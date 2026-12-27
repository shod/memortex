package store

import (
	"errors"
	"testing"
	"time"
)

// feedbackNow is the fixed clock of the AddFeedback tests.
var feedbackNow = time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

// feedbackSeed opens a seeded store with a settable fixed clock and one card.
//
// @created-by T023
func feedbackSeed(t *testing.T) (*cdSeed, Card, *time.Time) {
	t.Helper()
	g := newCDSeed(t)
	now := feedbackNow
	g.s.now = func() time.Time { return now }
	return g, g.card("fb", "summary", g.projectID, 1), &now
}

// feedbackInput builds a valid agent mark for a card.
//
// @created-by T023
func feedbackInput(id int64) FeedbackInput {
	return FeedbackInput{CardID: id, Verdict: "useful", Reason: "ok", Source: "agent", Client: "claude"}
}

// feedbackRows counts card_feedback rows of one card uid.
//
// @created-by T023
func feedbackRows(t *testing.T, s *Store, uid string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(t.Context(),
		`SELECT COUNT(*) FROM card_feedback WHERE card_uid = ?`, uid).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

// feedbackCounts reads the stored counters of one card uid.
//
// @created-by T023
func feedbackCounts(t *testing.T, s *Store, uid string) (useful, wrong int) {
	t.Helper()
	err := s.db.QueryRowContext(t.Context(),
		`SELECT useful, wrong FROM card_feedback_counts WHERE card_uid = ?`, uid).Scan(&useful, &wrong)
	if err != nil {
		t.Fatalf("read counts: %v", err)
	}
	return useful, wrong
}

// TestAddFeedbackInserts checks that a mark adds one row and 1 to the right counter.
//
// @created-by T023
func TestAddFeedbackInserts(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	ctx := t.Context()

	res, err := g.s.AddFeedback(ctx, feedbackInput(c.ID))
	if err != nil {
		t.Fatalf("AddFeedback: %v", err)
	}
	if want := (FeedbackResult{Useful: 1}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	in := feedbackInput(c.ID)
	in.Verdict, in.Client = "wrong", "cli"
	res, err = g.s.AddFeedback(ctx, in)
	if err != nil {
		t.Fatalf("AddFeedback wrong: %v", err)
	}
	if want := (FeedbackResult{Useful: 1, Wrong: 1}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	if n := feedbackRows(t, g.s, c.UID); n != 2 {
		t.Errorf("rows = %d, want 2", n)
	}
	if u, w := feedbackCounts(t, g.s, c.UID); u != 1 || w != 1 {
		t.Errorf("counts = %d/%d, want 1/1", u, w)
	}
	var verdict, reason, source, client, created string
	if err := g.s.db.QueryRowContext(ctx,
		`SELECT verdict, reason, source, client, created_at FROM card_feedback
		 WHERE card_uid = ? ORDER BY id LIMIT 1`, c.UID).Scan(&verdict, &reason, &source, &client, &created); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if verdict != "useful" || reason != "ok" || source != "agent" || client != "claude" ||
		created != feedbackNow.Format(time.RFC3339) {
		t.Errorf("row = %q %q %q %q %q", verdict, reason, source, client, created)
	}
}

// TestAddFeedbackDuplicate checks the 10-minute window (FR-020).
//
// @created-by T023
// @spec FR-020
func TestAddFeedbackDuplicate(t *testing.T) {
	g, c, now := feedbackSeed(t)
	ctx := t.Context()
	if _, err := g.s.AddFeedback(ctx, feedbackInput(c.ID)); err != nil {
		t.Fatalf("first: %v", err)
	}

	*now = feedbackNow.Add(9 * time.Minute)
	res, err := g.s.AddFeedback(ctx, feedbackInput(c.ID))
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if want := (FeedbackResult{Duplicate: true, Useful: 1}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}
	if n := feedbackRows(t, g.s, c.UID); n != 1 {
		t.Errorf("rows = %d, want 1 (a duplicate writes nothing)", n)
	}
	if u, _ := feedbackCounts(t, g.s, c.UID); u != 1 {
		t.Errorf("useful = %d, want 1", u)
	}

	// After the window the same mark counts again.
	*now = feedbackNow.Add(11 * time.Minute)
	res, err = g.s.AddFeedback(ctx, feedbackInput(c.ID))
	if err != nil {
		t.Fatalf("after window: %v", err)
	}
	if want := (FeedbackResult{Useful: 2}); res != want {
		t.Errorf("after window result = %+v, want %+v", res, want)
	}
}

// TestAddFeedbackNotDuplicate checks that another client, verdict or source is a new mark.
//
// @created-by T023
// @spec FR-020
func TestAddFeedbackNotDuplicate(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	ctx := t.Context()
	if _, err := g.s.AddFeedback(ctx, feedbackInput(c.ID)); err != nil {
		t.Fatalf("first: %v", err)
	}
	otherClient := feedbackInput(c.ID)
	otherClient.Client = "cli"
	otherVerdict := feedbackInput(c.ID)
	otherVerdict.Verdict = "wrong"
	otherSource := feedbackInput(c.ID)
	otherSource.Source = "user"
	for name, in := range map[string]FeedbackInput{"client": otherClient, "verdict": otherVerdict, "source": otherSource} {
		res, err := g.s.AddFeedback(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Duplicate {
			t.Errorf("%s: Duplicate = true, want false", name)
		}
	}
	if n := feedbackRows(t, g.s, c.UID); n != 4 {
		t.Errorf("rows = %d, want 4", n)
	}
}

// TestAddFeedbackKeeps20Rows checks that only the newest 20 rows stay and counters keep totals.
//
// @created-by T023
func TestAddFeedbackKeeps20Rows(t *testing.T) {
	g, c, now := feedbackSeed(t)
	ctx := t.Context()
	for i := range 21 {
		*now = feedbackNow.Add(time.Duration(i) * 11 * time.Minute)
		res, err := g.s.AddFeedback(ctx, feedbackInput(c.ID))
		if err != nil {
			t.Fatalf("mark %d: %v", i+1, err)
		}
		if res.Duplicate || res.Useful != i+1 {
			t.Fatalf("mark %d result = %+v", i+1, res)
		}
	}
	if n := feedbackRows(t, g.s, c.UID); n != 20 {
		t.Errorf("rows = %d, want 20", n)
	}
	if u, _ := feedbackCounts(t, g.s, c.UID); u != 21 {
		t.Errorf("useful = %d, want 21", u)
	}
	var oldest string
	if err := g.s.db.QueryRowContext(ctx,
		`SELECT MIN(created_at) FROM card_feedback WHERE card_uid = ?`, c.UID).Scan(&oldest); err != nil {
		t.Fatalf("oldest: %v", err)
	}
	if want := feedbackNow.Add(11 * time.Minute).Format(time.RFC3339); oldest != want {
		t.Errorf("oldest = %s, want %s (the first mark is dropped)", oldest, want)
	}
}

// TestAddFeedbackUnknownCard checks ErrNotFound for a missing card and no writes.
//
// @created-by T023
func TestAddFeedbackUnknownCard(t *testing.T) {
	g, _, _ := feedbackSeed(t)
	_, err := g.s.AddFeedback(t.Context(), feedbackInput(987654321))
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	var n int
	if err := g.s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM card_feedback`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}

// TestAddFeedbackReadOnly checks ErrReadOnly in read-only mode.
//
// @created-by T023
func TestAddFeedbackReadOnly(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	g.s.mode = ReadOnly
	if _, err := g.s.AddFeedback(t.Context(), feedbackInput(c.ID)); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}
