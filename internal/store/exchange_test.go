package store

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Valid ULIDs used as instance folder names.
const (
	exchFolderA = "01JZ8K3M5N7P9Q2R4S6T8V0W1X"
	exchFolderB = "01JZ8K3M5N7P9Q2R4S6T8V0W2Y"
)

// exchangeAllKinds is the full list of allowed exchange warning kinds.
var exchangeAllKinds = []string{
	"placeholder", "partial", "bad_frontmatter", "unknown_format", "conflict_copy",
	"bad_header", "own_instance_folder", "folder_unavailable", "write_failed",
	// Kinds that the brainsync scan also gives (T041 and the phase 3 fix round).
	"bad_tombstone", "unreadable", "too_large",
}

// TestSetExchangeStateRoundTrip checks that all fields of the state row are written and read.
//
// @created-by T049
// @spec FR-017
func TestSetExchangeStateRoundTrip(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	started := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	want := ExchangeState{
		StartedAt: started, FinishedAt: started.Add(3 * time.Second),
		Trigger: "manual", Status: "partial",
		Written: 1, Updated: 2, Removed: 3, TombstonesWritten: 4,
		Imported: 5, ImportUpdated: 6, Deleted: 7, Unchanged: 8, Skipped: 9, Failed: 10,
		Error: "folder not writable",
	}
	if err := s.SetExchangeState(ctx, want); err != nil {
		t.Fatalf("SetExchangeState: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found {
		t.Fatal("Found = false after SetExchangeState")
	}
	g := got.State
	if !g.StartedAt.Equal(want.StartedAt) || !g.FinishedAt.Equal(want.FinishedAt) {
		t.Errorf("times = %v / %v, want %v / %v", g.StartedAt, g.FinishedAt, want.StartedAt, want.FinishedAt)
	}
	g.StartedAt, g.FinishedAt = want.StartedAt, want.FinishedAt
	if g != want {
		t.Errorf("state = %+v, want %+v", g, want)
	}
}

// TestSetExchangeStateKeepsOneRow checks that a second write replaces the single row.
//
// @created-by T049
// @spec FR-017
func TestSetExchangeStateKeepsOneRow(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "start", Status: "ok", Written: 1}); err != nil {
		t.Fatalf("SetExchangeState first: %v", err)
	}
	if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "timer", Status: "failed", Failed: 2, Error: "boom"}); err != nil {
		t.Fatalf("SetExchangeState second: %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exchange_state`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("exchange_state rows = %d, %v; want 1", n, err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if got.State.Trigger != "timer" || got.State.Status != "failed" || got.State.Written != 0 || got.State.Failed != 2 {
		t.Errorf("state = %+v; want the second write only", got.State)
	}
}

// TestSetExchangeStateValidation checks the allowed triggers and statuses.
//
// @created-by T049
// @spec FR-017
func TestSetExchangeStateValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	for _, trigger := range []string{"start", "timer", "card", "manual"} {
		if err := s.SetExchangeState(ctx, ExchangeState{Trigger: trigger, Status: "ok"}); err != nil {
			t.Errorf("trigger %q: %v", trigger, err)
		}
	}
	for _, status := range []string{"ok", "partial", "failed", "skipped"} {
		if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "start", Status: status}); err != nil {
			t.Errorf("status %q: %v", status, err)
		}
	}
	if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "cron", Status: "ok"}); !errors.Is(err, ErrInvalidExchange) {
		t.Errorf("unknown trigger: err = %v, want ErrInvalidExchange", err)
	}
	if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "start", Status: "done"}); !errors.Is(err, ErrInvalidExchange) {
		t.Errorf("unknown status: err = %v, want ErrInvalidExchange", err)
	}
}

// TestExchangeStatusEmpty checks that a store with no exchange reports Found = false.
//
// @created-by T049
// @spec FR-017
func TestExchangeStatusEmpty(t *testing.T) {
	s := openProjectsStore(t)
	got, err := s.ExchangeStatus(t.Context())
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if got.Found || len(got.Warnings) != 0 {
		t.Errorf("status = %+v, want Found = false and no warnings", got)
	}
}

// TestExchangeStatusReadsWarnings checks that the status holds the state with its warnings.
//
// @created-by T049
// @spec FR-017
func TestExchangeStatusReadsWarnings(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	raised := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	if err := s.SetExchangeState(ctx, ExchangeState{Trigger: "start", Status: "partial", Skipped: 1}); err != nil {
		t.Fatalf("SetExchangeState: %v", err)
	}
	ws := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "bad_frontmatter", Message: "a.md: bad frontmatter", RaisedAt: raised},
		{Folder: "", RelPath: "", Kind: "folder_unavailable", Message: "sync folder is not available", RaisedAt: raised},
	}
	if err := s.ReplaceExchangeWarnings(ctx, ws, nil); err != nil {
		t.Fatalf("ReplaceExchangeWarnings: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if !got.Found || got.State.Status != "partial" || len(got.Warnings) != 2 {
		t.Fatalf("status = %+v; want the state and 2 warnings", got)
	}
	for _, w := range got.Warnings {
		if w.ID == 0 || w.RaisedAt.IsZero() || w.Message == "" {
			t.Errorf("incomplete warning: %+v", w)
		}
	}
}

// TestReplaceExchangeWarningsReplacesByFile checks the (folder, rel_path) uniqueness.
//
// @created-by T049
// @spec FR-017
func TestReplaceExchangeWarningsReplacesByFile(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	first := ExchangeWarning{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "first"}
	other := ExchangeWarning{Folder: exchFolderB, RelPath: "cards/a.md", Kind: "placeholder", Message: "other folder"}
	if err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{first, other}, nil); err != nil {
		t.Fatalf("ReplaceExchangeWarnings first: %v", err)
	}
	again := ExchangeWarning{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "bad_frontmatter", Message: "second"}
	if err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{again}, nil); err != nil {
		t.Fatalf("ReplaceExchangeWarnings again: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if len(got.Warnings) != 2 {
		t.Fatalf("warnings = %+v; want 2 (one per file)", got.Warnings)
	}
	for _, w := range got.Warnings {
		if w.Folder == exchFolderA && (w.Kind != "bad_frontmatter" || w.Message != "second") {
			t.Errorf("replaced warning = %+v; want kind bad_frontmatter, message second", w)
		}
		if w.Folder == exchFolderB && w.Message != "other folder" {
			t.Errorf("other folder warning changed: %+v", w)
		}
	}
}

// TestReplaceExchangeWarningsClearsFiles checks that the rows of cleared files are removed.
//
// @created-by T049
// @spec FR-017
func TestReplaceExchangeWarningsClearsFiles(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	ws := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "a"},
		{Folder: exchFolderA, RelPath: "cards/b.md", Kind: "partial", Message: "b"},
		{Folder: exchFolderB, RelPath: "cards/a.md", Kind: "partial", Message: "c"},
	}
	if err := s.ReplaceExchangeWarnings(ctx, ws, nil); err != nil {
		t.Fatalf("ReplaceExchangeWarnings: %v", err)
	}
	cleared := []ExchangeFile{
		{Folder: exchFolderA, RelPath: "cards/a.md"},
		{Folder: exchFolderA, RelPath: "cards/missing.md"}, // no row: not an error
	}
	if err := s.ReplaceExchangeWarnings(ctx, nil, cleared); err != nil {
		t.Fatalf("ReplaceExchangeWarnings clear: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if len(got.Warnings) != 2 {
		t.Fatalf("warnings = %+v; want 2 left", got.Warnings)
	}
	for _, w := range got.Warnings {
		if w.Folder == exchFolderA && w.RelPath == "cards/a.md" {
			t.Errorf("cleared warning still present: %+v", w)
		}
	}
}

// TestReplaceExchangeWarningsClearAndRaiseSameFile checks that a file that is both
// cleared and raised in one call keeps the new warning.
//
// @created-by T049
// @spec FR-017
func TestReplaceExchangeWarningsClearAndRaiseSameFile(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	w := ExchangeWarning{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "old"}
	if err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{w}, nil); err != nil {
		t.Fatalf("ReplaceExchangeWarnings: %v", err)
	}
	w.Message = "new"
	cleared := []ExchangeFile{{Folder: w.Folder, RelPath: w.RelPath}}
	if err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{w}, cleared); err != nil {
		t.Fatalf("ReplaceExchangeWarnings both: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Message != "new" {
		t.Errorf("warnings = %+v; want the new warning kept", got.Warnings)
	}
}

// TestReplaceExchangeWarningsValidation checks the allowed kinds and the message rules.
//
// @created-by T049
// @spec FR-017
func TestReplaceExchangeWarningsValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	for _, kind := range exchangeAllKinds {
		w := ExchangeWarning{Folder: exchFolderA, RelPath: "cards/" + kind + ".md", Kind: kind, Message: "m"}
		if err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{w}, nil); err != nil {
			t.Errorf("kind %q: %v", kind, err)
		}
	}
	bad := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "x.md", Kind: "other", Message: "m"},
		{Folder: exchFolderA, RelPath: "x.md", Kind: "Partial", Message: "m"}, // kinds are case-sensitive
		{Folder: exchFolderA, RelPath: "x.md", Kind: "partial", Message: "  "},
	}
	for _, w := range bad {
		err := s.ReplaceExchangeWarnings(ctx, []ExchangeWarning{w}, nil)
		if !errors.Is(err, ErrInvalidExchange) {
			t.Errorf("warning %+v: err = %v, want ErrInvalidExchange", w, err)
		}
	}
}

// TestReplaceExchangeWarningsRejectsBatchAtomically checks that one bad warning
// leaves the table unchanged.
//
// @created-by T049
// @spec FR-017
func TestReplaceExchangeWarningsRejectsBatchAtomically(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	ws := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "ok"},
		{Folder: exchFolderA, RelPath: "cards/b.md", Kind: "nope", Message: "bad"},
	}
	if err := s.ReplaceExchangeWarnings(ctx, ws, nil); !errors.Is(err, ErrInvalidExchange) {
		t.Fatalf("err = %v, want ErrInvalidExchange", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exchange_warnings`).Scan(&n); err != nil || n != 0 {
		t.Errorf("exchange_warnings rows = %d, %v; want 0", n, err)
	}
}

// TestExchangeWritesRefusedOnReadOnlyStore checks that a ReadOnly store cannot write.
//
// @created-by T049
// @spec FR-017
func TestExchangeWritesRefusedOnReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	if err := ro.SetExchangeState(ctx, ExchangeState{Trigger: "start", Status: "ok"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("SetExchangeState: err = %v, want ErrReadOnly", err)
	}
	w := ExchangeWarning{Folder: exchFolderA, RelPath: "a.md", Kind: "partial", Message: "m"}
	if err := ro.ReplaceExchangeWarnings(ctx, []ExchangeWarning{w}, nil); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ReplaceExchangeWarnings: err = %v, want ErrReadOnly", err)
	}
}
