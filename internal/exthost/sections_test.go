package exthost

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/ext"
)

// sectionFixture is a bundle folder with one section runner and a manual clock.
type sectionFixture struct {
	root  string
	clock *manualClock
	r     *SectionRunner
	loads atomic.Int64
	last  atomic.Pointer[ext.BundleLoad]
	fail  atomic.Bool
	logs  *jobLog
}

// startSection starts a runner of the folder "ex". With watch false the runner uses the poll only.
func startSection(t *testing.T, watch bool) *sectionFixture {
	t.Helper()
	f := &sectionFixture{root: t.TempDir(), clock: &manualClock{}, logs: &jobLog{}}
	writeSectionFile(t, f.root, "ex/a.yaml", "a: 1\n")
	f.r = &SectionRunner{
		module: "m", folder: "ex", clock: f.clock, root: f.root,
		log:      slog.New(slog.NewTextHandler(f.logs, nil)),
		debounce: 20 * time.Millisecond, noWatch: !watch, stop: make(chan struct{}),
		load: func(_ context.Context, _ ext.Daemon, in ext.BundleLoad) error {
			f.loads.Add(1)
			f.last.Store(&in)
			if f.fail.Load() {
				return errors.New("secret file text")
			}
			return nil
		},
	}
	f.r.start(t.Context())
	ctx, cancel := context.WithCancel(t.Context())
	go func() { _ = f.r.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if !f.r.Wait(5 * time.Second) {
			t.Errorf("runner did not stop")
		}
	})
	return f
}

func writeSectionFile(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatalf("make folder: %v", err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatalf("write file: %v", err)
	}
}

// tick fires the newest poll channel of the manual clock and waits until the runner has armed the
// next one, so the cycle of the tick has started.
func (f *sectionFixture) tick(t *testing.T) {
	t.Helper()
	f.clock.mu.Lock()
	n := len(f.clock.arms)
	ch := f.clock.arms[n-1]
	f.clock.mu.Unlock()
	ch <- time.Time{}
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.clock.mu.Lock()
		armed := len(f.clock.arms)
		f.clock.mu.Unlock()
		if armed > n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the runner did not arm the next poll")
		}
		time.Sleep(time.Millisecond)
	}
}

// waitLoads waits until the load count is n.
func (f *sectionFixture) waitLoads(t *testing.T, n int64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.loads.Load() != n {
		if time.Now().After(deadline) {
			t.Fatalf("loads = %d, want %d", f.loads.Load(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestSectionRunnerPollLoadsOnChangeOnly checks that the section loads at start, that a poll tick
// with the same files does not load, and that a changed file loads on the next tick.
//
// @created-by T031
// @spec FR-019
func TestSectionRunnerPollLoadsOnChangeOnly(t *testing.T) {
	f := startSection(t, false)
	f.waitLoads(t, 1)

	f.tick(t)
	// The cycle of the first tick runs after the runner arms the next poll. The runner is one
	// goroutine, so when a second tick is taken (it arms the poll again), the first cycle has
	// ended. This replaces a fixed sleep.
	f.tick(t)
	if n := f.loads.Load(); n != 1 {
		t.Fatalf("loads after a tick with no change = %d, want 1", n)
	}
	writeSectionFile(t, f.root, "ex/a.yaml", "a: 22\n")
	f.tick(t)
	f.waitLoads(t, 2)
	if got := string(f.last.Load().Files[0].Data); got != "a: 22\n" {
		t.Errorf("data = %q, want the new text", got)
	}
}

// TestSectionRunnerFileEventLoads checks that a file event loads after the quiet time, with no
// clock move.
//
// @created-by T031
// @spec FR-019
func TestSectionRunnerFileEventLoads(t *testing.T) {
	f := startSection(t, true)
	f.waitLoads(t, 1)

	writeSectionFile(t, f.root, "ex/b.yaml", "b: 1\n")
	f.waitLoads(t, 2)
	if got := len(f.last.Load().Files); got != 2 {
		t.Errorf("files = %d, want 2", got)
	}
}

// TestSectionRunnerFailedLoadRetries checks that a failed Load gives a fixed log line with no
// error text, and that the next tick loads again although no file changed.
//
// @created-by T031
func TestSectionRunnerFailedLoadRetries(t *testing.T) {
	f := startSection(t, false)
	f.waitLoads(t, 1)

	f.fail.Store(true)
	writeSectionFile(t, f.root, "ex/a.yaml", "a: 333\n")
	f.tick(t)
	f.waitLoads(t, 2)
	f.tick(t)
	f.waitLoads(t, 3)
	log := f.logs.String()
	if !strings.Contains(log, "module bundle section failed") {
		t.Errorf("log has no failure line:\n%s", log)
	}
	if strings.Contains(log, "secret file text") {
		t.Errorf("log holds the error text:\n%s", log)
	}
}
