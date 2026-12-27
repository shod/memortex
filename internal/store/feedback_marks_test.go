package store

import (
	"testing"
)

// feedbackCountsSeed inserts one card_feedback_counts row directly.
//
// @created-by T008
func feedbackCountsSeed(t *testing.T, s *Store, uid string, useful, wrong int) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(),
		`INSERT INTO card_feedback_counts(card_uid, useful, wrong, last_at)
		 VALUES (?, ?, ?, '2026-05-01T00:00:00Z')`, uid, useful, wrong); err != nil {
		t.Fatalf("insert counts %s: %v", uid, err)
	}
}

// TestFeedbackMarksForEmptyIDs checks that an empty id list gives an empty map.
//
// @created-by T008
func TestFeedbackMarksForEmptyIDs(t *testing.T) {
	g := newCDSeed(t)
	for _, ids := range [][]int64{nil, {}} {
		got, err := g.s.FeedbackMarksFor(t.Context(), ids)
		if err != nil {
			t.Fatalf("FeedbackMarksFor(%v): %v", ids, err)
		}
		if got == nil || len(got) != 0 {
			t.Errorf("FeedbackMarksFor(%v) = %#v, want empty non-nil map", ids, got)
		}
	}
}

// TestFeedbackMarksForCases checks every counts shape in one call.
//
// @created-by T008
func TestFeedbackMarksForCases(t *testing.T) {
	g := newCDSeed(t)
	noRow := g.card("norow", "s1", g.projectID, 1)
	zero := g.card("zero", "s2", g.projectID, 2)
	useful := g.card("useful", "s3", g.projectID, 3)
	wrong := g.card("wrong", "s4", g.projectID, 4)
	equal := g.card("equal", "s5", g.projectID, 5)
	outside := g.card("outside", "s6", g.projectID, 6)
	orphan := g.card("orphan", "s7", g.projectID, 7)

	feedbackCountsSeed(t, g.s, zero.UID, 0, 0)
	feedbackCountsSeed(t, g.s, useful.UID, 3, 1)
	feedbackCountsSeed(t, g.s, wrong.UID, 1, 2)
	feedbackCountsSeed(t, g.s, equal.UID, 2, 2)
	feedbackCountsSeed(t, g.s, outside.UID, 5, 0)
	// A counts row whose uid has no card is never returned.
	feedbackCountsSeed(t, g.s, "no-such-card-uid", 4, 9)
	if _, err := g.s.db.ExecContext(t.Context(), `DELETE FROM cards WHERE id = ?`, orphan.ID); err != nil {
		t.Fatalf("delete card: %v", err)
	}
	feedbackCountsSeed(t, g.s, orphan.UID, 1, 5)

	ids := []int64{noRow.ID, zero.ID, useful.ID, wrong.ID, equal.ID, orphan.ID, 987654321}
	got, err := g.s.FeedbackMarksFor(t.Context(), ids)
	if err != nil {
		t.Fatalf("FeedbackMarksFor: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("len(got) = %d, want 3: %+v", len(got), got)
	}
	if want := (FeedbackMarks{Useful: 3, Wrong: 1}); got[useful.ID] != want {
		t.Errorf("useful = %+v, want %+v", got[useful.ID], want)
	}
	if want := (FeedbackMarks{Useful: 1, Wrong: 2, MarkedWrong: true}); got[wrong.ID] != want {
		t.Errorf("wrong = %+v, want %+v", got[wrong.ID], want)
	}
	if want := (FeedbackMarks{Useful: 2, Wrong: 2}); got[equal.ID] != want {
		t.Errorf("equal = %+v, want %+v (equal counts are not marked wrong)", got[equal.ID], want)
	}
	for _, id := range []int64{noRow.ID, zero.ID, orphan.ID, 987654321} {
		if _, ok := got[id]; ok {
			t.Errorf("card %d should be absent, got %+v", id, got[id])
		}
	}
	if _, ok := got[outside.ID]; ok {
		t.Errorf("card %d was not requested, got %+v", outside.ID, got[outside.ID])
	}
}

// TestFeedbackMarksForManyIDs checks a list longer than one query chunk.
//
// @created-by T008
func TestFeedbackMarksForManyIDs(t *testing.T) {
	g := newCDSeed(t)
	marked := g.card("marked", "s", g.projectID, 1)
	feedbackCountsSeed(t, g.s, marked.UID, 0, 1)
	ids := make([]int64, 0, 2*feedbackMarksChunk+10)
	for i := range 2*feedbackMarksChunk + 9 {
		ids = append(ids, int64(1_000_000+i))
	}
	ids = append(ids, marked.ID)
	got, err := g.s.FeedbackMarksFor(t.Context(), ids)
	if err != nil {
		t.Fatalf("FeedbackMarksFor: %v", err)
	}
	if want := (FeedbackMarks{Wrong: 1, MarkedWrong: true}); len(got) != 1 || got[marked.ID] != want {
		t.Errorf("got %+v, want only %d: %+v", got, marked.ID, want)
	}
}
