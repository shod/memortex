package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// collectorBase is a fixed time for the collector tests.
var collectorBase = time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)

// seedCollectorSource creates a claude_code source and returns its ID.
func seedCollectorSource(t *testing.T, s *Store) int64 {
	t.Helper()
	return seedSyncSource(t, s)
}

// testFileUpdate builds a valid update for the session sess with the given segment seqs.
func testFileUpdate(srcID int64, path, sess string, seqs ...int) FileUpdate {
	segs := make([]Segment, 0, len(seqs))
	for _, seq := range seqs {
		at := collectorBase.Add(time.Duration(seq) * time.Minute)
		segs = append(segs, Segment{
			Seq: seq, FromUUID: fmt.Sprintf("u%d-a", seq), ToUUID: fmt.Sprintf("u%d-b", seq),
			StartedAt: at, EndedAt: at.Add(time.Minute),
			Text: fmt.Sprintf("text %s %d", sess, seq), ContentHash: fmt.Sprintf("h-%s-%d", sess, seq),
			Status: "pending",
		})
	}
	mtime := collectorBase
	return FileUpdate{
		File: SourceFile{
			SourceID: srcID, Path: path, SizeBytes: 100, MTime: &mtime,
			ByteOffset: 100, OpenOffset: 60, State: "active",
		},
		Item: Item{
			SourceID: srcID, ExternalID: sess, Kind: "session", Title: "title " + sess,
			OccurredAt: collectorBase.Add(time.Hour),
		},
		Segments: segs,
	}
}

// segmentsOf returns the segments of an item by seq.
func segmentsOf(t *testing.T, s *Store, itemID int64) map[int]Segment {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(),
		`SELECT `+segmentColumns+` FROM segments WHERE item_id = ?`, itemID)
	if err != nil {
		t.Fatalf("query segments: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int]Segment{}
	for rows.Next() {
		g, err := scanSegment(rows)
		if err != nil {
			t.Fatalf("scan segment: %v", err)
		}
		out[g.Seq] = g
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

// setSegmentStatus forces a segment status for the test setup.
func setSegmentStatus(t *testing.T, s *Store, id int64, status string) {
	t.Helper()
	if _, err := s.db.ExecContext(t.Context(),
		`UPDATE segments SET status = ? WHERE id = ?`, status, id); err != nil {
		t.Fatalf("set status: %v", err)
	}
}

// TestSchemaVersion checks that Open migrates to schema the current version.
//
// @created-by T003
// @modified-by T005
// @modified-by T007
// @modified-by T004
// @modified-by T005 (031)
// @spec FR-006
func TestSchemaVersion(t *testing.T) {
	s := openProjectsStore(t)
	requireSchemaVersion(t, s)
}

// TestSourceFileOpenOffsetDefaultsToZero checks the default of open_offset.
//
// @created-by T003
// @spec FR-006
func TestSourceFileOpenOffsetDefaultsToZero(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	if _, err := s.UpsertSourceFile(ctx, SourceFile{SourceID: srcID, Path: "/a.jsonl"}); err != nil {
		t.Fatalf("UpsertSourceFile: %v", err)
	}
	got, err := s.GetSourceFile(ctx, srcID, "/a.jsonl")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if got.OpenOffset != 0 {
		t.Errorf("OpenOffset = %d, want 0", got.OpenOffset)
	}
	if _, err := s.UpsertSourceFile(ctx, SourceFile{
		SourceID: srcID, Path: "/a.jsonl", ByteOffset: 90, OpenOffset: 40,
	}); err != nil {
		t.Fatalf("UpsertSourceFile update: %v", err)
	}
	got, err = s.GetSourceFile(ctx, srcID, "/a.jsonl")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if got.OpenOffset != 40 || got.ByteOffset != 90 {
		t.Errorf("offsets = %d/%d, want 40/90", got.OpenOffset, got.ByteOffset)
	}
}

// TestSyncRunCollectorCountersRoundTrip checks the four new sync_runs counters.
//
// @created-by T003
// @spec FR-026
func TestSyncRunCollectorCountersRoundTrip(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	runID, err := s.StartSyncRun(ctx, srcID, "manual")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	err = s.FinishSyncRun(ctx, SyncRun{
		ID: runID, Status: "ok", SegmentsNew: 7, SegmentsSkipped: 2, LinesTotal: 500, ParseErrors: 3,
	})
	if err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
	got, err := s.GetSyncRun(ctx, runID)
	if err != nil {
		t.Fatalf("GetSyncRun: %v", err)
	}
	if got.SegmentsNew != 7 || got.SegmentsSkipped != 2 || got.LinesTotal != 500 || got.ParseErrors != 3 {
		t.Errorf("counters = %+v", got)
	}
}

// TestSegmentStatusOpenIsAccepted checks that CreateSegment accepts status open.
//
// @created-by T003
// @spec FR-006
func TestSegmentStatusOpenIsAccepted(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: srcID, ExternalID: "s1", Kind: "session", OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	id, err := s.CreateSegment(ctx, Segment{
		ItemID: itemID, Seq: 1, Text: "x", ContentHash: "h", Status: "open",
		StartedAt: collectorBase, EndedAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateSegment open: %v", err)
	}
	g, err := s.GetSegment(ctx, id)
	if err != nil || g.Status != "open" {
		t.Errorf("segment = %+v, %v; want status open", g, err)
	}
}

// TestApplyFileUpdateInsertsThenUpdates checks the item upsert and the file upsert.
//
// @created-by T003
// @spec FR-006
func TestApplyFileUpdateInsertsThenUpdates(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "s1", 1, 2))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if !res.ItemCreated || res.ItemID == 0 || res.SegmentsAdded != 2 || res.SegmentsDeleted != 0 {
		t.Errorf("result = %+v", res)
	}
	item, err := s.GetItemByExternalID(ctx, srcID, "s1")
	if err != nil || item.ID != res.ItemID || item.Title != "title s1" {
		t.Fatalf("item = %+v, %v", item, err)
	}
	file, err := s.GetSourceFile(ctx, srcID, "/a.jsonl")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if file.ByteOffset != 100 || file.OpenOffset != 60 || file.MTime == nil ||
		file.ItemID == nil || *file.ItemID != res.ItemID {
		t.Errorf("file = %+v", file)
	}
	if got := segmentsOf(t, s, res.ItemID); len(got) != 2 || got[1].ID == 0 {
		t.Errorf("segments = %+v", got)
	}

	upd := testFileUpdate(srcID, "/a.jsonl", "s1", 3)
	upd.Item.Title = "new title"
	upd.File.ByteOffset = 200
	res2, err := s.ApplyFileUpdate(ctx, upd)
	if err != nil {
		t.Fatalf("second ApplyFileUpdate: %v", err)
	}
	if res2.ItemCreated || res2.ItemID != res.ItemID || res2.SegmentsAdded != 1 {
		t.Errorf("second result = %+v", res2)
	}
	item, _ = s.GetItemByExternalID(ctx, srcID, "s1")
	if item.Title != "new title" {
		t.Errorf("title = %q, want new title", item.Title)
	}
	if got := segmentsOf(t, s, res.ItemID); len(got) != 3 {
		t.Errorf("segments after update = %d, want 4", len(got))
	}
	file, _ = s.GetSourceFile(ctx, srcID, "/a.jsonl")
	if file.ByteOffset != 200 {
		t.Errorf("ByteOffset = %d, want 200", file.ByteOffset)
	}
}

// TestApplyFileUpdateReplaceFromSeqKeepsFinalSegments checks which statuses a rebuild deletes.
//
// @created-by T003
// @spec FR-005
func TestApplyFileUpdateReplaceFromSeqKeepsFinalSegments(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "s1", 1, 2, 3, 4, 5, 6, 7))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	segs := segmentsOf(t, s, res.ItemID)
	setSegmentStatus(t, s, segs[1].ID, "open")
	setSegmentStatus(t, s, segs[2].ID, "processing")
	setSegmentStatus(t, s, segs[3].ID, "carded")
	setSegmentStatus(t, s, segs[4].ID, "skipped")
	setSegmentStatus(t, s, segs[5].ID, "failed")
	// Seq 6 and 7 stay pending.

	upd := testFileUpdate(srcID, "/a.jsonl", "s1")
	upd.ReplaceFromSeq = 2
	res2, err := s.ApplyFileUpdate(ctx, upd)
	if err != nil {
		t.Fatalf("rebuild ApplyFileUpdate: %v", err)
	}
	if res2.SegmentsDeleted != 2 {
		t.Errorf("SegmentsDeleted = %d, want 2 (pending 6 and 7)", res2.SegmentsDeleted)
	}
	got := segmentsOf(t, s, res.ItemID)
	for _, seq := range []int{1, 2, 3, 4, 5} {
		if _, ok := got[seq]; !ok {
			t.Errorf("segment seq %d was deleted, want kept", seq)
		}
	}
	for _, seq := range []int{6, 7} {
		if _, ok := got[seq]; ok {
			t.Errorf("pending segment seq %d kept, want deleted", seq)
		}
	}

	// An open segment at or after ReplaceFromSeq is deleted.
	upd.ReplaceFromSeq = 1
	if _, err := s.ApplyFileUpdate(ctx, upd); err != nil {
		t.Fatalf("second rebuild: %v", err)
	}
	got = segmentsOf(t, s, res.ItemID)
	if _, ok := got[1]; ok {
		t.Error("open segment seq 1 kept, want deleted")
	}
	if len(got) != 4 {
		t.Errorf("segments left = %d, want 4 (processing, carded, skipped, failed)", len(got))
	}
}

// TestApplyFileUpdateRollsBackOnFailure injects a duplicate seq and checks nothing is stored.
//
// @created-by T003
// @spec FR-006
func TestApplyFileUpdateRollsBackOnFailure(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	upd := testFileUpdate(srcID, "/a.jsonl", "s1", 1, 1)
	if _, err := s.ApplyFileUpdate(ctx, upd); err == nil {
		t.Fatal("ApplyFileUpdate with duplicate seq: want error")
	}
	if _, err := s.GetItemByExternalID(ctx, srcID, "s1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("item after rollback: err = %v, want ErrNotFound", err)
	}
	if _, err := s.GetSourceFile(ctx, srcID, "/a.jsonl"); !errors.Is(err, ErrNotFound) {
		t.Errorf("file after rollback: err = %v, want ErrNotFound", err)
	}

	// A failed rebuild keeps the old segments.
	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "s1", 1, 2))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	bad := testFileUpdate(srcID, "/a.jsonl", "s1", 2, 2)
	bad.ReplaceFromSeq = 2
	if _, err := s.ApplyFileUpdate(ctx, bad); err == nil {
		t.Fatal("rebuild with duplicate seq: want error")
	}
	if got := segmentsOf(t, s, res.ItemID); len(got) != 2 {
		t.Errorf("segments after failed rebuild = %d, want 2", len(got))
	}
}

// TestApplyFileUpdateReadOnly checks that a read-only store refuses the write.
//
// @created-by T003
// @spec FR-006
func TestApplyFileUpdateReadOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = rw.Close() })
	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ReadOnly: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	if _, err := ro.ApplyFileUpdate(ctx, testFileUpdate(1, "/a.jsonl", "s1", 1)); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// TestListOpenSegmentsAndCloseSegments checks the close transitions.
//
// @created-by T003
// @spec FR-006
func TestListOpenSegmentsAndCloseSegments(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	upd := testFileUpdate(srcID, "/a.jsonl", "s1", 1, 2, 3)
	for i := range upd.Segments {
		upd.Segments[i].Status = "open"
	}
	res, err := s.ApplyFileUpdate(ctx, upd)
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	open, err := s.ListOpenSegments(ctx, srcID)
	if err != nil || len(open) != 3 {
		t.Fatalf("ListOpenSegments = %d, %v; want 4", len(open), err)
	}
	if open[0].ExternalID != "s1" || open[0].ItemID != res.ItemID || open[0].Text == "" {
		t.Errorf("open[0] = %+v", open[0])
	}

	err = s.CloseSegments(ctx, []SegmentClose{
		{SegmentID: open[0].ID, Status: "pending"},
		{SegmentID: open[1].ID, Status: "skipped", SkipReason: "too_short"},
	})
	if err != nil {
		t.Fatalf("CloseSegments: %v", err)
	}
	segs := segmentsOf(t, s, res.ItemID)
	if segs[1].Status != "pending" || segs[2].Status != "skipped" || segs[2].SkipReason != "too_short" {
		t.Errorf("segments = %+v", segs)
	}
	if rest, _ := s.ListOpenSegments(ctx, srcID); len(rest) != 1 {
		t.Errorf("open left = %d, want 1", len(rest))
	}

	// A segment that is not open cannot be closed, and nothing else changes.
	err = s.CloseSegments(ctx, []SegmentClose{
		{SegmentID: open[2].ID, Status: "pending"},
		{SegmentID: open[0].ID, Status: "skipped", SkipReason: "too_short"},
	})
	if err == nil {
		t.Fatal("CloseSegments on a pending segment: want error")
	}
	if g := segmentsOf(t, s, res.ItemID)[3]; g.Status != "open" {
		t.Errorf("segment 3 status = %q, want open (rolled back)", g.Status)
	}
}

// TestCloseSegmentsAdvanceFiles checks that a close with AdvanceFiles moves
// open_offset of the files of the segment item to byte_offset, in the same
// transaction, and that a close without it keeps open_offset.
//
// @created-by T028
// @spec FR-006, FR-015
func TestCloseSegmentsAdvanceFiles(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	open := func(path, sess string) {
		upd := testFileUpdate(srcID, path, sess, 1)
		upd.Segments[0].Status = "open"
		if _, err := s.ApplyFileUpdate(ctx, upd); err != nil {
			t.Fatalf("ApplyFileUpdate %s: %v", path, err)
		}
	}
	open("/a.jsonl", "s1")
	open("/b.jsonl", "s2")
	segs, err := s.ListOpenSegments(ctx, srcID)
	if err != nil || len(segs) != 2 {
		t.Fatalf("ListOpenSegments = %d, %v; want 2", len(segs), err)
	}
	byExt := map[string]OpenSegment{}
	for _, g := range segs {
		byExt[g.ExternalID] = g
	}
	err = s.CloseSegments(ctx, []SegmentClose{
		{SegmentID: byExt["s1"].ID, Status: "pending", AdvanceFiles: true},
		{SegmentID: byExt["s2"].ID, Status: "pending"},
	})
	if err != nil {
		t.Fatalf("CloseSegments: %v", err)
	}
	for path, want := range map[string]int64{"/a.jsonl": 100, "/b.jsonl": 60} {
		f, err := s.GetSourceFile(ctx, srcID, path)
		if err != nil {
			t.Fatal(err)
		}
		if f.OpenOffset != want || f.ByteOffset != 100 {
			t.Errorf("%s: open_offset = %d, byte_offset = %d; want %d, 100", path, f.OpenOffset, f.ByteOffset, want)
		}
	}
}

// TestMarkSourceFilesGoneKeepsData checks that gone files keep items and segments.
//
// @created-by T003
// @spec FR-005
func TestMarkSourceFilesGoneKeepsData(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)

	res, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/a.jsonl", "s1", 1, 2))
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if _, err := s.ApplyFileUpdate(ctx, testFileUpdate(srcID, "/b.jsonl", "s2", 1)); err != nil {
		t.Fatalf("ApplyFileUpdate b: %v", err)
	}
	if err := s.MarkSourceFilesGone(ctx, srcID, []string{"/a.jsonl"}); err != nil {
		t.Fatalf("MarkSourceFilesGone: %v", err)
	}
	files, err := s.ListSourceFiles(ctx, srcID)
	if err != nil || len(files) != 2 {
		t.Fatalf("ListSourceFiles = %d, %v; want 2", len(files), err)
	}
	states := map[string]string{}
	for _, f := range files {
		states[f.Path] = f.State
	}
	if states["/a.jsonl"] != "gone" || states["/b.jsonl"] != "active" {
		t.Errorf("states = %v", states)
	}
	if _, err := s.GetItem(ctx, res.ItemID); err != nil {
		t.Errorf("item deleted: %v", err)
	}
	if got := segmentsOf(t, s, res.ItemID); len(got) != 2 {
		t.Errorf("segments = %d, want 2", len(got))
	}
}

// TestGetItemByExternalIDNotFound checks the missing item error.
//
// @created-by T003
// @spec FR-006
func TestGetItemByExternalIDNotFound(t *testing.T) {
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)
	if _, err := s.GetItemByExternalID(t.Context(), srcID, "none"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// TestEnsureSourceCreatesOnlyOnce checks the create-if-kind-missing rule.
//
// @created-by T003
// @spec FR-001
func TestEnsureSourceCreatesOnlyOnce(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	id, created, err := s.EnsureSource(ctx, Source{
		Kind: "claude_code", Name: "claude-code", ConfigJSON: `{"a":1}`, Enabled: true,
	})
	if err != nil || !created || id <= 0 {
		t.Fatalf("first EnsureSource = %d, %v, %v", id, created, err)
	}
	id2, created2, err := s.EnsureSource(ctx, Source{
		Kind: "claude_code", Name: "other", ConfigJSON: `{"b":2}`, Enabled: false,
	})
	if err != nil || created2 || id2 != id {
		t.Fatalf("second EnsureSource = %d, %v, %v; want %d, false", id2, created2, err, id)
	}
	got, err := s.GetSourceByName(ctx, "claude-code")
	if err != nil || got.ConfigJSON != `{"a":1}` || !got.Enabled {
		t.Errorf("source changed: %+v, %v", got, err)
	}
	if _, err := s.GetSourceByName(ctx, "other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second row created: err = %v", err)
	}
}

// TestBackfillProgressCountsProcessedFiles checks the mtime-based progress.
//
// @created-by T003
// @spec FR-026
func TestBackfillProgressCountsProcessedFiles(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcID := seedCollectorSource(t, s)
	mt := collectorBase

	for _, f := range []SourceFile{
		{SourceID: srcID, Path: "/discovered.jsonl"},
		{SourceID: srcID, Path: "/done1.jsonl", MTime: &mt},
		{SourceID: srcID, Path: "/done2.jsonl", MTime: &mt},
		{SourceID: srcID, Path: "/gone.jsonl", MTime: &mt, State: "gone"},
		{SourceID: srcID, Path: "/gone2.jsonl", State: "gone"},
	} {
		if _, err := s.UpsertSourceFile(ctx, f); err != nil {
			t.Fatalf("UpsertSourceFile %s: %v", f.Path, err)
		}
	}
	got, err := s.BackfillProgress(ctx)
	if err != nil {
		t.Fatalf("BackfillProgress: %v", err)
	}
	if p := got[srcID]; p.Total != 3 || p.Processed != 2 {
		t.Errorf("progress = %+v, want Total 3 Processed 2", p)
	}
}
