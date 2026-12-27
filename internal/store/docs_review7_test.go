package store

import (
	"testing"
	"time"
)

// finishCountedRun records one finished sync run of a source with the trigger and counters.
func finishCountedRun(t *testing.T, s *Store, srcID int64, trigger string, skipped, errs int) {
	t.Helper()

	ctx := t.Context()

	id, err := s.StartSyncRun(ctx, srcID, trigger)
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}

	finished := collectorBase.Add(time.Hour)
	if err := s.FinishSyncRun(ctx, SyncRun{
		ID: id, Status: "ok", FinishedAt: &finished, SegmentsSkipped: skipped, ParseErrors: errs,
	}); err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
}

// TestDocCountersIgnoreWatcherRuns checks that the skipped and error counters come from the
// last full run: a watcher run after it does not reset them (data-model.md).
//
// @created-by phase-7-review
// @spec FR-029
func TestDocCountersIgnoreWatcherRuns(t *testing.T) {
	s := openProjectsStore(t)
	src, _ := moveSource(t.Context(), t, s, "a")
	other, _ := moveSource(t.Context(), t, s, "b")

	finishCountedRun(t, s, src, "timer", 1, 1)
	finishCountedRun(t, s, src, "watcher", 0, 0)
	finishCountedRun(t, s, other, "timer", 7, 8)

	c, err := s.DocCounters(t.Context(), src)
	if err != nil {
		t.Fatalf("DocCounters: %v", err)
	}

	if c.Skipped != 1 || c.Errors != 1 {
		t.Errorf("skipped/errors = %d/%d after a watcher run, want 1/1", c.Skipped, c.Errors)
	}

	// A newer manual run is a full run and wins.
	finishCountedRun(t, s, src, "manual", 2, 3)

	c, err = s.DocCounters(t.Context(), src)
	if err != nil {
		t.Fatalf("DocCounters: %v", err)
	}

	if c.Skipped != 2 || c.Errors != 3 {
		t.Errorf("skipped/errors = %d/%d after a manual run, want 2/3", c.Skipped, c.Errors)
	}
}

// TestDisableMarkdownSourceClearsWarnings checks that the warnings of the removed source go
// away and the warnings of another source stay.
//
// @created-by phase-7-review
// @spec FR-021
func TestDisableMarkdownSourceClearsWarnings(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	other, _ := moveSource(ctx, t, s, "b")

	for _, w := range []SourceWarning{
		{SourceID: src, Kind: "root_missing", Message: "gone"},
		{SourceID: src, Kind: "md_not_text", Message: "bin.md: not a text file"},
		{SourceID: other, Kind: "md_not_text", Message: "x.md: not a text file"},
	} {
		if err := s.RaiseWarning(ctx, w); err != nil {
			t.Fatalf("RaiseWarning: %v", err)
		}
	}

	if err := s.DisableMarkdownSource(ctx, src, collectorBase.Add(time.Hour)); err != nil {
		t.Fatalf("DisableMarkdownSource: %v", err)
	}

	if n := countRows(t, s, `SELECT COUNT(*) FROM source_warnings WHERE source_id = ?`, src); n != 0 {
		t.Errorf("warnings of the removed source = %d, want 0", n)
	}

	if n := countRows(t, s, `SELECT COUNT(*) FROM source_warnings WHERE source_id = ?`, other); n != 1 {
		t.Errorf("warnings of the other source = %d, want 1", n)
	}
}
