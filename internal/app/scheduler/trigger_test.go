package scheduler_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/store"
)

const (
	// busyKind is the kind of the sources that hold a long job in these tests.
	busyKind = "github"
	// settleTime is the pause that lets a wrong start happen in a goroutine.
	settleTime = 50 * time.Millisecond
)

// liveHarness returns a harness whose scheduler is running and has processed
// one tick with no sources. Trigger calls are accepted after that point: a
// Trigger sent before Run is listening is dropped by design.
//
// @created-by T033
// @spec FR-033
func liveHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t)
	h.run()
	h.tick()
	return h
}

// busyHarness adds a second job kind whose jobs block until released.
//
// @created-by T033
func busyHarness(t *testing.T) (*harness, *fakeKind) {
	t.Helper()
	h := liveHarness(t)
	busy := newFakeKind()
	busy.block = make(chan struct{})
	h.reg.Register(busyKind, busy.factory)
	t.Cleanup(busy.release)
	return h, busy
}

// release unblocks the blocked jobs of the kind; it is safe to call twice.
//
// @created-by T033
func (k *fakeKind) release() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.block != nil {
		close(k.block)
		k.block = nil
	}
}

// addBusySource stores an enabled source of the busy kind.
//
// @created-by T033
func (h *harness) addBusySource(name string) int64 {
	h.t.Helper()
	id, err := h.st.UpsertSource(h.t.Context(), store.Source{
		Kind: busyKind, Name: name, Enabled: true, SyncIntervalS: int(testInterval / time.Second),
	})
	if err != nil {
		h.t.Fatalf("upsert busy source %q: %v", name, err)
	}
	return id
}

func expectStarted(t *testing.T, k *fakeKind) int64 {
	t.Helper()
	select {
	case id := <-k.started:
		return id
	case <-time.After(waitTimeout):
		t.Fatal("no job started in time")
		return 0
	}
}

func expectNoStart(t *testing.T, k *fakeKind) {
	t.Helper()
	select {
	case id := <-k.started:
		t.Fatalf("job of source %d started, want no start", id)
	case <-time.After(settleTime):
	}
}

// TestTriggerIdleStartsAtOnce: Trigger on an idle source starts a run without
// a tick.
//
// @created-by T033
// @spec FR-033
func TestTriggerIdleStartsAtOnce(t *testing.T) {
	h := liveHarness(t)
	id := h.addSource("a", int(testInterval/time.Second))

	h.sched.Trigger(id)

	if got := expectStarted(t, h.kind); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	}
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("jobs did not end in time")
	}
	h.expectRuns(id, 1)
}

// TestTriggerBusyMerges: Trigger on a busy source starts no second run and
// queues none; the next run waits for the next due tick.
//
// @created-by T033
// @spec FR-033
func TestTriggerBusyMerges(t *testing.T) {
	h, busy := busyHarness(t)
	id := h.addBusySource("busy")

	h.sched.Trigger(id)
	if got := expectStarted(t, busy); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	}

	for range 3 {
		h.sched.Trigger(id)
	}
	// Trigger is async. TriggerSources goes through the same FIFO queue and
	// answers, so its reply proves the Run loop handled the three triggers
	// before the release below. Without it a slow loop could read a trigger
	// after the run ended and start a second run.
	rep, err := h.sched.TriggerSources(t.Context(), []int64{id})
	if err != nil {
		t.Fatalf("TriggerSources: %v", err)
	}
	if !slices.Contains(rep.Busy, id) || len(rep.Started) != 0 {
		t.Fatalf("TriggerSources report = %+v, want source %d busy and no start", rep, id)
	}
	expectNoStart(t, busy)

	busy.release()
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("the run did not end after release")
	}
	expectNoStart(t, busy) // no queued run starts after the first one ended
	if got := busy.count(id); got != 1 {
		t.Fatalf("runs of source %d = %d, want 1", id, got)
	}

	h.tickAndSettle() // the manual run counts as the last start: not due yet
	if got := busy.count(id); got != 1 {
		t.Fatalf("runs of source %d after a tick = %d, want 1", id, got)
	}
}

// TestTriggerAllStartsIdleEnabled: TriggerAll starts every idle enabled source,
// skips a disabled one and merges into a busy one.
//
// @created-by T033
// @spec FR-033
func TestTriggerAllStartsIdleEnabled(t *testing.T) {
	h, busy := busyHarness(t)
	idle1 := h.addSource("idle1", int(testInterval/time.Second))
	idle2 := h.addSource("idle2", int(testInterval/time.Second))
	off := h.upsert("off", int(testInterval/time.Second), false)
	busyID := h.addBusySource("busy")

	h.sched.Trigger(busyID)
	if got := expectStarted(t, busy); got != busyID {
		t.Fatalf("started source = %d, want %d", got, busyID)
	}

	h.sched.TriggerAll()

	started := map[int64]bool{}
	for range 2 {
		started[expectStarted(t, h.kind)] = true
	}
	if !started[idle1] || !started[idle2] {
		t.Fatalf("started sources = %v, want %d and %d", started, idle1, idle2)
	}
	expectNoStart(t, h.kind)
	expectNoStart(t, busy)

	if got := h.kind.count(off); got != 0 {
		t.Fatalf("runs of disabled source = %d, want 0", got)
	}
	if got := busy.count(busyID); got != 1 {
		t.Fatalf("runs of busy source = %d, want 1 (merged)", got)
	}
	busy.release()
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("jobs did not end in time")
	}
}

// TestTriggerUnknownSource: an unknown source ID starts no run and does not
// panic.
//
// @created-by T033
// @spec FR-033
func TestTriggerUnknownSource(t *testing.T) {
	h := liveHarness(t)

	h.sched.Trigger(987654)

	expectNoStart(t, h.kind)
}

// TestTriggerOutsideRunIsDropped: Trigger before Run and after Run ended does
// not block, does not panic and starts no run. The chosen behavior is: dropped.
//
// @created-by T033
// @spec FR-033
func TestTriggerOutsideRunIsDropped(t *testing.T) {
	h := newHarness(t)
	id := h.addSource("a", int(testInterval/time.Second))

	h.sched.Trigger(id) // before Run
	h.sched.TriggerAll()
	expectNoStart(t, h.kind)

	ctx, cancel := context.WithCancel(t.Context())
	go func() { h.done <- h.sched.Run(ctx) }()
	h.tickAndSettle()
	h.expectRuns(id, 1) // only the timer run: the early Trigger was dropped
	if got := expectStarted(t, h.kind); got != id {
		t.Fatalf("started source = %d, want %d", got, id)
	} // consume the start event of the timer run, so the checks below see only new starts

	cancel()
	select {
	case err := <-h.done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want nil or context.Canceled", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return after cancel")
	}

	h.sched.Trigger(id) // after Run ended
	h.sched.TriggerAll()
	expectNoStart(t, h.kind)
	h.expectRuns(id, 1)
}

// ignoringKind builds jobs that ignore the context and end only when released.
//
// @created-by T033
type ignoringKind struct {
	started chan struct{}
	release chan struct{}
}

func (k ignoringKind) factory(store.Source) (scheduler.Job, error) { return ignoringJob(k), nil }

type ignoringJob ignoringKind

func (j ignoringJob) Run(context.Context, scheduler.Trigger) (scheduler.Result, error) {
	j.started <- struct{}{}
	<-j.release
	return scheduler.Result{}, nil
}

// TestRunReturnsAfterCancelAndWait: Run returns after the context is cancelled
// and the jobs ended; Wait(timeout) is false while a job ignores the cancel and
// true once it ends.
//
// @created-by T033
// @spec FR-033
func TestRunReturnsAfterCancelAndWait(t *testing.T) {
	h := newHarness(t)
	k := ignoringKind{started: make(chan struct{}, 1), release: make(chan struct{})}
	h.reg.Register(busyKind, k.factory)
	if _, err := h.st.UpsertSource(t.Context(), store.Source{
		Kind: busyKind, Name: "stubborn", Enabled: true, SyncIntervalS: int(testInterval / time.Second),
	}); err != nil {
		t.Fatalf("upsert source: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	go func() { h.done <- h.sched.Run(ctx) }()
	h.tick()
	select {
	case <-k.started:
	case <-time.After(waitTimeout):
		t.Fatal("the job did not start")
	}

	cancel()
	if h.sched.Wait(100 * time.Millisecond) {
		t.Fatal("Wait = true while a job still runs, want false")
	}
	select {
	case err := <-h.done:
		t.Fatalf("Run returned (%v) while a job still runs", err)
	case <-time.After(settleTime):
	}

	close(k.release)
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("Wait = false after the job ended, want true")
	}
	select {
	case err := <-h.done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want nil or context.Canceled", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return after the job ended")
	}
}

// blockingFactory blocks inside the factory until released, so a planning pass
// stays in progress.
//
// @created-by T035
type blockingFactory struct {
	entered chan struct{}
	release chan struct{}
	kind    *fakeKind
}

func (b blockingFactory) factory(src store.Source) (scheduler.Job, error) {
	b.entered <- struct{}{}
	<-b.release
	return b.kind.factory(src)
}

// TestCancelDuringPlanningPass: a cancel while a planning pass is in progress
// does not let Wait report "all ended" before the pass ends, and the pass
// starts no job after the cancel.
//
// @created-by T035
// @spec FR-016
// @spec FR-028
func TestCancelDuringPlanningPass(t *testing.T) {
	h := newHarness(t)
	k := newFakeKind()
	bf := blockingFactory{entered: make(chan struct{}, 1), release: make(chan struct{}), kind: k}
	h.reg.Register(busyKind, bf.factory)
	id := h.addBusySource("slow-factory")

	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go func() { h.done <- h.sched.Run(ctx) }()
	h.clock.Tick(t)
	select {
	case <-bf.entered:
	case <-time.After(waitTimeout):
		t.Fatal("the planning pass did not reach the factory")
	}

	cancel()
	if h.sched.Wait(100 * time.Millisecond) {
		t.Fatal("Wait = true while a planning pass is in progress, want false")
	}
	select {
	case err := <-h.done:
		t.Fatalf("Run returned (%v) while a planning pass is in progress", err)
	case <-time.After(settleTime):
	}

	close(bf.release)
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("Wait = false after the planning pass ended, want true")
	}
	select {
	case err := <-h.done:
		if err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want nil or context.Canceled", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return after the planning pass ended")
	}
	if h.sched.SourceStarted(id) {
		t.Fatal("a job started after the cancel")
	}
	expectNoStart(t, k)
	h.expectRuns(id, 0)
}

// TestDroppedTriggerIsLogged: a Trigger dropped because Run is not active gives
// a debug record with the source ID and the reason.
//
// @created-by T035
// @spec FR-033
func TestDroppedTriggerIsLogged(t *testing.T) {
	h := newHarness(t)
	h.sched.Trigger(42)
	h.sched.TriggerAll()

	var single, all bool
	for _, line := range strings.Split(h.logs.String(), "\n") {
		if !strings.Contains(line, "level=DEBUG") || !strings.Contains(line, "trigger dropped") ||
			!strings.Contains(line, `reason="scheduler not running"`) {
			continue
		}
		single = single || strings.Contains(line, "source_id=42")
		all = all || strings.Contains(line, "source_id=all")
	}
	if !single || !all {
		t.Fatalf("dropped-trigger records: single=%v all=%v, want both; log:\n%s", single, all, h.logs.String())
	}
}
