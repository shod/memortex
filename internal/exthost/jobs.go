package exthost

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/shod/memortex/ext"
)

// JobClock is the clock of the job runners. A test replaces it with a fake clock.
//
// @created-by T023
type JobClock interface {
	// After returns a channel that gets one value after d.
	After(d time.Duration) <-chan time.Time
}

// realJobClock is the JobClock of the real time.
type realJobClock struct{}

func (realJobClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// RealJobClock returns the JobClock of the real time.
//
// @created-by T023
func RealJobClock() JobClock { return realJobClock{} }

// JobRunner runs one job of a module: a pass at the start (RunAtStart), a pass on each tick
// of the interval and a pass after each Wake. It runs one pass at a time. A Wake during a pass
// gives one more pass after it, however many Wake calls came. An error or a panic of the job
// is logged with a fixed message and never stops the loop.
//
// @created-by T023
// @spec FR-026b
type JobRunner struct {
	module string
	job    ext.Job
	d      ext.Daemon
	clock  JobClock
	paused func() bool
	log    *slog.Logger
	// wake holds at most one pending pass request.
	wake chan struct{}
	// tick is the channel of the next interval tick (nil without an interval).
	tick <-chan time.Time

	mu sync.Mutex
	// waiters are closed when the next pass ends.
	waiters []chan struct{}
	wg      sync.WaitGroup
}

// newJobRunner returns a runner. The constructor counts Run, as the other runners do, so Wait
// sees a runner that is about to start. It arms the first tick here, so a fake clock that moves
// before Run starts still fires the tick.
func newJobRunner(module string, job ext.Job, d ext.Daemon, clock JobClock, paused func() bool, log *slog.Logger) *JobRunner {
	r := &JobRunner{
		module: module, job: job, d: d, clock: clock, paused: paused, log: log,
		wake: make(chan struct{}, 1),
	}
	if job.Interval > 0 {
		r.tick = clock.After(job.Interval)
	}
	r.wg.Add(1)
	return r
}

// Wake asks for one more pass. It never blocks.
//
// @created-by T023
func (r *JobRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Trigger asks for a pass and returns a channel that is closed when a pass that started after
// this call has ended. A pass that the pause policy skips also ends.
//
// @created-by T023
func (r *JobRunner) Trigger() <-chan struct{} {
	done := make(chan struct{})
	r.mu.Lock()
	r.waiters = append(r.waiters, done)
	r.mu.Unlock()
	r.Wake()
	return done
}

// Run works until ctx ends. It returns nil.
//
// @created-by T023
func (r *JobRunner) Run(ctx context.Context) error {
	defer r.wg.Done()
	if r.job.RunAtStart {
		r.pass(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.tick:
			// Arm the next tick before the pass, so the period does not drift by the pass time.
			r.tick = r.clock.After(r.job.Interval)
			r.pass(ctx)
		case <-r.wake:
			r.pass(ctx)
		}
	}
}

// pass takes the waiters, runs the job when the pause policy allows it and releases the waiters.
func (r *JobRunner) pass(ctx context.Context) {
	r.mu.Lock()
	waiters := r.waiters
	r.waiters = nil
	r.mu.Unlock()
	defer func() {
		for _, w := range waiters {
			close(w)
		}
	}()
	if ctx.Err() != nil {
		return
	}
	if r.job.Pause != ext.PauseRun && r.paused != nil && r.paused() {
		return
	}
	r.execute(ctx)
}

// execute calls the job. An error or a panic gives one fixed log line with the module name and
// the job name. The text of an ext.SafeError is added. No other error text and no panic value
// is logged.
func (r *JobRunner) execute(ctx context.Context) {
	defer func() {
		if recover() != nil {
			r.log.ErrorContext(ctx, "module job panicked", "module", r.module, "job", r.job.Name)
		}
	}()
	err := r.job.Run(ctx, r.d)
	if err == nil || ctx.Err() != nil {
		return
	}
	if text, ok := ext.SafeText(err); ok {
		r.log.ErrorContext(ctx, "module job failed", "module", r.module, "job", r.job.Name, "reason", text)
		return
	}
	r.log.ErrorContext(ctx, "module job failed", "module", r.module, "job", r.job.Name)
}

// Wait blocks until Run has returned or the timeout passes. It reports true when Run ended.
//
// @created-by T023
func (r *JobRunner) Wait(timeout time.Duration) bool {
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

// jobKey is the key of a job in the runner table.
func jobKey(module, job string) string { return module + "\x00" + job }

// JobRunners builds the runner of each job of the enabled modules and keeps them for WakeJob
// and RunJob. Each runner gets the ext.Daemon of its module. The app adds the runners to the
// runner group. Call it once, after Prepare.
//
// @created-by T023
// @spec FR-026b
func (h *Host) JobRunners(deps DaemonDeps, clock JobClock) []*JobRunner {
	if clock == nil {
		clock = RealJobClock()
	}
	log := deps.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var out []*JobRunner
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	h.jobs = map[string]*JobRunner{}
	for _, it := range h.modules {
		d, _ := h.Daemon(it.Module, deps)
		for _, j := range it.Jobs {
			if j.Run == nil {
				continue
			}
			r := newJobRunner(it.Module, j, d, clock, deps.Paused, log)
			h.jobs[jobKey(it.Module, j.Name)] = r
			out = append(out, r)
		}
	}
	return out
}

// jobRunner returns the runner of a job, or nil.
func (h *Host) jobRunner(module, job string) *JobRunner {
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	return h.jobs[jobKey(module, job)]
}

// WakeJob asks the job of a module to run one more pass. An unknown job is ignored.
//
// @created-by T023
func (h *Host) WakeJob(module, job string) {
	if r := h.jobRunner(module, job); r != nil {
		r.Wake()
	}
}

// RunJob starts one pass of a job and waits until it ends or ctx ends. The pause policy of the
// job applies, so a PauseSkip job does no work while the daemon is paused.
//
// @created-by T023
func (h *Host) RunJob(ctx context.Context, module, job string) error {
	r := h.jobRunner(module, job)
	if r == nil {
		return fmt.Errorf("exthost: no job %q in module %q", job, module)
	}
	select {
	case <-r.Trigger():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
