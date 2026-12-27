package tray

import (
	"context"
	"encoding/json"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Integration test: the controller with the real apiclient talks to the real
// internal/api server over loopback HTTP (SC-001, SC-002).
//
// @created-by T019
// @modified-by T045
// @modified-by T002
// @spec FR-004
// @spec FR-010
// @spec FR-011

// itStatus is a StatusSource that always answers an idle daemon.
type itStatus struct{ st apiproto.Status }

func (s itStatus) Status(context.Context) (apiproto.Status, error) { return s.st, nil }

// itSyncer and itPauser are the unused control seams of the server.
type itSyncer struct{}

func (itSyncer) Sync(context.Context, string) ([]string, []string, []string, error) {
	return nil, nil, nil, nil
}

type itPauser struct{}

func (itPauser) Paused() bool                          { return false }
func (itPauser) SetPaused(context.Context, bool) error { return nil }

// waitFor polls cond until it holds or the limit passes.
func waitFor(t *testing.T, limit time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out after %v waiting for %s", limit, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// apiEnv is a running API test server with a tray controller connected to it.
type apiEnv struct {
	sh          *fakeShell
	clk         *fakeClock
	closeServer func()
}

// startAPIController starts the real api.New server on a loopback port (127.0.0.1:0),
// writes the discovery files into a short temp dir and starts a controller with the real
// apiclient against it.
func startAPIController(t *testing.T, src api.StatusSource, hub *api.Hub) apiEnv {
	t.Helper()
	token := secretToken(43, secAlnum+"_-")

	// Real listener first: the server checks the Host header against its port.
	srv := httptest.NewUnstartedServer(nil)
	portNum := srv.Listener.Addr().(*net.TCPAddr).Port
	apiSrv := api.New(api.Deps{
		Status: src, Syncer: itSyncer{}, Pauser: itPauser{},
		Events: hub, Version: "v-test",
	}, api.WithToken(token), api.WithPort(portNum))
	srv.Config.Handler = apiSrv.Handler()
	srv.Start()
	closed := false
	closeServer := func() {
		if closed {
			return
		}
		closed = true
		// Cancel the api server base context first. The controller can open a new
		// GET /events stream between CloseClientConnections and Close, and the SSE
		// handler returns only when this context ends. The http.Server inside apiSrv
		// is never started here, so Shutdown only cancels the context and returns.
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := apiSrv.Shutdown(ctx); err != nil {
			t.Logf("api shutdown: %v", err)
		}
		srv.CloseClientConnections()
		srv.Close()
	}
	t.Cleanup(closeServer)

	// Temp data folder with run.json and api.token, found by Discover.
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.toml")
	run, _ := json.Marshal(map[string]string{"api_addr": srv.Listener.Addr().String()})
	if err := os.WriteFile(config.RunInfoPath(dataDir), run, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.TokenPath(cfgPath), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	discover := func() (apiclient.Endpoint, error) {
		return apiclient.Discover(apiclient.DiscoverOptions{
			ConfigPath: cfgPath, DataDir: dataDir,
			Getenv: func(string) string { return "" },
		})
	}

	clk := newFakeClock()
	ctrl := newController(newAPIDaemon(discover), nil)
	ctrl.clock = clk
	sh := newFakeShell()
	ctrl.Start(t.Context(), sh)
	t.Cleanup(ctrl.Stop)
	return apiEnv{sh: sh, clk: clk, closeServer: closeServer}
}

func TestIntegrationIdleSyncingNotAvailable(t *testing.T) {
	var idle apiproto.Status
	loadJSON(t, "status_idle.json", &idle)
	hub := api.NewHub()
	env := startAPIController(t, itStatus{st: idle}, hub)
	sh, clk, closeServer := env.sh, env.clk, env.closeServer

	waitFor(t, 3*time.Second, "icon idle", func() bool { return sh.Icon() == IconIdle })

	// SC-001: sync.started shows "syncing" within 2 s. The hub keeps no history,
	// so publish until the stream is subscribed; the event is idempotent.
	data := json.RawMessage(`{"source":"claude-code"}`)
	started := time.Now()
	waitFor(t, 2*time.Second, "icon syncing", func() bool {
		hub.Publish(apiproto.Event{Name: apiproto.EventSyncStarted, Data: data})
		return sh.Icon() == IconSyncing
	})
	if d := time.Since(started); d > 2*time.Second {
		t.Errorf("syncing shown after %v, want within 2s", d)
	}

	// SC-002: the server goes away; the fake clock drives the retry waits.
	closeServer()
	waitFor(t, 5*time.Second, "icon not_available", func() bool {
		clk.Advance(time.Second)
		return sh.Icon() == IconNotAvailable
	})
}

// scopeSource is a StatusSource whose scope block can change between tray updates.
// The tray package may not import internal/app or internal/store (.go-arch-lint.yml),
// so the test cannot call the app status builder. The source returns the block in
// the shape that builder emits: bundle_state, last_ok_read_at, mode and item counts.
//
// @created-by T045
type scopeSource struct {
	mu   sync.Mutex
	base apiproto.Status
	sc   *apiproto.ScopeStatus
}

// Set replaces the scope block that the next GET /status returns.
func (s *scopeSource) Set(sc *apiproto.ScopeStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sc = sc
}

func (s *scopeSource) Status(context.Context) (apiproto.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.base
	st.Scope = s.sc
	return st, nil
}

// TestIntegrationScopeTooltipAfterBundleChange checks SC-008: a valid bundle shows the
// scope counts and "allowlist ok"; after the sources.yaml turns invalid, one tray update
// shows "allowlist invalid" and the warning icon (quickstart Scenario 6).
//
// @created-by T045
// @spec FR-031
// @spec FR-032
// @spec SC-008
func TestIntegrationScopeTooltipAfterBundleChange(t *testing.T) {
	var idle apiproto.Status
	loadJSON(t, "status_idle.json", &idle)
	readAt := time.Date(2026, 11, 30, 9, 41, 0, 0, time.UTC)
	src := &scopeSource{base: idle}
	src.Set(&apiproto.ScopeStatus{
		BundleState:  "ok",
		BundlePath:   "bundle",
		BundleID:     "team-bundle",
		Problems:     []apiproto.ScopeProblem{},
		LastOKReadAt: &apiproto.Time{Time: readAt},
		Mode:         "normal",
		Items:        apiproto.ScopeCards{Team: 7, Personal: 3},
	})
	hub := api.NewHub()
	env := startAPIController(t, src, hub)
	sh := env.sh

	// First state: a valid bundle.
	wantOK := "Scope: team 7 · personal 3 · allowlist ok (read " +
		readAt.Local().Format("15:04") + ")"
	waitFor(t, 3*time.Second, "scope line with allowlist ok", func() bool {
		return strings.Contains(sh.Tooltip(), wantOK)
	})
	if got := sh.Icon(); got != IconIdle {
		t.Errorf("icon with a valid bundle = %v, want idle", got)
	}

	// The sources.yaml breaks: the scope recompute keeps the counts and marks the bundle
	// invalid. One status update (segment.queued reads /status without a throttle)
	// must show it.
	src.Set(&apiproto.ScopeStatus{
		BundleState: "invalid",
		BundlePath:  "bundle",
		Problems: []apiproto.ScopeProblem{{
			File: "sources.yaml", Line: 1, Message: "invalid sources.yaml",
		}},
		LastOKReadAt: &apiproto.Time{Time: readAt},
		Mode:         "normal",
		Items:        apiproto.ScopeCards{Team: 7, Personal: 3},
	})
	data := json.RawMessage(`{}`)
	waitFor(t, 3*time.Second, "warning icon and allowlist invalid", func() bool {
		// The hub keeps no history, so publish until the stream is subscribed.
		hub.Publish(apiproto.Event{Name: apiproto.EventSegmentQueued, Data: data})
		return sh.Icon() == IconWarning && strings.Contains(sh.Tooltip(), "allowlist invalid")
	})
	if tip := sh.Tooltip(); strings.Contains(tip, "allowlist ok") {
		t.Errorf("tooltip still shows allowlist ok: %q", tip)
	}
}
