package store

import (
	"testing"
	"time"
)

// TestApplyCardResultAfterDocUpdateRemovedSegment checks the race of a doc update and the
// carder (phase 2 review, option A). The carder claims a batch of two doc segments. While the
// LLM works, a doc update removes one segment of the batch. The result of the batch is then
// stale: ApplyCardResult must drop it, store no card of the batch, and return a nil error with
// no ids. A typed error would stop the carder loop (processBatch returns store errors to the
// caller), and a dropped batch is a normal case, not a failure.
//
// @created-by T023
// @spec FR-006
func TestApplyCardResultAfterDocUpdateRemovedSegment(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	res := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"),
		docHeader("a.md", "One")+"alpha body", docHeader("a.md", "Two")+"beta body"))

	b, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), packAll)
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if b.ItemID != res.ItemID || len(b.Segments) != 2 {
		t.Fatalf("batch = item %d with %d segments, want item %d with 2", b.ItemID, len(b.Segments), res.ItemID)
	}

	// The file changes: the second section is gone and a new one appears.
	next := fileUpdate(src, "a.md", hashOf("cd"),
		docHeader("a.md", "One")+"alpha body", docHeader("a.md", "Three")+"gamma body")
	next.ExternalID = res.ExternalID
	upd := applyDoc(ctx, t, s, next)
	if upd.Deleted != 1 {
		t.Fatalf("update = %+v, want one deleted segment", upd)
	}

	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b,
		Cards: []CardInput{answerCard("Orphan one", ""), answerCard("Orphan two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult returned %v, want nil: a dropped result must not stop the carder", err)
	}
	if len(ids) != 0 {
		t.Errorf("ids = %v, want none for a dropped result", ids)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ? AND batch_id = ?`, b.ItemID, b.ID); n != 0 {
		t.Errorf("cards of the batch = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ?`, b.ItemID); n != 0 {
		t.Errorf("cards of the item = %d, want 0", n)
	}

	// The kept segment goes back to the queue, and NextBatch returns it with the new segment.
	if n := countRows(t, s, `SELECT COUNT(*) FROM segments WHERE item_id = ? AND status = 'pending' AND batch_id IS NULL`, b.ItemID); n != 2 {
		t.Errorf("pending segments without a batch = %d, want 2", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM segments WHERE item_id = ? AND status = 'processing'`, b.ItemID); n != 0 {
		t.Errorf("processing segments = %d, want 0", n)
	}
	again, err := s.NextBatch(ctx, collectorBase.Add(2*time.Hour), packAll)
	if err != nil {
		t.Fatalf("NextBatch after the drop: %v", err)
	}
	if again.ItemID != b.ItemID || len(again.Segments) != 2 {
		t.Errorf("next batch = item %d with %d segments, want item %d with 2", again.ItemID, len(again.Segments), b.ItemID)
	}
}
