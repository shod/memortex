package scheduler_test

import (
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/store"
)

// onKind is a source kind whose collector stays on in these tests. The off kind
// is testKind.
const onKind = "codex"

// unknownSourceID is an ID that no source of these tests has.
const unknownSourceID = int64(987654)

// offHarness is a scheduler harness with the kind testKind off. It counts the
// jobs that the scheduler builds for the off kind and reads the user pause from
// a flag.
//
// @created-by T006
type offHarness struct {
	*runsHarness
	paused    atomic.Bool
	offBuilds atomic.Int32
}

func newOffHarness(t *testing.T) *offHarness {
	t.Helper()
	o := &offHarness{runsHarness: newRunsHarness(t)}
	o.reg.Register(testKind, func(src store.Source) (scheduler.Job, error) {
		o.offBuilds.Add(1)
		return o.kind.factory(src)
	})
	o.reg.Register(onKind, o.kind.factory)
	o.sched = scheduler.New(o.st, o.reg,
		scheduler.WithClock(o.clock),
		scheduler.WithLogger(slog.New(slog.NewTextHandler(o.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		scheduler.WithAfterTick(func() { o.ticked <- struct{}{} }),
		scheduler.WithPaused(o.paused.Load),
		scheduler.WithOffKinds([]string{testKind}),
	)
	return o
}

// addOff stores an enabled source of the off kind.
func (o *offHarness) addOff(name string) int64 {
	o.t.Helper()
	return o.addSource(name, int(testInterval/time.Second))
}

// addOn stores a source of the kind that is on.
func (o *offHarness) addOn(name string, enabled bool) int64 {
	o.t.Helper()
	id, err := o.st.UpsertSource(o.t.Context(), store.Source{
		Kind: onKind, Name: name, Enabled: enabled, SyncIntervalS: int(testInterval / time.Second),
	})
	if err != nil {
		o.t.Fatalf("upsert source %q: %v", name, err)
	}
	return id
}

// runWithoutTimerPass starts Run and processes one paused tick. Run then
// listens for triggers, and no timer pass has started a job.
func (o *offHarness) runWithoutTimerPass() {
	o.t.Helper()
	o.paused.Store(true)
	o.run()
	o.tickAndSettle()
	o.paused.Store(false)
}

// settleTriggers waits until the Run loop has handled the triggers sent before
// this call and all jobs ended. The loop handles requests in order, so the
// answer to an empty request comes after them.
func (o *offHarness) settleTriggers() {
	o.t.Helper()
	mustTriggerSources(o.t, o.sched, unknownSourceID)
	if !o.sched.Wait(reportWait) {
		o.t.Fatal("jobs did not end in time")
	}
}

// expectOffUntouched checks that the scheduler built no job, started no job and
// wrote no sync_runs row for the off source.
func (o *offHarness) expectOffUntouched(id int64) {
	o.t.Helper()
	if got := o.offBuilds.Load(); got != 0 {
		o.t.Errorf("jobs built for the off kind = %d, want 0", got)
	}
	if got := o.kind.count(id); got != 0 {
		o.t.Errorf("runs of the off source = %d, want 0", got)
	}
	if got := len(o.runsOf(id)); got != 0 {
		o.t.Errorf("sync_runs rows of the off source = %d, want 0", got)
	}
}

// expectRanTimes checks the run count and the sync_runs rows of a source.
func (o *offHarness) expectRanTimes(id int64, want int) {
	o.t.Helper()
	o.expectRuns(id, want)
	if got := len(o.runsOf(id)); got != want {
		o.t.Fatalf("sync_runs rows of source %d = %d, want %d", id, got, want)
	}
}

// expectOffReport compares all four lists of a report.
func expectOffReport(t *testing.T, rep scheduler.TriggerReport, started, paused, off []int64) {
	t.Helper()
	expectReport(t, rep, started, nil, paused)
	expectIDs(t, "Off", rep.Off, off)
}

// TestOffKindTimerPassStartsNoRun: the timer pass starts no job, builds no job
// and writes no sync_runs row for a source of an off kind, also after the
// interval passed. A source of another kind runs as usual.
//
// @created-by T006
// @spec FR-002
func TestOffKindTimerPassStartsNoRun(t *testing.T) {
	o := newOffHarness(t)
	off := o.addOff("off")
	on := o.addOn("on", true)
	o.run()

	for range 3 {
		o.tickAndSettle()
		o.clock.AdvanceMono(testInterval)
	}

	o.expectRanTimes(on, 3)
	o.expectOffUntouched(off)
}

// TestOffKindTriggersStartNoRun: Trigger, TriggerWith and TriggerAll start no
// job, build no job and write no sync_runs row for a source of an off kind. A
// source of another kind runs.
//
// @created-by T006
// @spec FR-002
// @spec FR-008
func TestOffKindTriggersStartNoRun(t *testing.T) {
	tests := []struct {
		name    string
		trigger func(s *scheduler.Scheduler, off, on int64)
	}{
		{"Trigger", func(s *scheduler.Scheduler, off, on int64) {
			s.Trigger(off)
			s.Trigger(on)
		}},
		{"TriggerWith watcher", func(s *scheduler.Scheduler, off, on int64) {
			s.TriggerWith(off, scheduler.TriggerWatcher)
			s.TriggerWith(on, scheduler.TriggerWatcher)
		}},
		{"TriggerAll", func(s *scheduler.Scheduler, _, _ int64) {
			s.TriggerAll()
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := newOffHarness(t)
			off := o.addOff("off")
			on := o.addOn("on", true)
			o.runWithoutTimerPass()

			tt.trigger(o.sched, off, on)
			o.settleTriggers()

			o.expectRanTimes(on, 1)
			o.expectOffUntouched(off)
		})
	}
}

// TestOffKindTriggerSourcesListsOff: TriggerSources starts no job for a source
// of an off kind and lists it in Off, for a request by ID and for a request for
// all sources.
//
// @created-by T006
// @spec FR-002
// @spec FR-008
func TestOffKindTriggerSourcesListsOff(t *testing.T) {
	tests := []struct {
		name  string
		ids   func(off, on int64) []int64
		runOn bool
	}{
		{"all sources", func(_, _ int64) []int64 { return nil }, true},
		{"both by ID", func(off, on int64) []int64 { return []int64{off, on} }, true},
		{"only the off source", func(off, _ int64) []int64 { return []int64{off} }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := newOffHarness(t)
			off := o.addOff("off")
			on := o.addOn("on", true)
			o.runWithoutTimerPass()

			rep := mustTriggerSources(t, o.sched, tt.ids(off, on)...)
			if !o.sched.Wait(reportWait) {
				t.Fatal("jobs did not end in time")
			}

			var started []int64
			wantRuns := 0
			if tt.runOn {
				started, wantRuns = []int64{on}, 1
			}
			o.expectOffUntouched(off)
			o.expectRanTimes(on, wantRuns)
			expectOffReport(t, rep, started, nil, []int64{off})
		})
	}
}

// TestOffKindTriggerSourcesListsOffWhilePaused: the user pause does not move a
// source of an off kind into Paused; it stays in Off. Nothing starts.
//
// @created-by T006
// @spec FR-008
func TestOffKindTriggerSourcesListsOffWhilePaused(t *testing.T) {
	o := newOffHarness(t)
	off := o.addOff("off")
	on := o.addOn("on", true)
	o.paused.Store(true)
	o.run()
	o.tickAndSettle() // Run is listening after the tick; the tick is paused

	byID := mustTriggerSources(t, o.sched, off, on)
	all := mustTriggerSources(t, o.sched)
	if !o.sched.Wait(reportWait) {
		t.Fatal("the scheduler did not become idle")
	}

	o.expectOffUntouched(off)
	o.expectRanTimes(on, 0)
	expectOffReport(t, byID, nil, []int64{on}, []int64{off})
	expectOffReport(t, all, nil, []int64{on}, []int64{off})
}

// TestOffKindsKeepDisabledSourceInNoList: the switch does not change a source
// that was disabled in another way. A disabled source row of a kind that is on
// does not run and is in no list, also while paused.
//
// @created-by T006
// @spec FR-012
func TestOffKindsKeepDisabledSourceInNoList(t *testing.T) {
	for _, paused := range []bool{false, true} {
		name := "running"
		if paused {
			name = "paused"
		}
		t.Run(name, func(t *testing.T) {
			o := newOffHarness(t)
			off := o.addOff("off")
			disabled := o.addOn("disabled", false)
			o.runWithoutTimerPass()
			o.paused.Store(paused)

			byID := mustTriggerSources(t, o.sched, off, disabled)
			all := mustTriggerSources(t, o.sched)
			if !o.sched.Wait(reportWait) {
				t.Fatal("the scheduler did not become idle")
			}

			o.expectRanTimes(disabled, 0)
			o.expectOffUntouched(off)
			expectOffReport(t, byID, nil, nil, []int64{off})
			expectOffReport(t, all, nil, nil, []int64{off})
		})
	}
}
