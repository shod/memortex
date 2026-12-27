package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// apiTestConfig returns a Config for an in-process daemon run with the API on
// the given port. The token goes next to ConfigPath.
//
// @created-by T011
// @spec FR-001
func apiTestConfig(t *testing.T, port int) config.Config {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config"), 0o700); err != nil {
		t.Fatalf("create config folder: %v", err)
	}
	return config.Config{
		ConfigPath:      filepath.Join(root, "config", "config.toml"),
		DataDir:         filepath.Join(root, "data"),
		LogLevel:        "info",
		ShutdownTimeout: 5 * time.Second,
		APIPort:         port,
	}
}

// loopbackPort returns a port on 127.0.0.1 that was free a moment ago.
//
// @created-by T011
// @spec FR-001
func loopbackPort(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find a free port: %v", err)
	}
	defer func() { _ = ln.Close() }()
	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", ln.Addr())
	}
	return addr.Port
}

// apiRun is a daemon started in-process by startAPIRun.
//
// @created-by T011
type apiRun struct {
	cfg    config.Config
	cancel context.CancelFunc
	done   chan int
	stderr *bytes.Buffer
}

// startAPIRun runs the daemon in a goroutine and waits for the "ready" log
// line. The cleanup stops the daemon if the test did not.
//
// @created-by T011
// @spec FR-001
func startAPIRun(t *testing.T, cfg config.Config) *apiRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &apiRun{cfg: cfg, cancel: cancel, done: make(chan int, 1), stderr: &bytes.Buffer{}}
	go func() { r.done <- runDaemon(ctx, cfg, r.stderr) }()
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-r.done:
			r.done <- code
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop at cleanup")
		}
	})

	readyWait := perfslack.Scale(5 * time.Second)
	deadline := time.Now().Add(readyWait)
	for {
		data, _ := os.ReadFile(config.LogPath(cfg.DataDir))
		if strings.Contains(string(data), `"msg":"ready"`) {
			return r
		}
		if time.Now().After(deadline) {
			t.Fatalf("ready log line did not appear within %v\nstderr: %s", readyWait, r.stderr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// stop cancels the run and returns the exit code.
//
// @created-by T011
func (r *apiRun) stop(t *testing.T) int {
	t.Helper()
	r.cancel()
	select {
	case code := <-r.done:
		r.done <- code
		return code
	case <-time.After(10 * time.Second):
		t.Fatal("daemon did not stop within 10s")
		return -1
	}
}

// runJSONFields reads run.json as a generic map.
//
// @created-by T011
// @spec FR-004
func runJSONFields(t *testing.T, dataDir string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(config.RunInfoPath(dataDir))
	if err != nil {
		t.Fatalf("read run.json: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("parse run.json: %v", err)
	}
	return m
}

// TestAPIDaemonServesStatusThroughClient runs the daemon with the API on, then
// finds it with apiclient.Discover and calls Status. It also checks the token
// file, api_addr in run.json, the loopback address, and the stop.
//
// @created-by T011
// @spec FR-001
// @spec FR-003
// @spec FR-024
func TestAPIDaemonServesStatusThroughClient(t *testing.T) {
	port := loopbackPort(t)
	cfg := apiTestConfig(t, port)
	r := startAPIRun(t, cfg)

	if data, err := os.ReadFile(config.TokenPath(cfg.ConfigPath)); err != nil || strings.TrimSpace(string(data)) == "" {
		t.Errorf("api.token next to the config: err = %v, length = %d", err, len(data))
	}
	addr, _ := runJSONFields(t, cfg.DataDir)["api_addr"].(string)
	host, gotPort, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" || gotPort != strconv.Itoa(port) {
		t.Fatalf("run.json api_addr = %q (err %v), want 127.0.0.1:%d", addr, err, port)
	}

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	st, err := apiclient.New(ep).Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if st.State != "running" || st.PID != os.Getpid() {
		t.Errorf("Status = state %q pid %d, want running and pid %d", st.State, st.PID, os.Getpid())
	}

	if code := r.stop(t); code != ExitOK {
		t.Fatalf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
	if _, err := os.Stat(config.RunInfoPath(cfg.DataDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("run.json still exists after stop: %v", err)
	}
	if conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(context.Background(), "tcp", addr); err == nil {
		_ = conn.Close()
		t.Errorf("the API still listens on %s after stop", addr)
	}
}

// TestAPIDaemonServesSearchAndCards seeds one card, runs the daemon with the API
// on, and checks that Search and Cards answer with the card (not 503).
//
// @created-by T016
// @spec FR-001
func TestAPIDaemonServesSearchAndCards(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	seed, err := store.Open(context.Background(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	storetest.SeedCards(t, seed, []store.Card{
		{Type: "note", Title: "Zebrafish rollout", Summary: "zebrafish rollout plan", Importance: 2},
	})
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	startAPIRun(t, cfg)
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	c := apiclient.New(ep)

	found, err := c.Search(context.Background(), apiproto.SearchParams{Query: "zebrafish"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(found.Hits) != 1 {
		t.Errorf("Search returned %d hits, want 1", len(found.Hits))
	}
	page, err := c.Cards(context.Background(), apiproto.CardParams{})
	if err != nil {
		t.Fatalf("Cards: %v", err)
	}
	if len(page.Cards) != 1 {
		t.Errorf("Cards returned %d cards, want 1", len(page.Cards))
	}
}

// TestAPIDaemonPortZeroHasNoListener checks that api_port = 0 writes no token
// and no api_addr.
//
// @created-by T011
// @spec FR-001
func TestAPIDaemonPortZeroHasNoListener(t *testing.T) {
	cfg := apiTestConfig(t, 0)
	r := startAPIRun(t, cfg)

	if _, has := runJSONFields(t, cfg.DataDir)["api_addr"]; has {
		t.Error("run.json has api_addr while the API is off")
	}
	if _, err := os.Stat(config.TokenPath(cfg.ConfigPath)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("api.token exists while the API is off: %v", err)
	}
	if code := r.stop(t); code != ExitOK {
		t.Errorf("exit code = %d, want %d", code, ExitOK)
	}
}

// TestAPIDaemonBusyPortKeepsRunning holds the port and checks that the daemon
// runs, logs one error line, and writes no api_addr.
//
// @created-by T011
// @spec FR-008
func TestAPIDaemonBusyPortKeepsRunning(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("hold a port: %v", err)
	}
	defer func() { _ = ln.Close() }()
	busy, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("listener address is %T, want *net.TCPAddr", ln.Addr())
	}
	cfg := apiTestConfig(t, busy.Port)
	r := startAPIRun(t, cfg)

	if _, has := runJSONFields(t, cfg.DataDir)["api_addr"]; has {
		t.Error("run.json has api_addr while the port is busy")
	}
	// Count only the API error records. The test environment has no claude
	// command, so the carder logs its own unrelated error asynchronously.
	errorLines := 0
	for _, rec := range logRecords(t, config.LogPath(cfg.DataDir)) {
		level, _ := rec["level"].(string)
		msg, _ := rec["msg"].(string)
		if strings.EqualFold(level, "error") && strings.HasPrefix(msg, "api") {
			errorLines++
		}
	}
	if errorLines != 1 {
		t.Errorf("error log records = %d, want 1", errorLines)
	}
	if code := r.stop(t); code != ExitOK {
		t.Errorf("exit code = %d, want %d\nstderr: %s", code, ExitOK, r.stderr.String())
	}
}

// postShutdown sends POST /shutdown with the daemon token and returns the HTTP
// status. A transport error returns 0 and the error.
//
// @created-by T024
// @spec FR-025
func postShutdown(t *testing.T, addr, token string) (int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/shutdown", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode, nil
}

// TestAPIDaemonShutdownRoute sends POST /shutdown to a running test daemon on a
// free port. The daemon must answer 202, stop cleanly with exit code 0 within
// shutdown_timeout, log "stop requested" with reason=api, free run.lock and
// remove run.json. A second request during the stop must not force the stop.
//
// @created-by T024
// @spec FR-025
func TestAPIDaemonShutdownRoute(t *testing.T) {
	cfg := apiTestConfig(t, loopbackPort(t))
	r := startAPIRun(t, cfg)

	addr, _ := runJSONFields(t, cfg.DataDir)["api_addr"].(string)
	raw, err := os.ReadFile(config.TokenPath(cfg.ConfigPath))
	if err != nil {
		t.Fatalf("read token: %v", err)
	}
	token := strings.TrimSpace(string(raw))

	code, err := postShutdown(t, addr, token)
	if err != nil || code != http.StatusAccepted {
		t.Fatalf("POST /shutdown = status %d, err %v, want 202", code, err)
	}
	// A second request while the stop runs: 202 or a transport error, never a forced stop.
	if code2, err2 := postShutdown(t, addr, token); err2 == nil && code2 != http.StatusAccepted {
		t.Errorf("second POST /shutdown = status %d, want 202 or a transport error", code2)
	}

	select {
	case exit := <-r.done:
		r.done <- exit
		if exit != ExitOK {
			t.Fatalf("exit code = %d, want %d (a forced stop gives 130)\nstderr: %s", exit, ExitOK, r.stderr.String())
		}
	case <-time.After(cfg.ShutdownTimeout + 2*time.Second):
		t.Fatalf("daemon did not stop within shutdown_timeout after POST /shutdown")
	}

	var found bool
	for _, rec := range logRecords(t, config.LogPath(cfg.DataDir)) {
		if rec["msg"] == "stop requested" {
			found = true
			if rec["reason"] != "api" {
				t.Errorf("stop requested reason = %v, want api", rec["reason"])
			}
		}
	}
	if !found {
		t.Error(`log has no "stop requested" line`)
	}
	if held, err := platform.ProbeLock(config.LockPath(cfg.DataDir)); err != nil || held {
		t.Errorf("run.lock held = %v, err = %v, want free", held, err)
	}
	if _, err := os.Stat(config.RunInfoPath(cfg.DataDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("run.json still exists after stop: %v", err)
	}
}

// causeAtLogHandler records the cancel cause of the run at the time of the
// "stop requested" record.
type causeAtLogHandler struct {
	// cause returns the cancel cause of the run.
	cause  func() error
	causes chan error
}

func (h causeAtLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h causeAtLogHandler) Handle(_ context.Context, rec slog.Record) error {
	if rec.Message == "stop requested" {
		h.causes <- h.cause()
	}
	return nil
}

func (h causeAtLogHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h causeAtLogHandler) WithGroup(string) slog.Handler { return h }

// TestStopRequesterCancelsBeforeLog checks that RequestStop cancels the run
// before it logs, so a log call that blocks cannot keep the daemon running.
//
// @created-by T032
// @spec FR-025
func TestStopRequesterCancelsBeforeLog(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	causes := make(chan error, 1)
	s := stopRequester{logger: slog.New(causeAtLogHandler{
		cause:  func() error { return context.Cause(ctx) },
		causes: causes,
	}), cancel: cancel}

	s.RequestStop("api")

	select {
	case cause := <-causes:
		if !errors.Is(cause, errStopRequest) {
			t.Errorf("cancel cause at the log call = %v, want %v", cause, errStopRequest)
		}
	default:
		t.Fatal(`no "stop requested" record`)
	}
}
