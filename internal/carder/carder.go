package carder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/store"
)

// Carder takes batches of pending segments one at a time, asks the provider
// for cards and writes the result.
//
// @created-by T018
// @modified-by T023, T037, T053, T008
// @spec FR-001, FR-005, FR-019, FR-021
type Carder struct {
	st       *store.Store
	provider Provider
	clock    Clock
	log      *slog.Logger
	emit     Emitter
	deps     *Deps         // provider factories; nil keeps the provider passed to New
	paused   func() bool   // user pause check; nil means never paused
	profile  ProfileFunc   // profile of a batch; nil means DefaultProfile
	wake     chan struct{} // buffered(1); Wake ends the idle wait of Run
	// skipKinds holds the source kinds whose segments stay in the queue.
	// @created-by T008
	skipKinds []string

	mu          sync.Mutex
	done        chan struct{} // closed when the current Run returns; nil before the first Run
	pausedUntil time.Time     // no provider call before this time; zero when not paused
	loaded      bool          // the stored pause was read once
	pausedBy    string        // provider whose limit set pausedUntil
	notReadyKey string        // provider and reason of the last not_ready error record; empty when ready
	// callNotReadyKey is notReadyKey for a not_ready error of Call. Ready does
	// not see that state, so only an answered call clears it.
	callNotReadyKey string
}

// Option changes a Carder built by New.
//
// @created-by T018
type Option func(*Carder)

// WithClock sets the time source. Tests pass a fake clock.
//
// @created-by T018
func WithClock(c Clock) Option {
	return func(cd *Carder) { cd.clock = c }
}

// Emitter receives the events of the carder: card.created and budget.exhausted.
// The attrs hold ids and counts only, never card text.
//
// @created-by T034
// @spec FR-024
type Emitter func(name string, attrs map[string]any)

// WithEmitter sets the event emitter. Without it the carder emits nothing.
//
// @created-by T034
// @spec FR-024
func WithEmitter(e Emitter) Option {
	return func(cd *Carder) { cd.emit = e }
}

// WithLogger sets the logger. Tests pass a logger that writes to a buffer.
//
// @created-by T029
func WithLogger(l *slog.Logger) Option {
	return func(cd *Carder) { cd.log = l }
}

// WithPaused sets the user pause check. While it returns true the carder takes
// no new batch and reports the state paused_user; a batch in progress ends
// normally. Without it the carder is never paused by the user.
//
// @created-by T045
// @modified-by T053
// @spec FR-021
func WithPaused(paused func() bool) Option {
	return func(cd *Carder) { cd.paused = paused }
}

// WithProfile sets the function that picks the profile of each batch. Without
// it the carder uses DefaultProfile for every batch.
//
// @created-by T014
func WithProfile(f ProfileFunc) Option {
	return func(cd *Carder) { cd.profile = f }
}

// WithSkipSourceKinds makes the carder leave the segments of sources of these
// kinds in the queue: they get no provider call and their rows do not change.
// Without it, or without kinds, the carder takes the segments of every kind.
//
// @created-by T008
// @spec FR-004, SC-002
func WithSkipSourceKinds(kinds ...string) Option {
	kinds = slices.Clone(kinds)
	return func(cd *Carder) { cd.skipKinds = kinds }
}

// New returns a Carder that reads from st and calls provider.
//
// @created-by T018
// @modified-by T053
func New(st *store.Store, provider Provider, opts ...Option) *Carder {
	c := &Carder{
		st: st, provider: provider, clock: systemClock{}, log: slog.Default(),
		wake: make(chan struct{}, 1),
	}
	for _, o := range opts {
		o(c)
	}

	return c
}

// RunOnce processes at most one batch. It returns true when it took a batch
// and false when the queue was empty.
//
// @created-by T018
// @modified-by T023, T032, T053, T008
// @spec FR-001, FR-004, FR-005, FR-013a, FR-021
func (c *Carder) RunOnce(ctx context.Context) (bool, error) {
	set := ReadSettings(ctx, c.st)

	// A provider limit pauses the carder until the resume time. The stored pause
	// is read first, so a not_ready state below cannot erase it (FR-013a).
	c.loadPause(ctx)

	// The provider is chosen again for every pass, so a change of llm.provider
	// needs no restart (FR-020). It is chosen before any state is written, so a
	// stored resume time always stands next to the provider that it belongs to.
	if c.deps != nil {
		c.provider = NewProvider(set.Provider, *c.deps)
	}
	c.dropOtherPause()

	// The user pause wins over every other state: the user asked for it, so no
	// budget, limit or not_ready state may replace paused_user (FR-021). It sits
	// after loadPause, so a stored limit pause is read before this state is written.
	if c.userPaused() {
		c.setPausedUser(ctx, set)
		return false, nil
	}

	// A provider that is not ready gives the state not_ready and no batch
	// (FR-017); the next pass checks it again.
	if !c.providerReady(ctx, set) {
		return false, nil
	}

	c.mu.Lock()
	until := c.pausedUntil
	c.mu.Unlock()
	if !until.IsZero() {
		if c.clock.Now().Before(until) {
			return false, nil
		}
		c.mu.Lock()
		c.pausedUntil = time.Time{}
		c.mu.Unlock()
	}

	if c.budgetExhausted(ctx, set) {
		return false, nil
	}

	b, err := c.st.NextBatch(ctx, c.clock.Now(), func(segs []store.Segment) []store.Segment {
		return queue.Pack(segs, set.MaxCardChars)
	}, store.SkipSourceKinds(c.skipKinds...))
	if errors.Is(err, store.ErrNotFound) {
		c.setState(ctx, "idle", set)
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("carder: next batch: %w", err)
	}

	c.setState(ctx, "working", set)
	err = c.processBatch(ctx, set, b)
	if errors.Is(err, errCallNotReady) {
		// The batch is back in the queue: wait, do not call again at once.
		return false, nil
	}
	if err != nil {
		return true, err
	}

	return true, nil
}

// userPaused reports whether the user pause is on.
//
// @created-by T053
// @spec FR-021
func (c *Carder) userPaused() bool {
	return c.paused != nil && c.paused()
}

// setPausedUser writes the state paused_user. It keeps the resume time of a
// limit pause that is still running, so a restart during the user pause still
// waits for it (FR-013a).
//
// @created-by T053
// @spec FR-013a, FR-021
func (c *Carder) setPausedUser(ctx context.Context, set Settings) {
	var resume *time.Time
	c.mu.Lock()
	if until := c.pausedUntil; !until.IsZero() && until.After(c.clock.Now()) {
		resume = &until
	}
	c.mu.Unlock()
	// The error is ignored on purpose: the state is a status display only.
	_ = c.st.SetCarderState(ctx, store.CarderState{
		State:     "paused_user",
		ResumeAt:  resume,
		Provider:  c.provider.Name(),
		Model:     ModelName(c.provider, set.Model),
		UpdatedAt: c.clock.Now(),
	})
}

// Wake ends the idle wait of Run at once, so the carder looks at the queue and
// at the user pause without waiting for idleWait. The app calls it after a
// pause or a resume. It never blocks and is safe without a running Run.
//
// @created-by T053
// @spec FR-021
func (c *Carder) Wake() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// dropOtherPause ends a limit pause of another provider than the selected one:
// a usage limit belongs to the provider that reported it. The daily budget and
// the user pause are not stored here, so they stay.
//
// @spec 043-codex-cli-provider/FR-010
func (c *Carder) dropOtherPause() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pausedBy != c.provider.Name() {
		c.pausedUntil = time.Time{}
	}
}

// providerReady checks the provider of the next batch. When it is
// not ready it writes the state not_ready with the safe reason, logs one error
// record for the same provider and reason, and returns false.
//
// @created-by T048
// @spec FR-017, FR-020
func (c *Carder) providerReady(ctx context.Context, set Settings) bool {
	err := c.provider.Ready(ctx)
	if err == nil {
		c.notReadyKey = ""
		return true
	}

	key := c.setNotReady(ctx, set, notReadyReason(err))
	if key != c.notReadyKey {
		c.notReadyKey = key
		c.logNotReady(err)
	}

	return false
}

// setNotReady writes the state not_ready with the safe reason. It returns the
// key of the provider and the reason for the repeat guard of the error record.
//
// @created-by T048
// @spec FR-017
func (c *Carder) setNotReady(ctx context.Context, set Settings, reason string) string {
	// A limit pause keeps its resume time in the not_ready state, so a later
	// restart still waits for it (FR-013a).
	var resume *time.Time
	c.mu.Lock()
	if until := c.pausedUntil; !until.IsZero() && until.After(c.clock.Now()) {
		resume = &until
	}
	c.mu.Unlock()
	// The error is ignored on purpose: the state is a status display only.
	_ = c.st.SetCarderState(ctx, store.CarderState{
		State:     "not_ready",
		Reason:    reason,
		ResumeAt:  resume,
		Provider:  c.provider.Name(),
		Model:     ModelName(c.provider, set.Model),
		UpdatedAt: c.clock.Now(),
	})

	return c.provider.Name() + "|" + reason
}

// logNotReady writes the error record of a provider that is not ready.
func (c *Carder) logNotReady(err error) {
	c.log.Error("carder: provider not ready", "provider", c.provider.Name(), "reason", notReadyReason(err))
}

// loadPause reads the stored carder_state once. A paused_limit state with a
// resume time in the future keeps the pause after a restart (FR-013a). A budget
// pause needs no loading: the budget is checked again before every batch.
//
// @created-by T037
// @modified-by T053
// @spec FR-013a
func (c *Carder) loadPause(ctx context.Context) {
	c.mu.Lock()
	if c.loaded {
		c.mu.Unlock()
		return
	}
	c.loaded = true
	c.mu.Unlock()

	status, err := c.st.CarderStatus(ctx, queue.BudgetDay(c.clock.Now(), time.Local))
	if err != nil {
		c.log.Warn("carder: cannot read stored state", "error", errorText(err.Error(), maxErrorChars))
		return
	}
	s := status.State
	// not_ready keeps the resume time of an earlier limit pause (see providerReady).
	limitState := s.State == "paused_limit" || s.State == "not_ready" || s.State == "paused_user"
	if limitState && s.ResumeAt != nil && s.ResumeAt.After(c.clock.Now()) {
		c.mu.Lock()
		c.pausedUntil = *s.ResumeAt
		c.pausedBy = s.Provider
		c.mu.Unlock()
	}
}

// budgetExhausted checks the budget of the local day before a batch. When a
// limit is reached it sets paused_budget until the next local midnight and
// emits budget.exhausted once per budget day (exhausted_day guards it across
// restarts). It returns true when the carder must not take a batch.
//
// @created-by T037
// @spec FR-019, FR-024
func (c *Carder) budgetExhausted(ctx context.Context, set Settings) bool {
	now := c.clock.Now()
	day := queue.BudgetDay(now, time.Local)
	status, err := c.st.CarderStatus(ctx, day)
	if err != nil {
		c.log.Warn("carder: cannot read budget", "error", errorText(err.Error(), maxErrorChars))
		return false
	}
	over, reason := queue.Exceeded(status.Today, set.Limits)
	if !over {
		return false
	}

	resume := queue.NextMidnight(now, time.Local)
	// The error is ignored on purpose: the state is a status display only.
	_ = c.st.SetCarderState(ctx, store.CarderState{
		State:        "paused_budget",
		Reason:       reason,
		ResumeAt:     &resume,
		Provider:     c.provider.Name(),
		Model:        ModelName(c.provider, set.Model),
		ExhaustedDay: day,
		UpdatedAt:    now,
	})
	if status.State.ExhaustedDay != day {
		limit := "usd"
		if status.Today.Cards >= set.Limits.Cards {
			limit = "cards"
		}
		c.send("budget.exhausted", map[string]any{"limit": limit, "resume_at": resume.Format(time.RFC3339)})
	}

	return true
}

// send passes an event to the emitter, if there is one.
//
// @created-by T037
// @spec FR-024
func (c *Carder) send(name string, attrs map[string]any) {
	if c.emit != nil {
		c.emit(name, attrs)
	}
}

// setState writes the carder state. A failed write never stops the carder.
//
// @created-by T023
func (c *Carder) setState(ctx context.Context, state string, set Settings) {
	// The error is ignored on purpose: the state is a status display only.
	_ = c.st.SetCarderState(ctx, store.CarderState{
		State:     state,
		Provider:  c.provider.Name(),
		Model:     ModelName(c.provider, set.Model),
		UpdatedAt: c.clock.Now(),
	})
}

// Run processes batches until ctx ends: the next batch at once after a batch,
// idleWait on an empty queue. It returns nil when ctx is canceled.
//
// @created-by T018
// @modified-by T023, T053
// @spec FR-001, FR-005
func (c *Carder) Run(ctx context.Context) error {
	done := make(chan struct{})
	c.mu.Lock()
	c.done = done
	c.mu.Unlock()
	defer close(done)

	for {
		if ctx.Err() != nil {
			return nil
		}
		took, err := c.RunOnce(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if took {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-c.wake:
		case <-c.clock.After(idleWait):
		}
	}
}

// Wait blocks until Run has returned or timeout has passed. It returns true
// when Run has returned.
//
// @created-by T018
// @modified-by T023
func (c *Carder) Wait(timeout time.Duration) bool {
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()
	if done == nil {
		return false
	}

	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}
