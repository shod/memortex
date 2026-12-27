package scheduler_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/app/scheduler/schedtest"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

const (
	testKind     = "claude_code"
	testInterval = 15 * time.Minute
	waitTimeout  = 3 * time.Second
)

// fakeKind is a fake job kind. It counts runs per source and can block the
// runs to simulate long syncs.
//
// @created-by T031
type fakeKind struct {
	mu      sync.Mutex
	runs    map[int64]int
	started chan int64    // gets the source ID when a run starts
	block   chan struct{} // when set, a run waits until it is closed or ctx is done
}

func newFakeKind() *fakeKind {
	return &fakeKind{runs: make(map[int64]int), started: make(chan int64, 100)}
}

func (k *fakeKind) factory(src store.Source) (scheduler.Job, error) {
	return fakeJob{k: k, id: src.ID}, nil
}

func (k *fakeKind) count(id int64) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.runs[id]
}

type fakeJob struct {
	k  *fakeKind
	id int64
}

func (j fakeJob) Run(ctx context.Context, _ scheduler.Trigger) (scheduler.Result, error) {
	j.k.mu.Lock()
	j.k.runs[j.id]++
	block := j.k.block
	j.k.mu.Unlock()
	j.k.started <- j.id
	if block != nil {
		select {
		case <-block:
		case <-ctx.Done():
		}
	}
	return scheduler.Result{}, nil
}

// syncBuffer is a bytes.Buffer safe for concurrent use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// harness runs a scheduler with a fake clock and a fake job kind.
//
// @created-by T031
type harness struct {
	t      *testing.T
	st     *store.Store
	clock  *schedtest.FakeClock
	kind   *fakeKind
	reg    *scheduler.Registry
	sched  *scheduler.Scheduler
	logs   *syncBuffer
	ticked chan struct{}
	done   chan error
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{
		t:      t,
		st:     storetest.New(t),
		clock:  schedtest.NewFakeClock(time.Date(2026, 11, 5, 9, 0, 0, 0, time.UTC)),
		kind:   newFakeKind(),
		reg:    scheduler.NewRegistry(),
		logs:   &syncBuffer{},
		ticked: make(chan struct{}, 100),
		done:   make(chan error, 1),
	}
	h.reg.Register(testKind, h.kind.factory)
	h.sched = scheduler.New(h.st, h.reg,
		scheduler.WithClock(h.clock),
		scheduler.WithLogger(slog.New(slog.NewTextHandler(h.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		scheduler.WithAfterTick(func() { h.ticked <- struct{}{} }),
	)
	return h
}

// addSource stores an enabled source with the given interval in seconds.
func (h *harness) addSource(name string, intervalS int) int64 {
	h.t.Helper()
	return h.upsert(name, intervalS, true)
}

func (h *harness) upsert(name string, intervalS int, enabled bool) int64 {
	h.t.Helper()
	id, err := h.st.UpsertSource(h.t.Context(), store.Source{
		Kind: testKind, Name: name, Enabled: enabled, SyncIntervalS: intervalS,
	})
	if err != nil {
		h.t.Fatalf("upsert source %q: %v", name, err)
	}
	return id
}

// run starts the scheduler; it stops when the test ends.
func (h *harness) run() {
	h.t.Helper()
	ctx, cancel := context.WithCancel(h.t.Context())
	go func() { h.done <- h.sched.Run(ctx) }()
	h.t.Cleanup(func() {
		cancel()
		h.releaseOnce()
	})
}

func (h *harness) releaseOnce() {
	h.kind.mu.Lock()
	defer h.kind.mu.Unlock()
	if h.kind.block != nil {
		close(h.kind.block)
		h.kind.block = nil
	}
}

// tick fires one tick and waits until the scheduler has processed it.
func (h *harness) tick() {
	h.t.Helper()
	h.clock.Tick(h.t)
	select {
	case <-h.ticked:
	case err := <-h.done:
		h.t.Fatalf("scheduler Run returned before the tick was processed: %v", err)
	case <-time.After(waitTimeout):
		h.t.Fatal("the scheduler did not process the tick")
	}
}

// tickAndSettle fires a tick and waits until all jobs ended.
func (h *harness) tickAndSettle() {
	h.t.Helper()
	h.tick()
	if !h.sched.Wait(waitTimeout) {
		h.t.Fatal("jobs did not end in time")
	}
}

// expectRuns checks the run count of a source after the jobs ended.
func (h *harness) expectRuns(id int64, want int) {
	h.t.Helper()
	if got := h.kind.count(id); got != want {
		h.t.Fatalf("runs of source %d = %d, want %d", id, got, want)
	}
}

// TestFirstRunWithinOneTick: the first run of an enabled source starts within
// one tick after Run, and the next run only after the interval.
//
// @created-by T031
// @spec FR-028
func TestFirstRunWithinOneTick(t *testing.T) {
	h := newHarness(t)
	id := h.addSource("a", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(id, 1)

	h.clock.AdvanceMono(testInterval - time.Second)
	h.tickAndSettle()
	h.expectRuns(id, 1) // not due yet

	h.clock.AdvanceMono(time.Second)
	h.tickAndSettle()
	h.expectRuns(id, 2) // the interval passed
}

// TestNoSourcesStaysIdle: no sources, no runs, no error (US4 scenario 7 guard).
//
// @created-by T031
// @spec FR-028
func TestNoSourcesStaysIdle(t *testing.T) {
	h := newHarness(t)
	h.run()
	h.tickAndSettle()
	select {
	case id := <-h.kind.started:
		t.Fatalf("job of source %d started with no sources", id)
	default:
	}
}

// TestLongRunNotStartedTwice: a run longer than the interval is not started a
// second time; the missed start is skipped, not queued.
//
// @created-by T031
// @spec FR-029
func TestLongRunNotStartedTwice(t *testing.T) {
	h := newHarness(t)
	h.kind.block = make(chan struct{})
	id := h.addSource("a", int(testInterval/time.Second))
	h.run()

	h.tick()
	select {
	case <-h.kind.started:
	case <-time.After(waitTimeout):
		t.Fatal("the first run did not start")
	}

	for range 3 {
		h.clock.AdvanceMono(2 * testInterval) // intervals pass while the run is busy
		h.tick()
	}
	// A wrong second start would also block on h.kind.block. After the release,
	// Wait returns only when every started job ended, so its run is counted.
	h.releaseOnce()
	if !h.sched.Wait(waitTimeout) {
		t.Fatal("the run did not end after release")
	}
	h.expectRuns(id, 1)

	// The missed starts were skipped: after the run ends there is no burst.
	h.tickAndSettle()
	h.expectRuns(id, 2) // the run was due: exactly one new run, no burst
	h.tickAndSettle()
	h.expectRuns(id, 2)
}

// TestWallJumpForwardGivesOneRun: the wall clock jumps 3 h forward while the
// monotonic clock does not move (sleep): exactly one run per source.
//
// @created-by T031
// @spec FR-030
func TestWallJumpForwardGivesOneRun(t *testing.T) {
	h := newHarness(t)
	a := h.addSource("a", int(testInterval/time.Second))
	b := h.addSource("b", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(a, 1)
	h.expectRuns(b, 1)

	h.clock.JumpWall(3 * time.Hour)
	h.tickAndSettle()
	h.expectRuns(a, 2)
	h.expectRuns(b, 2)

	h.tickAndSettle() // no more clock change: no catch-up runs
	h.expectRuns(a, 2)
	h.expectRuns(b, 2)
}

// TestWallJumpBackwardGivesNoRun: the wall clock jumps back; no extra run, and
// the monotonic clock still drives the next run.
//
// @created-by T031
// @spec FR-030
func TestWallJumpBackwardGivesNoRun(t *testing.T) {
	h := newHarness(t)
	id := h.addSource("a", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(id, 1)

	h.clock.JumpWall(-3 * time.Hour)
	h.tickAndSettle()
	h.expectRuns(id, 1)

	h.clock.AdvanceMono(testInterval)
	h.tickAndSettle()
	h.expectRuns(id, 2)
}

// TestDisabledSourceDoesNotRun: a disabled source never starts; enabling it
// later starts it on the next tick.
//
// @created-by T031
// @spec FR-032
func TestDisabledSourceDoesNotRun(t *testing.T) {
	h := newHarness(t)
	off := h.upsert("off", int(testInterval/time.Second), false)
	on := h.addSource("on", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(off, 0)
	h.expectRuns(on, 1)

	h.clock.AdvanceMono(testInterval)
	h.tickAndSettle()
	h.expectRuns(off, 0)
	h.expectRuns(on, 2)

	h.upsert("off", int(testInterval/time.Second), true)
	h.tickAndSettle()
	h.expectRuns(off, 1)
}

// TestIntervalChangeUsedOnNextTick: a new interval in the store is used on the
// next tick without a restart.
//
// @created-by T031
// @spec FR-032
func TestIntervalChangeUsedOnNextTick(t *testing.T) {
	h := newHarness(t)
	id := h.addSource("a", 3600)
	h.run()

	h.tickAndSettle()
	h.expectRuns(id, 1)

	h.clock.AdvanceMono(10 * time.Minute)
	h.tickAndSettle()
	h.expectRuns(id, 1) // 1 h interval: not due

	h.upsert("a", 300, true) // 5 min: 10 min have passed
	h.tickAndSettle()
	h.expectRuns(id, 2)
}

// TestSourceAddedWhileRunning: a source added to the store while the scheduler
// runs starts on the next tick.
//
// @created-by T031
// @spec FR-032
func TestSourceAddedWhileRunning(t *testing.T) {
	h := newHarness(t)
	first := h.addSource("first", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(first, 1)

	second := h.addSource("second", int(testInterval/time.Second))
	h.tickAndSettle()
	h.expectRuns(second, 1)
	h.expectRuns(first, 1)
}

// TestIntervalBelowMinimumRaisedWithOneWarning: an interval below 60 s is
// raised to 60 s, and the scheduler logs one warning for it.
//
// @created-by T031
// @spec FR-032
func TestIntervalBelowMinimumRaisedWithOneWarning(t *testing.T) {
	h := newHarness(t)
	id := h.addSource("fast", 10)
	h.run()

	h.tickAndSettle()
	h.expectRuns(id, 1)

	h.clock.AdvanceMono(30 * time.Second)
	h.tickAndSettle()
	h.expectRuns(id, 1) // 10 s would be due; 60 s is not

	h.clock.AdvanceMono(30 * time.Second)
	h.tickAndSettle()
	h.expectRuns(id, 2) // 60 s passed

	warnings := 0
	for _, line := range strings.Split(h.logs.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, "interval") {
			warnings++
		}
	}
	if warnings != 1 {
		t.Fatalf("interval warnings = %d, want 1; log:\n%s", warnings, h.logs.String())
	}
}

// TestSafeErrorText: only a JobError gives its own text; any other error gives
// the Go type name and never its message (constitution II).
//
// @created-by T031
// @spec FR-026
func TestSafeErrorText(t *testing.T) {
	cause := errors.New("secret collected text")
	got := scheduler.SafeErrorText(&scheduler.JobError{Kind: "io", SafeMsg: "cannot read file", Err: cause})
	if !strings.Contains(got, "cannot read file") || strings.Contains(got, "secret") {
		t.Fatalf("JobError text = %q, want the SafeMsg and not the cause", got)
	}
	got = scheduler.SafeErrorText(cause)
	if got != "job failed: *errors.errorString" {
		t.Fatalf("plain error text = %q, want %q", got, "job failed: *errors.errorString")
	}
}

// TestBrainSyncSourceSkippedWithoutWarning: a source of kind brain_sync has no
// job factory by design; the scheduler skips it and logs no warning.
//
// @created-by T033
// @spec FR-006
func TestBrainSyncSourceSkippedWithoutWarning(t *testing.T) {
	h := newHarness(t)
	if _, err := h.st.UpsertSource(t.Context(), store.Source{
		Kind: "brain_sync", Name: "sync:peer", Enabled: true, SyncIntervalS: int(testInterval / time.Second),
	}); err != nil {
		t.Fatalf("upsert brain_sync source: %v", err)
	}
	normal := h.addSource("normal", int(testInterval/time.Second))
	h.run()

	h.tickAndSettle()
	h.expectRuns(normal, 1)
	if logs := h.logs.String(); strings.Contains(logs, "no job factory") {
		t.Fatalf("the scheduler warned about a brain_sync source:\n%s", logs)
	}
}
