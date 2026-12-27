package store

import (
	"errors"
	"testing"
	"time"
)

// TestSetExchangeWarningsReplacesAll checks that the new set replaces every old row.
//
// @created-by T058
// @spec FR-017, FR-021
func TestSetExchangeWarningsReplacesAll(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	old := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "a"},
		{Folder: exchFolderB, RelPath: "", Kind: "bad_header", Message: "b"},
		{Folder: "", RelPath: "", Kind: "folder_unavailable", Message: "c"},
	}
	if err := s.SetExchangeWarnings(ctx, old); err != nil {
		t.Fatalf("SetExchangeWarnings old: %v", err)
	}
	fresh := []ExchangeWarning{{Folder: exchFolderA, RelPath: "cards/z.md", Kind: "conflict_copy", Message: "z"}}
	if err := s.SetExchangeWarnings(ctx, fresh); err != nil {
		t.Fatalf("SetExchangeWarnings fresh: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].RelPath != "cards/z.md" || got.WarningsTotal != 1 {
		t.Fatalf("warnings = %+v, total = %d; want only cards/z.md", got.Warnings, got.WarningsTotal)
	}
	if err := s.SetExchangeWarnings(ctx, nil); err != nil {
		t.Fatalf("SetExchangeWarnings nil: %v", err)
	}
	if got, err = s.ExchangeStatus(ctx); err != nil || len(got.Warnings) != 0 || got.WarningsTotal != 0 {
		t.Fatalf("after an empty set: %+v, err = %v; want none", got, err)
	}
}

// TestSetExchangeWarningsValidation checks that one invalid warning keeps the old
// rows.
//
// @created-by T058
// @spec FR-017
func TestSetExchangeWarningsValidation(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	keep := ExchangeWarning{Folder: exchFolderA, RelPath: "cards/a.md", Kind: "partial", Message: "a"}
	if err := s.SetExchangeWarnings(ctx, []ExchangeWarning{keep}); err != nil {
		t.Fatalf("SetExchangeWarnings: %v", err)
	}
	bad := []ExchangeWarning{
		{Folder: exchFolderA, RelPath: "cards/b.md", Kind: "partial", Message: "b"},
		{Folder: exchFolderA, RelPath: "cards/c.md", Kind: "no_such_kind", Message: "c"},
	}
	if err := s.SetExchangeWarnings(ctx, bad); !errors.Is(err, ErrInvalidExchange) {
		t.Fatalf("bad kind: err = %v, want ErrInvalidExchange", err)
	}
	empty := []ExchangeWarning{{Folder: exchFolderA, RelPath: "cards/d.md", Kind: "partial", Message: "  "}}
	if err := s.SetExchangeWarnings(ctx, empty); !errors.Is(err, ErrInvalidExchange) {
		t.Fatalf("empty message: err = %v, want ErrInvalidExchange", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil || len(got.Warnings) != 1 || got.Warnings[0].RelPath != "cards/a.md" {
		t.Fatalf("after rejected batches: %+v, err = %v; want the old row", got.Warnings, err)
	}
}

// TestExchangeStatusLimitsWarnings checks that ExchangeStatus returns the newest
// MaxExchangeStatusWarnings rows and the total count.
//
// @created-by T058
// @spec FR-021
func TestExchangeStatusLimitsWarnings(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	base := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	const total = MaxExchangeStatusWarnings + 7
	ws := make([]ExchangeWarning, 0, total)
	for i := range total {
		ws = append(ws, ExchangeWarning{
			Folder: exchFolderA, RelPath: "cards/" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".md",
			Kind: "partial", Message: "partial", RaisedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	if err := s.SetExchangeWarnings(ctx, ws); err != nil {
		t.Fatalf("SetExchangeWarnings: %v", err)
	}
	got, err := s.ExchangeStatus(ctx)
	if err != nil {
		t.Fatalf("ExchangeStatus: %v", err)
	}
	if len(got.Warnings) != MaxExchangeStatusWarnings || got.WarningsTotal != total {
		t.Fatalf("got %d warnings, total %d; want %d and %d", len(got.Warnings), got.WarningsTotal, MaxExchangeStatusWarnings, total)
	}
	if !got.Warnings[0].RaisedAt.Equal(base.Add((total - 1) * time.Minute)) {
		t.Errorf("first warning raised at %v, want the newest", got.Warnings[0].RaisedAt)
	}
	for i := 1; i < len(got.Warnings); i++ {
		if got.Warnings[i].RaisedAt.After(got.Warnings[i-1].RaisedAt) {
			t.Fatalf("warnings are not newest first at %d", i)
		}
	}
}
