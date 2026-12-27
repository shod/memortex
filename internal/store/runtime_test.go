package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// openRuntimeStore opens a ReadWrite store on a temp file and returns it with its path.
//
// @created-by T012
func openRuntimeStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := Open(t.Context(), path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

// openRuntimeReadOnly opens a second, ReadOnly store on the same file.
//
// @created-by T012
func openRuntimeReadOnly(t *testing.T, path string) *Store {
	t.Helper()
	ro, err := Open(t.Context(), path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	return ro
}

// seedRuntimeSegment creates an item with one segment in the given state.
//
// @created-by T012
func seedRuntimeSegment(t *testing.T, s *Store, sourceID int64, external string, g Segment) int64 {
	t.Helper()
	ctx := t.Context()
	itemID, err := s.CreateItem(ctx, validItem(sourceID, external))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	seg := validSegment(itemID, 0)
	seg.Status = g.Status
	seg.Attempts = g.Attempts
	seg.NextAttemptAt = g.NextAttemptAt
	seg.LastError = g.LastError
	id, err := s.CreateSegment(ctx, seg)
	if err != nil {
		t.Fatalf("CreateSegment: %v", err)
	}
	return id
}

// runtimeSource creates an enabled source and returns its ID.
//
// @created-by T012
func runtimeSource(t *testing.T, s *Store, name string) int64 {
	t.Helper()
	id, err := s.UpsertSource(t.Context(), Source{Kind: "manual", Name: name, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return id
}

// finishRun starts and finishes a sync run at the given time with the given status.
//
// @created-by T012
func finishRun(t *testing.T, s *Store, sourceID int64, status string, at time.Time) {
	t.Helper()
	ctx := t.Context()
	id, err := s.StartSyncRun(ctx, sourceID, "timer")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	if err := s.FinishSyncRun(ctx, SyncRun{ID: id, Status: status, FinishedAt: &at}); err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
}

// TestLastSyncRuns checks that LastSyncRuns picks the same run as LastSyncs and
// returns its start time, counters and error text.
//
// @created-by T041
// @spec FR-016
func TestLastSyncRuns(t *testing.T) {
	ctx := t.Context()
	s, path := openRuntimeStore(t)
	a := runtimeSource(t, s, "a")
	b := runtimeSource(t, s, "b")

	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	finishRun(t, s, a, "ok", t1)
	id, err := s.StartSyncRun(ctx, a, "manual")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	err = s.FinishSyncRun(ctx, SyncRun{
		ID: id, Status: "failed", FinishedAt: &t2, ItemsNew: 2, SegmentsNew: 5,
		CardsCreated: 1, ParseErrors: 3, Error: "boom",
	})
	if err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
	if _, err := s.StartSyncRun(ctx, b, "timer"); err != nil { // still running: no entry
		t.Fatalf("StartSyncRun b: %v", err)
	}

	for name, st := range map[string]*Store{"rw": s, "ro": openRuntimeReadOnly(t, path)} {
		got, err := st.LastSyncRuns(ctx)
		if err != nil {
			t.Fatalf("%s LastSyncRuns: %v", name, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s len = %d, want 1: %+v", name, len(got), got)
		}
		r := got[a]
		if r.ID != id || r.Status != "failed" || r.Error != "boom" || r.ItemsNew != 2 ||
			r.SegmentsNew != 5 || r.CardsCreated != 1 || r.ParseErrors != 3 {
			t.Errorf("%s run = %+v, want the failed run %d with its counters", name, r, id)
		}
		if r.FinishedAt == nil || !r.FinishedAt.Equal(t2) || r.StartedAt.IsZero() {
			t.Errorf("%s times = started %v finished %v, want finished %v", name, r.StartedAt, r.FinishedAt, t2)
		}
	}
}

// TestRequeueProcessing checks that only processing segments become pending and
// that attempts, next_attempt_at and last_error are kept.
//
// @created-by T012
// @spec FR-004
func TestRequeueProcessing(t *testing.T) {
	ctx := t.Context()
	s, _ := openRuntimeStore(t)
	src := runtimeSource(t, s, "requeue")
	next := time.Date(2026, 3, 1, 13, 0, 0, 0, time.UTC)

	proc1 := seedRuntimeSegment(t, s, src, "a", Segment{
		Status: "processing", Attempts: 2, NextAttemptAt: &next, LastError: "timeout",
	})
	proc2 := seedRuntimeSegment(t, s, src, "b", Segment{Status: "processing", Attempts: 1})
	pending := seedRuntimeSegment(t, s, src, "c", Segment{Status: "pending"})
	carded := seedRuntimeSegment(t, s, src, "d", Segment{Status: "carded"})
	failed := seedRuntimeSegment(t, s, src, "e", Segment{Status: "failed", Attempts: 5, LastError: "bad"})

	n, err := s.RequeueProcessing(ctx)
	if err != nil {
		t.Fatalf("RequeueProcessing: %v", err)
	}
	if n != 2 {
		t.Errorf("count = %d, want 2", n)
	}

	want := map[int64]string{
		proc1: "pending", proc2: "pending", pending: "pending", carded: "carded", failed: "failed",
	}
	for id, status := range want {
		g, err := s.GetSegment(ctx, id)
		if err != nil {
			t.Fatalf("GetSegment %d: %v", id, err)
		}
		if g.Status != status {
			t.Errorf("segment %d status = %q, want %q", id, g.Status, status)
		}
	}

	g, err := s.GetSegment(ctx, proc1)
	if err != nil {
		t.Fatalf("GetSegment: %v", err)
	}
	if g.Attempts != 2 || g.LastError != "timeout" ||
		g.NextAttemptAt == nil || !g.NextAttemptAt.Equal(next) {
		t.Errorf("fields not kept: %+v", g)
	}

	n, err = s.RequeueProcessing(ctx)
	if err != nil || n != 0 {
		t.Errorf("second RequeueProcessing = %d, %v; want 0, nil", n, err)
	}
}

// TestRequeueProcessingReadOnly checks that a ReadOnly store refuses the update.
//
// @created-by T012
// @spec FR-004
func TestRequeueProcessingReadOnly(t *testing.T) {
	_, path := openRuntimeStore(t)
	ro := openRuntimeReadOnly(t, path)

	if _, err := ro.RequeueProcessing(t.Context()); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// TestStatus checks the counters and that the read-only store reports the same.
//
// @created-by T012
// @spec FR-004
func TestStatus(t *testing.T) {
	ctx := t.Context()
	s, path := openRuntimeStore(t)

	empty, err := s.Status(ctx)
	if err != nil {
		t.Fatalf("Status (empty): %v", err)
	}
	if empty.QueuePending != 0 || empty.QueueFailed != 0 || empty.CardsTotal != 0 || empty.LastSyncAt != nil {
		t.Errorf("empty status = %+v", empty)
	}

	src := runtimeSource(t, s, "status")
	seedRuntimeSegment(t, s, src, "a", Segment{Status: "pending"})
	seedRuntimeSegment(t, s, src, "b", Segment{Status: "pending"})
	seedRuntimeSegment(t, s, src, "c", Segment{Status: "failed", Attempts: 3})
	seedRuntimeSegment(t, s, src, "d", Segment{Status: "processing"})

	older := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	finishRun(t, s, src, "ok", older)
	finishRun(t, s, src, "partial", newer)
	// A failed run does not count for last_sync_at in v_status.
	finishRun(t, s, src, "failed", newer.Add(time.Hour))

	for name, st := range map[string]*Store{"rw": s, "ro": openRuntimeReadOnly(t, path)} {
		got, err := st.Status(ctx)
		if err != nil {
			t.Fatalf("%s Status: %v", name, err)
		}
		if got.QueuePending != 2 || got.QueueFailed != 1 || got.CardsTotal != 0 {
			t.Errorf("%s counts = %+v", name, got)
		}
		if got.LastSyncAt == nil || !got.LastSyncAt.Equal(newer) {
			t.Errorf("%s LastSyncAt = %v, want %v", name, got.LastSyncAt, newer)
		}
	}
}

// TestListSources checks that all sources come back with enabled and the interval.
//
// @created-by T012
// @spec FR-016
func TestListSources(t *testing.T) {
	ctx := t.Context()
	s, path := openRuntimeStore(t)

	if _, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "on", Enabled: true, SyncIntervalS: 60}); err != nil {
		t.Fatalf("UpsertSource on: %v", err)
	}
	if _, err := s.UpsertSource(ctx, Source{Kind: "github", Name: "off"}); err != nil {
		t.Fatalf("UpsertSource off: %v", err)
	}

	for name, st := range map[string]*Store{"rw": s, "ro": openRuntimeReadOnly(t, path)} {
		got, err := st.ListSources(ctx)
		if err != nil {
			t.Fatalf("%s ListSources: %v", name, err)
		}
		if len(got) != 2 {
			t.Fatalf("%s len = %d, want 2: %+v", name, len(got), got)
		}
		byName := map[string]Source{}
		for _, src := range got {
			byName[src.Name] = src
		}
		if on := byName["on"]; !on.Enabled || on.SyncIntervalS != 60 || on.ID == 0 {
			t.Errorf("%s source on = %+v", name, on)
		}
		if off := byName["off"]; off.Enabled || off.SyncIntervalS != 900 || off.Kind != "github" {
			t.Errorf("%s source off = %+v", name, off)
		}
	}
}

// TestLastSyncs checks the last finished run per source, any final status, and that
// running runs and sources without finished runs have no entry.
//
// @created-by T012
// @spec FR-016
func TestLastSyncs(t *testing.T) {
	ctx := t.Context()
	s, path := openRuntimeStore(t)
	a := runtimeSource(t, s, "a")
	b := runtimeSource(t, s, "b")
	c := runtimeSource(t, s, "c")
	d := runtimeSource(t, s, "d") // no runs at all

	t1 := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	finishRun(t, s, a, "ok", t1)
	finishRun(t, s, a, "failed", t2) // the last finished run is failed
	finishRun(t, s, b, "partial", t1)
	if _, err := s.StartSyncRun(ctx, b, "manual"); err != nil { // still running: ignored
		t.Fatalf("StartSyncRun b: %v", err)
	}
	if _, err := s.StartSyncRun(ctx, c, "timer"); err != nil { // only a running run
		t.Fatalf("StartSyncRun c: %v", err)
	}

	for name, st := range map[string]*Store{"rw": s, "ro": openRuntimeReadOnly(t, path)} {
		got, err := st.LastSyncs(ctx)
		if err != nil {
			t.Fatalf("%s LastSyncs: %v", name, err)
		}
		if len(got) != 2 {
			t.Errorf("%s len = %d, want 2: %+v", name, len(got), got)
		}
		if g := got[a]; g.Status != "failed" || !g.FinishedAt.Equal(t2) {
			t.Errorf("%s source a = %+v, want failed at %v", name, g, t2)
		}
		if g := got[b]; g.Status != "partial" || !g.FinishedAt.Equal(t1) {
			t.Errorf("%s source b = %+v, want partial at %v", name, g, t1)
		}
		if _, ok := got[c]; ok {
			t.Errorf("%s source c has an entry, want none", name)
		}
		if _, ok := got[d]; ok {
			t.Errorf("%s source d has an entry, want none", name)
		}
	}
}
