package search

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/internal/store"
)

// @created-by T038
// @spec SC-005, FR-024

const (
	feedbackPerfMarks = 5_000 // cards with a card_feedback_counts row
	feedbackPerfTop   = 8     // the answer size agents get
)

// feedbackPerfStore returns a ReadOnly store over perfCards cards with feedbackPerfMarks
// feedback counter rows and a card_usage row for every card. The data is deterministic.
func feedbackPerfStore(tb testing.TB, now time.Time) *store.Store {
	tb.Helper()
	_, path := perfStore(tb, now)

	db, err := sql.Open("sqlite", path)
	if err != nil {
		tb.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	ctx := context.Background()

	rows, err := db.QueryContext(ctx, `SELECT uid FROM cards ORDER BY id`)
	if err != nil {
		tb.Fatalf("list uids: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var uids []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			tb.Fatalf("scan uid: %v", err)
		}
		uids = append(uids, uid)
	}
	if err := rows.Err(); err != nil {
		tb.Fatalf("list uids: %v", err)
	}
	_ = rows.Close()
	if len(uids) != perfCards {
		tb.Fatalf("seeded cards = %d, want %d", len(uids), perfCards)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		tb.Fatalf("begin: %v", err)
	}
	at := now.UTC().Format(time.RFC3339)
	for i, uid := range uids {
		if i%2 == 0 && i/2 < feedbackPerfMarks { // every second card has marks
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO card_feedback_counts (card_uid, useful, wrong, last_at) VALUES (?, ?, ?, ?)`,
				uid, i%5, i%3, at); err != nil {
				tb.Fatalf("insert counts: %v", err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO card_usage (card_uid, returns, opens, last_used_at) VALUES (?, ?, ?, ?)`,
			uid, i%7, i%4, at); err != nil {
			tb.Fatalf("insert usage: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatalf("commit: %v", err)
	}

	ro, err := store.Open(ctx, path, store.ReadOnly)
	if err != nil {
		tb.Fatalf("open read-only: %v", err)
	}
	tb.Cleanup(func() { _ = ro.Close() })
	return ro
}

// feedbackPerfRounds runs the control queries with the agent answer size (top 8).
func feedbackPerfRounds(ctx context.Context, tb testing.TB, s *Searcher, rounds int) []time.Duration {
	tb.Helper()
	out := make([]time.Duration, 0, rounds*len(perfQueries))
	for range rounds {
		for _, q := range perfQueries {
			start := time.Now()
			if _, err := s.Search(ctx, Query{Text: q, Limit: feedbackPerfTop}); err != nil {
				tb.Errorf("Search(%q): %v", q, err)
				return out
			}
			out = append(out, time.Since(start))
		}
	}
	return out
}

// TestPerfSearchWithFeedbackP95 checks that top 8 on 10,000 cards with 5,000 feedback rows
// and full usage rows has p95 <= 100 ms. Run it alone: go test ./internal/search -p 1. It
// follows the guards of TestPerfSearchP95 (-short and CI skips).
//
// @created-by T038
// @spec SC-005, FR-024
func TestPerfSearchWithFeedbackP95(t *testing.T) {
	if testing.Short() {
		t.Skip("perf test skipped with -short")
	}
	skipPerfP95InCI(t)
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	s := New(feedbackPerfStore(t, now), WithClock(func() time.Time { return now }))

	feedbackPerfRounds(t.Context(), t, s, 1) // warm-up
	assertP95(t, "search with feedback", feedbackPerfRounds(t.Context(), t, s, perfRounds), perfslack.Scale(perfLimit))
}

// BenchmarkSearchWithFeedback measures one pass over the 20 control queries (top 8) on
// 10,000 cards with 5,000 feedback rows and full usage rows.
//
// @created-by T038
// @spec SC-005, FR-024
func BenchmarkSearchWithFeedback(b *testing.B) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	s := New(feedbackPerfStore(b, now), WithClock(func() time.Time { return now }))

	feedbackPerfRounds(b.Context(), b, s, 1) // warm-up
	b.ResetTimer()
	for range b.N {
		feedbackPerfRounds(b.Context(), b, s, 1)
	}
}
