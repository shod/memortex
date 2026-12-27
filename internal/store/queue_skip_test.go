package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

// The three ways a batch waits in the queue (data-model.md, "Queue selection").
const (
	waitRequeued = "requeued" // pending with a batch_id
	waitRetry    = "retry"    // failed, next attempt due
	waitNew      = "new"      // pending without a batch_id
)

// skipNow is the NextBatch time of these tests; every seeded batch is due then.
var skipNow = collectorBase.Add(24 * time.Hour)

// seedKindSource creates an enabled source of the kind.
//
// @created-by T005
func seedKindSource(ctx context.Context, t *testing.T, s *Store, kind string) int64 {
	t.Helper()
	id, err := s.UpsertSource(ctx, Source{Kind: kind, Name: "skip-" + kind, Namespace: "personal", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", kind, err)
	}
	return id
}

// seedWaitingBatch creates an item with two segments that wait in the given way
// and returns the segment IDs in seq order. The first ID is the batch ID of a
// requeued or retry batch.
//
// @created-by T005
func seedWaitingBatch(ctx context.Context, t *testing.T, s *Store, srcID int64, ext, wait string, endMin int) []int64 {
	t.Helper()
	itemID, ids := seedQueueItem(ctx, t, s, srcID, ext,
		queueSeg{status: "pending", endMin: endMin}, queueSeg{status: "pending", endMin: endMin + 1})
	var err error
	switch wait {
	case waitRequeued:
		err = execSQL(ctx, s, `UPDATE segments SET batch_id = ?, attempts = 1 WHERE item_id = ?`, ids[0], itemID)
	case waitRetry:
		err = execSQL(ctx, s, `UPDATE segments SET batch_id = ? WHERE item_id = ?`, ids[0], itemID)
		if err == nil {
			markBatchFailed(ctx, t, s, ids[0], 2, collectorBase)
		}
	case waitNew:
	default:
		t.Fatalf("unknown wait %q", wait)
	}
	if err != nil {
		t.Fatalf("seed %s batch %s: %v", wait, ext, err)
	}
	return ids
}

// segmentRows reads the rows of the segments.
//
// @created-by T005
func segmentRows(ctx context.Context, t *testing.T, s *Store, ids []int64) []Segment {
	t.Helper()
	out := make([]Segment, 0, len(ids))
	for _, id := range ids {
		out = append(out, segmentRow(ctx, t, s, id))
	}
	return out
}

// assertRowsUnchanged checks the queue fields of skipped rows against an earlier read.
//
// @created-by T005
func assertRowsUnchanged(ctx context.Context, t *testing.T, s *Store, before []Segment) {
	t.Helper()
	for _, want := range before {
		got := segmentRow(ctx, t, s, want.ID)
		if got.Status != want.Status {
			t.Errorf("segment %d status = %s, want %s", want.ID, got.Status, want.Status)
		}
		if got.Attempts != want.Attempts {
			t.Errorf("segment %d attempts = %d, want %d", want.ID, got.Attempts, want.Attempts)
		}
		if !reflect.DeepEqual(got.BatchID, want.BatchID) {
			t.Errorf("segment %d batch_id changed", want.ID)
		}
		if !reflect.DeepEqual(got.NextAttemptAt, want.NextAttemptAt) {
			t.Errorf("segment %d next_attempt_at = %v, want %v", want.ID, got.NextAttemptAt, want.NextAttemptAt)
		}
		if got.Seq != want.Seq {
			t.Errorf("segment %d seq = %d, want %d", want.ID, got.Seq, want.Seq)
		}
	}
}

// assertBatchIDs checks that the batch holds exactly these segments in this order.
//
// @created-by T005
func assertBatchIDs(t *testing.T, b Batch, want []int64) {
	t.Helper()
	got := make([]int64, 0, len(b.Segments))
	for _, g := range b.Segments {
		got = append(got, g.ID)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("batch segments = %v, want %v", got, want)
	}
}

// TestNextBatchSkipsKind checks that a requeued batch, a due retry batch and a new
// batch of a skipped kind are not taken, not offered to Pack and not changed.
//
// @created-by T005
// @spec FR-004
func TestNextBatchSkipsKind(t *testing.T) {
	for _, wait := range []string{waitRequeued, waitRetry, waitNew} {
		t.Run(wait, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			src := seedKindSource(ctx, t, s, "codex")
			ids := seedWaitingBatch(ctx, t, s, src, "off", wait, 10)
			before := segmentRows(ctx, t, s, ids)

			offered := 0
			b, err := s.NextBatch(ctx, skipNow, func(segs []Segment) []Segment {
				offered += len(segs)
				return segs
			}, SkipSourceKinds("codex"))
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("NextBatch = batch %d with %d segments, err = %v; want ErrNotFound",
					b.ID, len(b.Segments), err)
			}
			if offered != 0 {
				t.Errorf("Pack was offered %d segments of a skipped kind, want 0", offered)
			}
			assertRowsUnchanged(ctx, t, s, before)
		})
	}
}

// TestNextBatchSkipKeepsOtherKindOfSameState checks that a skipped batch does not
// hide a batch of another kind that waits in the same way, although the skipped one
// comes first in the usual order.
//
// @created-by T005
// @spec FR-004
func TestNextBatchSkipKeepsOtherKindOfSameState(t *testing.T) {
	for _, tc := range []struct {
		wait              string
		offEnd, keptStart int
	}{
		// Requeued and retry batches go by batch_id: the one seeded first wins.
		{wait: waitRequeued, offEnd: 10, keptStart: 20},
		{wait: waitRetry, offEnd: 10, keptStart: 20},
		// New batches go by the newest ended_at.
		{wait: waitNew, offEnd: 50, keptStart: 20},
	} {
		t.Run(tc.wait, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			off := seedKindSource(ctx, t, s, "codex")
			kept := seedKindSource(ctx, t, s, "claude_code")
			offIDs := seedWaitingBatch(ctx, t, s, off, "off", tc.wait, tc.offEnd)
			keptIDs := seedWaitingBatch(ctx, t, s, kept, "kept", tc.wait, tc.keptStart)
			before := segmentRows(ctx, t, s, offIDs)

			b, err := s.NextBatch(ctx, skipNow, packAll, SkipSourceKinds("codex"))
			if err != nil {
				t.Fatalf("NextBatch: %v", err)
			}
			assertBatchIDs(t, b, keptIDs)
			assertRowsUnchanged(ctx, t, s, before)
		})
	}
}

// TestNextBatchSkipKeepsUsualOrder checks that the batches of the other kinds come
// in the usual order (requeued, retry, new) while the skipped batches wait.
//
// @created-by T005
// @spec FR-004
func TestNextBatchSkipKeepsUsualOrder(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	claude := seedKindSource(ctx, t, s, "claude_code")
	codex := seedKindSource(ctx, t, s, "codex")
	markdown := seedKindSource(ctx, t, s, "markdown")

	var skipped []int64
	skipped = append(skipped, seedWaitingBatch(ctx, t, s, claude, "off-requeued", waitRequeued, 10)...)
	skipped = append(skipped, seedWaitingBatch(ctx, t, s, codex, "off-retry", waitRetry, 20)...)
	skipped = append(skipped, seedWaitingBatch(ctx, t, s, codex, "off-new", waitNew, 500)...)
	oldNew := seedWaitingBatch(ctx, t, s, markdown, "md-old", waitNew, 30)
	newNew := seedWaitingBatch(ctx, t, s, markdown, "md-new", waitNew, 40)
	retry := seedWaitingBatch(ctx, t, s, markdown, "md-retry", waitRetry, 50)
	requeued := seedWaitingBatch(ctx, t, s, markdown, "md-requeued", waitRequeued, 60)
	before := segmentRows(ctx, t, s, skipped)

	skip := SkipSourceKinds("claude_code", "codex")
	for _, want := range [][]int64{requeued, retry, newNew, oldNew} {
		b, err := s.NextBatch(ctx, skipNow, packAll, skip)
		if err != nil {
			t.Fatalf("NextBatch: %v", err)
		}
		assertBatchIDs(t, b, want)
	}
	if b, err := s.NextBatch(ctx, skipNow, packAll, skip); !errors.Is(err, ErrNotFound) {
		t.Errorf("last NextBatch = batch %d, err = %v; want ErrNotFound", b.ID, err)
	}
	assertRowsUnchanged(ctx, t, s, before)
}

// TestNextBatchWithoutSkippedKinds checks that no option, and an option without
// kinds, keep the old behavior.
//
// @created-by T005
// @spec FR-004
func TestNextBatchWithoutSkippedKinds(t *testing.T) {
	for name, opts := range map[string][]NextBatchOption{
		"no option": nil,
		"no kinds":  {SkipSourceKinds()},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			codex := seedKindSource(ctx, t, s, "codex")
			fresh := seedWaitingBatch(ctx, t, s, codex, "new", waitNew, 10)
			retry := seedWaitingBatch(ctx, t, s, codex, "retry", waitRetry, 20)
			requeued := seedWaitingBatch(ctx, t, s, codex, "requeued", waitRequeued, 30)

			for _, want := range [][]int64{requeued, retry, fresh} {
				b, err := s.NextBatch(ctx, skipNow, packAll, opts...)
				if err != nil {
					t.Fatalf("NextBatch: %v", err)
				}
				assertBatchIDs(t, b, want)
			}
		})
	}
}
