package scheduler_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// reportWait caps every wait of the TriggerSources tests, so a missing feature
// fails the test instead of hanging it.
const reportWait = 2 * time.Second

// triggerSources calls TriggerSources with a capped context.
func triggerSources(t *testing.T, s *scheduler.Scheduler, ids ...int64) (scheduler.TriggerReport, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), reportWait)
	defer cancel()
	return s.TriggerSources(ctx, ids)
}

// mustTriggerSources fails the test when TriggerSources returns an error.
func mustTriggerSources(t *testing.T, s *scheduler.Scheduler, ids ...int64) scheduler.TriggerReport {
	t.Helper()
	rep, err := triggerSources(t, s, ids...)
	if err != nil {
		t.Fatalf("TriggerSources: %v", err)
	}
	return rep
}

// expectIDs compares two ID lists without regard to order.
func expectIDs(t *testing.T, name string, got, want []int64) {
	t.Helper()
	g, w := slices.Clone(got), slices.Clone(want)
	slices.Sort(g)
	slices.Sort(w)
	if !slices.Equal(g, w) {
		t.Fatalf("%s = %v, want %v", name, got, want)
	}
}

// expectReport compares the three lists of a report.
func expectReport(t *testing.T, rep scheduler.TriggerReport, started, busy, paused []int64) {
	t.Helper()
	expectIDs(t, "Started", rep.Started, started)
	expectIDs(t, "Busy", rep.Busy, busy)
	expectIDs(t, "Paused", rep.Paused, paused)
}

// TestTriggerSourcesAnswersBeforeJobsEnd: the Run loop starts the idle sources
// and replies at once; the jobs still run when the answer arrives.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesAnswersBeforeJobsEnd(t *testing.T) {
	h := liveHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	b := h.addSource("b", int(testInterval/time.Second))
	h.kind.block = make(chan struct{})

	rep := mustTriggerSources(t, h.sched, a, b)

	expectReport(t, rep, []int64{a, b}, nil, nil)
	if h.sched.Wait(settleTime) {
		t.Fatal("the jobs ended before the answer; the answer must not wait for them")
	}
	h.releaseOnce()
	if !h.sched.Wait(reportWait) {
		t.Fatal("the jobs did not end after the release")
	}
	h.expectRuns(a, 1)
	h.expectRuns(b, 1)
}

// TestTriggerSourcesEmptyIDsMeansAllEnabled: an empty list starts every enabled
// source and skips the disabled ones.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesEmptyIDsMeansAllEnabled(t *testing.T) {
	h := liveHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	b := h.addSource("b", int(testInterval/time.Second))
	off := h.upsert("off", int(testInterval/time.Second), false)

	rep := mustTriggerSources(t, h.sched)

	expectReport(t, rep, []int64{a, b}, nil, nil)
	if !h.sched.Wait(reportWait) {
		t.Fatal("jobs did not end in time")
	}
	h.expectRuns(a, 1)
	h.expectRuns(b, 1)
	h.expectRuns(off, 0)
}

// TestTriggerSourcesBusyGetsNoSecondRun: a source with a running job is in Busy
// and gets no second run.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesBusyGetsNoSecondRun(t *testing.T) {
	h := liveHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	b := h.addSource("b", int(testInterval/time.Second))
	h.kind.block = make(chan struct{})

	first := mustTriggerSources(t, h.sched, a)
	expectReport(t, first, []int64{a}, nil, nil)
	if got := expectStarted(t, h.kind); got != a {
		t.Fatalf("started source = %d, want %d", got, a)
	}

	second := mustTriggerSources(t, h.sched, a, b)
	expectReport(t, second, []int64{b}, []int64{a}, nil)

	h.releaseOnce()
	if !h.sched.Wait(reportWait) {
		t.Fatal("jobs did not end in time")
	}
	h.expectRuns(a, 1)
	h.expectRuns(b, 1)
}

// TestTriggerSourcesPausedStartsNothing: while the pause is on, every requested
// source is in Paused, no job starts and no sync_runs row appears.
//
// @created-by T044
// @spec FR-021
func TestTriggerSourcesPausedStartsNothing(t *testing.T) {
	p := newPauseHarness(t)
	a := p.addSource("a", int(testInterval/time.Second))
	b := p.addSource("b", int(testInterval/time.Second))
	p.paused.Store(true)
	p.run()
	p.tickAndSettle() // Run is listening after the tick; the tick is paused

	byID := mustTriggerSources(t, p.sched, a, b)
	expectReport(t, byID, nil, nil, []int64{a, b})

	all := mustTriggerSources(t, p.sched)
	expectReport(t, all, nil, nil, []int64{a, b})

	expectNoStart(t, p.kind)
	if !p.sched.Wait(reportWait) {
		t.Fatal("the scheduler did not become idle")
	}
	p.expectRuns(a, 0)
	p.expectRuns(b, 0)
	p.expectNoSyncRuns()
}

// TestTriggerSourcesUnknownAndDisabledInNoList: an unknown or disabled ID is in
// none of the lists; the other IDs are reported as usual.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesUnknownAndDisabledInNoList(t *testing.T) {
	h := liveHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	off := h.upsert("off", int(testInterval/time.Second), false)
	const unknown = int64(987654)

	rep := mustTriggerSources(t, h.sched, a, off, unknown)

	expectReport(t, rep, []int64{a}, nil, nil)
	if !h.sched.Wait(reportWait) {
		t.Fatal("jobs did not end in time")
	}
	h.expectRuns(a, 1)
	h.expectRuns(off, 0)
}

// TestTriggerSourcesUnknownAndDisabledWhilePaused: the pause does not move an
// unknown or disabled ID into Paused.
//
// @created-by T044
// @spec FR-021
func TestTriggerSourcesUnknownAndDisabledWhilePaused(t *testing.T) {
	p := newPauseHarness(t)
	a := p.addSource("a", int(testInterval/time.Second))
	off := p.upsert("off", int(testInterval/time.Second), false)
	p.paused.Store(true)
	p.run()
	p.tickAndSettle()

	rep := mustTriggerSources(t, p.sched, a, off, 987654)

	expectReport(t, rep, nil, nil, []int64{a})
}

// TestTriggerSourcesWithoutRunReturnsError: when Run is not running the call
// returns an error and starts nothing.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesWithoutRunReturnsError(t *testing.T) {
	h := newHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))

	rep, err := triggerSources(t, h.sched, a)

	if err == nil {
		t.Fatalf("error = nil, want an error; report = %+v", rep)
	}
	expectReport(t, rep, nil, nil, nil)
	expectNoStart(t, h.kind)
	h.expectRuns(a, 0)
}

// TestTriggerSourcesAfterRunEndedReturnsError: after Run has returned the call
// returns an error and starts nothing.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesAfterRunEndedReturnsError(t *testing.T) {
	h := newHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	runCtx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { h.done <- h.sched.Run(runCtx) }()
	// The first tick starts the timer run. Let it end before the cancel: otherwise
	// the cancel races with the job, and the run count is 0 or 1.
	h.tickAndSettle()
	h.expectRuns(a, 1)
	if got := expectStarted(t, h.kind); got != a {
		t.Fatalf("started source = %d, want %d", got, a)
	} // consume the start event of the timer run, so the check below sees only new starts
	cancel()
	select {
	case err := <-h.done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(reportWait):
		t.Fatal("Run did not return after the cancel")
	}

	rep, err := triggerSources(t, h.sched, a)

	if err == nil {
		t.Fatalf("error = nil, want an error; report = %+v", rep)
	}
	expectNoStart(t, h.kind)
	h.expectRuns(a, 1) // only the timer run
}

// TestTriggerSourcesEndedContextReturnsError: when the caller context has
// ended, the call returns an error and starts nothing.
//
// @created-by T044
// @spec FR-020
func TestTriggerSourcesEndedContextReturnsError(t *testing.T) {
	h := liveHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	rep, err := h.sched.TriggerSources(ctx, []int64{a})

	if err == nil {
		t.Fatalf("error = nil, want an error; report = %+v", rep)
	}
	expectNoStart(t, h.kind)
	h.expectRuns(a, 0)
}
