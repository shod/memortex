package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

// moveSource creates an enabled markdown source with a scope_folders row and returns both ids.
func moveSource(ctx context.Context, t *testing.T, s *Store, name string) (srcID, folderID int64) {
	t.Helper()
	srcID, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: name, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", name, err)
	}
	at := formatTime(collectorBase)
	if err := execSQL(ctx, s, `INSERT INTO scope_folders(source_id, root_path, scope, reason, first_seen_at, checked_at)
		VALUES (?, ?, 'personal', 'no match', ?, ?)`, srcID, "/notes/"+name, at, at); err != nil {
		t.Fatalf("insert scope_folders: %v", err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM scope_folders WHERE source_id = ?`, srcID).Scan(&folderID); err != nil {
		t.Fatalf("read scope_folders id: %v", err)
	}
	return srcID, folderID
}

// fileUpdate builds an update for a file at path with the given file hash and part texts.
func fileUpdate(srcID int64, path, hash string, texts ...string) DocUpdate {
	u := testDocUpdate(srcID, texts...)
	u.Path = path
	u.File.Path = path
	u.File.FileHash = hash
	return u
}

// docHeader builds the header of a doc part like internal/collector/markdown does:
// a File line, a Section line and an empty line.
func docHeader(path, section string) string {
	return "File: " + path + "\nSection: " + section + "\n\n"
}

// hashOf returns a valid file hash made from one repeated byte pair.
func hashOf(b string) string { return "sha256:" + strings.Repeat(b, 32) }

// queryString reads one string value and fails the test on an error.
func queryString(ctx context.Context, t *testing.T, s *Store, q string, args ...any) string {
	t.Helper()
	var v string
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&v); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return v
}

// staleAt returns items.stale_at of the item; an empty string stands for NULL.
func staleAt(ctx context.Context, t *testing.T, s *Store, itemID int64) string {
	t.Helper()
	return queryString(ctx, t, s, `SELECT COALESCE(stale_at, '') FROM items WHERE id = ?`, itemID)
}

// TestMoveDocKeepsItemSegmentsAndCards checks that a move in the same source keeps the item
// id, the segments and the cards, changes the path and the url, and writes no scope_changes row.
//
// @created-by T023
// @spec FR-008
func TestMoveDocKeepsItemSegmentsAndCards(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	res := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"), "alpha text", "beta text"))
	segs := docSegments(ctx, t, s, res.ItemID)
	docCard(ctx, t, s, res.ItemID, segs[0].ID, "Kumquat")
	changes := tableCount(ctx, t, s, "scope_changes")

	if err := s.MoveDoc(ctx, res.ItemID, src, "sub/a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc: %v", err)
	}

	if got := itemURL(ctx, t, s, res.ItemID); got != "sub/a.md" {
		t.Errorf("items.url = %q, want sub/a.md", got)
	}
	f, err := s.GetSourceFile(ctx, src, "sub/a.md")
	if err != nil {
		t.Fatalf("GetSourceFile sub/a.md: %v", err)
	}
	if f.ItemID == nil || *f.ItemID != res.ItemID {
		t.Errorf("source file item = %v, want %d", f.ItemID, res.ItemID)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM source_files WHERE source_id = ? AND path = 'a.md'`, src); n != 0 {
		t.Errorf("old source file rows = %d, want 0", n)
	}
	if got := docSegments(ctx, t, s, res.ItemID); len(got) != 2 {
		t.Errorf("segments = %d, want 2", len(got))
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ?`, res.ItemID); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
	if n := tableCount(ctx, t, s, "scope_changes"); n != changes {
		t.Errorf("scope_changes rows = %d, want %d (a move writes none)", n, changes)
	}
}

// TestMoveDocToAnotherSource checks that the item changes its source and its folder_id.
//
// @created-by T023
// @spec FR-008
func TestMoveDocToAnotherSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	srcA, _ := moveSource(ctx, t, s, "a")
	srcB, folderB := moveSource(ctx, t, s, "b")
	res := applyDoc(ctx, t, s, fileUpdate(srcA, "a.md", hashOf("ab"), "alpha text"))

	if err := s.MoveDoc(ctx, res.ItemID, srcB, "b.md", "", ""); err != nil {
		t.Fatalf("MoveDoc: %v", err)
	}

	var gotSrc, gotFolder int64
	if err := s.db.QueryRowContext(ctx, `SELECT source_id, folder_id FROM items WHERE id = ?`, res.ItemID).Scan(&gotSrc, &gotFolder); err != nil {
		t.Fatalf("read item: %v", err)
	}
	if gotSrc != srcB || gotFolder != folderB {
		t.Errorf("item source/folder = %d/%d, want %d/%d", gotSrc, gotFolder, srcB, folderB)
	}
	if _, err := s.GetSourceFile(ctx, srcB, "b.md"); err != nil {
		t.Errorf("GetSourceFile in the new source: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM source_files WHERE source_id = ?`, srcA); n != 0 {
		t.Errorf("source files left in the old source = %d, want 0", n)
	}
}

// TestMoveDocRepoRoot checks that repoRoot sets items.repo_id and an empty repoRoot sets NULL.
//
// @created-by T023
// @spec FR-008
func TestMoveDocRepoRoot(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	res := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"), "alpha text"))

	if err := s.MoveDoc(ctx, res.ItemID, src, "r/a.md", "/work/app", "github.com/acme/app"); err != nil {
		t.Fatalf("MoveDoc with a repository: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items i JOIN scope_repos r ON r.id = i.repo_id
		WHERE i.id = ? AND r.root_path = '/work/app'`, res.ItemID); n != 1 {
		t.Errorf("items joined to the repository = %d, want 1", n)
	}

	if err := s.MoveDoc(ctx, res.ItemID, src, "a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc without a repository: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE id = ? AND repo_id IS NULL`, res.ItemID); n != 1 {
		t.Error("repo_id is not NULL after a move with an empty repoRoot")
	}
}

// TestMoveDocRewritesSegmentHeader checks that a move rewrites the File line of each segment
// and its content_hash, so the next update at the new path keeps every segment and its cards.
// Phase 3 review finding: content_hash covers the File line.
//
// @created-by T023
// @spec FR-008
func TestMoveDocRewritesSegmentHeader(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	body1, body2 := "alpha body", "beta body"
	res := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"),
		docHeader("a.md", "One")+body1, docHeader("a.md", "Two")+body2))
	segs := docSegments(ctx, t, s, res.ItemID)
	docCard(ctx, t, s, res.ItemID, segs[0].ID, "Pomelo")

	if err := s.MoveDoc(ctx, res.ItemID, src, "sub/a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc: %v", err)
	}

	moved := docSegments(ctx, t, s, res.ItemID)
	if len(moved) != 2 {
		t.Fatalf("segments after the move = %d, want 2", len(moved))
	}
	for i, g := range moved {
		if !strings.HasPrefix(g.Text, "File: sub/a.md\n") || strings.Contains(g.Text, "File: a.md") {
			t.Errorf("segment %d text = %q, want the new File line", i, g.Text)
		}
		if g.ContentHash != sha256Hex(g.Text) {
			t.Errorf("segment %d content_hash does not match the new text", i)
		}
	}

	again := fileUpdate(src, "sub/a.md", hashOf("ab"),
		docHeader("sub/a.md", "One")+body1, docHeader("sub/a.md", "Two")+body2)
	again.ExternalID = res.ExternalID
	res2 := applyDoc(ctx, t, s, again)
	if res2.Kept != 2 || res2.Added != 0 || res2.Deleted != 0 || res2.CardsDeleted != 0 {
		t.Errorf("update after the move = %+v, want Kept 2, Added 0, Deleted 0, CardsDeleted 0", res2)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ?`, res.ItemID); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
}

// TestMarkDocsStaleKeepsCards checks that the marked files are gone, their items are stale and
// every card stays.
//
// @created-by T023
// @spec FR-008
func TestMarkDocsStaleKeepsCards(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	r1 := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"), "alpha text"))
	r2 := applyDoc(ctx, t, s, fileUpdate(src, "b.md", hashOf("cd"), "beta text"))
	docCard(ctx, t, s, r1.ItemID, docSegments(ctx, t, s, r1.ItemID)[0].ID, "Lychee")
	at := collectorBase.Add(time.Hour)

	n, err := s.MarkDocsStale(ctx, src, []string{"a.md"}, at)
	if err != nil {
		t.Fatalf("MarkDocsStale: %v", err)
	}
	if n != 1 {
		t.Errorf("marked = %d, want 1", n)
	}
	f, err := s.GetSourceFile(ctx, src, "a.md")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if f.State != "gone" {
		t.Errorf("a.md state = %q, want gone", f.State)
	}
	if got := staleAt(ctx, t, s, r1.ItemID); got != formatTime(at) {
		t.Errorf("stale_at = %q, want %q", got, formatTime(at))
	}
	if got := staleAt(ctx, t, s, r2.ItemID); got != "" {
		t.Errorf("the other item has stale_at = %q, want NULL", got)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE item_id = ?`, r1.ItemID); n != 1 {
		t.Errorf("cards = %d, want 1 (a stale item keeps its cards)", n)
	}
}

// TestFindDocByHash checks that only a gone file or a stale item is found, and that the oldest
// one wins when several have the same hash and none has the asked base name.
//
// @created-by T023
// @spec FR-008
func TestFindDocByHash(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	hash := hashOf("e1")
	oldest := applyDoc(ctx, t, s, fileUpdate(src, "dir1/notes.md", hash, "same body"))
	applyDoc(ctx, t, s, fileUpdate(src, "dir2/other.md", hash, "same body"))

	if _, ok, err := s.FindDocByHash(ctx, hash, "x.md"); err != nil || ok {
		t.Fatalf("active files: ok = %v, err = %v, want not found and no error", ok, err)
	}
	if _, err := s.MarkDocsStale(ctx, src, []string{"dir1/notes.md", "dir2/other.md"}, collectorBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkDocsStale: %v", err)
	}

	ref, ok, err := s.FindDocByHash(ctx, hash, "x.md")
	if err != nil || !ok {
		t.Fatalf("FindDocByHash: ok = %v, err = %v, want found", ok, err)
	}
	if ref.ItemID != oldest.ItemID || ref.SourceID != src || ref.Path != "dir1/notes.md" || !ref.Gone {
		t.Errorf("ref = %+v, want the oldest item %d at dir1/notes.md, gone", ref, oldest.ItemID)
	}
	if _, ok, err := s.FindDocByHash(ctx, hashOf("ff"), "x.md"); err != nil || ok {
		t.Errorf("unknown hash: ok = %v, err = %v, want not found and no error", ok, err)
	}
}

// TestMoveDocRevivesStaleItem checks that a move clears stale_at and makes the file active.
//
// @created-by T023
// @spec FR-008
func TestMoveDocRevivesStaleItem(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	res := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"), "alpha text"))
	if _, err := s.MarkDocsStale(ctx, src, []string{"a.md"}, collectorBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkDocsStale: %v", err)
	}

	if err := s.MoveDoc(ctx, res.ItemID, src, "moved/a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc: %v", err)
	}

	if got := staleAt(ctx, t, s, res.ItemID); got != "" {
		t.Errorf("stale_at = %q after the move, want NULL", got)
	}
	f, err := s.GetSourceFile(ctx, src, "moved/a.md")
	if err != nil {
		t.Fatalf("GetSourceFile: %v", err)
	}
	if f.State != "active" {
		t.Errorf("moved file state = %q, want active", f.State)
	}
}

// TestDisableMarkdownSource checks that the source is disabled, all its files are gone and
// all its items are stale, and that another source is not touched.
//
// @created-by T023
// @spec FR-008
func TestDisableMarkdownSource(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	other, _ := moveSource(ctx, t, s, "b")
	r1 := applyDoc(ctx, t, s, fileUpdate(src, "a.md", hashOf("ab"), "alpha text"))
	r2 := applyDoc(ctx, t, s, fileUpdate(src, "b.md", hashOf("cd"), "beta text"))
	r3 := applyDoc(ctx, t, s, fileUpdate(other, "c.md", hashOf("ef"), "gamma text"))
	at := collectorBase.Add(time.Hour)

	if err := s.DisableMarkdownSource(ctx, src, at); err != nil {
		t.Fatalf("DisableMarkdownSource: %v", err)
	}

	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE id = ? AND enabled = 0`, src); n != 1 {
		t.Error("the source is still enabled")
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM source_files WHERE source_id = ? AND state = 'gone'`, src); n != 2 {
		t.Errorf("gone files = %d, want 2", n)
	}
	for _, id := range []int64{r1.ItemID, r2.ItemID} {
		if got := staleAt(ctx, t, s, id); got != formatTime(at) {
			t.Errorf("item %d stale_at = %q, want %q", id, got, formatTime(at))
		}
	}
	if got := staleAt(ctx, t, s, r3.ItemID); got != "" {
		t.Errorf("an item of another source has stale_at = %q, want NULL", got)
	}
}

// TestFindDocByHashPrefersSameName checks that a gone file with the asked base name wins over
// an older gone file with the same hash and another name.
//
// @created-by T023
// @spec FR-008
func TestFindDocByHashPrefersSameName(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src, _ := moveSource(ctx, t, s, "a")
	hash := hashOf("dd")
	applyDoc(ctx, t, s, fileUpdate(src, "dir1/old.md", hash, "same body"))
	want := applyDoc(ctx, t, s, fileUpdate(src, "dir2/wanted.md", hash, "same body"))
	if _, err := s.MarkDocsStale(ctx, src, []string{"dir1/old.md", "dir2/wanted.md"}, collectorBase.Add(time.Hour)); err != nil {
		t.Fatalf("MarkDocsStale: %v", err)
	}

	ref, ok, err := s.FindDocByHash(ctx, hash, "wanted.md")
	if err != nil || !ok {
		t.Fatalf("FindDocByHash: ok = %v, err = %v, want found", ok, err)
	}
	if ref.ItemID != want.ItemID || ref.Path != "dir2/wanted.md" {
		t.Errorf("ref = %+v, want the newer item %d with the same base name", ref, want.ItemID)
	}
}
