package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// defaultRequeueTimeout is the time limit of the requeue at stop (research R7).
//
// @created-by T029
// @spec FR-016
const defaultRequeueTimeout = 2 * time.Second

// Runner is the background work the lifecycle starts and stops. The scheduler
// implements it.
//
// @created-by T027
// @spec FR-016
type Runner interface {
	// Run works until ctx is done and returns after all jobs ended.
	Run(ctx context.Context) error
	// Wait reports whether all jobs ended before the timeout.
	Wait(timeout time.Duration) bool
}

// Lifecycle owns the start and stop sequence of the background work and the
// store: recovery, start of the runner, cancel, wait, requeue, close.
//
// @created-by T027
// @modified-by T029
// @modified-by T036
// @spec FR-016
// @spec FR-017
// @spec FR-034
type Lifecycle struct {
	cfg            config.Config
	st             *store.Store
	runner         Runner
	sched          *scheduler.Scheduler
	onRunnerFail   func(error)
	log            *slog.Logger
	requeueTimeout time.Duration

	mu      sync.Mutex
	cancel  context.CancelFunc
	requeue func(timeout time.Duration) (int64, error) // set by Start; keeps the Start context values, never cancelled
	stopped bool
}

// LifecycleOption changes a Lifecycle.
//
// @created-by T027
// @spec FR-016
type LifecycleOption func(*Lifecycle)

// WithRequeueTimeout sets the time limit of the requeue at stop (default 2 s).
//
// @created-by T027
// @modified-by T029
// @spec FR-016
func WithRequeueTimeout(d time.Duration) LifecycleOption {
	return func(l *Lifecycle) { l.requeueTimeout = d }
}

// WithScheduler tells the Lifecycle that its Runner is this scheduler, so
// Scheduler returns it.
//
// @created-by T036
// @spec FR-034
func WithScheduler(s *scheduler.Scheduler) LifecycleOption {
	return func(l *Lifecycle) { l.sched = s }
}

// WithRunnerFailure sets the function the Lifecycle calls when the Runner's Run
// returns an error other than a cancel while the run is live. runDaemon uses it
// to stop the daemon with exit code 1 (FR-028).
//
// @created-by T036
// @spec FR-028
func WithRunnerFailure(f func(error)) LifecycleOption {
	return func(l *Lifecycle) { l.onRunnerFail = f }
}

// Scheduler returns the scheduler that runs the sources, or nil if the
// Lifecycle has none. Features 007 and 008 call Trigger and TriggerAll on it
// (FR-034). Requests sent while the scheduler does not run are dropped.
//
// @created-by T036
// @spec FR-034
func (l *Lifecycle) Scheduler() *scheduler.Scheduler { return l.sched }

// NewLifecycle builds a Lifecycle. It does not start anything.
//
// @created-by T027
// @modified-by T029
// @spec FR-016
func NewLifecycle(cfg config.Config, st *store.Store, runner Runner, logger *slog.Logger, opts ...LifecycleOption) *Lifecycle {
	l := &Lifecycle{
		cfg:            cfg,
		st:             st,
		runner:         runner,
		log:            logger,
		requeueTimeout: defaultRequeueTimeout,
	}
	for _, opt := range opts {
		opt(l)
	}
	return l
}

// Start requeues segments left in "processing" (logging the count), then starts
// the runner in a goroutine with a jobs context derived from ctx. Segments in
// "processing" at start can only come from a crashed daemon, because only one
// daemon writes the store (research R7).
//
// @created-by T027
// @modified-by T029
// @modified-by T036
// @spec FR-016
// @spec FR-028
func (l *Lifecycle) Start(ctx context.Context) error {
	n, err := l.st.RequeueProcessing(ctx)
	if err != nil {
		return fmt.Errorf("recover segments: %w", err)
	}
	l.log.Info("recovered segments", "count", n)

	jobsCtx, cancel := context.WithCancel(ctx)
	l.mu.Lock()
	l.cancel = cancel
	// The stop requeue must run after the signal context is cancelled, so it
	// uses the values of ctx but not its cancellation.
	l.requeue = func(timeout time.Duration) (int64, error) {
		rctx, rcancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer rcancel()
		return l.st.RequeueProcessing(rctx)
	}
	l.mu.Unlock()

	go func() {
		err := l.runner.Run(jobsCtx)
		if err == nil || errors.Is(err, context.Canceled) || jobsCtx.Err() != nil {
			return
		}
		// A failure while the run is live: the daemon cannot work without its
		// runner, so ask the owner of the run to stop it (FR-028).
		l.log.Error("runner failed", "error", err.Error())
		if l.onRunnerFail != nil {
			l.onRunnerFail(err)
		}
	}()
	return nil
}

// Stop ends the background work in this order: cancel the jobs context, wait up
// to ShutdownTimeout (jobs that ignore cancel are abandoned), requeue
// "processing" segments with a 2 s timeout, close the store. A requeue failure
// is logged, not returned: the next start recovers the segments. Stop returns
// the store close error. A second call does nothing.
//
// @created-by T027
// @modified-by T029
// @spec FR-016
// @spec FR-017
func (l *Lifecycle) Stop(reason string) error {
	l.mu.Lock()
	if l.stopped {
		l.mu.Unlock()
		return nil
	}
	l.stopped = true
	cancel, requeue := l.cancel, l.requeue
	l.mu.Unlock()

	l.log.Info("stopping", "reason", reason)
	if cancel != nil {
		cancel()
		if !l.runner.Wait(l.cfg.ShutdownTimeout) {
			l.log.Warn("jobs did not end in time, abandoned", "timeout", l.cfg.ShutdownTimeout.String())
		}
	}

	if requeue != nil {
		if n, err := requeue(l.requeueTimeout); err != nil {
			l.log.Warn("requeue at stop failed", "error", err.Error())
		} else {
			l.log.Info("requeued segments", "count", n)
		}
	}

	if err := l.st.Close(); err != nil {
		return fmt.Errorf("close store: %w", err)
	}
	return nil
}
