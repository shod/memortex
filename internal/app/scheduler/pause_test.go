package scheduler_test

import (
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// pauseWait caps every wait of the pause tests, so a missing feature fails the
// test instead of hanging it.
const pauseWait = time.Second

// pauseHarness is a scheduler harness whose scheduler reads the user pause from
// a flag that the test sets.
//
// @created-by T043
type pauseHarness struct {
	*runsHarness
	paused atomic.Bool
}

func newPauseHarness(t *testing.T) *pauseHarness {
	t.Helper()
	p := &pauseHarness{runsHarness: newRunsHarness(t)}
	p.sched = scheduler.New(p.st, p.reg,
		scheduler.WithClock(p.clock),
		scheduler.WithLogger(slog.New(slog.NewTextHandler(p.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		scheduler.WithAfterTick(func() { p.ticked <- struct{}{} }),
		scheduler.WithPaused(p.paused.Load),
	)
	return p
}

// pausedDebugLines returns the log lines that say a start was dropped because
// of the pause. It fails the test when a paused line is not a debug record.
func (p *pauseHarness) pausedDebugLines() int {
	p.t.Helper()
	n := 0
	for _, line := range strings.Split(p.logs.String(), "\n") {
		if !strings.Contains(strings.ToLower(line), "paused") {
			continue
		}
		if !strings.Contains(line, "level=DEBUG") {
			p.t.Fatalf("a pause log record is not a debug record: %q", line)
		}
		n++
	}
	return n
}

// waitPausedLines waits (capped) until the log holds at least n pause records.
func (p *pauseHarness) waitPausedLines(n int) {
	p.t.Helper()
	deadline := time.After(pauseWait)
	for p.pausedDebugLines() < n {
		select {
		case <-deadline:
			p.t.Fatalf("pause debug records = %d, want %d; log:\n%s", p.pausedDebugLines(), n, p.logs.String())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// expectNoWarn fails when the log holds a warning or an error.
func (p *pauseHarness) expectNoWarn() {
	p.t.Helper()
	log := p.logs.String()
	if strings.Contains(log, "level=WARN") || strings.Contains(log, "level=ERROR") {
		p.t.Fatalf("the pause must log at debug level only; log:\n%s", log)
	}
}

// expectNoSyncRuns fails when any sync_runs row exists.
func (p *pauseHarness) expectNoSyncRuns() {
	p.t.Helper()
	if got := len(p.syncRuns()); got != 0 {
		p.t.Fatalf("sync_runs rows = %d, want 0", got)
	}
}

// waitStarted waits (capped) for a job to start and returns its source ID.
func (p *pauseHarness) waitStarted() int64 {
	p.t.Helper()
	select {
	case id := <-p.kind.started:
		return id
	case <-time.After(pauseWait):
		p.t.Fatal("no job started")
		return 0
	}
}

// TestPausedTimerStartsNoRun: while paused, a timer tick starts no run and
// writes no sync_runs row. The drop is a debug record, not a warning.
//
// @created-by T043
// @spec FR-021
func TestPausedTimerStartsNoRun(t *testing.T) {
	p := newPauseHarness(t)
	id := p.addSource("a", int(testInterval/time.Second))
	p.paused.Store(true)
	p.run()

	p.tickAndSettle()
	p.expectRuns(id, 0)
	p.expectNoSyncRuns()
	p.waitPausedLines(1)
	p.expectNoWarn()
}

// TestPausedTriggersStartNoRun: while paused, a manual trigger, a watcher
// trigger and a trigger for all sources start no run. Each drop is a debug
// record, not a warning.
//
// @created-by T043
// @spec FR-021
func TestPausedTriggersStartNoRun(t *testing.T) {
	p := newPauseHarness(t)
	id := p.addSource("a", int(testInterval/time.Second))
	p.paused.Store(true)
	p.run()

	// A paused tick first: Run is listening when the tick is processed, so the
	// triggers below are not dropped as "scheduler not running".
	p.tickAndSettle()
	p.waitPausedLines(1)

	p.sched.Trigger(id)
	p.sched.TriggerWith(id, scheduler.TriggerWatcher)
	p.sched.TriggerAll()
	p.waitPausedLines(4)

	if !p.sched.Wait(pauseWait) {
		t.Fatal("the scheduler did not become idle")
	}
	p.expectRuns(id, 0)
	p.expectNoSyncRuns()
	p.expectNoWarn()
}

// TestPauseLetsRunningJobEndNormally: a job that runs when the pause starts
// ends normally: its sync_runs row is finished with status ok. The pause then
// blocks the next due run.
//
// @created-by T043
// @spec FR-021
func TestPauseLetsRunningJobEndNormally(t *testing.T) {
	p := newPauseHarness(t)
	id := p.addSource("a", int(testInterval/time.Second))
	p.kind.block = make(chan struct{})
	p.run()

	p.tick()
	if got := p.waitStarted(); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	}

	p.paused.Store(true)
	p.releaseOnce()
	if !p.sched.Wait(pauseWait) {
		t.Fatal("the running job did not end after the pause started")
	}
	run := p.onlyRun(id)
	if run.Status != "ok" || run.Error != "" || run.FinishedAt == nil {
		t.Fatalf("run = %+v, want a finished ok run", run)
	}

	p.clock.AdvanceMono(testInterval)
	p.tickAndSettle()
	p.expectRuns(id, 1)
	if got := len(p.runsOf(id)); got != 1 {
		t.Fatalf("sync_runs rows after the paused tick = %d, want 1", got)
	}
}

// TestResumeNextTickStartsDueSources: after the pause ends, the next tick starts
// a source that never ran and a source whose interval has passed. A source that
// is not due stays idle.
//
// @created-by T043
// @spec FR-021
func TestResumeNextTickStartsDueSources(t *testing.T) {
	p := newPauseHarness(t)
	ran := p.addSource("ran", int(testInterval/time.Second))
	p.run()

	p.tickAndSettle() // the first run of "ran"
	p.expectRuns(ran, 1)

	fresh := p.addSource("fresh", int(testInterval/time.Second))
	p.paused.Store(true)
	p.clock.AdvanceMono(testInterval) // "ran" is due
	p.tickAndSettle()
	p.expectRuns(ran, 1)
	p.expectRuns(fresh, 0)
	p.expectNoWarn()

	p.paused.Store(false)
	p.tickAndSettle()
	p.expectRuns(ran, 2)
	p.expectRuns(fresh, 1)

	p.tickAndSettle() // nothing is due now
	p.expectRuns(ran, 2)
	p.expectRuns(fresh, 1)
}

// TestResumeAllowsManualTrigger: after the pause ends, a manual trigger starts
// a run again.
//
// @created-by T043
// @spec FR-021
func TestResumeAllowsManualTrigger(t *testing.T) {
	p := newPauseHarness(t)
	id := p.addSource("a", int(testInterval/time.Second))
	p.paused.Store(true)
	p.run()

	p.tickAndSettle() // Run is listening after the tick; the tick is paused
	p.waitPausedLines(1)

	p.sched.Trigger(id)
	p.waitPausedLines(2)
	p.expectRuns(id, 0)

	p.paused.Store(false)
	p.sched.Trigger(id)
	if got := p.waitStarted(); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	}
	if !p.sched.Wait(pauseWait) {
		t.Fatal("the manual run did not end")
	}
	if run := p.onlyRun(id); run.Trigger != "manual" || run.Status != "ok" {
		t.Fatalf("run = %+v, want a manual ok run", run)
	}
}
