package scheduler_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/store"
)

const (
	// runsKind is a store source kind used by the behavior jobs of these tests.
	runsKind = "github"
	// unknownKind is a valid store kind that has no factory in the registry.
	unknownKind = "codex"
	// planted is fake collected text. It must never reach sync_runs or a log.
	planted = "session text: user said PLANTED-MARKER-123"
)

type jobFunc func(trig scheduler.Trigger) (scheduler.Result, error)

// behaviors maps a source name to the behavior of its job.
//
// @created-by T032
type behaviors struct {
	mu sync.Mutex
	m  map[string]jobFunc
}

func (b *behaviors) set(name string, f jobFunc) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.m[name] = f
}

func (b *behaviors) get(name string) jobFunc {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.m[name]
}

type behaviorJob struct {
	b    *behaviors
	name string
}

func (j behaviorJob) Run(_ context.Context, trig scheduler.Trigger) (scheduler.Result, error) {
	return j.b.get(j.name)(trig)
}

// runsHarness adds behavior jobs to the scheduler harness.
//
// @created-by T032
type runsHarness struct {
	*harness
	b *behaviors
}

func newRunsHarness(t *testing.T) *runsHarness {
	t.Helper()
	r := &runsHarness{harness: newHarness(t), b: &behaviors{m: make(map[string]jobFunc)}}
	r.reg.Register(runsKind, func(src store.Source) (scheduler.Job, error) {
		return behaviorJob{b: r.b, name: src.Name}, nil
	})
	return r
}

// addJob stores an enabled behavior source with the given job behavior.
func (r *runsHarness) addJob(name string, f jobFunc) int64 {
	r.t.Helper()
	r.b.set(name, f)
	id, err := r.st.UpsertSource(r.t.Context(), store.Source{
		Kind: runsKind, Name: name, Enabled: true, SyncIntervalS: int(testInterval / time.Second),
	})
	if err != nil {
		r.t.Fatalf("upsert source %q: %v", name, err)
	}
	return id
}

// syncRuns returns all sync_runs rows, in ID order.
func (r *runsHarness) syncRuns() []store.SyncRun {
	r.t.Helper()
	var runs []store.SyncRun
	for id := int64(1); ; id++ {
		run, err := r.st.GetSyncRun(r.t.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return runs
		}
		if err != nil {
			r.t.Fatalf("get sync run %d: %v", id, err)
		}
		runs = append(runs, run)
	}
}

// runsOf returns the sync_runs rows of one source.
func (r *runsHarness) runsOf(sourceID int64) []store.SyncRun {
	r.t.Helper()
	var out []store.SyncRun
	for _, run := range r.syncRuns() {
		if run.SourceID == sourceID {
			out = append(out, run)
		}
	}
	return out
}

// onlyRun returns the single sync_runs row of a source.
func (r *runsHarness) onlyRun(sourceID int64) store.SyncRun {
	r.t.Helper()
	runs := r.runsOf(sourceID)
	if len(runs) != 1 {
		r.t.Fatalf("sync_runs rows of source %d = %d, want 1", sourceID, len(runs))
	}
	return runs[0]
}

// expectNoPlanted fails when the planted text is in any row or in the log.
func (r *runsHarness) expectNoPlanted() {
	r.t.Helper()
	for _, run := range r.syncRuns() {
		if strings.Contains(run.Error, "PLANTED-MARKER") {
			r.t.Fatalf("planted text in sync_runs row %d: %q", run.ID, run.Error)
		}
	}
	if strings.Contains(r.logs.String(), "PLANTED-MARKER") {
		r.t.Fatalf("planted text in the log:\n%s", r.logs.String())
	}
}

func okJob(scheduler.Trigger) (scheduler.Result, error) { return scheduler.Result{}, nil }

// TestRunWritesOneRowPerRunWithTimerTrigger: a timer run writes one finished
// sync_runs row with trigger "timer", status "ok" and the job counters.
//
// @created-by T032
// @spec FR-031
func TestRunWritesOneRowPerRunWithTimerTrigger(t *testing.T) {
	r := newRunsHarness(t)
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{ItemsSeen: 5, ItemsNew: 3, ItemsUpdated: 1, CardsCreated: 2, CostUSD: 0.25}, nil
	})
	r.run()

	r.tickAndSettle()
	run := r.onlyRun(id)
	if run.Trigger != "timer" || run.Status != "ok" || run.Error != "" || run.FinishedAt == nil {
		t.Fatalf("run = %+v, want trigger timer, status ok, no error, finished", run)
	}
	if run.ItemsSeen != 5 || run.ItemsNew != 3 || run.ItemsUpdated != 1 || run.CardsCreated != 2 || run.CostUSD != 0.25 {
		t.Fatalf("counters = %+v, want 5/3/1/2/0.25", run)
	}

	r.clock.AdvanceMono(testInterval)
	r.tickAndSettle()
	if got := len(r.runsOf(id)); got != 2 {
		t.Fatalf("sync_runs rows after two runs = %d, want 2", got)
	}
}

// TestManualRunWritesManualTrigger: Trigger starts a run whose row has trigger
// "manual" and whose job gets the manual trigger.
//
// @created-by T032
// @spec FR-031
func TestManualRunWritesManualTrigger(t *testing.T) {
	r := newRunsHarness(t)
	got := make(chan scheduler.Trigger, 4)
	id := r.addJob("a", func(trig scheduler.Trigger) (scheduler.Result, error) {
		got <- trig
		return scheduler.Result{}, nil
	})
	r.run()
	r.tickAndSettle() // the first timer run
	<-got

	r.sched.Trigger(id)
	select {
	case trig := <-got:
		if trig != scheduler.TriggerManual {
			t.Fatalf("job trigger = %q, want %q", trig, scheduler.TriggerManual)
		}
	case <-time.After(waitTimeout):
		t.Fatal("the manual run did not start")
	}
	if !r.sched.Wait(waitTimeout) {
		t.Fatal("the manual run did not end")
	}

	runs := r.runsOf(id)
	if len(runs) != 2 {
		t.Fatalf("sync_runs rows = %d, want 2 (timer, manual)", len(runs))
	}
	if runs[0].Trigger != "timer" || runs[1].Trigger != "manual" {
		t.Fatalf("triggers = %q, %q, want timer, manual", runs[0].Trigger, runs[1].Trigger)
	}
}

// TestJobErrorStoresKindAndSafeMessage: a *JobError gives status "failed" and
// error "<Kind>: <SafeMsg>"; the cause is not stored.
//
// @created-by T032
// @spec FR-031
func TestJobErrorStoresKindAndSafeMessage(t *testing.T) {
	r := newRunsHarness(t)
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{}, &scheduler.JobError{Kind: "parse", SafeMsg: "bad line format", Err: errors.New(planted)}
	})
	r.run()

	r.tickAndSettle()
	run := r.onlyRun(id)
	if run.Status != "failed" || run.Error != "parse: bad line format" {
		t.Fatalf("run = %+v, want status failed, error %q", run, "parse: bad line format")
	}
	r.expectNoPlanted()
}

// TestOtherErrorStoresOnlyTypeName: any other error, also one that wraps
// collected text, gives "job failed: <Go type name>"; the text is in no row
// and no log record (constitution II).
//
// @created-by T032
// @spec FR-026
// @spec FR-031
func TestOtherErrorStoresOnlyTypeName(t *testing.T) {
	r := newRunsHarness(t)
	wrapped := fmt.Errorf("parse: %w", errors.New(planted))
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{}, wrapped
	})
	r.run()

	r.tickAndSettle()
	run := r.onlyRun(id)
	want := fmt.Sprintf("job failed: %T", wrapped)
	if run.Status != "failed" || run.Error != want {
		t.Fatalf("run = %+v, want status failed, error %q", run, want)
	}
	r.expectNoPlanted()
}

// TestJobPanicFailsRunAndSchedulerKeepsRunning: a panic gives status "failed"
// and error "job panicked" without the panic value; the scheduler keeps
// running, other sources still run, and the panicking source runs again.
//
// @created-by T032
// @spec FR-031
func TestJobPanicFailsRunAndSchedulerKeepsRunning(t *testing.T) {
	r := newRunsHarness(t)
	bad := r.addJob("bad", func(scheduler.Trigger) (scheduler.Result, error) {
		panic(planted)
	})
	good := r.addJob("good", okJob)
	r.run()

	r.tickAndSettle()
	run := r.onlyRun(bad)
	if run.Status != "failed" || run.Error != "job panicked" {
		t.Fatalf("panic run = %+v, want status failed, error %q", run, "job panicked")
	}
	if ok := r.onlyRun(good); ok.Status != "ok" {
		t.Fatalf("other source run = %+v, want status ok", ok)
	}
	r.expectNoPlanted()

	r.clock.AdvanceMono(testInterval)
	r.tickAndSettle() // the scheduler still plans and runs both sources
	if got := len(r.runsOf(bad)); got != 2 {
		t.Fatalf("rows of the panicking source = %d, want 2", got)
	}
	if got := len(r.runsOf(good)); got != 2 {
		t.Fatalf("rows of the other source = %d, want 2", got)
	}
	r.expectNoPlanted()
}

// TestPartialResultGivesPartialStatus: Result.Partial with a nil error gives
// status "partial"; the counters are stored.
//
// @created-by T032
// @spec FR-031
func TestPartialResultGivesPartialStatus(t *testing.T) {
	r := newRunsHarness(t)
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{ItemsSeen: 7, ItemsNew: 4, Partial: true}, nil
	})
	r.run()

	r.tickAndSettle()
	run := r.onlyRun(id)
	if run.Status != "partial" || run.Error != "" {
		t.Fatalf("run = %+v, want status partial and no error", run)
	}
	if run.ItemsSeen != 7 || run.ItemsNew != 4 {
		t.Fatalf("counters = %d/%d, want 7/4", run.ItemsSeen, run.ItemsNew)
	}
}

// TestUnknownKindWarnsOnceAndWritesNoRow: a source with a kind that has no
// factory gives no sync_runs row and one warning per daemon life, also over
// several ticks.
//
// @created-by T032
// @spec FR-031
func TestUnknownKindWarnsOnceAndWritesNoRow(t *testing.T) {
	r := newRunsHarness(t)
	id, err := r.st.UpsertSource(t.Context(), store.Source{
		Kind: unknownKind, Name: "no-factory", Enabled: true, SyncIntervalS: int(testInterval / time.Second),
	})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	good := r.addJob("good", okJob)
	r.run()

	for range 4 {
		r.tickAndSettle()
		r.clock.AdvanceMono(testInterval)
	}

	if got := len(r.runsOf(id)); got != 0 {
		t.Fatalf("sync_runs rows of the unknown kind = %d, want 0", got)
	}
	if got := len(r.runsOf(good)); got != 4 {
		t.Fatalf("rows of the known source = %d, want 4 (it is not blocked)", got)
	}

	warnings := 0
	for _, line := range strings.Split(r.logs.String(), "\n") {
		if strings.Contains(line, "level=WARN") && strings.Contains(line, unknownKind) {
			warnings++
		}
	}
	if warnings != 1 {
		t.Fatalf("unknown kind warnings = %d, want 1; log:\n%s", warnings, r.logs.String())
	}
}
