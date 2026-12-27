package app

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// fastClock is a real clock whose After waits a thousandth of the time. The
// end-to-end test uses it to skip the 5-second quiet time of the Runner.
//
// @created-by T018
type fastClock struct{}

// Now returns the wall-clock time.
func (fastClock) Now() time.Time { return time.Now() }

// After fires after d/1000.
func (fastClock) After(d time.Duration) <-chan time.Time { return time.After(d / 1000) }

// TestContradictEndToEnd runs the daemon with a fake provider that always
// answers "supersedes". A decision note and then an opposite decision note go
// in through the API. The note path wakes the contradiction Runner, and the
// supersedes link (newer to older, origin auto) appears.
//
// @created-by T018
// @spec FR-001, FR-002, FR-006
func TestContradictEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	cfg := apiTestConfig(t, loopbackPort(t))
	provider := answerProvider{text: `{"verdict":"supersedes","reason":"gRPC replaces REST for the public API."}`}

	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	ready := make(chan struct{}, 1)
	hooks := &runHooks{
		tick: 20 * time.Millisecond, provider: provider, contradictClock: fastClock{},
		afterReady: func(*slog.Logger) { ready <- struct{}{} },
	}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()
	select {
	case <-ready:
	case code := <-done:
		t.Fatalf("runDaemon returned %d before ready\nstderr: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("daemon was not ready within 10s")
	}
	t.Cleanup(func() {
		cancelRun()
		select {
		case code := <-done:
			if code != ExitOK {
				t.Errorf("daemon exit code = %d, want 0\nstderr: %s", code, stderr.String())
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop within 10s")
		}
	})

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	c := apiclient.New(ep)
	older, err := c.RecordNote(t.Context(), apiproto.NoteRequest{
		Text: "Use REST for the public API", Type: "decision", Reason: "simple for clients", Project: "demo",
		Tags: []string{"public", "api", "rest"},
	})
	if err != nil {
		t.Fatalf("record older note: %v", err)
	}
	time.Sleep(20 * time.Millisecond) // the second note must have a later time
	newer, err := c.RecordNote(t.Context(), apiproto.NoteRequest{
		Text: "Switch the public API to gRPC and remove REST", Type: "decision", Reason: "REST is too slow", Project: "demo",
		Tags: []string{"public", "api", "rest", "grpc"},
	})
	if err != nil {
		t.Fatalf("record newer note: %v", err)
	}

	deadline := time.Now().Add(15 * time.Second)
	for {
		links := cardLinks(t, cfg.DataDir, newer.CardID)
		for _, l := range links {
			if l.SrcCardID == newer.CardID && l.DstCardID == older.CardID && l.Relation == "supersedes" && l.Origin == "auto" {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no supersedes link %d -> %d within 15s; links: %+v\nstderr: %s", newer.CardID, older.CardID, links, stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// cardLinks reads the links of a card with a read-only store.
//
// @created-by T018
func cardLinks(t *testing.T, dataDir string, id int64) []store.CardLink {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadOnly)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()
	links, err := st.ListCardLinks(t.Context(), id)
	if err != nil {
		t.Fatalf("list links: %v", err)
	}
	return links
}
