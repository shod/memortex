package app

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// qualityAPICall sends one request with the API token and decodes the answer.
//
// @created-by T020
func qualityAPICall(t *testing.T, ep apiclient.Endpoint, method, path string, out any) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://"+ep.Addr+path, nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+ep.Token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if out != nil && (resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusAccepted) {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("decode %s: %v", path, err)
		}
	}
	return resp.StatusCode
}

// TestQualityEndToEnd starts the daemon with normal, thin and near-duplicate
// cards, queues a build with POST /quality/rebuild and checks that GET /quality
// shows the counts, and that the Quality status line is set.
//
// @created-by T020
// @spec FR-001
// @spec FR-008
func TestQualityEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	cfg := apiTestConfig(t, loopbackPort(t))
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatalf("create data folder: %v", err)
	}
	seed, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	long := "Retry policy of the export queue uses exponential backoff with jitter and a cap of five attempts per batch."
	storetest.SeedCards(t, seed, []store.Card{
		{Type: "note", Title: "Retry policy", Summary: long, AtomsJSON: "[]", Importance: 2},
		{Type: "note", Title: "Retry policy copy", Summary: long + " Done.", AtomsJSON: "[]", Importance: 2},
		{Type: "note", Title: "Cache layout", Summary: "The cache keeps one file per project and one index file for the whole data folder.", AtomsJSON: "[]", Importance: 2},
		{Type: "note", Title: "Tiny", Summary: "short", AtomsJSON: "[]", Importance: 2},
	})
	if err := seed.Close(); err != nil {
		t.Fatalf("close seed store: %v", err)
	}

	startAPIRun(t, cfg)
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}

	var before apiproto.QualityReport
	if code := qualityAPICall(t, ep, http.MethodGet, "/quality", &before); code != http.StatusOK || before.Status != "never" {
		t.Fatalf("GET /quality before the build = %d status %q, want 200 never", code, before.Status)
	}
	if code := qualityAPICall(t, ep, http.MethodPost, "/quality/rebuild", nil); code != http.StatusAccepted && code != http.StatusOK {
		t.Fatalf("POST /quality/rebuild = %d", code)
	}

	deadline := time.Now().Add(10 * time.Second)
	var rep apiproto.QualityReport
	for {
		rep = apiproto.QualityReport{}
		qualityAPICall(t, ep, http.MethodGet, "/quality", &rep)
		if rep.Status == "ok" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("quality build did not finish within 10s; last status %q", rep.Status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rep.Total != 4 || rep.Thin != 1 || rep.DupGroups != 1 || rep.DupCards != 2 {
		t.Errorf("report total/thin/dup groups/dup cards = %d/%d/%d/%d, want 4/1/1/2", rep.Total, rep.Thin, rep.DupGroups, rep.DupCards)
	}

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	if r.Quality == nil || r.Quality.Status != "ok" || r.Quality.DupGroups != 1 || r.Quality.ThinPct != 25 {
		t.Errorf("status quality = %+v, want ok, 1 dup group, thin 25%%", r.Quality)
	}
}
