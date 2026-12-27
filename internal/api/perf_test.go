package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T061
// @spec SC-001, SC-002

const (
	// perfCards is the size of the store of the search test (SC-001).
	perfCards = 10_000
	// perfSearchLimit is the p95 budget of one GET /search round trip (SC-001).
	perfSearchLimit = 150 * time.Millisecond
	// perfSearchCalls is the number of timed searches.
	perfSearchCalls = 200
	// perfProjectsLimit is the p95 budget of one GET /projects round trip (SC-003).
	perfProjectsLimit = 200 * time.Millisecond
	// perfProjectsCalls is the number of timed project list calls.
	perfProjectsCalls = 200
	// perfEventLimit is the p95 budget of the event delivery time (SC-002).
	perfEventLimit = time.Second
	// perfEventCount is the number of events published to every stream.
	perfEventCount = 200
	// perfEventGap is the pause between two published events.
	perfEventGap = 5 * time.Millisecond
	// perfStreams is the number of open event streams (SC-002).
	perfStreams = 3
	// perfForceEnv makes the perf tests run in CI too (same name as in internal/mcpserver).
	perfForceEnv = "MEMORTEX_PERF"
	// perfEventName is the name of the events the test publishes.
	perfEventName = apiproto.EventCardCreated
)

// perfQueries are the control queries of the shared perf fixture (storetest).
var perfQueries = storetest.PerfQueries()

// skipPerfInCI skips a p95 test in CI and with -short. Shared CI runners have
// unstable timing, like in internal/mcpserver; set MEMORTEX_PERF=1 to run it in CI.
//
// @created-by T061
func skipPerfInCI(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv(perfForceEnv) != "1" {
		t.Skipf("p95 perf test skipped in CI: shared runner timing is not stable; set %s=1 to run it", perfForceEnv)
	}
}

// perfP95 returns the 95th percentile of the samples and sorts them.
func perfP95(samples []time.Duration) (p50, p95 time.Duration) {
	slices.Sort(samples)
	at := func(p float64) time.Duration { return samples[int(float64(len(samples)-1)*p+0.5)] }
	return at(0.50), at(0.95)
}

// seedPerfStore fills a new store file with perfCards cards of the shared
// perf fixture (storetest.SeedPerfCards).
func seedPerfStore(t *testing.T, path string) {
	t.Helper()
	rw, err := store.Open(t.Context(), path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store to seed: %v", err)
	}
	defer func() { _ = rw.Close() }()
	start := time.Now()
	storetest.SeedPerfCards(t, rw, perfCards)
	t.Logf("seeded %d cards in %v", perfCards, time.Since(start).Round(time.Millisecond))
}

// startPerfServer serves a new server on 127.0.0.1:0 and returns its base URL
// and the bearer token. The token is built at run time. The server stops when
// the test ends.
func startPerfServer(t *testing.T, deps Deps) (base, token string) {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	token = mwToken(7)
	s := New(deps, WithToken(token), WithPort(port))
	done := make(chan error, 1)
	go func() { done <- s.Serve(context.WithoutCancel(t.Context()), ln) }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), sseWait)
		defer cancel()
		_ = s.Shutdown(ctx)
		if err := <-done; err != nil {
			t.Logf("Serve: %v", err)
		}
	})
	return "http://" + ln.Addr().String(), token
}

// TestPerfSearchEndpointP95 checks that GET /search over 10 000 cards has a
// round-trip p95 <= 150 ms (SC-001). It is skipped with -short and in CI.
//
// @created-by T061
// @spec SC-001
func TestPerfSearchEndpointP95(t *testing.T) {
	skipPerfInCI(t)
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedPerfStore(t, path)
	ro, err := store.Open(t.Context(), path, store.ReadOnly)
	if err != nil {
		t.Fatalf("open read-only store: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	base, token := startPerfServer(t, Deps{Store: ro, Version: sseVersion})
	client := &http.Client{Timeout: 10 * time.Second}
	call := func(q string) time.Duration {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
			base+"/search?q="+url.QueryEscape(q), http.NoBody)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /search %q: %v", q, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		took := time.Since(start)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /search %q: status %d, want 200", q, resp.StatusCode)
		}
		return took
	}

	for _, q := range perfQueries { // warm-up
		call(q)
	}
	samples := make([]time.Duration, 0, perfSearchCalls)
	for i := range perfSearchCalls {
		samples = append(samples, call(perfQueries[i%len(perfQueries)]))
	}
	p50, p95 := perfP95(samples)
	t.Logf("GET /search over %d cards: n=%d p50=%v p95=%v max=%v (budget %v)",
		perfCards, len(samples), p50, p95, samples[len(samples)-1], perfslack.Scale(perfSearchLimit))
	if p95 > perfslack.Scale(perfSearchLimit) {
		t.Errorf("p95 = %v, want <= %v", p95, perfslack.Scale(perfSearchLimit))
	}
}

// TestPerfProjectsEndpointP95 checks that GET /projects over 10 000 cards has a
// round-trip p95 <= 200 ms (SC-003). It is skipped with -short and in CI.
//
// @created-by T020
// @spec SC-003
func TestPerfProjectsEndpointP95(t *testing.T) {
	skipPerfInCI(t)
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedPerfStore(t, path)
	ro, err := store.Open(t.Context(), path, store.ReadOnly)
	if err != nil {
		t.Fatalf("open read-only store: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	base, token := startPerfServer(t, Deps{Store: ro, Version: sseVersion})
	client := &http.Client{Timeout: 10 * time.Second}
	call := func() (time.Duration, int) {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, base+"/projects", http.NoBody)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET /projects: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		took := time.Since(start)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /projects: status %d, want 200", resp.StatusCode)
		}
		var list apiproto.ProjectList
		if err := json.Unmarshal(body, &list); err != nil {
			t.Fatalf("decode GET /projects: %v", err)
		}
		return took, len(list.Projects)
	}

	call() // warm-up
	samples := make([]time.Duration, 0, perfProjectsCalls)
	projects := 0
	for range perfProjectsCalls {
		took, n := call()
		samples = append(samples, took)
		projects = n
	}
	if projects == 0 {
		t.Fatal("GET /projects returned an empty projects array on a seeded store")
	}
	p50, p95 := perfP95(samples)
	t.Logf("GET /projects over %d cards: projects=%d n=%d p50=%v p95=%v max=%v (budget %v)",
		perfCards, projects, len(samples), p50, p95, samples[len(samples)-1], perfslack.Scale(perfProjectsLimit))
	if p95 > perfslack.Scale(perfProjectsLimit) {
		t.Errorf("p95 = %v, want <= %v", p95, perfslack.Scale(perfProjectsLimit))
	}
}

// perfStamp is the data of a published perf event.
type perfStamp struct {
	N int `json:"n"`
}

// sentLog keeps the publish time of each event. It uses the monotonic clock,
// which is finer than the wall clock on Windows.
type sentLog struct {
	mu    sync.Mutex
	times []time.Time
}

func (l *sentLog) add(t time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.times = append(l.times, t)
}

func (l *sentLog) at(n int) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.times[n]
}

// readPerfStream reads frames from one stream until count events of perfEventName
// arrived. It returns the publish-to-receive time of each event.
func readPerfStream(r io.Reader, count int, sent *sentLog) ([]time.Duration, error) {
	br := bufio.NewReader(r)
	var event string
	out := make([]time.Duration, 0, count)
	for len(out) < count {
		line, err := br.ReadString('\n')
		if err != nil {
			return out, fmt.Errorf("after %d events: %w", len(out), err)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && event == perfEventName:
			var st perfStamp
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &st); err != nil {
				return out, fmt.Errorf("decode data: %w", err)
			}
			out = append(out, time.Since(sent.at(st.N)))
		}
	}
	return out, nil
}

// TestPerfEventDeliveryP95 checks that an event reaches each of 3 open streams
// with p95 <= 1 s after Publish (SC-002). It is skipped with -short and in CI.
//
// @created-by T061
// @spec SC-002
func TestPerfEventDeliveryP95(t *testing.T) {
	skipPerfInCI(t)
	hub := NewHub()
	base, token := startPerfServer(t, Deps{Events: hub, Version: sseVersion})

	type result struct {
		samples []time.Duration
		err     error
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	results := make(chan result, perfStreams)
	sent := &sentLog{}
	var wg sync.WaitGroup
	for range perfStreams {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/events", http.NoBody)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req) //nolint:bodyclose // closed by the reader goroutine below
		if err != nil {
			t.Fatalf("GET /events: %v", err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET /events status = %d, want 200", resp.StatusCode)
		}
		// Do returned, so the handler has already subscribed the stream.
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { _ = resp.Body.Close() }()
			s, err := readPerfStream(resp.Body, perfEventCount, sent)
			results <- result{samples: s, err: err}
		}()
	}

	for i := range perfEventCount {
		data, err := json.Marshal(perfStamp{N: i})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		sent.add(time.Now())
		hub.Publish(apiproto.Event{Name: perfEventName, Data: data})
		time.Sleep(perfEventGap)
	}
	wg.Wait()
	close(results)

	var all []time.Duration
	for r := range results {
		if r.err != nil {
			t.Fatalf("stream: %v", r.err)
		}
		all = append(all, r.samples...)
	}
	p50, p95 := perfP95(all)
	t.Logf("event delivery: streams=%d n=%d p50=%v p95=%v max=%v (budget %v)",
		perfStreams, len(all), p50, p95, all[len(all)-1], perfslack.Scale(perfEventLimit))
	if p95 > perfslack.Scale(perfEventLimit) {
		t.Errorf("p95 = %v, want <= %v", p95, perfslack.Scale(perfEventLimit))
	}
}
