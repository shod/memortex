package scheduler_test

import (
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
)

// eventLog collects the events a scheduler sends. The receiver may also run a
// check at the moment an event arrives (hook), to test the order of effects.
//
// @created-by T025
type eventLog struct {
	mu   sync.Mutex
	list []scheduler.Event
	hook func(scheduler.Event)
}

func (l *eventLog) receive(e scheduler.Event) {
	if l.hook != nil {
		l.hook(e)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, e)
}

func (l *eventLog) all() []scheduler.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]scheduler.Event(nil), l.list...)
}

// names returns the event names in the order of arrival.
func (l *eventLog) names() []string {
	var out []string
	for _, e := range l.all() {
		out = append(out, e.Name)
	}
	return out
}

// find returns the first event with the name, or fails the test.
func (l *eventLog) find(t *testing.T, name string) scheduler.Event {
	t.Helper()
	for _, e := range l.all() {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no %q event; got %v", name, l.names())
	return scheduler.Event{}
}

// newEventsHarness is a runs harness whose scheduler sends events to the log.
// A nil receiver builds a scheduler without the option.
func newEventsHarness(t *testing.T, log *eventLog) *runsHarness {
	t.Helper()
	r := newRunsHarness(t)
	opts := []scheduler.Option{
		scheduler.WithClock(r.clock),
		scheduler.WithLogger(slog.New(slog.NewTextHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))),
		scheduler.WithAfterTick(func() { r.ticked <- struct{}{} }),
	}
	if log != nil {
		opts = append(opts, scheduler.WithEvents(log.receive))
	}
	r.sched = scheduler.New(r.st, r.reg, opts...)
	return r
}

// attrInt reads an integer attribute, whatever the integer type is.
func attrInt(t *testing.T, e scheduler.Event, key string) int64 {
	t.Helper()
	switch v := e.Attrs[key].(type) {
	case int:
		return int64(v)
	case int64:
		return v
	default:
		t.Fatalf("%s attr %q = %#v (%T), want an integer", e.Name, key, e.Attrs[key], e.Attrs[key])
		return 0
	}
}

func attrString(t *testing.T, e scheduler.Event, key string) string {
	t.Helper()
	s, ok := e.Attrs[key].(string)
	if !ok {
		t.Fatalf("%s attr %q = %#v (%T), want a string", e.Name, key, e.Attrs[key], e.Attrs[key])
	}
	return s
}

// TestEventsOrderAndFields: a run sends sync.started, sync.finished and (with
// new segments) segment.queued, in this order, with the run counters.
//
// @created-by T025
// @spec FR-031
func TestEventsOrderAndFields(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, log)
	r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		r.clock.AdvanceMono(1500 * time.Millisecond)
		return scheduler.Result{
			ItemsNew: 3, ItemsUpdated: 2, SegmentsNew: 4, SegmentsSkipped: 1, ParseErrors: 5,
		}, nil
	})
	r.run()
	r.tickAndSettle()

	want := []string{"sync.started", "sync.finished", "segment.queued"}
	got := log.names()
	if len(got) != len(want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events = %v, want %v", got, want)
		}
	}

	started := log.find(t, "sync.started")
	if s := attrString(t, started, "source"); s != "a" {
		t.Fatalf("sync.started source = %q, want %q", s, "a")
	}
	if s := attrString(t, started, "trigger"); s != "timer" {
		t.Fatalf("sync.started trigger = %q, want %q", s, "timer")
	}

	fin := log.find(t, "sync.finished")
	if s := attrString(t, fin, "source"); s != "a" {
		t.Fatalf("sync.finished source = %q, want %q", s, "a")
	}
	if s := attrString(t, fin, "status"); s != "ok" {
		t.Fatalf("sync.finished status = %q, want ok", s)
	}
	for key, want := range map[string]int64{
		"items_new": 3, "items_updated": 2, "segments_new": 4, "segments_skipped": 1,
		"parse_errors": 5, "duration_ms": 1500,
	} {
		if got := attrInt(t, fin, key); got != want {
			t.Fatalf("sync.finished %s = %d, want %d", key, got, want)
		}
	}

	q := log.find(t, "segment.queued")
	if s := attrString(t, q, "source"); s != "a" {
		t.Fatalf("segment.queued source = %q, want %q", s, "a")
	}
	if n := attrInt(t, q, "count"); n != 4 {
		t.Fatalf("segment.queued count = %d, want 4", n)
	}
}

// TestEventsFollowStoreWrites: sync.started arrives after StartSyncRun (the row
// exists, not finished); sync.finished arrives after FinishSyncRun (finished).
//
// @created-by T025
// @spec FR-031
func TestEventsFollowStoreWrites(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, log)
	id := r.addJob("a", okJob)
	checked := map[string]bool{}
	log.hook = func(e scheduler.Event) {
		runs := r.runsOf(id)
		if len(runs) != 1 {
			t.Errorf("%s: sync_runs rows = %d, want 1", e.Name, len(runs))
			return
		}
		finished := runs[0].FinishedAt != nil
		switch e.Name {
		case "sync.started":
			if finished {
				t.Errorf("sync.started arrived after FinishSyncRun")
			}
		case "sync.finished":
			if !finished {
				t.Errorf("sync.finished arrived before FinishSyncRun")
			}
		}
		checked[e.Name] = true
	}
	r.run()
	r.tickAndSettle()

	if !checked["sync.started"] || !checked["sync.finished"] {
		t.Fatalf("events seen = %v, want sync.started and sync.finished", log.names())
	}
}

// TestEventsNoSegmentQueuedWithoutNewSegments: segments_new = 0 sends no
// segment.queued event.
//
// @created-by T025
// @spec FR-031
func TestEventsNoSegmentQueuedWithoutNewSegments(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, log)
	r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{ItemsNew: 2, SegmentsSkipped: 3}, nil
	})
	r.run()
	r.tickAndSettle()

	got := log.names()
	if len(got) != 2 || got[0] != "sync.started" || got[1] != "sync.finished" {
		t.Fatalf("events = %v, want [sync.started sync.finished]", got)
	}
}

// TestEventsStatusPartialAndFailed: the status of sync.finished follows the
// sync_runs status.
//
// @created-by T025
// @spec FR-031
func TestEventsStatusPartialAndFailed(t *testing.T) {
	for _, tc := range []struct {
		name string
		job  jobFunc
		want string
	}{
		{"partial", func(scheduler.Trigger) (scheduler.Result, error) {
			return scheduler.Result{Partial: true}, nil
		}, "partial"},
		{"failed", func(scheduler.Trigger) (scheduler.Result, error) {
			return scheduler.Result{}, &scheduler.JobError{Kind: "test", SafeMsg: "boom"}
		}, "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &eventLog{}
			r := newEventsHarness(t, log)
			r.addJob("a", tc.job)
			r.run()
			r.tickAndSettle()

			fin := log.find(t, "sync.finished")
			if s := attrString(t, fin, "status"); s != tc.want {
				t.Fatalf("status = %q, want %q", s, tc.want)
			}
		})
	}
}

// TestEventsPanickingJobStillFinishes: a panicking job sends sync.finished
// with status failed; the panic value is not in any attribute.
//
// @created-by T025
// @spec FR-031
func TestEventsPanickingJobStillFinishes(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, log)
	r.addJob("bad", func(scheduler.Trigger) (scheduler.Result, error) { panic(planted) })
	r.run()
	r.tickAndSettle()

	fin := log.find(t, "sync.finished")
	if s := attrString(t, fin, "status"); s != "failed" {
		t.Fatalf("status = %q, want failed", s)
	}
	for _, e := range log.all() {
		for k, v := range e.Attrs {
			if s, ok := v.(string); ok && s == planted {
				t.Fatalf("%s attr %q holds the panic value", e.Name, k)
			}
		}
	}
}

// TestEventsManualTriggerValue: a manual run reports trigger "manual".
//
// @created-by T025
// @spec FR-031
func TestEventsManualTriggerValue(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, log)
	id := r.addJob("a", okJob)
	r.run()
	r.tickAndSettle() // the first timer run

	r.sched.TriggerWith(id, scheduler.TriggerWatcher)
	deadline := time.After(waitTimeout)
	for len(log.all()) < 4 {
		select {
		case <-deadline:
			t.Fatalf("events = %v, want a second run", log.names())
		case <-time.After(5 * time.Millisecond):
		}
	}
	if !r.sched.Wait(waitTimeout) {
		t.Fatal("the watcher run did not end")
	}

	var triggers []string
	for _, e := range log.all() {
		if e.Name == "sync.started" {
			triggers = append(triggers, attrString(t, e, "trigger"))
		}
	}
	if len(triggers) != 2 || triggers[0] != "timer" || triggers[1] != "watcher" {
		t.Fatalf("sync.started triggers = %v, want [timer watcher]", triggers)
	}
}

// TestNoEventsOptionNoCalls: a scheduler without WithEvents runs normally; a
// receiver that is not given to it is never called.
//
// @created-by T025
// @spec FR-031
func TestNoEventsOptionNoCalls(t *testing.T) {
	log := &eventLog{}
	r := newEventsHarness(t, nil)
	id := r.addJob("a", func(scheduler.Trigger) (scheduler.Result, error) {
		return scheduler.Result{SegmentsNew: 2}, nil
	})
	r.run()
	r.tickAndSettle()

	if got := len(log.all()); got != 0 {
		t.Fatalf("events = %v, want none", log.names())
	}
	if run := r.onlyRun(id); run.Status != "ok" || run.FinishedAt == nil {
		t.Fatalf("run = %+v, want a finished ok run", run)
	}
}
