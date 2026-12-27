package panel

import (
	"bufio"
	"context"
	"encoding/json"
	"html"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/pkg/apiproto"
)

// Integration test: the panel handler with the real apiBackend talks to the
// real internal/api server over loopback HTTP (SC-003, FR-072).
//
// @created-by T023
// @spec FR-021
// @spec FR-072

// itStatus is a StatusSource that always answers a running daemon.
type itStatus struct{}

func (itStatus) Status(context.Context) (apiproto.Status, error) {
	return apiproto.Status{State: "running"}, nil
}

// itSyncer and itPauser are the unused control seams of the server.
type itSyncer struct{}

func (itSyncer) Sync(context.Context, string) ([]string, []string, []string, error) {
	return nil, nil, nil, nil
}

type itPauser struct{}

func (itPauser) Paused() bool                          { return false }
func (itPauser) SetPaused(context.Context, bool) error { return nil }

// itBackend is the real apiBackend with canned page data. The daemon in this
// test has no card store, so Sources, Cards and Costs answer fixed data, but
// only after the real GET /status succeeded. A stopped daemon therefore fails
// through the real transport.
type itBackend struct {
	*apiBackend
	canned *fakeBackend
}

func (b itBackend) up(ctx context.Context) error {
	_, err := b.Status(ctx)
	return err
}

func (b itBackend) Sources(ctx context.Context) (apiproto.SourceList, error) {
	if err := b.up(ctx); err != nil {
		return apiproto.SourceList{}, err
	}
	return b.canned.Sources(ctx)
}

func (b itBackend) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	if err := b.up(ctx); err != nil {
		return apiproto.CardPage{}, err
	}
	return b.canned.Cards(ctx, p)
}

func (b itBackend) Costs(ctx context.Context) (apiproto.CostSummary, error) {
	if err := b.up(ctx); err != nil {
		return apiproto.CostSummary{}, err
	}
	return b.canned.Costs(ctx)
}

// newJarClient returns a client with a cookie jar that does not follow redirects.
func newJarClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func TestIntegrationLiveCardAndDaemonDown(t *testing.T) {
	token := testSecret(43)
	hub := api.NewHub()

	// Real listener first: the server checks the Host header against its port.
	srv := httptest.NewUnstartedServer(nil)
	portNum := srv.Listener.Addr().(*net.TCPAddr).Port
	apiSrv := api.New(api.Deps{
		Status: itStatus{}, Syncer: itSyncer{}, Pauser: itPauser{},
		Events: hub, Version: "v-test",
	}, api.WithToken(token), api.WithPort(portNum))
	srv.Config.Handler = apiSrv.Handler()
	srv.Start()
	closed := false
	closeDaemon := func() {
		if closed {
			return
		}
		closed = true
		srv.CloseClientConnections()
		srv.Close()
	}
	t.Cleanup(closeDaemon)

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
	be := itBackend{
		apiBackend: newAPIBackend(config.Overrides{ConfigPath: cfgPath, DataDir: dataDir},
			func(string) string { return "" }),
		canned: summaryBackend(),
	}

	// The panel over the real backend. It has its own hub, closed with the test.
	clock := &testClock{t: fixedNow}
	auth := newAuthStore(clock.Now)
	ph := newHub(hubOptions{Backend: be})
	t.Cleanup(ph.Close)
	panelSrv := httptest.NewServer(Handler(Deps{
		Backend: be, Now: clock.Now, Secret: testPanelSecret, Auth: auth, Hub: ph,
	}))
	t.Cleanup(panelSrv.Close)
	client := newJarClient(t)
	envs.Store(client, &testEnv{auth: auth, clock: clock})
	t.Cleanup(func() { envs.Delete(client) })

	login(t, panelSrv, client)

	status, body := getBody(t, panelSrv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("GET /: status %d, want 200", status)
	}
	mustContain(t, body, "claude-code", "Summary card A", "$0.25")
	if strings.Contains(html.UnescapeString(body), bannerText) {
		t.Error("banner shown while the daemon answers")
	}

	// Open /live and read lines on a channel.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, panelSrv.URL+"/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /live: status %d, want 200", resp.StatusCode)
	}
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()

	// SC-003: card.created reaches the browser within 2 s. The hub keeps no
	// history, so publish until the upstream stream is subscribed; the 2 s
	// limit is an upper bound, not a wait.
	data := json.RawMessage(`{"card_id":123,"project":"acme-store"}`)
	started := time.Now()
	deadline := time.After(2 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	got := false
	for !got {
		hub.Publish(apiproto.Event{Name: apiproto.EventCardCreated, Data: data})
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("live stream ended")
			}
			got = l == "event: card.created"
		case <-tick.C:
		case <-deadline:
			t.Fatal("card.created did not reach /live within 2s")
		}
	}
	if d := time.Since(started); d > 2*time.Second {
		t.Errorf("card.created arrived after %v, want within 2s", d)
	}

	// The daemon stops: "/" shows the banner with the cached data.
	closeDaemon()
	status, body = getBody(t, panelSrv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("GET / after stop: status %d, want 200 (the panel works)", status)
	}
	if !strings.Contains(html.UnescapeString(body), bannerText) {
		t.Error("banner is missing after the daemon stopped")
	}
	mustContain(t, body, "possibly old", "claude-code", "Summary card A", "$0.25")
}
