package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// queueSeg describes one segment to seed: status, end offset in minutes and kind.
type queueSeg struct {
	status string
	endMin int
	kind   string
}

// seedQueueItem creates a session item with the given segments and returns the
// item ID and the segment IDs in seq order.
func seedQueueItem(ctx context.Context, t *testing.T, s *Store, srcID int64, ext string, segs ...queueSeg) (int64, []int64) {
	t.Helper()
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: ext, Kind: "session", Title: "title " + ext,
		OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", ext, err)
	}
	ids := make([]int64, 0, len(segs))
	for i, g := range segs {
		end := collectorBase.Add(time.Duration(g.endMin) * time.Minute)
		kind := g.kind
		if kind == "" {
			kind = "dialog"
		}
		id, err := s.CreateSegment(ctx, Segment{
			ItemID: itemID, Seq: i + 1, Kind: kind, StartedAt: end.Add(-time.Minute), EndedAt: end,
			Text: fmt.Sprintf("text %s %d", ext, i+1), ContentHash: fmt.Sprintf("h-%s-%d", ext, i+1),
			Status: g.status,
		})
		if err != nil {
			t.Fatalf("CreateSegment %s/%d: %v", ext, i+1, err)
		}
		ids = append(ids, id)
	}
	return itemID, ids
}

// seedQueueSource creates an enabled claude_code source in the namespace.
func seedQueueSource(ctx context.Context, t *testing.T, s *Store, namespace string) int64 {
	t.Helper()
	id, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "cc-" + namespace, Namespace: namespace, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return id
}

// packAll is a PackFunc that takes every offered segment.
func packAll(segs []Segment) []Segment { return segs }

// packFirst returns a PackFunc that takes the first n offered segments.
func packFirst(n int) PackFunc {
	return func(segs []Segment) []Segment {
		if len(segs) < n {
			return segs
		}
		return segs[:n]
	}
}

// segmentRow reads one segment with its queue fields.
func segmentRow(ctx context.Context, t *testing.T, s *Store, id int64) Segment {
	t.Helper()
	g, err := s.GetSegment(ctx, id)
	if err != nil {
		t.Fatalf("GetSegment %d: %v", id, err)
	}
	return g
}

// TestNextBatchPicksNewestDueItem checks that the item with the newest ended_at
// among its pending segments goes first.
//
// @created-by T017
// @spec FR-001
func TestNextBatchPicksNewestDueItem(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, oldIDs := seedQueueItem(ctx, t, s, src, "old", queueSeg{status: "pending", endMin: 10})
	newItem, newIDs := seedQueueItem(ctx, t, s, src, "new",
		queueSeg{status: "pending", endMin: 5}, queueSeg{status: "pending", endMin: 30})

	b, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), packAll)
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if b.ItemID != newItem {
		t.Errorf("ItemID = %d, want %d (item with the newest ended_at)", b.ItemID, newItem)
	}
	if len(b.Segments) != 2 || b.Segments[0].ID != newIDs[0] || b.Segments[1].ID != newIDs[1] {
		t.Errorf("Segments = %+v, want the two segments of the new item in seq order", b.Segments)
	}
	if b.Mode != "dialog" {
		t.Errorf("Mode = %q, want dialog", b.Mode)
	}
	if g := segmentRow(ctx, t, s, oldIDs[0]); g.Status != "pending" || g.BatchID != nil {
		t.Errorf("other item segment = %s batch %v, want pending without batch_id", g.Status, g.BatchID)
	}
}

// TestNextBatchSetsBatchIDAndProcessing checks batch_id = first segment id and the
// processing status, and that segments left out by Pack stay pending.
//
// @created-by T017
// @spec FR-001
func TestNextBatchSetsBatchIDAndProcessing(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, ids := seedQueueItem(ctx, t, s, src, "a",
		queueSeg{status: "pending", endMin: 1}, queueSeg{status: "pending", endMin: 2},
		queueSeg{status: "pending", endMin: 3})

	b, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), packFirst(2))
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if b.ID != ids[0] {
		t.Errorf("Batch.ID = %d, want the first segment id %d", b.ID, ids[0])
	}
	if len(b.Segments) != 2 {
		t.Fatalf("len(Segments) = %d, want 2", len(b.Segments))
	}
	for _, id := range ids[:2] {
		g := segmentRow(ctx, t, s, id)
		if g.Status != "processing" || g.BatchID == nil || *g.BatchID != ids[0] {
			t.Errorf("segment %d = %s batch %v, want processing batch %d", id, g.Status, g.BatchID, ids[0])
		}
	}
	if g := segmentRow(ctx, t, s, ids[2]); g.Status != "pending" || g.BatchID != nil {
		t.Errorf("left-out segment = %s batch %v, want pending without batch_id", g.Status, g.BatchID)
	}

	// The next call takes the segment that was left out, as a batch of its own.
	b2, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), packAll)
	if err != nil {
		t.Fatalf("second NextBatch: %v", err)
	}
	if b2.ID != ids[2] || len(b2.Segments) != 1 {
		t.Errorf("second batch = id %d with %d segments, want id %d with 1", b2.ID, len(b2.Segments), ids[2])
	}
}

// TestNextBatchEmptyQueue checks ErrNotFound on an empty queue.
//
// @created-by T017
// @spec FR-001
func TestNextBatchEmptyQueue(t *testing.T) {
	s := openProjectsStore(t)
	if _, err := s.NextBatch(t.Context(), collectorBase, packAll); !errors.Is(err, ErrNotFound) {
		t.Errorf("NextBatch on an empty store err = %v, want ErrNotFound", err)
	}
}

// TestNextBatchIgnoresOpenAndSkipped checks that open, skipped and carded segments
// are never taken.
//
// @created-by T017
// @spec FR-001
func TestNextBatchIgnoresOpenAndSkipped(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	seedQueueItem(ctx, t, s, src, "only-open", queueSeg{status: "open", endMin: 50})
	seedQueueItem(ctx, t, s, src, "only-skipped", queueSeg{status: "skipped", endMin: 60})
	seedQueueItem(ctx, t, s, src, "only-carded", queueSeg{status: "carded", endMin: 70})
	if _, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), packAll); !errors.Is(err, ErrNotFound) {
		t.Fatalf("NextBatch err = %v, want ErrNotFound", err)
	}

	// A newer open segment does not hide the pending segment of the same item,
	// and Pack is offered the pending segments only.
	item, ids := seedQueueItem(ctx, t, s, src, "mixed",
		queueSeg{status: "pending", endMin: 5}, queueSeg{status: "open", endMin: 90})
	var offered []int64
	b, err := s.NextBatch(ctx, collectorBase.Add(time.Hour), func(segs []Segment) []Segment {
		for _, g := range segs {
			offered = append(offered, g.ID)
		}
		return segs
	})
	if err != nil {
		t.Fatalf("NextBatch with a mixed item: %v", err)
	}
	if b.ItemID != item || len(b.Segments) != 1 || b.Segments[0].ID != ids[0] {
		t.Errorf("batch = item %d segments %+v, want item %d with the pending segment only", b.ItemID, b.Segments, item)
	}
	if len(offered) != 1 || offered[0] != ids[0] {
		t.Errorf("Pack was offered %v, want only %d", offered, ids[0])
	}
	if g := segmentRow(ctx, t, s, ids[1]); g.Status != "open" {
		t.Errorf("open segment status = %s, want open", g.Status)
	}
}

// TestNextBatchReadOnly checks that a read-only store refuses the write.
//
// @created-by T017
// @spec FR-001
func TestNextBatchReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if _, err := s.NextBatch(t.Context(), collectorBase, packAll); !errors.Is(err, ErrReadOnly) {
		t.Errorf("NextBatch err = %v, want ErrReadOnly", err)
	}
}

// TestBatchContext checks the item, source and project data and the last card.
//
// @created-by T017
// @spec FR-003
func TestBatchContext(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "work")
	projID, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe", Aliases: "sailo, scribe-app"})
	if err != nil {
		t.Fatalf("UpsertProject scribe: %v", err)
	}
	if _, err := s.UpsertProject(ctx, Project{Slug: "lumen", Name: "Lumen"}); err != nil {
		t.Fatalf("UpsertProject lumen: %v", err)
	}
	itemID, ids := seedQueueItem(ctx, t, s, src, "ctx", queueSeg{status: "processing", endMin: 5})
	it, err := s.GetItem(ctx, itemID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	it.ProjectID = &projID
	if err := s.UpdateItem(ctx, it); err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	for seq, title := range []string{"First card", "Second card"} {
		c := validCard(itemID)
		c.Seq, c.Title, c.Summary = seq, title, "summary of "+title
		if _, err := s.CreateCard(ctx, c); err != nil {
			t.Fatalf("CreateCard %d: %v", seq, err)
		}
	}

	bc, err := s.BatchContext(ctx, Batch{ID: ids[0], ItemID: itemID, Mode: "dialog"})
	if err != nil {
		t.Fatalf("BatchContext: %v", err)
	}
	if bc.ItemTitle != "title ctx" || bc.ItemKind != "session" {
		t.Errorf("item = %q / %q, want %q / session", bc.ItemTitle, bc.ItemKind, "title ctx")
	}
	if !bc.ItemOccurredAt.Equal(collectorBase) {
		t.Errorf("ItemOccurredAt = %v, want items.occurred_at %v", bc.ItemOccurredAt, collectorBase)
	}
	if bc.SourceKind != "claude_code" || bc.Namespace != "work" {
		t.Errorf("source = %q / %q, want claude_code / work", bc.SourceKind, bc.Namespace)
	}
	if bc.ProjectSlug != "scribe" {
		t.Errorf("ProjectSlug = %q, want scribe", bc.ProjectSlug)
	}
	got := map[string]bool{}
	for _, k := range bc.KnownProjects {
		got[k] = true
	}
	for _, want := range []string{"scribe", "sailo", "scribe-app", "lumen"} {
		if !got[want] {
			t.Errorf("KnownProjects = %v, missing %q", bc.KnownProjects, want)
		}
	}
	if len(bc.KnownProjects) != 4 {
		t.Errorf("KnownProjects = %v, want 4 entries without blanks", bc.KnownProjects)
	}
	if bc.PreviousTitle != "Second card" || bc.PreviousText != "summary of Second card" {
		t.Errorf("previous = %q / %q, want the card with the highest seq", bc.PreviousTitle, bc.PreviousText)
	}
}

// TestBatchContextNoProjectNoCard checks the empty values.
//
// @created-by T017
// @spec FR-003
func TestBatchContextNoProjectNoCard(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, ids := seedQueueItem(ctx, t, s, src, "bare", queueSeg{status: "processing", endMin: 5})

	bc, err := s.BatchContext(ctx, Batch{ID: ids[0], ItemID: itemID})
	if err != nil {
		t.Fatalf("BatchContext: %v", err)
	}
	if bc.ProjectSlug != "" || bc.PreviousTitle != "" || bc.PreviousText != "" {
		t.Errorf("context = %+v, want empty project and previous card", bc)
	}
	if len(bc.KnownProjects) != 0 {
		t.Errorf("KnownProjects = %v, want none", bc.KnownProjects)
	}
	if bc.Namespace != "personal" {
		t.Errorf("Namespace = %q, want personal", bc.Namespace)
	}
}

// TestBatchContextItemPath checks that ItemPath holds the relative slash path of a
// markdown item (items.url) and stays empty for items of other source kinds.
//
// @created-by T008
func TestBatchContextItemPath(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	const mdPath = "notes/meetings/2026/kickoff.md"
	mdSrc, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: "markdown:notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource markdown: %v", err)
	}
	mdItem, err := s.CreateItem(ctx, Item{
		SourceID: mdSrc, ExternalID: mdPath, Kind: "note", Title: "Kickoff", URL: mdPath,
		OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem markdown: %v", err)
	}
	mdSegID, err := s.CreateSegment(ctx, Segment{
		ItemID: mdItem, Seq: 1, Kind: "dialog", StartedAt: collectorBase, EndedAt: collectorBase,
		Text: "kickoff text", ContentHash: "h-kickoff", Status: "processing",
	})
	if err != nil {
		t.Fatalf("CreateSegment markdown: %v", err)
	}

	ccSrc := seedQueueSource(ctx, t, s, "work")
	ccItem, ccIDs := seedQueueItem(ctx, t, s, ccSrc, "cc-path", queueSeg{status: "processing", endMin: 5})

	bc, err := s.BatchContext(ctx, Batch{ID: mdSegID, ItemID: mdItem})
	if err != nil {
		t.Fatalf("BatchContext markdown: %v", err)
	}
	if bc.SourceKind != "markdown" {
		t.Errorf("SourceKind = %q, want markdown", bc.SourceKind)
	}
	if bc.ItemPath != mdPath {
		t.Errorf("ItemPath = %q, want %q", bc.ItemPath, mdPath)
	}

	bc, err = s.BatchContext(ctx, Batch{ID: ccIDs[0], ItemID: ccItem})
	if err != nil {
		t.Fatalf("BatchContext claude_code: %v", err)
	}
	if bc.SourceKind != "claude_code" {
		t.Errorf("SourceKind = %q, want claude_code", bc.SourceKind)
	}
	if bc.ItemPath != "" {
		t.Errorf("ItemPath = %q, want empty for a claude_code item", bc.ItemPath)
	}
}

// TestBatchContextCodexSource checks that the batch context of an item of a codex source has
// SourceKind codex. The carder prints this value as "source:" in its input.
//
// @created-by T036
// @spec FR-022
func TestBatchContextCodexSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, err := s.UpsertSource(ctx, Source{Kind: "codex", Name: "codex", Namespace: "personal", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource codex: %v", err)
	}
	itemID, ids := seedQueueItem(ctx, t, s, src, "codex-ctx", queueSeg{status: "pending", endMin: 5})

	b, err := s.NextBatch(ctx, time.Now(), packAll)
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	if b.ItemID != itemID || len(b.Segments) != 1 || b.Segments[0].ID != ids[0] {
		t.Fatalf("batch = item %d, %d segments, want item %d with segment %d", b.ItemID, len(b.Segments), itemID, ids[0])
	}
	bc, err := s.BatchContext(ctx, b)
	if err != nil {
		t.Fatalf("BatchContext: %v", err)
	}
	if bc.SourceKind != "codex" || bc.Namespace != "personal" {
		t.Errorf("source = %q / %q, want codex / personal", bc.SourceKind, bc.Namespace)
	}
}

// TestBatchContextUnknownItem checks ErrNotFound for a missing item.
//
// @created-by T017
// @spec FR-003
func TestBatchContextUnknownItem(t *testing.T) {
	s := openProjectsStore(t)
	if _, err := s.BatchContext(t.Context(), Batch{ID: 1, ItemID: 999}); !errors.Is(err, ErrNotFound) {
		t.Errorf("BatchContext err = %v, want ErrNotFound", err)
	}
}

// markBatchFailed sets the segments of a batch to failed with the given attempts
// and next attempt time.
func markBatchFailed(ctx context.Context, t *testing.T, s *Store, batchID int64, attempts int, next time.Time) {
	t.Helper()
	if err := execSQL(ctx, s,
		`UPDATE segments SET status = 'failed', attempts = ?, next_attempt_at = ?, last_error = 'boom'
		 WHERE batch_id = ?`, attempts, formatTime(next), batchID); err != nil {
		t.Fatalf("mark batch failed: %v", err)
	}
}

// TestFailBatchRecordsAttempt checks that FailBatch writes the llm_calls rows,
// attempts+1, last_error, next_attempt_at and failed for every segment.
//
// @created-by T028
// @spec FR-013
func TestFailBatchRecordsAttempt(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "fail", nil)
	next := collectorBase.Add(2 * time.Hour)

	err := s.FailBatch(ctx, BatchFailure{
		BatchID: b.ID, Error: "provider exploded", NextAttemptAt: &next,
		Calls: []LLMCall{okCall(b, "error", 0), okCall(b, "invalid", 0)},
	})
	if err != nil {
		t.Fatalf("FailBatch: %v", err)
	}
	for _, g := range b.Segments {
		got := segmentRow(ctx, t, s, g.ID)
		if got.Status != "failed" || got.Attempts != 1 || got.LastError != "provider exploded" {
			t.Errorf("segment %d = %s attempts %d error %q, want failed / 1 / provider exploded",
				g.ID, got.Status, got.Attempts, got.LastError)
		}
		if got.NextAttemptAt == nil || !got.NextAttemptAt.Equal(next) {
			t.Errorf("segment %d next_attempt_at = %v, want %v", g.ID, got.NextAttemptAt, next)
		}
		if got.BatchID == nil || *got.BatchID != b.ID {
			t.Errorf("segment %d batch_id = %v, want %d kept", g.ID, got.BatchID, b.ID)
		}
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 2 {
		t.Errorf("llm_calls rows = %d, want 2", n)
	}
}

// TestFailBatchLastAttempt checks that a nil NextAttemptAt leaves no next attempt.
//
// @created-by T028
// @spec FR-013
func TestFailBatchLastAttempt(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "last", nil)

	if err := s.FailBatch(ctx, BatchFailure{BatchID: b.ID, Error: "final", Calls: []LLMCall{okCall(b, "error", 0)}}); err != nil {
		t.Fatalf("FailBatch: %v", err)
	}
	for _, g := range b.Segments {
		got := segmentRow(ctx, t, s, g.ID)
		if got.Status != "failed" || got.NextAttemptAt != nil {
			t.Errorf("segment %d = %s next %v, want failed without next attempt", g.ID, got.Status, got.NextAttemptAt)
		}
	}
}

// TestFailBatchRollsBack checks that a bad llm_calls row leaves the segments and
// the call table unchanged.
//
// @created-by T028
// @spec FR-013
func TestFailBatchRollsBack(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "failrb", nil)
	next := collectorBase.Add(time.Hour)

	err := s.FailBatch(ctx, BatchFailure{
		BatchID: b.ID, Error: "x", NextAttemptAt: &next,
		Calls: []LLMCall{okCall(b, "error", 0), okCall(b, "bogus", 0)},
	})
	if err == nil {
		t.Fatal("FailBatch succeeded; want an error from the bad llm_calls row")
	}
	if errors.Is(err, errNotImplemented) {
		t.Fatalf("err = %v; the stub is not a rollback", err)
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 0 {
		t.Errorf("llm_calls rows = %d, want 0 after rollback", n)
	}
	for _, g := range b.Segments {
		if got := segmentRow(ctx, t, s, g.ID); got.Status != "processing" || got.Attempts != 0 {
			t.Errorf("segment %d = %s attempts %d, want unchanged processing / 0", g.ID, got.Status, got.Attempts)
		}
	}
}

// TestFailBatchReadOnly checks that a read-only store refuses the write.
//
// @created-by T028
// @spec FR-013
func TestFailBatchReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if err := s.FailBatch(t.Context(), BatchFailure{BatchID: 1}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("FailBatch err = %v, want ErrReadOnly", err)
	}
}

// TestNextBatchRetriesDueFailedBatch checks that a due failed batch is taken with
// its batch_id and segments, and that a not yet due batch is not.
//
// @created-by T028
// @spec FR-013
func TestNextBatchRetriesDueFailedBatch(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "retry", nil)
	due := collectorBase.Add(time.Hour)
	markBatchFailed(ctx, t, s, b.ID, 2, due)

	if _, err := s.NextBatch(ctx, due.Add(-time.Second), packAll); !errors.Is(err, ErrNotFound) {
		t.Fatalf("NextBatch before due: err = %v, want ErrNotFound", err)
	}
	got, err := s.NextBatch(ctx, due, packAll)
	if err != nil {
		t.Fatalf("NextBatch at due time: %v", err)
	}
	if got.ID != b.ID || len(got.Segments) != len(b.Segments) {
		t.Fatalf("batch = id %d with %d segments, want id %d with %d", got.ID, len(got.Segments), b.ID, len(b.Segments))
	}
	for i, g := range got.Segments {
		if g.ID != b.Segments[i].ID {
			t.Errorf("segment %d = %d, want %d", i, g.ID, b.Segments[i].ID)
		}
		row := segmentRow(ctx, t, s, g.ID)
		if row.Status != "processing" || row.Attempts != 2 || row.BatchID == nil || *row.BatchID != b.ID {
			t.Errorf("segment %d = %s attempts %d batch %v, want processing / 2 / %d",
				g.ID, row.Status, row.Attempts, row.BatchID, b.ID)
		}
	}
}

// TestNextBatchNeverTakesExhaustedBatch checks that a failed batch with
// attempts = 4 is not taken again, even when next_attempt_at is due.
//
// @created-by T028
// @spec FR-013
func TestNextBatchNeverTakesExhaustedBatch(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "exhausted", nil)
	markBatchFailed(ctx, t, s, b.ID, 4, collectorBase)

	if got, err := s.NextBatch(ctx, collectorBase.Add(24*time.Hour), packAll); !errors.Is(err, ErrNotFound) {
		t.Errorf("NextBatch = %+v, err = %v; want ErrNotFound for attempts = 4", got, err)
	}
	if g := segmentRow(ctx, t, s, b.ID); g.Status != "failed" {
		t.Errorf("segment status = %s, want failed", g.Status)
	}
}

// TestReleaseBatchKeepsAttempts checks that ReleaseBatch sets pending without
// changing attempts and writes the limit call row, and that the batch is taken
// again with the same batch id and segments.
//
// @created-by T028
// @spec FR-013a
func TestReleaseBatchKeepsAttempts(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "release", nil)
	if err := execSQL(ctx, s, `UPDATE segments SET attempts = 2 WHERE batch_id = ?`, b.ID); err != nil {
		t.Fatalf("set attempts: %v", err)
	}

	if err := s.ReleaseBatch(ctx, b.ID, []LLMCall{okCall(b, "limit", 0)}); err != nil {
		t.Fatalf("ReleaseBatch: %v", err)
	}
	for _, g := range b.Segments {
		got := segmentRow(ctx, t, s, g.ID)
		if got.Status != "pending" || got.Attempts != 2 {
			t.Errorf("segment %d = %s attempts %d, want pending / 2", g.ID, got.Status, got.Attempts)
		}
	}
	var outcome string
	if err := s.db.QueryRowContext(ctx, `SELECT outcome FROM llm_calls`).Scan(&outcome); err != nil || outcome != "limit" {
		t.Errorf("llm_calls outcome = %q, err = %v; want one limit row", outcome, err)
	}

	again, err := s.NextBatch(ctx, collectorBase.Add(24*time.Hour), packAll)
	if err != nil {
		t.Fatalf("NextBatch after release: %v", err)
	}
	assertSameBatch(t, again, b)
}

// TestReleaseBatchReadOnly checks that a read-only store refuses the write.
//
// @created-by T028
// @spec FR-013a
func TestReleaseBatchReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if err := s.ReleaseBatch(t.Context(), 1, []LLMCall{{}}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ReleaseBatch err = %v, want ErrReadOnly", err)
	}
}

// TestRequeueProcessingKeepsBatch checks the daemon restart path: NextBatch,
// RequeueProcessing, NextBatch returns the same batch id and segments (no re-pack).
//
// @created-by T028
// @spec FR-016
func TestRequeueProcessingKeepsBatch(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, ids := seedQueueItem(ctx, t, s, src, "requeue",
		queueSeg{status: "pending", endMin: 1}, queueSeg{status: "pending", endMin: 2},
		queueSeg{status: "pending", endMin: 3})
	now := collectorBase.Add(time.Hour)

	first, err := s.NextBatch(ctx, now, packFirst(2))
	if err != nil {
		t.Fatalf("first NextBatch: %v", err)
	}
	n, err := s.RequeueProcessing(ctx)
	if err != nil || n != 2 {
		t.Fatalf("RequeueProcessing = %d, %v; want 2, nil", n, err)
	}
	// A requeued batch must come back as it was, not packed again.
	again, err := s.NextBatch(ctx, now, packAll)
	if err != nil {
		t.Fatalf("NextBatch after requeue: %v", err)
	}
	assertSameBatch(t, again, first)
	if again.ID != ids[0] {
		t.Errorf("Batch.ID = %d, want %d", again.ID, ids[0])
	}
}

// assertSameBatch checks that two batches have the same id and the same segments.
func assertSameBatch(t *testing.T, got, want Batch) {
	t.Helper()
	if got.ID != want.ID {
		t.Errorf("Batch.ID = %d, want %d", got.ID, want.ID)
	}
	if len(got.Segments) != len(want.Segments) {
		t.Fatalf("len(Segments) = %d, want %d", len(got.Segments), len(want.Segments))
	}
	for i := range want.Segments {
		if got.Segments[i].ID != want.Segments[i].ID {
			t.Errorf("segment %d = %d, want %d", i, got.Segments[i].ID, want.Segments[i].ID)
		}
	}
}

// TestReleaseBatchStoresAllCalls checks that ReleaseBatch stores every call row of
// the batch (answered parts, an invalid first call, the limit row) in the same
// transaction, so BudgetUsage sees the real spending.
//
// @created-by T033
// @spec FR-013a
func TestReleaseBatchStoresAllCalls(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "release-all", nil)

	calls := []LLMCall{okCall(b, "cards", 2), okCall(b, "invalid", 0), okCall(b, "limit", 0)}
	if err := s.ReleaseBatch(ctx, b.ID, calls); err != nil {
		t.Fatalf("ReleaseBatch: %v", err)
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 3 {
		t.Errorf("llm_calls rows = %d, want 3", n)
	}
	usage, err := s.BudgetUsage(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("BudgetUsage: %v", err)
	}
	if usage.Cards != 2 || usage.Calls != 3 {
		t.Errorf("usage = %+v, want 2 cards and 3 calls", usage)
	}
}

// reuseTwin describes one earlier segment of the item: its status and skip reason.
type reuseTwin struct {
	status string
	reason string
}

// seedReuseBatch seeds an item with one earlier segment per twin (same
// content_hash as the new segment at the same position, all in batch 1 of the
// earlier run) and one new pending segment per twin. A twin with an empty
// status gets no earlier segment, so its new segment has no twin. The returned
// batch holds the new segments; the second value is the batch_id of the twins.
func seedReuseBatch(ctx context.Context, t *testing.T, s *Store, srcID int64, ext string, twins ...reuseTwin) (Batch, int64) {
	t.Helper()
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: ext, Kind: "session", Title: "title " + ext, OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", ext, err)
	}
	const oldBatch = int64(9001)
	seq := 0
	create := func(i int, status string) int64 {
		seq++
		end := collectorBase.Add(time.Duration(seq) * time.Minute)
		id, err := s.CreateSegment(ctx, Segment{
			ItemID: itemID, Seq: seq, Kind: "dialog", StartedAt: end.Add(-time.Minute), EndedAt: end,
			Text: fmt.Sprintf("text %s %d", ext, i), ContentHash: fmt.Sprintf("h-%s-%d", ext, i), Status: status,
		})
		if err != nil {
			t.Fatalf("CreateSegment %s/%d: %v", ext, i, err)
		}
		return id
	}
	for i, tw := range twins {
		if tw.status == "" {
			continue
		}
		id := create(i, tw.status)
		var reason any
		if tw.reason != "" {
			reason = tw.reason
		}
		if err := execSQL(ctx, s, `UPDATE segments SET batch_id = ?, skip_reason = ? WHERE id = ?`, oldBatch, reason, id); err != nil {
			t.Fatalf("mark twin %d: %v", i, err)
		}
	}
	var newIDs []int64
	for i := range twins {
		newIDs = append(newIDs, create(i, "pending"))
	}
	b := Batch{ID: newIDs[0], ItemID: itemID, Mode: "dialog"}
	for _, id := range newIDs {
		b.Segments = append(b.Segments, segmentRow(ctx, t, s, id))
	}
	return b, oldBatch
}

// insertReuseCall inserts one llm_calls row for the earlier batch.
func insertReuseCall(ctx context.Context, t *testing.T, s *Store, batchID, itemID int64, promptVersion int, outcome string) {
	t.Helper()
	err := execSQL(ctx, s, `INSERT INTO llm_calls
		(batch_id, item_id, attempt, provider, model, prompt_version, outcome, started_at, ended_at, budget_day)
		VALUES (?, ?, 1, 'claude-cli', 'haiku', ?, ?, '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', '2026-11-05')`,
		batchID, itemID, promptVersion, outcome)
	if err != nil {
		t.Fatalf("insert llm_calls: %v", err)
	}
}

// TestFindReuseCarded checks that a batch whose every segment has a carded twin
// with a cards call of the same prompt_version is reused with the status carded.
//
// @created-by T042
// @spec FR-023
func TestFindReuseCarded(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-carded",
		reuseTwin{status: "carded"}, reuseTwin{status: "carded"})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "cards")

	got, ok, err := s.FindReuse(ctx, b, 1, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if !ok || got.Status != "carded" || got.SkipReason != "" {
		t.Errorf("FindReuse = %+v, ok %v; want carded with no skip reason", got, ok)
	}
}

// TestFindReuseSkippedByLLM checks that LLM-skipped twins give status skipped
// and carry their skip reason over.
//
// @created-by T042
// @spec FR-023
func TestFindReuseSkippedByLLM(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-skip",
		reuseTwin{status: "skipped", reason: "llm:not_useful"}, reuseTwin{status: "skipped", reason: "llm:not_useful"})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "skip")

	got, ok, err := s.FindReuse(ctx, b, 1, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if !ok || got.Status != "skipped" || got.SkipReason != "llm:not_useful" {
		t.Errorf("FindReuse = %+v, ok %v; want skipped with llm:not_useful", got, ok)
	}
}

// TestFindReuseNeedsTwinForEverySegment checks that one segment without a twin
// makes the whole batch not reusable.
//
// @created-by T042
// @spec FR-023
func TestFindReuseNeedsTwinForEverySegment(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-partial",
		reuseTwin{status: "carded"}, reuseTwin{})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "cards")

	got, ok, err := s.FindReuse(ctx, b, 1, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if ok {
		t.Errorf("FindReuse = %+v, ok true; want not ok (one segment has no twin)", got)
	}
}

// TestFindReuseIgnoresCollectorSkip checks that a twin skipped by a collector
// filter (no llm: reason) is not a done twin.
//
// @created-by T042
// @spec FR-023
func TestFindReuseIgnoresCollectorSkip(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-filter",
		reuseTwin{status: "carded"}, reuseTwin{status: "skipped", reason: "too_short"})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "cards")

	got, ok, err := s.FindReuse(ctx, b, 1, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if ok {
		t.Errorf("FindReuse = %+v, ok true; want not ok (twin skipped by too_short)", got)
	}
}

// TestFindReuseOtherPromptVersion checks that a success call of another
// prompt_version does not count, and that a failed call does not count either.
//
// @created-by T042
// @spec FR-023
func TestFindReuseOtherPromptVersion(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-version",
		reuseTwin{status: "carded"}, reuseTwin{status: "carded"})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "cards")
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 2, "error")

	got, ok, err := s.FindReuse(ctx, b, 2, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if ok {
		t.Errorf("FindReuse = %+v, ok true; want not ok (no success call with prompt_version 2)", got)
	}
}
