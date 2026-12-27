package panel

import (
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api/apitest"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
)

// Performance test of the search page (SC-002): the panel with the real
// apiBackend renders GET /search over the real internal/api server and a
// real store with 10 000 cards. The server and the cards come from the shared
// perf fixture (api/apitest, storetest.SeedPerfCards), the same data as the
// 007 test in internal/api/perf_test.go (T061, SC-001).
//
// @created-by T040
// @spec SC-002

const (
	// perfCards is the size of the store.
	perfCards = 10_000
	// perfSearchLimit is the p95 budget of one GET /search page render (SC-002).
	perfSearchLimit = 500 * time.Millisecond
	// perfSearchCalls is the number of timed page requests.
	perfSearchCalls = 100
	// perfForceEnv makes the test run in CI too (same name as in internal/api).
	perfForceEnv = "MEMORTEX_PERF"
)

// perfP95 returns the median and the 95th percentile of the samples and sorts them.
func perfP95(samples []time.Duration) (p50, p95 time.Duration) {
	slices.Sort(samples)
	at := func(p float64) time.Duration { return samples[int(float64(len(samples)-1)*p+0.5)] }
	return at(0.50), at(0.95)
}

// writeDiscovery writes run.json with addr and api.token with token where
// Discover looks, and returns the overrides for the panel backend.
func writeDiscovery(t *testing.T, addr, token string) config.Overrides {
	t.Helper()
	dir := t.TempDir()
	dataDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.toml")
	run, err := json.Marshal(map[string]string{"api_addr": addr})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.RunInfoPath(dataDir), run, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.TokenPath(cfgPath), []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return config.Overrides{ConfigPath: cfgPath, DataDir: dataDir}
}

// searchPageFailure tells why a search page body is not a page with hits, or
// returns "" for a good page. A failed daemon call also answers 200 (a page
// with a banner), so the status alone proves nothing.
func searchPageFailure(body string) string {
	switch {
	case !strings.Contains(body, "</html>"):
		return "answer is not a full page"
	case !strings.Contains(body, `<ol class="hits">`):
		return "page has no hits list"
	}
	plain := html.UnescapeString(body)
	for _, kind := range []string{bannerDaemonDown, bannerRefused} {
		if text := bannerTexts[kind]; strings.Contains(plain, text) {
			return "page shows the banner " + kind
		}
	}
	return ""
}

// TestPerfSearchPageP95 checks that GET /search of the panel over 10 000 cards
// has a p95 <= 500 ms (SC-002). It is skipped with -short and in CI (shared
// runners have unstable timing); set MEMORTEX_PERF=1 to run it in CI.
//
// @created-by T040
// @spec SC-002
func TestPerfSearchPageP95(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv(perfForceEnv) != "1" {
		t.Skipf("p95 perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", perfForceEnv)
	}

	seeded := time.Now()
	addr, token := apitest.NewSeededServer(t, perfCards)
	t.Logf("seeded %d cards in %v", perfCards, time.Since(seeded).Round(time.Millisecond))

	be := newAPIBackend(writeDiscovery(t, addr, token), func(string) string { return "" })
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

	call := func(q string) time.Duration {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			panelSrv.URL+"/search?q="+url.QueryEscape(q), http.NoBody)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /search %q: %v", q, err)
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		took := time.Since(start)
		if err != nil {
			t.Fatalf("read /search %q: %v", q, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /search %q: status %d, want 200", q, resp.StatusCode)
		}
		if why := searchPageFailure(string(body)); why != "" {
			t.Fatalf("GET /search %q: %s", q, why)
		}
		return took
	}

	perfQueries := apitest.PerfQueries()
	for _, q := range perfQueries { // warm-up
		call(q)
	}
	samples := make([]time.Duration, 0, perfSearchCalls)
	for i := range perfSearchCalls {
		samples = append(samples, call(perfQueries[i%len(perfQueries)]))
	}
	p50, p95 := perfP95(samples)
	t.Logf("GET /search page over %d cards: n=%d p50=%v p95=%v max=%v (budget %v)",
		perfCards, len(samples), p50, p95, samples[len(samples)-1], perfslack.Scale(perfSearchLimit))
	if p95 > perfslack.Scale(perfSearchLimit) {
		t.Errorf("p95 = %v, want <= %v", p95, perfslack.Scale(perfSearchLimit))
	}
}
