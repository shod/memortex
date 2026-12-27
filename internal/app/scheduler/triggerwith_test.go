package scheduler_test

import (
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// TestTriggerWithWatcherStoresWatcherTrigger: TriggerWith(id, TriggerWatcher)
// starts the job with the watcher trigger and stores it in sync_runs.trigger.
//
// @created-by T006
// @spec FR-033
func TestTriggerWithWatcherStoresWatcherTrigger(t *testing.T) {
	r := newRunsHarness(t)
	got := make(chan scheduler.Trigger, 4)
	id := r.addJob("a", func(trig scheduler.Trigger) (scheduler.Result, error) {
		got <- trig
		return scheduler.Result{}, nil
	})
	r.run()
	r.tickAndSettle() // the first timer run
	<-got

	r.sched.TriggerWith(id, scheduler.TriggerWatcher)
	select {
	case trig := <-got:
		if trig != scheduler.TriggerWatcher {
			t.Fatalf("job trigger = %q, want %q", trig, scheduler.TriggerWatcher)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the watcher run did not start")
	}
	if !r.sched.Wait(waitTimeout) {
		t.Fatal("the watcher run did not end")
	}

	runs := r.runsOf(id)
	if len(runs) != 2 {
		t.Fatalf("sync_runs rows = %d, want 2 (timer, watcher)", len(runs))
	}
	if runs[1].Trigger != "watcher" {
		t.Fatalf("stored trigger = %q, want watcher", runs[1].Trigger)
	}
}

// TestTriggerWithBusyMerges: TriggerWith on a busy source starts no second run.
//
// @created-by T006
// @spec FR-033
func TestTriggerWithBusyMerges(t *testing.T) {
	h, busy := busyHarness(t)
	id := h.addBusySource("busy")

	h.sched.TriggerWith(id, scheduler.TriggerWatcher)
	if got := expectStarted(t, busy); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	}
	h.sched.TriggerWith(id, scheduler.TriggerWatcher)
	h.sched.Trigger(id)
	expectNoStart(t, busy)
	busy.release()
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("the run did not end after release")
	}
	if got := busy.count(id); got != 1 {
		t.Fatalf("runs of source %d = %d, want 1", id, got)
	}
}

// TestResultCountersStoredInSyncRun: the collector counters of Result reach the
// sync run row.
//
// @created-by T006
// @spec FR-006
func TestResultCountersStoredInSyncRun(t *testing.T) {
	r := newRunsHarness(t)
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{SegmentsNew: 3, SegmentsSkipped: 2, LinesTotal: 40, ParseErrors: 1}, nil
	})
	r.run()
	r.tickAndSettle()

	run := r.onlyRun(id)
	if run.SegmentsNew != 3 || run.SegmentsSkipped != 2 || run.LinesTotal != 40 || run.ParseErrors != 1 {
		t.Fatalf("counters = new %d skipped %d lines %d parse %d, want 3 2 40 1",
			run.SegmentsNew, run.SegmentsSkipped, run.LinesTotal, run.ParseErrors)
	}
}
