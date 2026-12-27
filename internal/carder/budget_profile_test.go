package carder

import (
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver; the test sets the segments back to pending with it

	"github.com/shod/memortex/internal/queue"
)

// @created-by T047
// @spec FR-027, SC-005

// requeueAllDirect sets every carded segment back to pending, the way a profile
// re-queue does: the old cards stay, the attempt state is cleared. store.RequeueSegments
// (T048) is not ready, so the test writes through a second connection to the database.
func (r *retryFix) requeueAllDirect() int64 {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatalf("open writer: %v", err)
	}
	defer func() { _ = db.Close() }()

	res, err := db.ExecContext(r.t.Context(),
		`UPDATE segments SET status = 'pending', attempts = 0, next_attempt_at = NULL, last_error = NULL WHERE status = 'carded'`)
	if err != nil {
		r.t.Fatalf("re-queue segments: %v", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		r.t.Fatalf("RowsAffected: %v", err)
	}

	return n
}

// pendingCount returns the number of pending segments in the database.
func (r *retryFix) pendingCount() int {
	r.t.Helper()
	db, err := sql.Open("sqlite", r.dbPath+"?_pragma=busy_timeout(5000)")
	if err != nil {
		r.t.Fatalf("open reader: %v", err)
	}
	defer func() { _ = db.Close() }()

	var n int
	if err := db.QueryRowContext(r.t.Context(), `SELECT COUNT(*) FROM segments WHERE status = 'pending'`).Scan(&n); err != nil {
		r.t.Fatalf("count pending segments: %v", err)
	}

	return n
}

// TestRequeuedSegmentsStopAtTheDailyCardLimit checks FR-027 and SC-005: segments
// that a profile change set back to pending go through the normal queue. The
// daily card limit stops them, and the rest waits for the next budget day.
func TestRequeuedSegmentsStopAtTheDailyCardLimit(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "100")
	r.set("budget.daily_usd", "100")
	r.seedItems(6)
	r.pushCards(12, 0.001)
	log := &eventLog{}
	c := r.budgetCarder(log)

	// Day one: every segment is carded.
	if n := r.drain(c, 6); n != 6 {
		t.Fatalf("batches taken on day one = %d, want 6", n)
	}
	if n := r.pendingCount(); n != 0 {
		t.Fatalf("pending segments after day one = %d, want 0", n)
	}

	// Next budget day: a profile change re-queues all six segments, the limit is 2 cards.
	r.clock.Advance(queue.NextMidnight(r.clock.Now(), loc).Sub(r.clock.Now()) + time.Minute)
	r.set("budget.daily_cards", "2")
	if n := r.requeueAllDirect(); n != 6 {
		t.Fatalf("re-queued segments = %d, want 6", n)
	}
	callsBefore := r.prov.callCount()

	if n := r.drain(c, 6); n != 2 {
		t.Fatalf("batches taken for re-queued segments = %d, want 2 (the card limit)", n)
	}
	if n := r.prov.callCount() - callsBefore; n != 2 {
		t.Errorf("provider calls for re-queued segments = %d, want 2", n)
	}
	if n := r.pendingCount(); n != 4 {
		t.Errorf("pending segments after the limit = %d, want 4 (they wait for the next budget day)", n)
	}
	midnight := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily card limit reached (2)", &midnight)
	if n := len(log.named("budget.exhausted")); n != 1 {
		t.Errorf("budget.exhausted events = %d, want 1 (day one never hit the limit)", n)
	}

	// The next budget day: two more segments are carded, the rest still waits.
	r.clock.Advance(midnight.Sub(r.clock.Now()))
	if n := r.drain(c, 6); n != 2 {
		t.Fatalf("batches taken on the next budget day = %d, want 2", n)
	}
	if n := r.pendingCount(); n != 2 {
		t.Errorf("pending segments after the next budget day = %d, want 2", n)
	}
}

// TestRequeuedSegmentsStopAtTheDailyCostLimit checks FR-027 and SC-005: the
// daily cost limit also stops re-queued segments, and the rest waits.
func TestRequeuedSegmentsStopAtTheDailyCostLimit(t *testing.T) {
	loc := useWarsaw(t)
	r := newRetryFix(t)
	r.set("budget.daily_cards", "100")
	r.set("budget.daily_usd", "100")
	r.seedItems(4)
	r.pushCards(8, 0.60)
	c := r.budgetCarder(&eventLog{})

	if n := r.drain(c, 4); n != 4 {
		t.Fatalf("batches taken on day one = %d, want 4", n)
	}

	r.clock.Advance(queue.NextMidnight(r.clock.Now(), loc).Sub(r.clock.Now()) + time.Minute)
	r.set("budget.daily_usd", "1.00")
	if n := r.requeueAllDirect(); n != 4 {
		t.Fatalf("re-queued segments = %d, want 4", n)
	}

	// 0.60 + 0.60 crosses 1.00: the crossing call is stored, then the carder pauses.
	if n := r.drain(c, 4); n != 2 {
		t.Fatalf("batches taken for re-queued segments = %d, want 2 (0.60 + 0.60 crosses 1.00)", n)
	}
	if n := r.pendingCount(); n != 2 {
		t.Errorf("pending segments after the limit = %d, want 2", n)
	}
	midnight := queue.NextMidnight(r.clock.Now(), loc)
	r.wantState("paused_budget", "daily cost limit reached ($1.00)", &midnight)
}
