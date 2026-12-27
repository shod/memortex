package store

import (
	"context"
	"testing"
)

// folderSource creates an enabled markdown source and its scope_folders row through the API.
func folderSource(ctx context.Context, t *testing.T, s *Store, name string) (srcID, folderID int64) {
	t.Helper()
	srcID, err := s.UpsertSource(ctx, Source{Kind: "markdown", Name: name, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", name, err)
	}
	folderID, err = s.UpsertScopeFolder(ctx, srcID, "/notes/"+name)
	if err != nil {
		t.Fatalf("UpsertScopeFolder %s: %v", name, err)
	}
	return srcID, folderID
}

// folderDoc applies one markdown file and gives its item one card, so the card copy of the
// item scope can be checked. It returns the item id and the card id.
func folderDoc(ctx context.Context, t *testing.T, s *Store, srcID int64, path, hash, repoRoot string) (itemID, cardID int64) {
	t.Helper()
	u := fileUpdate(srcID, path, hashOf(hash), docHeader(path, "Intro")+"text of "+path)
	u.RepoRoot = repoRoot
	if repoRoot != "" {
		u.Origin = "github.com/acme/" + hash
	}
	res := applyDoc(ctx, t, s, u)
	segs := docSegments(ctx, t, s, res.ItemID)
	if len(segs) != 1 {
		t.Fatalf("%s: %d segments, want 1", path, len(segs))
	}
	if err := execSQL(ctx, s, `INSERT INTO cards(item_id, segment_id, seq, title, summary, occurred_at)
		VALUES (?, ?, 0, ?, 's', '2026-11-01T10:05:00Z')`, res.ItemID, segs[0].ID, "C "+path); err != nil {
		t.Fatalf("insert card for %s: %v", path, err)
	}
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM cards WHERE item_id = ?`, res.ItemID).Scan(&cardID); err != nil {
		t.Fatalf("read card id of %s: %v", path, err)
	}
	return res.ItemID, cardID
}

// repoIDByRoot returns the scope_repos id of the root.
func repoIDByRoot(ctx context.Context, t *testing.T, s *Store, root string) int64 {
	t.Helper()
	repos, err := s.ListScopeRepos(ctx)
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	for _, r := range repos {
		if r.RootPath == root {
			return r.ID
		}
	}
	t.Fatalf("no scope_repos row with root %q", root)
	return 0
}

// TestUpsertScopeFolder checks that the call creates one personal row for a source, returns the
// same id on a second call and that ListScopeFolders returns the rows ordered by id.
//
// @created-by T039
// @spec FR-026
func TestUpsertScopeFolder(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	srcA, idA := folderSource(ctx, t, s, "a")
	if idA == 0 {
		t.Fatal("UpsertScopeFolder returned id 0, want a row id")
	}
	again, err := s.UpsertScopeFolder(ctx, srcA, "/notes/a")
	if err != nil {
		t.Fatalf("second UpsertScopeFolder: %v", err)
	}
	if again != idA {
		t.Errorf("second UpsertScopeFolder id = %d, want %d (same source, same row)", again, idA)
	}
	srcB, idB := folderSource(ctx, t, s, "b")

	got, err := s.ListScopeFolders(ctx)
	if err != nil {
		t.Fatalf("ListScopeFolders: %v", err)
	}
	want := []ScopeFolder{
		{ID: idA, SourceID: srcA, RootPath: "/notes/a", Scope: "personal", Reason: "no match"},
		{ID: idB, SourceID: srcB, RootPath: "/notes/b", Scope: "personal", Reason: "no match"},
	}
	if len(got) != len(want) {
		t.Fatalf("ListScopeFolders = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("folder %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// TestApplyDocUpdateSetsFolderID checks that a new file takes the folder of its source.
//
// @created-by T039
// @spec FR-026
func TestApplyDocUpdateSetsFolderID(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	srcID, folderID := folderSource(ctx, t, s, "notes")
	itemID, _ := folderDoc(ctx, t, s, srcID, "notes/a.md", "aa", "")

	var got int64
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(folder_id, 0) FROM items WHERE id = ?`, itemID).Scan(&got); err != nil {
		t.Fatalf("read folder_id: %v", err)
	}
	if got != folderID || got == 0 {
		t.Errorf("items.folder_id = %d, want the folder of the source (%d)", got, folderID)
	}
}

// scopeFolderWorld builds one team folder source and one personal folder source with four files:
//
//	f1: team folder, no repository          -> team
//	f2: personal folder, team repository    -> team
//	f3: personal folder, personal repository -> personal
//	f4: personal folder, no repository      -> personal
//
// Entity 1 is on cards f1 and f2 (all team), entity 2 on cards f1 and f3. Link f1-f2 joins two
// team cards, link f1-f3 joins a team and a personal card.
type scopeFolderWorld struct {
	teamFolder, personalFolder int64
	repoTeam, repoPersonal     int64
	items                      [4]int64
	cards                      [4]int64
}

func newScopeFolderWorld(ctx context.Context, t *testing.T, s *Store) scopeFolderWorld {
	t.Helper()
	var w scopeFolderWorld
	srcT, folderT := folderSource(ctx, t, s, "team")
	srcP, folderP := folderSource(ctx, t, s, "personal")
	w.teamFolder, w.personalFolder = folderT, folderP
	w.items[0], w.cards[0] = folderDoc(ctx, t, s, srcT, "team/f1.md", "01", "")
	w.items[1], w.cards[1] = folderDoc(ctx, t, s, srcP, "personal/f2.md", "02", "/w/a")
	w.items[2], w.cards[2] = folderDoc(ctx, t, s, srcP, "personal/f3.md", "03", "/w/b")
	w.items[3], w.cards[3] = folderDoc(ctx, t, s, srcP, "personal/f4.md", "04", "")
	w.repoTeam = repoIDByRoot(ctx, t, s, "/w/a")
	w.repoPersonal = repoIDByRoot(ctx, t, s, "/w/b")
	for _, q := range []string{
		`INSERT INTO entities(id, kind, name, display_name) VALUES (1, 'tech', 'e1', 'E1'), (2, 'tech', 'e2', 'E2')`,
	} {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{
			`INSERT INTO card_entities(card_id, entity_id) VALUES (?, 1), (?, 1), (?, 2), (?, 2)`,
			[]any{w.cards[0], w.cards[1], w.cards[0], w.cards[2]},
		},
		{
			`INSERT INTO card_links(src_card_id, dst_card_id) VALUES (?, ?), (?, ?)`,
			[]any{w.cards[0], w.cards[1], w.cards[0], w.cards[2]},
		},
	} {
		if err := execSQL(ctx, s, q.sql, q.args...); err != nil {
			t.Fatalf("seed %q: %v", q.sql, err)
		}
	}
	return w
}

// input is the scope input that makes the team folder and the team repository team.
func (w scopeFolderWorld) input() ScopeInput {
	return ScopeInput{
		BundleState: "ok",
		Repos: []ScopeTarget{
			{ID: w.repoTeam, Origin: "github.com/acme/02", Scope: "team", Reason: "pattern github.com/acme/*"},
			{ID: w.repoPersonal, Origin: "github.com/acme/03", Scope: "personal", Reason: "no match"},
		},
		Folders: []ScopeTarget{
			{ID: w.teamFolder, Scope: "team", Reason: "folder team"},
			{ID: w.personalFolder, Scope: "personal", Reason: "no match"},
		},
	}
}

// TestScopeFolderMarkdownItemScope checks the markdown item rule of R14: team when the folder or
// the repository is team, else personal; segments and cards copy the item; entities and links
// follow the existing rules.
//
// @created-by T039
// @spec FR-026
// @spec FR-028
func TestScopeFolderMarkdownItemScope(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	w := newScopeFolderWorld(ctx, t, s)

	res, err := s.ApplyScope(ctx, w.input())
	if err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if res.Items != 2 || res.Cards != 2 || res.Entities != 1 || res.Links != 1 {
		t.Errorf("result = %+v, want Items 2, Cards 2, Entities 1, Links 1", res)
	}
	wantScope := [4]string{"team", "team", "personal", "personal"}
	for i, want := range wantScope {
		if got := scopeOf(ctx, t, s, "items", w.items[i]); got != want {
			t.Errorf("item f%d scope = %q, want %q", i+1, got, want)
		}
		if got := scopeOf(ctx, t, s, "cards", w.cards[i]); got != want {
			t.Errorf("card f%d scope = %q, want %q", i+1, got, want)
		}
		if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE item_id = ? AND scope <> ?`, w.items[i], want); n != 0 {
			t.Errorf("item f%d: %d segments with a scope other than %q", i+1, n, want)
		}
	}
	if got := scopeOf(ctx, t, s, "entities", 1); got != "team" {
		t.Errorf("entity 1 (team cards only) scope = %q, want team", got)
	}
	if got := scopeOf(ctx, t, s, "entities", 2); got != "personal" {
		t.Errorf("entity 2 (one personal card) scope = %q, want personal", got)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM card_links WHERE scope = 'team'`); n != 1 {
		t.Errorf("team links = %d, want 1 (only the link of two team cards)", n)
	}
}

// TestScopeFolderBackToPersonal checks that a folder that loses its team scope makes its items
// personal again, unless a team repository still holds them.
//
// @created-by T039
// @spec FR-028
func TestScopeFolderBackToPersonal(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	w := newScopeFolderWorld(ctx, t, s)
	if _, err := s.ApplyScope(ctx, w.input()); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	in := w.input()
	in.Folders = []ScopeTarget{
		{ID: w.teamFolder, Scope: "personal", Reason: "no match"},
		{ID: w.personalFolder, Scope: "personal", Reason: "no match"},
	}
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("second ApplyScope: %v", err)
	}
	if got := scopeOf(ctx, t, s, "items", w.items[0]); got != "personal" {
		t.Errorf("item f1 scope after the folder lost team = %q, want personal", got)
	}
	if got := scopeOf(ctx, t, s, "cards", w.cards[0]); got != "personal" {
		t.Errorf("card f1 scope after the folder lost team = %q, want personal", got)
	}
	if got := scopeOf(ctx, t, s, "items", w.items[1]); got != "team" {
		t.Errorf("item f2 scope = %q, want team (its repository is still team)", got)
	}
}

// TestScopeFolderChangeHistory checks that a folder scope change writes one scope_changes row
// with source_kind 'folder' and the folder root as the key, and that a second run with the same
// input changes nothing.
//
// @created-by T039
// @spec FR-027
func TestScopeFolderChangeHistory(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	w := newScopeFolderWorld(ctx, t, s)
	in := w.input()
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}

	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes WHERE source_kind = 'folder'`); n != 1 {
		t.Fatalf("folder scope_changes rows = %d, want 1", n)
	}
	var key, oldScope, newScope, reason string
	if err := s.db.QueryRowContext(ctx,
		`SELECT source_key, old_scope, new_scope, reason FROM scope_changes WHERE source_kind = 'folder'`).
		Scan(&key, &oldScope, &newScope, &reason); err != nil {
		t.Fatalf("read the folder scope change: %v", err)
	}
	if key != "/notes/team" || oldScope != "personal" || newScope != "team" || reason != "folder team" {
		t.Errorf("scope change = (%q, %q -> %q, %q), want (/notes/team, personal -> team, folder team)",
			key, oldScope, newScope, reason)
	}
	folders, err := s.ListScopeFolders(ctx)
	if err != nil {
		t.Fatalf("ListScopeFolders: %v", err)
	}
	for _, f := range folders {
		if f.ID == w.teamFolder && (f.Scope != "team" || f.Reason != "folder team") {
			t.Errorf("team folder row = %+v, want scope team and reason %q", f, "folder team")
		}
	}

	before := scopeSnapshot(ctx, t, s)
	res, err := s.ApplyScope(ctx, in)
	if err != nil {
		t.Fatalf("second ApplyScope: %v", err)
	}
	if res != (ScopeResult{}) {
		t.Errorf("second ApplyScope result = %+v, want no change", res)
	}
	after := scopeSnapshot(ctx, t, s)
	for k, v := range before {
		if after[k] != v {
			t.Errorf("second ApplyScope changed %s: %d -> %d", k, v, after[k])
		}
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes WHERE source_kind = 'folder'`); n != 1 {
		t.Errorf("folder scope_changes rows after the second run = %d, want 1", n)
	}
}

// TestMoveDocSetsScopeAtOnce checks that MoveDoc recomputes the item scope in its transaction:
// a team item moved to a personal source is personal at once, with its segments and cards, and
// a personal item moved to a team folder is team. The move writes no scope_changes row.
//
// @created-by phase-6-review
// @spec FR-027
func TestMoveDocSetsScopeAtOnce(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	teamSrc, teamFolder := folderSource(ctx, t, s, "team")
	personalSrc, personalFolder := folderSource(ctx, t, s, "personal")
	if _, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", Folders: []ScopeTarget{
		{ID: teamFolder, Scope: "team", Reason: "folder team"},
		{ID: personalFolder, Scope: "personal", Reason: "no match"},
	}}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	itemID, cardID := folderDoc(ctx, t, s, teamSrc, "notes/a.md", "aa", "")
	if _, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", Folders: []ScopeTarget{
		{ID: teamFolder, Scope: "team", Reason: "folder team"},
	}}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	segID := docSegments(ctx, t, s, itemID)[0].ID
	if got := scopeOf(ctx, t, s, "cards", cardID); got != "team" {
		t.Fatalf("card scope before the move = %q, want team", got)
	}
	changes := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes`)

	if err := s.MoveDoc(ctx, itemID, personalSrc, "p/a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc to personal: %v", err)
	}
	for table, id := range map[string]int64{"items": itemID, "segments": segID, "cards": cardID} {
		if got := scopeOf(ctx, t, s, table, id); got != "personal" {
			t.Errorf("%s scope right after a move to a personal source = %q, want personal", table, got)
		}
	}

	if err := s.MoveDoc(ctx, itemID, teamSrc, "notes/a.md", "", ""); err != nil {
		t.Fatalf("MoveDoc back to team: %v", err)
	}
	for table, id := range map[string]int64{"items": itemID, "segments": segID, "cards": cardID} {
		if got := scopeOf(ctx, t, s, table, id); got != "team" {
			t.Errorf("%s scope after a move to the team folder = %q, want team", table, got)
		}
	}
	if got := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes`); got != changes {
		t.Errorf("scope_changes rows = %d, want %d (a move writes none)", got, changes)
	}
}

// TestApplyDocUpdateNewRepoFact checks that NewRepoFact is true only for the update that
// inserts the scope_repos row.
//
// @created-by phase-6-review
// @spec FR-026
func TestApplyDocUpdateNewRepoFact(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	srcID, _ := folderSource(ctx, t, s, "notes")
	for i, want := range []bool{true, false} {
		path := []string{"a.md", "b.md"}[i]
		u := fileUpdate(srcID, path, hashOf(path), docHeader(path, "Intro")+"text "+path)
		u.RepoRoot, u.Origin = "/work/app", "github.com/acme/app"
		if got := applyDoc(ctx, t, s, u).NewRepoFact; got != want {
			t.Errorf("file %d: NewRepoFact = %v, want %v", i+1, got, want)
		}
	}
	noRepo := fileUpdate(srcID, "c.md", hashOf("c"), docHeader("c.md", "Intro")+"text c")
	if applyDoc(ctx, t, s, noRepo).NewRepoFact {
		t.Error("a file without a repository root has NewRepoFact = true")
	}
}
