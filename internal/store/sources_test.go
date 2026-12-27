package store

import (
	"errors"
	"testing"
	"time"
)

// TestUpsertSourceInsertsAndGets checks that a new source round-trips by name.
//
// @created-by T013
// @spec FR-007
func TestUpsertSourceInsertsAndGets(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "Claude Code (home PC)", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if id <= 0 {
		t.Fatalf("id = %d, want > 0", id)
	}

	got, err := s.GetSourceByName(ctx, "Claude Code (home PC)")
	if err != nil {
		t.Fatalf("GetSourceByName: %v", err)
	}
	if got.ID != id || got.Kind != "claude_code" || got.Namespace != "personal" ||
		got.ConfigJSON != "{}" || !got.Enabled || got.SyncIntervalS != 900 {
		t.Errorf("unexpected source: %+v", got)
	}
	if got.CreatedAt.IsZero() {
		t.Error("CreatedAt is zero")
	}
}

// TestUpsertSourceSameNameUpdates checks that the name is unique and the ID is stable.
//
// @created-by T013
// @spec FR-007
func TestUpsertSourceSameNameUpdates(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	first, err := s.UpsertSource(ctx, Source{Kind: "github", Name: "GitHub alex", Enabled: true})
	if err != nil {
		t.Fatalf("first UpsertSource: %v", err)
	}
	second, err := s.UpsertSource(ctx, Source{
		Kind: "gitlab", Name: "GitHub alex", Namespace: "work",
		ConfigJSON: `{"org":"x"}`, SyncIntervalS: 60,
	})
	if err != nil {
		t.Fatalf("second UpsertSource: %v", err)
	}
	if first != second {
		t.Errorf("ID changed: %d -> %d", first, second)
	}

	got, err := s.GetSourceByName(ctx, "GitHub alex")
	if err != nil {
		t.Fatalf("GetSourceByName: %v", err)
	}
	if got.Kind != "gitlab" || got.Namespace != "work" || got.ConfigJSON != `{"org":"x"}` ||
		got.Enabled || got.SyncIntervalS != 60 {
		t.Errorf("source was not updated: %+v", got)
	}
}

// TestUpsertSourceValidation checks that invalid sources are rejected.
//
// @created-by T013
// @spec FR-007
func TestUpsertSourceValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	for name, src := range map[string]Source{
		"empty name":   {Kind: "github"},
		"unknown kind": {Kind: "fax", Name: "x"},
	} {
		if _, err := s.UpsertSource(ctx, src); !errors.Is(err, ErrInvalidSource) {
			t.Errorf("%s: err = %v, want ErrInvalidSource", name, err)
		}
	}
}

// TestUpsertSourceMarkdownKind checks that the markdown kind is accepted.
//
// @created-by T020
// @spec FR-007
func TestUpsertSourceMarkdownKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}

	got, err := s.GetSourceByName(ctx, "markdown:notes")
	if err != nil {
		t.Fatalf("GetSourceByName: %v", err)
	}

	if got.ID != id || got.Kind != "markdown" {
		t.Errorf("unexpected source: %+v", got)
	}
}

// TestUpsertSourceCaseKind checks that the source kind case is not a core kind: it is refused
// until a module registers it as a derived kind, and accepted after that (T052).
//
// @created-by T005
// @modified-by T052
// @spec FR-020
func TestUpsertSourceCaseKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	if _, err := s.UpsertSource(ctx, Source{Kind: "case", Name: "cases", Enabled: true}); err == nil {
		t.Fatal("UpsertSource case before the registration: err = nil, want an invalid source error")
	}
	registerLegacyCaseKind(s)
	id, err := s.UpsertSource(ctx, Source{Kind: "case", Name: "cases", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	got, err := s.GetSourceByName(ctx, "cases")
	if err != nil {
		t.Fatalf("GetSourceByName: %v", err)
	}
	if got.ID != id || got.Kind != "case" {
		t.Errorf("unexpected source: %+v", got)
	}
}

// TestGetSourceByNameNotFound checks the ErrNotFound result.
//
// @created-by T013
// @spec FR-007
func TestGetSourceByNameNotFound(t *testing.T) {
	s := openProjectsStore(t)
	if _, err := s.GetSourceByName(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// TestUpsertSourceReadOnly checks that a read-only store rejects writes.
//
// @created-by T013
// @spec FR-007
func TestUpsertSourceReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly

	if _, err := s.UpsertSource(t.Context(), Source{Kind: "github", Name: "x"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// seedSyncSource inserts a source for the sync-run and source-file tests.
//
// @created-by T034
func seedSyncSource(t *testing.T, s *Store) int64 {
	t.Helper()
	id, err := s.UpsertSource(t.Context(), Source{Kind: "claude_code", Name: "cc", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return id
}

// TestStartAndFinishSyncRun checks the run lifecycle: running, then a final status with counts.
//
// @created-by T034
// @spec FR-006
func TestStartAndFinishSyncRun(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedSyncSource(t, s)

	runID, err := s.StartSyncRun(ctx, srcID, "manual")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	got, err := s.GetSyncRun(ctx, runID)
	if err != nil {
		t.Fatalf("GetSyncRun: %v", err)
	}
	if got.Status != "running" || got.Trigger != "manual" || got.SourceID != srcID ||
		got.FinishedAt != nil || got.StartedAt.IsZero() {
		t.Errorf("unexpected started run: %+v", got)
	}

	err = s.FinishSyncRun(ctx, SyncRun{
		ID: runID, Status: "partial", ItemsSeen: 10, ItemsNew: 4, ItemsUpdated: 3,
		CardsCreated: 2, CostUSD: 0.25, Error: "one file failed",
	})
	if err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
	got, err = s.GetSyncRun(ctx, runID)
	if err != nil {
		t.Fatalf("GetSyncRun: %v", err)
	}
	if got.Status != "partial" || got.ItemsSeen != 10 || got.ItemsNew != 4 || got.ItemsUpdated != 3 ||
		got.CardsCreated != 2 || got.CostUSD != 0.25 || got.Error != "one file failed" {
		t.Errorf("unexpected finished run: %+v", got)
	}
	if got.FinishedAt == nil || got.FinishedAt.Before(got.StartedAt) {
		t.Errorf("FinishedAt = %v, StartedAt = %v", got.FinishedAt, got.StartedAt)
	}
}

// TestStartSyncRunDefaultsTriggerAndChecksSource checks the default trigger and the source FK.
//
// @created-by T034
// @spec FR-006
func TestStartSyncRunDefaultsTriggerAndChecksSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedSyncSource(t, s)

	runID, err := s.StartSyncRun(ctx, srcID, "")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	got, err := s.GetSyncRun(ctx, runID)
	if err != nil {
		t.Fatalf("GetSyncRun: %v", err)
	}
	if got.Trigger != "timer" {
		t.Errorf("Trigger = %q, want timer", got.Trigger)
	}
	if _, err := s.StartSyncRun(ctx, srcID, "fax"); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("bad trigger: err = %v, want ErrInvalidSource", err)
	}
	if _, err := s.StartSyncRun(ctx, srcID+999, "timer"); err == nil {
		t.Error("unknown source: err = nil, want a foreign key error")
	}
}

// TestFinishSyncRunValidation checks the status check and the missing run.
//
// @created-by T034
// @spec FR-006
func TestFinishSyncRunValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedSyncSource(t, s)
	runID, err := s.StartSyncRun(ctx, srcID, "timer")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}

	for _, status := range []string{"", "running", "weird"} {
		if err := s.FinishSyncRun(ctx, SyncRun{ID: runID, Status: status}); !errors.Is(err, ErrInvalidSource) {
			t.Errorf("status %q: err = %v, want ErrInvalidSource", status, err)
		}
	}
	if err := s.FinishSyncRun(ctx, SyncRun{ID: runID + 999, Status: "ok"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing run: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetSyncRun(ctx, runID+999); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSyncRun missing: err = %v, want ErrNotFound", err)
	}
}

// TestUpsertSourceFileCreatesThenUpdates checks the unique (source_id, path) upsert.
//
// @created-by T034
// @spec FR-006
func TestUpsertSourceFileCreatesThenUpdates(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedSyncSource(t, s)

	mtime := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	first, err := s.UpsertSourceFile(ctx, SourceFile{
		SourceID: srcID, Path: "/x/a.jsonl", SizeBytes: 100, MTime: &mtime, ByteOffset: 90,
		LastLineUUID: "u1",
	})
	if err != nil {
		t.Fatalf("first UpsertSourceFile: %v", err)
	}
	got, err := s.GetSourceFile(ctx, srcID, "/x/a.jsonl")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if got.ID != first || got.SizeBytes != 100 || got.ByteOffset != 90 || got.LastLineUUID != "u1" ||
		got.State != "active" || got.MTime == nil || !got.MTime.Equal(mtime) ||
		got.LastLineAt != nil || got.ItemID != nil {
		t.Errorf("unexpected file: %+v", got)
	}

	lastLine := mtime.Add(time.Minute)
	itemID, err := s.CreateItem(ctx, validItem(srcID, "a"))
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	second, err := s.UpsertSourceFile(ctx, SourceFile{
		SourceID: srcID, Path: "/x/a.jsonl", SizeBytes: 250, MTime: &mtime, ByteOffset: 240,
		LastLineUUID: "u2", LastLineAt: &lastLine, ItemID: &itemID, State: "idle",
	})
	if err != nil {
		t.Fatalf("second UpsertSourceFile: %v", err)
	}
	if second != first {
		t.Errorf("ID changed: %d -> %d", first, second)
	}
	got, err = s.GetSourceFile(ctx, srcID, "/x/a.jsonl")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if got.SizeBytes != 250 || got.ByteOffset != 240 || got.LastLineUUID != "u2" || got.State != "idle" ||
		got.LastLineAt == nil || !got.LastLineAt.Equal(lastLine) || got.ItemID == nil || *got.ItemID != itemID {
		t.Errorf("file was not updated: %+v", got)
	}
}

// TestSourceFileErrors checks the missing row, the source FK, and invalid input.
//
// @created-by T034
// @spec FR-006
func TestSourceFileErrors(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedSyncSource(t, s)

	if _, err := s.GetSourceFile(ctx, srcID, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("GetSourceFile missing: err = %v, want ErrNotFound", err)
	}
	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID + 999, Path: "p"}); err == nil {
		t.Error("unknown source: err = nil, want a foreign key error")
	}
	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("empty path: err = %v, want ErrInvalidSource", err)
	}
	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID, Path: "p", State: "weird"}); !errors.Is(err, ErrInvalidSource) {
		t.Errorf("bad state: err = %v, want ErrInvalidSource", err)
	}
}

// TestSyncAndFileWritesReadOnly checks that a read-only store rejects the new writes.
//
// @created-by T034
// @spec FR-006
func TestSyncAndFileWritesReadOnly(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	s.mode = ReadOnly

	if _, err := s.StartSyncRun(ctx, 1, "timer"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("StartSyncRun: err = %v, want ErrReadOnly", err)
	}
	if err := s.FinishSyncRun(ctx, SyncRun{ID: 1, Status: "ok"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("FinishSyncRun: err = %v, want ErrReadOnly", err)
	}
	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: 1, Path: "p"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("UpsertSourceFile: err = %v, want ErrReadOnly", err)
	}
}

// TestSourceCursorRoundTrip checks that the cursor is empty at first and that
// UpsertSource does not change a stored cursor.
//
// @created-by T029
// @spec FR-008
func TestSourceCursorRoundTrip(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	id, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "cursor-src", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	got, err := s.SourceCursor(ctx, id)
	if err != nil || got != "" {
		t.Fatalf("SourceCursor = %q, %v, want empty", got, err)
	}
	if err := s.SetSourceCursor(ctx, id, `{"norm_version":1}`); err != nil {
		t.Fatalf("SetSourceCursor: %v", err)
	}
	if _, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "cursor-src", Enabled: true}); err != nil {
		t.Fatalf("UpsertSource again: %v", err)
	}
	if got, err = s.SourceCursor(ctx, id); err != nil || got != `{"norm_version":1}` {
		t.Errorf("SourceCursor = %q, %v, want the stored value", got, err)
	}
}

// TestSourceCursorUnknownSource checks ErrNotFound for a missing source.
//
// @created-by T029
// @spec FR-008
func TestSourceCursorUnknownSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if _, err := s.SourceCursor(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("SourceCursor error = %v, want ErrNotFound", err)
	}
	if err := s.SetSourceCursor(ctx, 999, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetSourceCursor error = %v, want ErrNotFound", err)
	}
}
