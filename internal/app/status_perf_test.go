package app

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

const (
	// readPerfLimit is the p95 budget of one GET /status or GET /projects (issue #115).
	readPerfLimit = 300 * time.Millisecond
	readPerfCalls = 20
	readPerfCards = 10_000
	readPerfRuns  = 100_000
	// readPerfEmptyProjects is the number of projects without a card. They are the worst case
	// of the project list: no card stops the search early.
	readPerfEmptyProjects = 20
)

// seedReadPerf fills a new store with the sizes of a real database after some months of work.
func seedReadPerf(t *testing.T, path string) {
	t.Helper()
	ctx := t.Context()
	s, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	defer func() { _ = s.Close() }()
	storetest.SeedPerfCards(t, s, readPerfCards)
	for i := range readPerfEmptyProjects {
		slug := fmt.Sprintf("empty-%d", i)
		if _, err := s.UpsertProject(ctx, store.Project{Slug: slug, Name: slug}); err != nil {
			t.Fatalf("seed project: %v", err)
		}
	}

	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO sync_runs(source_id, started_at, finished_at, status)
		SELECT (SELECT MIN(id) FROM sources), at, at, 'ok'
		FROM (SELECT strftime('%Y-%m-%dT%H:%M:%fZ', 1767225600 + i * 60, 'unixepoch') AS at FROM n)`,
		readPerfRuns); err != nil {
		t.Fatalf("seed sync runs: %v", err)
	}
}

// TestPerfStatusAndProjects checks that GET /status and GET /projects have a round-trip
// p95 <= 300 ms on a large database (issue #115). It is skipped with -short and in CI, where the
// timing is not stable; MEMORTEX_PERF=1 runs it in CI.
//
// @spec FR-004
func TestPerfStatusAndProjects(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv("MEMORTEX_PERF") != "1" {
		t.Skip("perf test skipped in CI: shared runner timing is not stable")
	}
	cfg := config.Config{ConfigPath: filepath.Join(t.TempDir(), "config.toml"), DataDir: t.TempDir()}
	seedReadPerf(t, config.StorePath(cfg.DataDir))
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open read-only store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	token := strings.Repeat("ab", 32)
	srv := api.New(api.Deps{Store: st, Status: statusSource{cfg: cfg, addr: addr, started: time.Now(), st: st}},
		api.WithToken(token), api.WithPort(ln.Addr().(*net.TCPAddr).Port))
	done := make(chan error, 1)
	go func() { done <- srv.Serve(context.WithoutCancel(t.Context()), ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if err := <-done; err != nil {
			t.Logf("Serve: %v", err)
		}
	})

	for path, want := range map[string]string{"/status": `"cards"`, "/projects": `"perf-0"`} {
		t.Run(path[1:], func(t *testing.T) {
			samples := make([]time.Duration, 0, readPerfCalls)
			for range readPerfCalls {
				took, body := timedGet(t, "http://"+addr+path, token)
				if !strings.Contains(body, want) {
					t.Fatalf("GET %s has no %s: %s", path, want, body)
				}
				samples = append(samples, took)
			}
			slices.Sort(samples)
			p95, limit := samples[readPerfCalls*95/100-1], perfslack.Scale(readPerfLimit)
			t.Logf("GET %s: p50=%v p95=%v (budget %v)", path, samples[readPerfCalls/2], p95, limit)
			if p95 > limit {
				t.Errorf("GET %s p95 = %v, want <= %v", path, p95, limit)
			}
		})
	}
}

// timedGet sends one GET request with the token and returns its time and body.
func timedGet(t *testing.T, url, token string) (time.Duration, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: time.Minute}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	took := time.Since(start)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d: %s", url, resp.StatusCode, body)
	}
	return took, string(body)
}
