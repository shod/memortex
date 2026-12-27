package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"
)

// usageRow reads one card_usage row. ok is false when the card has no row.
//
// @created-by T039
func usageRow(t *testing.T, s *Store, uid string) (returns, opens int, lastUsed string, ok bool) {
	t.Helper()
	err := s.db.QueryRowContext(t.Context(),
		`SELECT returns, opens, last_used_at FROM card_usage WHERE card_uid = ?`, uid).
		Scan(&returns, &opens, &lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, "", false
	}
	if err != nil {
		t.Fatalf("read usage: %v", err)
	}
	return returns, opens, lastUsed, true
}

// TestAddUsageUpserts checks that returned ids add to returns, opened ids add to opens and
// the row keeps the card uid and the time of the last call.
//
// @created-by T039
// @spec FR-025
func TestAddUsageUpserts(t *testing.T) {
	g, a, now := feedbackSeed(t)
	b := g.card("fb2", "summary", g.projectID, 2)

	if err := g.s.AddUsage(t.Context(), []int64{a.ID, b.ID}, nil); err != nil {
		t.Fatalf("AddUsage 1: %v", err)
	}
	*now = now.Add(time.Hour)
	if err := g.s.AddUsage(t.Context(), []int64{a.ID}, []int64{a.ID}); err != nil {
		t.Fatalf("AddUsage 2: %v", err)
	}

	ret, opn, last, ok := usageRow(t, g.s, a.UID)
	if !ok || ret != 2 || opn != 1 {
		t.Errorf("card a: returns/opens/ok = %d/%d/%v, want 2/1/true", ret, opn, ok)
	}
	if want := now.UTC().Format(time.RFC3339); last != want {
		t.Errorf("card a last_used_at = %q, want %q", last, want)
	}
	ret, opn, last, ok = usageRow(t, g.s, b.UID)
	if !ok || ret != 1 || opn != 0 {
		t.Errorf("card b: returns/opens/ok = %d/%d/%v, want 1/0/true", ret, opn, ok)
	}
	if want := feedbackNow.UTC().Format(time.RFC3339); last != want {
		t.Errorf("card b last_used_at = %q, want %q (not touched by the second call)", last, want)
	}
}

// TestAddUsageOpenedOnly checks that an opened id makes a row with returns 0.
//
// @created-by T039
func TestAddUsageOpenedOnly(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	if err := g.s.AddUsage(t.Context(), nil, []int64{c.ID}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	ret, opn, _, ok := usageRow(t, g.s, c.UID)
	if !ok || ret != 0 || opn != 1 {
		t.Errorf("returns/opens/ok = %d/%d/%v, want 0/1/true", ret, opn, ok)
	}
}

// TestAddUsageSkipsUnknownIDs checks that an unknown id is skipped, the known ids are still
// written and the call gives no error.
//
// @created-by T039
func TestAddUsageSkipsUnknownIDs(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	if err := g.s.AddUsage(t.Context(), []int64{999999, c.ID}, []int64{888888}); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	if ret, _, _, ok := usageRow(t, g.s, c.UID); !ok || ret != 1 {
		t.Errorf("known card: returns/ok = %d/%v, want 1/true", ret, ok)
	}
	var n int
	if err := g.s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM card_usage`).Scan(&n); err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if n != 1 {
		t.Errorf("card_usage rows = %d, want 1", n)
	}
}

// TestAddUsageEmpty checks that an empty call writes nothing and gives no error.
//
// @created-by T039
func TestAddUsageEmpty(t *testing.T) {
	g, _, _ := feedbackSeed(t)
	if err := g.s.AddUsage(t.Context(), nil, nil); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	var n int
	if err := g.s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM card_usage`).Scan(&n); err != nil {
		t.Fatalf("count usage: %v", err)
	}
	if n != 0 {
		t.Errorf("card_usage rows = %d, want 0", n)
	}
}

// TestAddUsageOneTransaction checks that a failed call writes nothing: with a cancelled
// context the call gives an error and no row stays.
//
// @created-by T039
func TestAddUsageOneTransaction(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := g.s.AddUsage(ctx, []int64{c.ID}, []int64{c.ID}); err == nil {
		t.Fatal("AddUsage with a cancelled context: err = nil, want an error")
	}
	if _, _, _, ok := usageRow(t, g.s, c.UID); ok {
		t.Error("a failed call left a card_usage row, want none")
	}
}

// TestAddUsageReadOnly checks ErrReadOnly in read-only mode.
//
// @created-by T039
func TestAddUsageReadOnly(t *testing.T) {
	g, c, _ := feedbackSeed(t)
	g.s.mode = ReadOnly
	if err := g.s.AddUsage(t.Context(), []int64{c.ID}, nil); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// TestQualityReportUsageStopsUnused checks that one return takes a card out of the unused
// count (US4 scenario 3).
//
// @created-by T039
// @spec FR-025
func TestQualityReportUsageStopsUnused(t *testing.T) {
	g := newQSeed(t)
	used := g.card(qCardOpt{ageDays: 100})
	g.card(qCardOpt{ageDays: 100})
	g.built()

	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport before: %v", err)
	}
	if r.Unused != 2 {
		t.Fatalf("unused before = %d, want 2", r.Unused)
	}
	if err := g.s.AddUsage(t.Context(), []int64{used.ID}, nil); err != nil {
		t.Fatalf("AddUsage: %v", err)
	}
	r, err = g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport after: %v", err)
	}
	if r.Unused != 1 {
		t.Errorf("unused after one return = %d, want 1", r.Unused)
	}
}

// TestQualityReportYoungCardNeverUnused checks that a card younger than quality.unused_days
// is not unused, with or without usage (US4 scenario 4).
//
// @created-by T039
// @spec FR-025
func TestQualityReportYoungCardNeverUnused(t *testing.T) {
	g := newQSeed(t)
	g.card(qCardOpt{ageDays: 5})
	g.card(qCardOpt{ageDays: 100})
	g.built()
	r, err := g.s.QualityReport(t.Context(), QualityFilter{})
	if err != nil {
		t.Fatalf("QualityReport: %v", err)
	}
	if r.Unused != 1 {
		t.Errorf("unused = %d, want 1 (only the old card)", r.Unused)
	}
}
