package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

// docParts builds parts "Doc > Section X" with one part each from the texts.
func docParts(texts ...string) []DocPart {
	out := make([]DocPart, 0, len(texts))
	for i, text := range texts {
		out = append(out, DocPart{Text: text, Heading: "Doc > Section " + string(rune('A'+i)), Part: 1, Parts: 1})
	}
	return out
}

// testDocUpdate builds a valid update for a new file with the given part texts.
func testDocUpdate(srcID int64, texts ...string) DocUpdate {
	return DocUpdate{
		SourceID: srcID, Path: "notes/plan.md", Title: "Plan", OccurredAt: collectorBase,
		File: SourceFile{
			SourceID: srcID, Path: "notes/plan.md", SizeBytes: 120, State: "active",
			FileHash: "sha256:" + strings.Repeat("ab", 32),
		},
		Parts: docParts(texts...),
	}
}

// applyDoc runs ApplyDocUpdate and fails the test on an error.
func applyDoc(ctx context.Context, t *testing.T, s *Store, u DocUpdate) DocUpdateResult {
	t.Helper()
	res, err := s.ApplyDocUpdate(ctx, u)
	if err != nil {
		t.Fatalf("ApplyDocUpdate: %v", err)
	}
	return res
}

// docSegments lists the segments of the item and fails the test on an error.
func docSegments(ctx context.Context, t *testing.T, s *Store, itemID int64) []Segment {
	t.Helper()
	segs, err := s.ListSegmentsByItem(ctx, itemID)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	return segs
}

// docCard seeds a card of the batch with a unique word in its title.
func docCard(ctx context.Context, t *testing.T, s *Store, itemID, batchID int64, word string) {
	t.Helper()
	_, err := s.CreateCard(ctx, Card{
		ItemID: itemID, BatchID: &batchID, Seq: int(batchID), Type: "note", Title: "Card " + word,
		Summary: "Summary of " + word + " in two sentences.", Importance: 2, OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateCard %s: %v", word, err)
	}
}

// sha256Hex returns the hex sha256 of the text.
func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// segmentIDs returns the IDs of the segments in order.
func segmentIDs(segs []Segment) []int64 {
	out := make([]int64, 0, len(segs))
	for _, g := range segs {
		out = append(out, g.ID)
	}
	return out
}

// statsMatch reports whether stats_json holds the heading, part and parts of the part.
func statsMatch(statsJSON string, p DocPart) bool {
	var got struct {
		Heading string `json:"heading"`
		Part    int    `json:"part"`
		Parts   int    `json:"parts"`
	}
	if err := json.Unmarshal([]byte(statsJSON), &got); err != nil {
		return false
	}
	return got.Heading == p.Heading && got.Part == p.Part && got.Parts == p.Parts
}

// itemURL returns items.url of the item; an empty string stands for NULL.
//
// @created-by T018
func itemURL(ctx context.Context, t *testing.T, s *Store, itemID int64) string {
	t.Helper()
	var url string
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(url, '') FROM items WHERE id = ?`, itemID).Scan(&url); err != nil {
		t.Fatalf("read items.url: %v", err)
	}
	return url
}

// TestApplyDocUpdateNewExternalID checks that an empty ExternalID gets "md:" and a uid from
// the store generator, and that the id is stored and returned.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateNewExternalID(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	res := applyDoc(ctx, t, s, testDocUpdate(src, "alpha text"))
	if !res.Created {
		t.Error("Created = false, want true for a new file")
	}
	uid, ok := strings.CutPrefix(res.ExternalID, "md:")
	if !ok || !strings.HasPrefix(uid, "01JTEST000") || len(uid) != 26 {
		t.Errorf("ExternalID = %q, want md: + a uid from the store generator", res.ExternalID)
	}
	it, err := s.GetItem(ctx, res.ItemID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if it.ExternalID != res.ExternalID {
		t.Errorf("stored external_id = %q, want %q", it.ExternalID, res.ExternalID)
	}

	again := testDocUpdate(src, "alpha text")
	again.ExternalID = res.ExternalID
	res2 := applyDoc(ctx, t, s, again)
	if res2.Created || res2.ItemID != res.ItemID || res2.ExternalID != res.ExternalID {
		t.Errorf("known id result = %+v, want the same item, Created = false", res2)
	}
}

// TestApplyDocUpdateFirstUpdate checks the item, the source file and the pending segments
// that the first update writes.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateFirstUpdate(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	u := testDocUpdate(src, "alpha text", "beta text")
	u.Parts[1].Part, u.Parts[1].Parts = 2, 3
	res := applyDoc(ctx, t, s, u)
	if res.Added != 2 || res.Kept != 0 || res.Deleted != 0 || res.CardsDeleted != 0 {
		t.Errorf("result = %+v, want Added 2 and nothing else", res)
	}

	it, err := s.GetItem(ctx, res.ItemID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if it.Kind != "file" || it.Title != "Plan" || it.SourceID != src {
		t.Errorf("item = kind %q title %q source %d, want file / Plan / %d", it.Kind, it.Title, it.SourceID, src)
	}

	if got := itemURL(ctx, t, s, res.ItemID); got != "notes/plan.md" {
		t.Errorf("items.url = %q, want the path %q", got, "notes/plan.md")
	}

	var hash string
	var itemID int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT file_hash, item_id FROM source_files WHERE source_id = ? AND path = ?`,
		src, "notes/plan.md").Scan(&hash, &itemID); err != nil {
		t.Fatalf("read source file: %v", err)
	}
	if hash != u.File.FileHash || itemID != res.ItemID {
		t.Errorf("source file = %q / item %d, want %q / item %d", hash, itemID, u.File.FileHash, res.ItemID)
	}

	segs := docSegments(ctx, t, s, res.ItemID)
	if len(segs) != 2 {
		t.Fatalf("segments = %d, want 2", len(segs))
	}
	for i, g := range segs {
		text := u.Parts[i].Text
		if g.Status != "pending" || g.Kind != "doc" || g.Seq != i+1 {
			t.Errorf("segment %d = %s / %s / seq %d, want pending / doc / seq %d", i, g.Status, g.Kind, g.Seq, i+1)
		}
		if g.ContentHash != sha256Hex(text) || g.Text != text {
			t.Errorf("segment %d hash %q text %q, want sha256(text) and the text", i, g.ContentHash, g.Text)
		}
		if !statsMatch(g.StatsJSON, u.Parts[i]) {
			t.Errorf("segment %d stats_json = %s, want heading %q, part %d, parts %d",
				i, g.StatsJSON, u.Parts[i].Heading, u.Parts[i].Part, u.Parts[i].Parts)
		}
	}
}

// TestApplyDocUpdateSamePartsKeepsSegments checks that a second update with the same parts
// keeps every segment with its id and status, and adds nothing.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateSamePartsKeepsSegments(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	first := applyDoc(ctx, t, s, testDocUpdate(src, "alpha", "beta", "gamma"))
	before := docSegments(ctx, t, s, first.ItemID)
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'carded' WHERE id = ?`, before[0].ID); err != nil {
		t.Fatalf("set status: %v", err)
	}
	before[0].Status = "carded"

	again := testDocUpdate(src, "alpha", "beta", "gamma")
	again.ExternalID = first.ExternalID
	again.Path = "notes/moved.md"
	res := applyDoc(ctx, t, s, again)
	if got := itemURL(ctx, t, s, first.ItemID); got != "notes/moved.md" {
		t.Errorf("items.url after an update = %q, want %q", got, "notes/moved.md")
	}
	if res.Kept != 3 || res.Added != 0 || res.Deleted != 0 || res.CardsDeleted != 0 || res.Created {
		t.Errorf("result = %+v, want Kept 3 and nothing else", res)
	}
	after := docSegments(ctx, t, s, first.ItemID)
	if !slices.Equal(segmentIDs(before), segmentIDs(after)) {
		t.Fatalf("segment ids = %v, want %v", segmentIDs(after), segmentIDs(before))
	}
	for i := range after {
		if after[i].Status != before[i].Status || after[i].Seq != before[i].Seq {
			t.Errorf("segment %d = %s / seq %d, want %s / seq %d",
				i, after[i].Status, after[i].Seq, before[i].Status, before[i].Seq)
		}
	}
}

// TestApplyDocUpdateChangedPart checks that a changed part keeps two segments, deletes one
// with the cards of its batch (and their FTS rows), and inserts one pending segment at
// the highest used seq + 1.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateChangedPart(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	first := applyDoc(ctx, t, s, testDocUpdate(src, "alpha", "beta", "gamma"))
	segs := docSegments(ctx, t, s, first.ItemID)
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'carded', batch_id = id WHERE item_id = ?`, first.ItemID); err != nil {
		t.Fatalf("set batch: %v", err)
	}
	docCard(ctx, t, s, first.ItemID, segs[0].ID, "zebraone")
	docCard(ctx, t, s, first.ItemID, segs[1].ID, "zebratwo")
	docCard(ctx, t, s, first.ItemID, segs[2].ID, "zebrathree")

	u := testDocUpdate(src, "alpha", "beta changed", "gamma")
	u.ExternalID = first.ExternalID
	res := applyDoc(ctx, t, s, u)
	if res.Kept != 2 || res.Deleted != 1 || res.Added != 1 || res.CardsDeleted != 1 {
		t.Errorf("result = %+v, want Kept 2, Deleted 1, Added 1, CardsDeleted 1", res)
	}

	after := docSegments(ctx, t, s, first.ItemID)
	if len(after) != 3 {
		t.Fatalf("segments = %d, want 3", len(after))
	}
	byID := map[int64]Segment{}
	for _, g := range after {
		byID[g.ID] = g
	}
	for _, kept := range []Segment{segs[0], segs[2]} {
		if got, ok := byID[kept.ID]; !ok || got.Status != "carded" || got.Seq != kept.Seq {
			t.Errorf("kept segment %d = %+v (found %v), want the same seq and status carded", kept.ID, got, ok)
		}
	}
	if _, ok := byID[segs[1].ID]; ok {
		t.Errorf("segment %d of the changed part still exists", segs[1].ID)
	}
	fresh := after[len(after)-1]
	if fresh.Text != "beta changed" || fresh.Status != "pending" || fresh.Seq != 4 || fresh.Kind != "doc" {
		t.Errorf("new segment = %q / %s / seq %d, want beta changed / pending / seq 4", fresh.Text, fresh.Status, fresh.Seq)
	}

	if n := tableCount(ctx, t, s, "cards"); n != 2 {
		t.Errorf("cards = %d, want 2", n)
	}
	if got := ftsMatch(ctx, t, s, "zebratwo"); len(got) != 0 {
		t.Errorf("MATCH zebratwo = %v, want none after the delete", got)
	}
	for _, word := range []string{"zebraone", "zebrathree"} {
		if got := ftsMatch(ctx, t, s, word); len(got) != 1 {
			t.Errorf("MATCH %s = %v, want one row", word, got)
		}
	}
}

// TestApplyDocUpdateClearsStale checks that an update clears items.stale_at.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateClearsStale(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	first := applyDoc(ctx, t, s, testDocUpdate(src, "alpha"))
	if err := execSQL(ctx, s, `UPDATE items SET stale_at = '2026-11-06T10:00:00Z' WHERE id = ?`, first.ItemID); err != nil {
		t.Fatalf("set stale_at: %v", err)
	}
	u := testDocUpdate(src, "alpha")
	u.ExternalID = first.ExternalID
	applyDoc(ctx, t, s, u)

	var stale *string
	if err := s.db.QueryRowContext(ctx, `SELECT stale_at FROM items WHERE id = ?`, first.ItemID).Scan(&stale); err != nil {
		t.Fatalf("read stale_at: %v", err)
	}
	if stale != nil {
		t.Errorf("stale_at = %q, want NULL", *stale)
	}
}

// TestApplyDocUpdateSetsRepo checks that RepoRoot sets items.repo_id through the scope repository.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateSetsRepo(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	u := testDocUpdate(src, "alpha")
	u.RepoRoot, u.Origin = "/work/notes", "git.example.com/me/notes"
	res := applyDoc(ctx, t, s, u)

	var rootPath string
	var origin *string
	err := s.db.QueryRowContext(ctx,
		`SELECT r.root_path, r.origin FROM items i JOIN scope_repos r ON r.id = i.repo_id WHERE i.id = ?`,
		res.ItemID).Scan(&rootPath, &origin)
	if err != nil {
		t.Fatalf("read repository of the item: %v", err)
	}
	if rootPath != u.RepoRoot || origin == nil || *origin != u.Origin {
		t.Errorf("repository = %q / %v, want %q / %q", rootPath, origin, u.RepoRoot, u.Origin)
	}
}

// TestApplyDocUpdateRollsBack checks that a failure in the last step undoes every earlier step.
// A trigger refuses the insert of the new segment after the old one is deleted.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateRollsBack(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	first := applyDoc(ctx, t, s, testDocUpdate(src, "alpha", "beta"))
	segs := docSegments(ctx, t, s, first.ItemID)
	if err := execSQL(ctx, s, `UPDATE segments SET batch_id = id WHERE item_id = ?`, first.ItemID); err != nil {
		t.Fatalf("set batch: %v", err)
	}
	docCard(ctx, t, s, first.ItemID, segs[1].ID, "rollbackword")
	if err := execSQL(ctx, s, `UPDATE items SET stale_at = '2026-11-06T10:00:00Z' WHERE id = ?`, first.ItemID); err != nil {
		t.Fatalf("set stale_at: %v", err)
	}
	if err := execSQL(ctx, s, `CREATE TRIGGER refuse_doc_insert BEFORE INSERT ON segments
		BEGIN SELECT RAISE(ABORT, 'refused'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	u := testDocUpdate(src, "alpha", "beta changed")
	u.ExternalID = first.ExternalID
	u.Title = "Changed title"
	u.File.FileHash = "sha256:" + strings.Repeat("cd", 32)
	u.RepoRoot = "/work/rollback"
	_, err := s.ApplyDocUpdate(ctx, u)
	if err == nil {
		t.Fatal("ApplyDocUpdate succeeded; want the trigger error")
	}
	if errors.Is(err, errNotImplemented) {
		t.Fatalf("err = %v; the stub is not a rollback", err)
	}

	after := docSegments(ctx, t, s, first.ItemID)
	if !slices.Equal(segmentIDs(after), segmentIDs(segs)) {
		t.Errorf("segment ids = %v, want %v after rollback", segmentIDs(after), segmentIDs(segs))
	}
	if n := tableCount(ctx, t, s, "cards"); n != 1 {
		t.Errorf("cards = %d, want 1 after rollback", n)
	}
	if got := ftsMatch(ctx, t, s, "rollbackword"); len(got) != 1 {
		t.Errorf("MATCH rollbackword = %v, want one row after rollback", got)
	}
	var title, hash string
	var stale *string
	var repoID *int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT i.title, i.stale_at, i.repo_id, f.file_hash FROM items i
		 JOIN source_files f ON f.item_id = i.id WHERE i.id = ?`, first.ItemID).Scan(&title, &stale, &repoID, &hash); err != nil {
		t.Fatalf("read rows: %v", err)
	}
	if title != "Plan" || stale == nil || repoID != nil || hash != "sha256:"+strings.Repeat("ab", 32) {
		t.Errorf("rows = title %q stale %v repo %v hash %q, want the values from before the update", title, stale, repoID, hash)
	}
	if n := tableCount(ctx, t, s, "scope_repos"); n != 0 {
		t.Errorf("scope_repos = %d, want 0 after rollback", n)
	}
}

// TestApplyDocUpdateEmptyParts checks that an empty part list deletes all segments and their cards.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateEmptyParts(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	first := applyDoc(ctx, t, s, testDocUpdate(src, "alpha", "beta"))
	segs := docSegments(ctx, t, s, first.ItemID)
	if err := execSQL(ctx, s, `UPDATE segments SET batch_id = id WHERE item_id = ?`, first.ItemID); err != nil {
		t.Fatalf("set batch: %v", err)
	}
	docCard(ctx, t, s, first.ItemID, segs[0].ID, "emptyone")
	docCard(ctx, t, s, first.ItemID, segs[1].ID, "emptytwo")

	u := testDocUpdate(src)
	u.ExternalID = first.ExternalID
	res := applyDoc(ctx, t, s, u)
	if res.Deleted != 2 || res.CardsDeleted != 2 || res.Kept != 0 || res.Added != 0 {
		t.Errorf("result = %+v, want Deleted 2 and CardsDeleted 2", res)
	}
	if got := docSegments(ctx, t, s, first.ItemID); len(got) != 0 {
		t.Errorf("segments = %d, want 0", len(got))
	}
	if n := tableCount(ctx, t, s, "cards"); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
	for _, word := range []string{"emptyone", "emptytwo"} {
		if got := ftsMatch(ctx, t, s, word); len(got) != 0 {
			t.Errorf("MATCH %s = %v, want none", word, got)
		}
	}
	if _, err := s.GetItem(ctx, first.ItemID); err != nil {
		t.Errorf("GetItem after empty update: %v; the item must stay", err)
	}
}

// TestApplyDocUpdateBlankPartRejected checks that a part of only spaces gives ErrInvalidSegment
// and writes nothing.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateBlankPartRejected(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedSyncSource(t, s)

	_, err := s.ApplyDocUpdate(ctx, testDocUpdate(src, "alpha", "   \n\t "))
	if !errors.Is(err, ErrInvalidSegment) {
		t.Fatalf("err = %v, want ErrInvalidSegment", err)
	}
	for _, table := range []string{"items", "segments", "source_files"} {
		if n := tableCount(ctx, t, s, table); n != 0 {
			t.Errorf("%s = %d, want 0 after the rejected update", table, n)
		}
	}
}

// TestApplyDocUpdateReadOnly checks that a read-only store refuses the write.
//
// @created-by T008
// @spec FR-006
func TestApplyDocUpdateReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if _, err := s.ApplyDocUpdate(t.Context(), DocUpdate{}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ApplyDocUpdate err = %v, want ErrReadOnly", err)
	}
}
