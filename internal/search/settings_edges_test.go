package search

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

// Edge tests of the search settings, the logger option and a card dated in the future.
//
// @created-by T053

func TestReadSettingsDefaults(t *testing.T) {
	f := newStaleFixture(t)
	got := ReadSettings(t.Context(), f.st)
	if got.TopK <= 0 || got.HalfLifeDays <= 0 {
		t.Errorf("TopK = %d, HalfLifeDays = %v, want both above 0", got.TopK, got.HalfLifeDays)
	}
	if got.FeedbackWrongPct != 30 || got.FeedbackUsefulPct != 120 {
		t.Errorf("feedback = %d/%d, want 30/120", got.FeedbackWrongPct, got.FeedbackUsefulPct)
	}
}

func TestWithLoggerSetsLogger(t *testing.T) {
	f := newStaleFixture(t)
	l := slog.New(slog.NewTextHandler(io.Discard, nil))
	if s := New(f.st, WithLogger(l)); s.log != l {
		t.Error("WithLogger did not set the logger")
	}
}

func TestSearchCardDatedInFutureHasZeroAge(t *testing.T) {
	f := newStaleFixture(t)
	// The cards are dated 24 hours before 2026-11-25 12:00; the clock is two days earlier.
	past := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	s := New(f.st, WithClock(func() time.Time { return past }))
	res, err := s.Search(t.Context(), Query{Text: "stalefixword"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) == 0 {
		t.Fatal("no results")
	}
	for _, r := range res {
		if r.AgeDays != 0 {
			t.Errorf("card %d AgeDays = %v, want 0", r.CardID, r.AgeDays)
		}
	}
}
