package app

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/store"
)

// skipCountingProvider is a ready fake provider that counts its calls and
// answers each batch with "skip".
//
// @created-by T011
type skipCountingProvider struct{ calls *atomic.Int32 }

// Name returns the fake name.
func (skipCountingProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (skipCountingProvider) Ready(context.Context) error { return nil }

// Call counts the call and returns an answer with no card.
func (p skipCountingProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.calls.Add(1)
	return carder.Response{Text: `{"skip":true,"skip_reason":"nothing to keep","cards":[]}`, Model: req.Model}, nil
}

// TestBuildCarderRunnerSkipsOffKinds checks the wiring from the config file to
// the carder that the daemon builds: the pending segments of an off kind get no
// provider call and stay pending, and the other switches do not hold them back.
// It fails when buildCarderRunner does not pass the off kinds of the config.
//
// @created-by T011
// @spec FR-004, SC-002
func TestBuildCarderRunnerSkipsOffKinds(t *testing.T) {
	for _, tc := range []struct {
		name       string
		collectors string
		wantTaken  bool
	}{
		{"claude_code off", "claude_code = false", false},
		{"codex off", "codex = false", true},
		{"no table", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSwitchEnv(t)
			e.writeConfig(t, tc.collectors, false)
			seedClosedSegments(t, e.cfg.DataDir, e.cfg)
			before, ok := readStatus(e.cfg.DataDir)
			if !ok || before.Queue.Pending == 0 {
				t.Fatalf("queue before = %+v (read %v), want pending segments", before.Queue, ok)
			}

			var calls atomic.Int32
			provider := skipCountingProvider{calls: &calls}
			var taken bool
			withSwitchStore(t, e.cfg.DataDir, store.ReadWrite, func(st *store.Store) {
				runner := buildCarderRunner(t.Context(), st, provider, e.cfg, slog.New(slog.DiscardHandler),
					&runHooks{provider: provider}, nil, func() bool { return false }, nil, nil, nil)
				built, isCarder := runner.(safeCarder)
				if !isCarder {
					t.Fatalf("runner type = %T, want safeCarder", runner)
				}
				var err error
				if taken, err = built.c.RunOnce(t.Context()); err != nil {
					t.Fatalf("RunOnce: %v", err)
				}
			})

			if taken != tc.wantTaken {
				t.Errorf("RunOnce took a batch = %v, want %v", taken, tc.wantTaken)
			}
			if got := calls.Load() > 0; got != tc.wantTaken {
				t.Errorf("provider calls = %d, want a call: %v", calls.Load(), tc.wantTaken)
			}
			after, ok := readStatus(e.cfg.DataDir)
			if !ok {
				t.Fatal("read status after the pass")
			}
			if !tc.wantTaken && after.Queue != before.Queue {
				t.Errorf("queue of an off kind changed: got %+v, want %+v", after.Queue, before.Queue)
			}
		})
	}
}
