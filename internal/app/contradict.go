package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/contradict"
	"github.com/shod/memortex/internal/store"
)

// Contradiction check timing: a pass at start, every 15 minutes, 5 s after the
// last Wake (research R2).
const (
	// contradictDebounce is the quiet time after the last Wake before a pass starts.
	contradictDebounce = 5 * time.Second
	// contradictInterval is the time between two passes when no Wake arrives.
	contradictInterval = 15 * time.Minute
	// contradictTickLimit is the number of cards that one pass takes (research R3).
	contradictTickLimit = 20
)

// contradictTickFunc runs one pass of the detector. It is contradict.Detector.Tick
// in the daemon and a fake in tests.
//
// @created-by T017
// @spec FR-001
type contradictTickFunc func(ctx context.Context, limit int) (contradict.TickResult, error)

// contradictRunner runs the card contradiction check in the daemon. It is a
// Runner with the structure of exchangeRunner (research R1).
//
// @created-by T017
// @spec FR-001, FR-005, FR-007
type contradictRunner struct {
	clock carder.Clock
	tick  contradictTickFunc
	// paused reports a user pause (FR-021); nil means never paused.
	paused func() bool
	log    *slog.Logger

	wake chan struct{} // buffered (1): a pending Wake is never lost and never blocks
	wg   sync.WaitGroup
}

// newContradictRunner returns a Runner that calls tick on the triggers above.
//
// @created-by T017
func newContradictRunner(clock carder.Clock, tick contradictTickFunc, paused func() bool, log *slog.Logger) *contradictRunner {
	r := &contradictRunner{clock: clock, tick: tick, paused: paused, log: log, wake: make(chan struct{}, 1)}
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// Run takes a pass at start, 5 s after the last Wake and every 15 min. After a
// limit or budget pause it starts no pass before the reset time. A failed pass
// never stops the loop. Run returns nil when ctx ends.
//
// @created-by T017
// @spec FR-001, FR-005, FR-007
func (r *contradictRunner) Run(ctx context.Context) error {
	defer r.wg.Done()

	var debounce <-chan time.Time // nil until a Wake; a nil channel never fires
	var pausedUntil time.Time
	timer := r.clock.After(r.pass(ctx, &pausedUntil))
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
			// A new Wake restarts the quiet time; the old timer is dropped.
			debounce = r.clock.After(contradictDebounce)
		case <-debounce:
			debounce = nil
			if r.waitingForReset(pausedUntil) {
				continue // the timer of the pause starts the next pass
			}
			timer = r.clock.After(r.pass(ctx, &pausedUntil))
		case <-timer:
			debounce = nil
			if r.waitingForReset(pausedUntil) {
				timer = r.clock.After(pausedUntil.Sub(r.clock.Now()))
				continue
			}
			timer = r.clock.After(r.pass(ctx, &pausedUntil))
		}
	}
}

// paused reports whether the check waits for a reset time.
func (r *contradictRunner) waitingForReset(until time.Time) bool {
	return !until.IsZero() && r.clock.Now().Before(until)
}

// pass runs one tick and returns the wait before the next one. A full batch
// asks for a short wait, a pause asks for a wait until the reset time, and any
// other result (also an error or a provider that is not ready) asks for the
// regular interval. While the user pause is on, it makes no tick and asks for the
// regular interval. The log has counts and an error class only.
//
// @created-by T017
func (r *contradictRunner) pass(ctx context.Context, pausedUntil *time.Time) time.Duration {
	*pausedUntil = time.Time{}
	if r.paused != nil && r.paused() {
		return contradictInterval // user pause: no paid call; the timer checks again
	}
	res, err := r.tick(ctx, contradictTickLimit)
	switch {
	case err == nil:
	case ctx.Err() != nil:
		return contradictInterval
	case errors.Is(err, carder.ErrNotReady):
		r.log.Info("contradict.not_ready")
		return contradictInterval
	default:
		r.log.Warn("contradict.failed", "error_class", errorClass(err))
		return contradictInterval
	}
	if now := r.clock.Now(); res.PausedUntil.After(now) {
		*pausedUntil = res.PausedUntil
		return res.PausedUntil.Sub(now)
	}
	if res.Scanned+res.Failed >= contradictTickLimit {
		return contradictDebounce
	}
	return contradictInterval
}

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended. When Run never started, it blocks until the timeout and reports
// false, because the constructor already counts Run.
//
// @created-by T017
func (r *contradictRunner) Wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// Wake asks for a pass after the quiet time. It is safe from any goroutine and
// never blocks: when a Wake is already pending, the new one merges with it.
//
// @created-by T017
func (r *contradictRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// buildContradictRunner returns the contradiction Runner. A non-nil deps makes the
// detector pick the provider by the llm.provider setting at every pass, like the
// carder. With nil deps it uses the fixed provider p (tests). paused is the user
// pause: while it is true, the Runner makes no pass.
//
// @created-by T018
// @spec FR-001
func buildContradictRunner(st *store.Store, p carder.Provider, deps *carder.Deps, clock carder.Clock, paused func() bool, logger *slog.Logger) *contradictRunner {
	d := &contradict.Detector{Store: st, Provider: p, Clock: clock, Log: logger}
	if deps != nil {
		d.Select = func(name string) carder.Provider { return carder.NewProvider(name, *deps) }
	}
	return newContradictRunner(clock, d.Tick, paused, logger)
}
