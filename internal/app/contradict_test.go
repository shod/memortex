package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/contradict"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// contradictHarness runs a contradictRunner on a fake clock. Each tick sends
// its limit on ticks; the result of a tick comes from next.
//
// @created-by T017
// @spec FR-001, FR-005, FR-007
type contradictHarness struct {
	clock  *fakeExportClock
	runner *contradictRunner
	ticks  chan int
	done   chan struct{}
	cancel context.CancelFunc

	mu       sync.Mutex
	next     func() (contradict.TickResult, error)
	isPaused bool // the user pause
}

// paused is the user pause function of the runner.
func (h *contradictHarness) paused() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.isPaused
}

func (h *contradictHarness) setPaused(v bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.isPaused = v
}

func startContradictHarness(t *testing.T) *contradictHarness {
	t.Helper()
	h := &contradictHarness{
		clock: newFakeExportClock(),
		ticks: make(chan int, 16),
		done:  make(chan struct{}),
	}
	tick := func(_ context.Context, limit int) (contradict.TickResult, error) {
		h.ticks <- limit
		h.mu.Lock()
		next := h.next
		h.mu.Unlock()
		if next == nil {
			return contradict.TickResult{}, nil
		}
		return next()
	}
	h.runner = newContradictRunner(h.clock, tick, h.paused, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		defer close(h.done)
		_ = h.runner.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

func (h *contradictHarness) setNext(f func() (contradict.TickResult, error)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.next = f
}

func (h *contradictHarness) expectTick(t *testing.T) int {
	t.Helper()
	select {
	case limit := <-h.ticks:
		return limit
	case <-time.After(exportWait):
		t.Fatal("expected a tick, none happened")
	}
	return 0
}

func (h *contradictHarness) expectNoTick(t *testing.T) {
	t.Helper()
	select {
	case <-h.ticks:
		t.Fatal("unexpected tick")
	case <-time.After(exportSettle):
	}
}

func (h *contradictHarness) waitPending(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for h.clock.pending() != n {
		if time.Now().After(deadline) {
			t.Fatalf("pending timers = %d, want %d", h.clock.pending(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestContradictRunnerTicksAtStartWithLimit(t *testing.T) {
	h := startContradictHarness(t)
	if got := h.expectTick(t); got != contradictTickLimit {
		t.Fatalf("limit = %d, want %d", got, contradictTickLimit)
	}
	h.expectNoTick(t)
}

func TestContradictRunnerTicksOnTimer(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	h.clock.advance(contradictInterval - time.Second)
	h.expectNoTick(t)
	h.clock.advance(time.Second)
	h.expectTick(t)
}

func TestContradictRunnerDebouncesWakes(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	if contradictDebounce != 5*time.Second {
		t.Fatalf("debounce = %v, want 5s", contradictDebounce)
	}
	h.runner.Wake()
	h.waitPending(t, 2)
	h.clock.advance(contradictDebounce - time.Second)
	h.expectNoTick(t)

	// A second Wake restarts the quiet time.
	h.runner.Wake()
	h.waitPending(t, 3) // the dropped timer is still pending on the fake clock
	h.clock.advance(contradictDebounce - time.Second)
	h.expectNoTick(t)
	h.clock.advance(time.Second)
	h.expectTick(t)
	h.expectNoTick(t)
}

func TestContradictRunnerPausesUntilReset(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	until := h.clock.Now().Add(2 * time.Hour)
	h.setNext(func() (contradict.TickResult, error) {
		return contradict.TickResult{PausedUntil: until}, nil
	})
	h.runner.Wake()
	h.waitPending(t, 2)
	h.clock.advance(contradictDebounce)
	h.expectTick(t) // this tick reports the pause
	h.setNext(nil)
	h.waitPending(t, 2)

	// A Wake during the pause starts nothing.
	h.runner.Wake()
	h.clock.advance(contradictDebounce)
	h.expectNoTick(t)

	// The regular 15-minute timer does not break the pause either.
	h.clock.advance(contradictInterval)
	h.expectNoTick(t)

	h.clock.advance(until.Sub(h.clock.Now()))
	h.expectTick(t)
}

func TestContradictRunnerNotReadyWaitsForNextTrigger(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	h.setNext(func() (contradict.TickResult, error) {
		return contradict.TickResult{}, fmt.Errorf("contradict: provider: %w", carder.ErrNotReady)
	})
	h.clock.advance(contradictInterval)
	h.expectTick(t)
	h.waitPending(t, 1)
	h.expectNoTick(t) // no tight loop

	h.setNext(nil)
	h.clock.advance(contradictInterval)
	h.expectTick(t)
}

func TestContradictRunnerErrorDoesNotStopLoop(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	h.setNext(func() (contradict.TickResult, error) {
		return contradict.TickResult{}, errors.New("store is broken")
	})
	h.clock.advance(contradictInterval)
	h.expectTick(t)
	h.waitPending(t, 1)
	h.setNext(nil)
	h.clock.advance(contradictInterval)
	h.expectTick(t)
}

func TestContradictRunnerFullBatchRunsAgainSoon(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	h.setNext(func() (contradict.TickResult, error) {
		return contradict.TickResult{Scanned: contradictTickLimit}, nil
	})
	h.clock.advance(contradictInterval)
	h.expectTick(t)
	h.waitPending(t, 1)
	h.setNext(nil)
	h.clock.advance(contradictDebounce)
	h.expectTick(t)
}

func TestContradictRunnerStopsOnCancel(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(exportWait):
		t.Fatal("Run did not return after cancel")
	}
	if !h.runner.Wait(exportWait) {
		t.Fatal("Wait reports a running Runner")
	}
	h.runner.Wake() // never blocks, even after the stop
	h.runner.Wake()
}

func TestContradictRunnerUserPauseMakesNoPass(t *testing.T) {
	h := startContradictHarness(t)
	h.expectTick(t)
	h.waitPending(t, 1)

	h.setPaused(true)
	// A Wake during the user pause starts no tick.
	h.runner.Wake()
	h.waitPending(t, 2)
	h.clock.advance(contradictDebounce)
	h.expectNoTick(t)
	// The regular timer does not tick either, and it is armed again.
	h.clock.advance(contradictInterval)
	h.expectNoTick(t)

	// After the resume, the next timer gives a tick.
	h.setPaused(false)
	h.clock.advance(contradictInterval)
	h.expectTick(t)
}

func TestContradictRunnerNoTickAtStartWhenPaused(t *testing.T) {
	h := &contradictHarness{clock: newFakeExportClock(), ticks: make(chan int, 4), isPaused: true}
	tick := func(_ context.Context, limit int) (contradict.TickResult, error) {
		h.ticks <- limit
		return contradict.TickResult{}, nil
	}
	r := newContradictRunner(h.clock, tick, h.paused, slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	h.waitPending(t, 1)
	h.expectNoTick(t)
}

// namedProvider is a fake provider that counts its calls.
type namedProvider struct {
	name  string
	mu    sync.Mutex
	calls int
}

func (p *namedProvider) Name() string                { return p.name }
func (p *namedProvider) Ready(context.Context) error { return nil }
func (p *namedProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	p.calls++
	p.mu.Unlock()
	return carder.Response{Text: `{"verdict":"none","reason":"Different topics."}`, Model: req.Model, CostUSD: 0.001, CostReported: true}, nil
}

func (p *namedProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

// TestContradictRunnerFollowsLLMProvider checks that the contradiction pass picks
// the provider by the llm.provider setting, like the carder (FR-020).
func TestContradictRunnerFollowsLLMProvider(t *testing.T) {
	st := storetest.New(t)
	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	storetest.SeedCards(t, st, []store.Card{
		{
			Namespace: "personal", Type: "decision", Title: "Keep the cache in memory", Summary: "The cache stays in memory.",
			Keywords: "cache", AtomsJSON: "[]", Importance: 2, OccurredAt: base.Add(-time.Hour),
		},
		{
			Namespace: "personal", Type: "note", Title: "Move the cache to Redis", Summary: "The cache moves to Redis.",
			Keywords: "cache", AtomsJSON: "[]", Importance: 2, OccurredAt: base,
		},
	}, "shop", "shop")
	for k, v := range map[string]string{"budget.daily_usd": "5.00", "contradict.daily_usd": "1.00", "llm.provider": "anthropic-api"} {
		if err := st.SetSetting(t.Context(), k, v); err != nil {
			t.Fatalf("SetSetting %s: %v", k, err)
		}
	}
	cli := &namedProvider{name: "claude-cli"}
	api := &namedProvider{name: "anthropic-api"}
	deps := carder.Deps{Factories: map[string]carder.Factory{
		"claude-cli":    func() carder.Provider { return cli },
		"anthropic-api": func() carder.Provider { return api },
	}}
	logger := slog.New(slog.NewTextHandler(&exportLogBuffer{}, nil))
	r := buildContradictRunner(st, cli, &deps, newFakeExportClock(), nil, logger)

	if _, err := r.tick(t.Context(), contradictTickLimit); err != nil {
		t.Fatalf("tick: %v", err)
	}
	if api.callCount() == 0 || cli.callCount() != 0 {
		t.Fatalf("calls: api %d, cli %d; want the api provider only", api.callCount(), cli.callCount())
	}
}
