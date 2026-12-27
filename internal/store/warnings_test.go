package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// TestRaiseWarningUpsertsByKind checks the (source_id, kind) uniqueness.
//
// @created-by T003
// @spec FR-023
func TestRaiseWarningUpsertsByKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "retention", Message: "first"}); err != nil {
		t.Fatalf("RaiseWarning: %v", err)
	}
	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "retention", Message: "second"}); err != nil {
		t.Fatalf("RaiseWarning again: %v", err)
	}
	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format", Message: "bad lines"}); err != nil {
		t.Fatalf("RaiseWarning format: %v", err)
	}
	got, err := s.ListWarnings(ctx)
	if err != nil || len(got) != 2 {
		t.Fatalf("ListWarnings = %+v, %v; want 2", got, err)
	}
	for _, w := range got {
		if w.Kind == "retention" && w.Message != "second" {
			t.Errorf("retention message = %q, want second", w.Message)
		}
		if w.SourceID != srcID || w.RaisedAt.IsZero() || w.ID == 0 {
			t.Errorf("unexpected warning: %+v", w)
		}
	}
}

// TestRaiseWarningValidation checks the allowed kinds and the empty message.
//
// @created-by T003
// @spec FR-023
func TestRaiseWarningValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	for _, kind := range []string{"format", "retention", "root_missing", "watch_failed", "profile_missing", "profile_invalid"} {
		if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: kind, Message: "m"}); err != nil {
			t.Errorf("kind %q: %v", kind, err)
		}
	}
	err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "other", Message: "m"})
	if !errors.Is(err, ErrInvalidWarning) {
		t.Errorf("unknown kind: err = %v, want ErrInvalidWarning", err)
	}
	err = s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format"})
	if !errors.Is(err, ErrInvalidWarning) {
		t.Errorf("empty message: err = %v, want ErrInvalidWarning", err)
	}
}

// TestClearWarningDeletes checks that ClearWarning removes one warning and ignores a missing one.
//
// @created-by T003
// @spec FR-023
func TestClearWarningDeletes(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	_ = s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "retention", Message: "m"})
	_ = s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format", Message: "m"})
	if err := s.ClearWarning(ctx, srcID, "retention"); err != nil {
		t.Fatalf("ClearWarning: %v", err)
	}
	if err := s.ClearWarning(ctx, srcID, "retention"); err != nil {
		t.Errorf("ClearWarning of a missing warning: %v", err)
	}
	got, err := s.ListWarnings(ctx)
	if err != nil || len(got) != 1 || got[0].Kind != "format" {
		t.Errorf("ListWarnings = %+v, %v; want only format", got, err)
	}
}

// TestListWarningsOnReadOnlyStore checks that a read-only store lists warnings
// and refuses to change them.
//
// @created-by T003
// @spec FR-023
func TestListWarningsOnReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	srcID := seedCollectorSource(t, rw)
	if err := rw.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "root_missing", Message: "m"}); err != nil {
		t.Fatalf("RaiseWarning: %v", err)
	}

	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	got, err := ro.ListWarnings(ctx)
	if err != nil || len(got) != 1 {
		t.Fatalf("ListWarnings = %+v, %v; want 1", got, err)
	}
	if err := ro.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format", Message: "m"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("RaiseWarning on read-only: err = %v, want ErrReadOnly", err)
	}
	if err := ro.ClearWarning(ctx, srcID, "root_missing"); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ClearWarning on read-only: err = %v, want ErrReadOnly", err)
	}
}

// TestWarningsCascadeWithSource checks that deleting a source deletes its warnings.
//
// @created-by T003
// @spec FR-023
func TestWarningsCascadeWithSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)
	_ = s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format", Message: "m"})
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sources WHERE id = ?`, srcID); err != nil {
		t.Fatalf("delete source: %v", err)
	}
	if got, err := s.ListWarnings(ctx); err != nil || len(got) != 0 {
		t.Errorf("ListWarnings = %+v, %v; want none", got, err)
	}
}

// TestBackfillProgressFollowsRegisteredFiles checks that files registered without
// an mtime count as not processed, and that setting the mtime completes them.
//
// @created-by T026
// @spec FR-026
func TestBackfillProgressFollowsRegisteredFiles(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	paths := []string{"/a.jsonl", "/b.jsonl"}
	for _, p := range paths {
		if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID, Path: p}); err != nil {
			t.Fatalf("register %s: %v", p, err)
		}
	}
	got, err := s.BackfillProgress(ctx)
	if err != nil {
		t.Fatalf("BackfillProgress: %v", err)
	}
	if p := got[srcID]; p.Total != 2 || p.Processed != 0 {
		t.Errorf("after registration: %+v, want Total 2 Processed 0", p)
	}

	mt := collectorBase
	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID, Path: paths[0], MTime: &mt}); err != nil {
		t.Fatal(err)
	}
	got, err = s.BackfillProgress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p := got[srcID]; p.Total != 2 || p.Processed != 1 {
		t.Errorf("after one file: %+v, want Total 2 Processed 1", p)
	}

	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID, Path: paths[1], MTime: &mt}); err != nil {
		t.Fatal(err)
	}
	got, err = s.BackfillProgress(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p := got[srcID]; p.Total != 2 || p.Processed != 2 {
		t.Errorf("after both files: %+v, want Total 2 Processed 2", p)
	}
}

// openWarningHookStore opens a ReadWrite store with the given warning hook.
func openWarningHookStore(t *testing.T, h func(SourceWarning)) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, WithWarningHook(h))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// TestWarningHookCalledForNewAndChangedWarning checks the hook runs for a new
// warning and for a changed message, after the warning is stored.
//
// @created-by T026
// @spec FR-031
func TestWarningHookCalledForNewAndChangedWarning(t *testing.T) {
	ctx := t.Context()
	var (
		s      *Store
		got    []SourceWarning
		stored []string // message read from the store inside each hook call
	)
	s = openWarningHookStore(t, func(w SourceWarning) {
		got = append(got, w)
		// The hook runs after the commit: the single write connection is free,
		// so a read on the same store must not block and must see the warning.
		rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		list, err := s.ListWarnings(rctx)
		if err != nil || len(list) != 1 {
			stored = append(stored, fmt.Sprintf("ListWarnings = %+v, %v", list, err))
			return
		}
		stored = append(stored, list[0].Message)
	})
	srcID := seedCollectorSource(t, s)

	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "retention", Message: "first"}); err != nil {
		t.Fatalf("RaiseWarning new: %v", err)
	}
	if len(got) != 1 || got[0].SourceID != srcID || got[0].Kind != "retention" || got[0].Message != "first" {
		t.Fatalf("hook calls after new warning = %+v, want one for retention/first", got)
	}
	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "retention", Message: "second"}); err != nil {
		t.Fatalf("RaiseWarning changed: %v", err)
	}
	if len(got) != 2 || got[1].Message != "second" {
		t.Fatalf("hook calls after changed message = %+v, want a second call with message second", got)
	}
	if want := []string{"first", "second"}; len(stored) != 2 || stored[0] != want[0] || stored[1] != want[1] {
		t.Errorf("messages visible inside the hook = %v, want %v", stored, want)
	}
}

// TestWarningHookGetsSourceName checks that the hook value carries the source
// name read by RaiseWarning, also when the caller sets a wrong name, so the hook
// needs no store read.
//
// @created-by T033
// @spec FR-031
func TestWarningHookGetsSourceName(t *testing.T) {
	ctx := t.Context()
	var got []SourceWarning
	s := openWarningHookStore(t, func(w SourceWarning) { got = append(got, w) })
	srcID := seedCollectorSource(t, s)

	err := s.RaiseWarning(ctx, SourceWarning{SourceID: srcID, Kind: "format", Message: "bad lines", SourceName: "wrong"})
	if err != nil {
		t.Fatalf("RaiseWarning: %v", err)
	}
	if len(got) != 1 || got[0].SourceName != "cc" {
		t.Fatalf("hook calls = %+v, want one with SourceName cc", got)
	}
}

// TestWarningHookNotCalledForSameMessage checks that repeating an unchanged
// warning does not call the hook again.
//
// @created-by T026
// @spec FR-031
func TestWarningHookNotCalledForSameMessage(t *testing.T) {
	ctx := t.Context()
	var calls int
	s := openWarningHookStore(t, func(SourceWarning) { calls++ })
	srcID := seedCollectorSource(t, s)

	w := SourceWarning{SourceID: srcID, Kind: "format", Message: "bad lines"}
	for i := range 3 {
		if err := s.RaiseWarning(ctx, w); err != nil {
			t.Fatalf("RaiseWarning #%d: %v", i, err)
		}
	}
	if calls != 1 {
		t.Errorf("hook calls = %d, want 1 (only the first raise)", calls)
	}
}

// TestWarningHookNotCalledWhenInsertFails checks that a failed insert (unknown
// source, foreign key violation) and invalid input do not call the hook.
//
// @created-by T026
// @spec FR-031
func TestWarningHookNotCalledWhenInsertFails(t *testing.T) {
	ctx := t.Context()
	var calls int
	s := openWarningHookStore(t, func(SourceWarning) { calls++ })

	err := s.RaiseWarning(ctx, SourceWarning{SourceID: 9999, Kind: "format", Message: "m"})
	if err == nil {
		t.Fatal("RaiseWarning with unknown source: err = nil, want an error")
	}
	if err := s.RaiseWarning(ctx, SourceWarning{SourceID: 9999, Kind: "other", Message: "m"}); !errors.Is(err, ErrInvalidWarning) {
		t.Errorf("unknown kind: err = %v, want ErrInvalidWarning", err)
	}
	if calls != 0 {
		t.Errorf("hook calls = %d, want 0 after failed raises", calls)
	}
}
