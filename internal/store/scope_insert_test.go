package store

import (
	"context"
	"path/filepath"
	"slices"
	"sort"
	"testing"
	"time"
)

// Test setup convention of this file: to make rows `team` before an insert, the tests use direct
// SQL (`UPDATE <table> SET scope = 'team'`) through setTeam. They do not call ApplyScope: the
// insert-time rules are about the moment between two recomputes, so the fixture must not depend
// on the recompute.

// setTeam sets scope = 'team' on the rows of a table with the given ids.
//
// @created-by T016
func setTeam(ctx context.Context, t *testing.T, s *Store, table string, ids ...int64) {
	t.Helper()
	for _, id := range ids {
		if err := execSQL(ctx, s, "UPDATE "+table+" SET scope = 'team' WHERE id = ?", id); err != nil {
			t.Fatalf("set %s %d team: %v", table, id, err)
		}
	}
}

// itemRepoRoots returns the sorted root paths of the repositories in item_repos of an item.
//
// @created-by T016
func itemRepoRoots(ctx context.Context, t *testing.T, s *Store, itemID int64) []string {
	t.Helper()
	rows, err := s.db.QueryContext(ctx,
		`SELECT r.root_path FROM item_repos ir JOIN scope_repos r ON r.id = ir.repo_id
		 WHERE ir.item_id = ?`, itemID)
	if err != nil {
		t.Fatalf("query item_repos: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var root string
		if err := rows.Scan(&root); err != nil {
			t.Fatalf("scan item_repos: %v", err)
		}
		out = append(out, root)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("item_repos rows: %v", err)
	}
	sort.Strings(out)
	return out
}

// linkScopeOf returns the scope of one stored link and fails when the link is missing.
//
// @created-by T016
func linkScopeOf(ctx context.Context, t *testing.T, s *Store, src, dst int64, relation string) string {
	t.Helper()
	var v string
	err := s.db.QueryRowContext(ctx,
		`SELECT scope FROM card_links WHERE src_card_id = ? AND dst_card_id = ? AND relation = ?`,
		src, dst, relation).Scan(&v)
	if err != nil {
		t.Fatalf("link %d->%d %s: %v", src, dst, relation, err)
	}
	return v
}

// wantLinkScope asserts the scope of one stored link.
//
// @created-by T016
func wantLinkScope(ctx context.Context, t *testing.T, s *Store, src, dst int64, relation, want string) {
	t.Helper()
	if got := linkScopeOf(ctx, t, s, src, dst, relation); got != want {
		t.Errorf("link %d->%d %s scope = %q, want %q", src, dst, relation, got, want)
	}
}

// TestApplyFileUpdateRepoFacts checks that a file update with RepoRoot upserts scope_repos and
// sets items.repo_id, and that an update without RepoRoot leaves repo_id NULL.
//
// @created-by T016
// @spec FR-016
func TestApplyFileUpdateRepoFacts(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedCollectorSource(t, s)

	u := testFileUpdate(src, "/p/in-repo.jsonl", "in-repo", 1)
	u.RepoRoot = "/w/a"
	u.Origin = "github.com/acme/a"
	res, err := s.ApplyFileUpdate(ctx, u)
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	var rootPath, origin, scope string
	var repoID int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT r.id, r.root_path, COALESCE(r.origin, ''), r.scope
		 FROM items i JOIN scope_repos r ON r.id = i.repo_id WHERE i.id = ?`, res.ItemID).
		Scan(&repoID, &rootPath, &origin, &scope); err != nil {
		t.Fatalf("items.repo_id does not point to a scope_repos row: %v", err)
	}
	if rootPath != "/w/a" || origin != "github.com/acme/a" {
		t.Errorf("repository = %q, %q; want /w/a and github.com/acme/a", rootPath, origin)
	}
	if scope != "personal" {
		t.Errorf("new repository scope = %q, want personal", scope)
	}

	// A second update of the same session and a second session in the same repository reuse the row.
	again := testFileUpdate(src, "/p/in-repo.jsonl", "in-repo", 2)
	again.RepoRoot, again.Origin = "/w/a", "github.com/acme/a"
	if _, err := s.ApplyFileUpdate(ctx, again); err != nil {
		t.Fatalf("ApplyFileUpdate again: %v", err)
	}
	u2 := testFileUpdate(src, "/p/in-repo-2.jsonl", "in-repo-2", 1)
	u2.RepoRoot = "/w/a"
	u2.Origin = "github.com/acme/a"
	if _, err := s.ApplyFileUpdate(ctx, u2); err != nil {
		t.Fatalf("ApplyFileUpdate second session: %v", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_repos`); n != 1 {
		t.Errorf("scope_repos rows = %d, want 1", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items WHERE repo_id = ?`, repoID); n != 2 {
		t.Errorf("items of the repository = %d, want 2", n)
	}

	// No RepoRoot: the working folder is outside any repository.
	out, err := s.ApplyFileUpdate(ctx, testFileUpdate(src, "/p/outside.jsonl", "outside", 1))
	if err != nil {
		t.Fatalf("ApplyFileUpdate outside: %v", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items WHERE id = ? AND repo_id IS NULL`, out.ItemID); n != 1 {
		t.Errorf("item outside a repository must have repo_id NULL")
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_repos`); n != 1 {
		t.Errorf("scope_repos rows after the outside item = %d, want 1", n)
	}
}

// TestApplyFileUpdateTouchedRoots checks that TouchedRoots fill item_repos with insert-or-ignore
// semantics and register each touched repository in scope_repos.
//
// @created-by T016
// @spec FR-016
func TestApplyFileUpdateTouchedRoots(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedCollectorSource(t, s)

	u := testFileUpdate(src, "/p/t.jsonl", "touch", 1)
	u.RepoRoot = "/w/a"
	u.Origin = "github.com/acme/a"
	u.TouchedRoots = []TouchedRepo{
		{Root: "/w/a", Origin: "github.com/acme/a"},
		{Root: "/w/b", Origin: "github.com/acme/b"},
	}
	res, err := s.ApplyFileUpdate(ctx, u)
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if got := itemRepoRoots(ctx, t, s, res.ItemID); len(got) != 2 || got[0] != "/w/a" || got[1] != "/w/b" {
		t.Errorf("item_repos roots = %v, want [/w/a /w/b]", got)
	}

	// The next pass repeats one root (ignored) and adds a new one (inserted).
	next := testFileUpdate(src, "/p/t.jsonl", "touch", 2)
	next.RepoRoot, next.Origin = "/w/a", "github.com/acme/a"
	next.TouchedRoots = []TouchedRepo{
		{Root: "/w/b", Origin: "github.com/acme/b"},
		{Root: "/w/c"},
	}
	if _, err := s.ApplyFileUpdate(ctx, next); err != nil {
		t.Fatalf("ApplyFileUpdate second pass: %v", err)
	}
	got := itemRepoRoots(ctx, t, s, res.ItemID)
	if len(got) != 3 || got[0] != "/w/a" || got[1] != "/w/b" || got[2] != "/w/c" {
		t.Errorf("item_repos roots after the second pass = %v, want [/w/a /w/b /w/c]", got)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_repos`); n != 3 {
		t.Errorf("scope_repos rows = %d, want 3", n)
	}
	if n := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM scope_repos WHERE root_path = '/w/c' AND origin IS NULL`); n != 1 {
		t.Errorf("a touched repository without an origin must store origin NULL")
	}
}

// TestApplyFileUpdateTouchedOutsideSticky checks that touched_outside starts 0, becomes 1 when a
// pass touches a file outside any repository, and never goes back to 0.
//
// @created-by T016
// @spec FR-016
func TestApplyFileUpdateTouchedOutsideSticky(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedCollectorSource(t, s)
	flag := func(itemID int64) int {
		t.Helper()
		var v int
		if err := s.db.QueryRowContext(ctx, `SELECT touched_outside FROM items WHERE id = ?`, itemID).Scan(&v); err != nil {
			t.Fatalf("read touched_outside: %v", err)
		}
		return v
	}

	u := testFileUpdate(src, "/p/sticky.jsonl", "sticky", 1)
	res, err := s.ApplyFileUpdate(ctx, u)
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if got := flag(res.ItemID); got != 0 {
		t.Fatalf("touched_outside of a new item = %d, want 0", got)
	}

	u = testFileUpdate(src, "/p/sticky.jsonl", "sticky", 2)
	u.TouchedOutside = true
	if _, err := s.ApplyFileUpdate(ctx, u); err != nil {
		t.Fatalf("ApplyFileUpdate with TouchedOutside: %v", err)
	}
	if got := flag(res.ItemID); got != 1 {
		t.Errorf("touched_outside after a pass that touched a file outside = %d, want 1", got)
	}

	u = testFileUpdate(src, "/p/sticky.jsonl", "sticky", 3)
	u.TouchedOutside = false
	if _, err := s.ApplyFileUpdate(ctx, u); err != nil {
		t.Fatalf("ApplyFileUpdate without TouchedOutside: %v", err)
	}
	if got := flag(res.ItemID); got != 1 {
		t.Errorf("touched_outside after a later pass with false = %d, want 1 (sticky)", got)
	}

	// A new item that touches outside in its first pass starts with 1.
	first := testFileUpdate(src, "/p/sticky2.jsonl", "sticky-2", 1)
	first.TouchedOutside = true
	r2, err := s.ApplyFileUpdate(ctx, first)
	if err != nil {
		t.Fatalf("ApplyFileUpdate first pass outside: %v", err)
	}
	if got := flag(r2.ItemID); got != 1 {
		t.Errorf("touched_outside of a new item that touched outside = %d, want 1", got)
	}
}

// TestNewRowsStartPersonal checks that a new item, segment, card, entity and link start personal.
// This already holds through the column default; the test guards it for T020.
//
// @created-by T016
// @spec FR-016
func TestNewRowsStartPersonal(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedCollectorSource(t, s)

	u := testFileUpdate(src, "/p/new.jsonl", "new-rows", 1)
	u.RepoRoot = "/w/a"
	u.Origin = "github.com/acme/a"
	res, err := s.ApplyFileUpdate(ctx, u)
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	if got := scopeOf(ctx, t, s, "items", res.ItemID); got != "personal" {
		t.Errorf("new item scope = %q, want personal", got)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE item_id = ? AND scope = 'personal'`, res.ItemID); n != 1 {
		t.Errorf("personal segments of the new item = %d, want 1", n)
	}

	a, err := s.CreateCard(ctx, validCard(res.ItemID))
	if err != nil {
		t.Fatalf("CreateCard a: %v", err)
	}
	second := validCard(res.ItemID)
	second.Seq = 1
	second.Title = "Second title"
	b, err := s.CreateCard(ctx, second)
	if err != nil {
		t.Fatalf("CreateCard b: %v", err)
	}
	if got := scopeOf(ctx, t, s, "cards", a); got != "personal" {
		t.Errorf("new card scope = %q, want personal", got)
	}
	eid, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: "alpha"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	if got := scopeOf(ctx, t, s, "entities", eid); got != "personal" {
		t.Errorf("new entity scope = %q, want personal", got)
	}
	if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: a, DstCardID: b, Relation: "related", Origin: "auto"}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}
	wantLinkScope(ctx, t, s, a, b, "related", "personal")
}

// TestApplyCardResultCardTakesItemScope checks that a card from ApplyCardResult takes the
// current scope of its item: team for a team item, personal for a personal item.
//
// @created-by T016
// @spec FR-016
func TestApplyCardResultCardTakesItemScope(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "work")

	teamBatch := graphBatch(ctx, t, s, src, "team-item", nil, 0)
	setTeam(ctx, t, s, "items", teamBatch.ItemID)
	personalBatch := graphBatch(ctx, t, s, src, "personal-item", nil, 0)

	teamCard := applyGraph(ctx, t, s, teamBatch, answerCard("Team card", ""))
	personalCard := applyGraph(ctx, t, s, personalBatch, answerCard("Personal card", ""))

	if got := scopeOf(ctx, t, s, "cards", teamCard); got != "team" {
		t.Errorf("card of a team item scope = %q, want team", got)
	}
	if got := scopeOf(ctx, t, s, "cards", personalCard); got != "personal" {
		t.Errorf("card of a personal item scope = %q, want personal", got)
	}
}

// TestPersonalCardMakesTeamEntityPersonal checks the entity rule in the same transaction as the
// card link: a personal card linked to a team entity makes the entity personal; a team card keeps
// a team entity team. It covers LinkCardEntity and the entities of ApplyCardResult.
//
// @created-by T016
// @spec FR-016
func TestPersonalCardMakesTeamEntityPersonal(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "work")

	newEntity := func(name string) int64 {
		t.Helper()
		id, err := s.UpsertEntity(ctx, Entity{Kind: "tech", Name: name})
		if err != nil {
			t.Fatalf("UpsertEntity %s: %v", name, err)
		}
		setTeam(ctx, t, s, "entities", id)
		return id
	}

	// LinkCardEntity: a personal card makes the entity personal.
	item, err := s.CreateItem(ctx, Item{SourceID: src, ExternalID: "ent-1", Kind: "session", OccurredAt: collectorBase})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	personalCard, err := s.CreateCard(ctx, validCard(item))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	teamCardInput := validCard(item)
	teamCardInput.Seq = 1
	teamCardInput.Title = "Team title"
	teamCard, err := s.CreateCard(ctx, teamCardInput)
	if err != nil {
		t.Fatalf("CreateCard team: %v", err)
	}
	setTeam(ctx, t, s, "cards", teamCard)

	byPersonal := newEntity("by-personal")
	if err := s.LinkCardEntity(ctx, personalCard, byPersonal); err != nil {
		t.Fatalf("LinkCardEntity personal: %v", err)
	}
	if got := scopeOf(ctx, t, s, "entities", byPersonal); got != "personal" {
		t.Errorf("team entity linked to a personal card: scope = %q, want personal", got)
	}
	byTeam := newEntity("by-team")
	if err := s.LinkCardEntity(ctx, teamCard, byTeam); err != nil {
		t.Fatalf("LinkCardEntity team: %v", err)
	}
	if got := scopeOf(ctx, t, s, "entities", byTeam); got != "team" {
		t.Errorf("team entity linked to a team card: scope = %q, want team", got)
	}

	// ApplyCardResult: the card of a personal item mentions a team entity.
	viaResult := newEntity("via-result")
	b := graphBatch(ctx, t, s, src, "ent-2", nil, 0)
	applyGraph(ctx, t, s, b, entityCard("Mentions entity", "via-result"))
	if got := scopeOf(ctx, t, s, "entities", viaResult); got != "personal" {
		t.Errorf("team entity mentioned by a personal card from ApplyCardResult: scope = %q, want personal", got)
	}
}

// TestUpsertCardLinkScope checks that a link made by UpsertCardLink is team only when both cards
// are team, for related/auto and for the supersedes relation.
//
// @created-by T016
// @spec FR-016
func TestUpsertCardLinkScope(t *testing.T) {
	cases := []struct {
		name         string
		teamA, teamB bool
		want         string
	}{
		{"both team", true, true, "team"},
		{"team and personal", true, false, "personal"},
		{"personal and team", false, true, "personal"},
		{"both personal", false, false, "personal"},
	}
	for _, c := range cases {
		for _, rel := range []string{"related", "supersedes"} {
			t.Run(c.name+" "+rel, func(t *testing.T) {
				ctx := t.Context()
				s, itemID := openCardsStore(t)
				a, b := seedTwoCards(t, s, itemID)
				if c.teamA {
					setTeam(ctx, t, s, "cards", a)
				}
				if c.teamB {
					setTeam(ctx, t, s, "cards", b)
				}
				if err := s.UpsertCardLink(ctx, CardLink{SrcCardID: a, DstCardID: b, Relation: rel, Origin: "auto"}); err != nil {
					t.Fatalf("UpsertCardLink: %v", err)
				}
				wantLinkScope(ctx, t, s, a, b, rel, c.want)
			})
		}
	}
}

// TestApplyCardResultAutoLinkScope checks the related/auto links of ApplyCardResult (shared
// entities): both directions are team when both cards are team, and personal when the new card
// or the old card is personal.
//
// @created-by T016
// @spec FR-016
func TestApplyCardResultAutoLinkScope(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "work")

	b1 := graphBatch(ctx, t, s, src, "al-1", nil, 0)
	b2 := graphBatch(ctx, t, s, src, "al-2", nil, 1)
	b3 := graphBatch(ctx, t, s, src, "al-3", nil, 2)
	setTeam(ctx, t, s, "items", b1.ItemID, b2.ItemID) // item 3 stays personal

	c1 := applyGraph(ctx, t, s, b1, entityCard("First", "alpha", "beta"))
	c2 := applyGraph(ctx, t, s, b2, entityCard("Second", "alpha", "beta"))
	c3 := applyGraph(ctx, t, s, b3, entityCard("Third", "alpha", "beta"))

	for _, p := range [][2]int64{{c1, c2}, {c2, c1}} {
		wantLinkScope(ctx, t, s, p[0], p[1], "related", "team")
	}
	for _, p := range [][2]int64{{c3, c1}, {c1, c3}, {c3, c2}, {c2, c3}} {
		wantLinkScope(ctx, t, s, p[0], p[1], "related", "personal")
	}
}

// TestRecordScanVerdictLinkScope checks that supersedes and conflicts links of a contradiction
// verdict are team only when both cards are team.
//
// @created-by T016
// @spec FR-016
func TestRecordScanVerdictLinkScope(t *testing.T) {
	for _, tc := range []struct {
		name     string
		teamBoth bool
		want     string
	}{
		{"both team", true, "team"},
		{"one personal", false, "personal"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			g := newCDSeed(t)
			older := g.card("Use A", "we use A", g.projectID, 0)
			newer := g.card("Use B", "we use B instead", g.projectID, 10)
			setTeam(ctx, t, g.s, "cards", newer.ID)
			if tc.teamBoth {
				setTeam(ctx, t, g.s, "cards", older.ID)
			}

			if err := g.s.RecordScan(ctx, scanResult(older, newer, "supersedes")); err != nil {
				t.Fatalf("RecordScan supersedes: %v", err)
			}
			wantLinkScope(ctx, t, g.s, newer.ID, older.ID, "supersedes", tc.want)

			other := g.card("Use C", "we use C", g.projectID, 20)
			if tc.teamBoth {
				setTeam(ctx, t, g.s, "cards", other.ID)
			}
			if err := g.s.RecordScan(ctx, scanResult(other, newer, "conflicts")); err != nil {
				t.Fatalf("RecordScan conflicts: %v", err)
			}
			// The conflict makes two links, one in each direction.
			wantLinkScope(ctx, t, g.s, other.ID, newer.ID, "conflicts", tc.want)
			wantLinkScope(ctx, t, g.s, newer.ID, other.ID, "conflicts", tc.want)
		})
	}
}

// TestRecordOutcomeLinkScope checks the links of RecordOutcome. The cards of a new outcome item
// start personal, so every outcome link is personal at insert time, also the links to a team
// session card (both cards must be team). The case "outcome link is team" cannot be reached
// through the public API: the item is new, so its cards are always personal.
//
// This test already passes; it guards the rule for T020.
//
// @created-by T016
// @spec FR-016
func TestRecordOutcomeLinkScope(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	pid, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := seedSessionCard(ctx, t, s, pid, "s1", outcomeAt.Add(-48*time.Hour), Entity{Kind: "topic", Name: "storage"})
	setTeam(ctx, t, s, "cards", sess)

	ids, err := s.RecordOutcome(ctx, outcomeRecord("scribe", "a"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	dec := ids.DecisionCardIDs[0]
	for _, p := range [][2]int64{
		{ids.OutcomeCardID, dec},
		{dec, ids.OutcomeCardID},
		{ids.OutcomeCardID, sess},
		{sess, ids.OutcomeCardID},
	} {
		wantLinkScope(ctx, t, s, p[0], p[1], "related", "personal")
	}
}

// TestApplyImportLinkScope checks the manual links of a sync import: a link is team only when both
// cards are team, for a link whose cards are both here (replaceImportedLinksTx saves it as pending and
// resolvePendingLinksTx makes it) and for a link whose target arrives in a later run.
//
// @created-by T016
// @spec FR-016
func TestApplyImportLinkScope(t *testing.T) {
	cardID := func(ctx context.Context, t *testing.T, s *Store, n int) int64 {
		t.Helper()
		var id int64
		if err := s.db.QueryRowContext(ctx, `SELECT id FROM cards WHERE origin = ? AND uid = ?`,
			foreignInstanceID, importUID(n)).Scan(&id); err != nil {
			t.Fatalf("card %d: %v", n, err)
		}
		return id
	}

	t.Run("direct link of two team cards", func(t *testing.T) {
		ctx := t.Context()
		s := openImportStore(t)
		if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
			t.Fatalf("ApplyImport: %v", err)
		}
		setTeam(ctx, t, s, "cards", cardID(ctx, t, s, 1), cardID(ctx, t, s, 2))

		changed := importBatch("alpha")
		changed.Cards = changed.Cards[:1]
		changed.Files = nil
		changed.Cards[0].Hash = "hash-1-v2"
		changed.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
		if _, err := s.ApplyImport(ctx, changed); err != nil {
			t.Fatalf("ApplyImport changed: %v", err)
		}
		wantLinkScope(ctx, t, s, cardID(ctx, t, s, 1), cardID(ctx, t, s, 2), "fixes", "team")
	})

	t.Run("direct link with a personal card", func(t *testing.T) {
		ctx := t.Context()
		s := openImportStore(t)
		if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
			t.Fatalf("ApplyImport: %v", err)
		}
		setTeam(ctx, t, s, "cards", cardID(ctx, t, s, 1)) // card 2 stays personal

		changed := importBatch("alpha")
		changed.Cards = changed.Cards[:1]
		changed.Files = nil
		changed.Cards[0].Hash = "hash-1-v2"
		changed.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
		if _, err := s.ApplyImport(ctx, changed); err != nil {
			t.Fatalf("ApplyImport changed: %v", err)
		}
		wantLinkScope(ctx, t, s, cardID(ctx, t, s, 1), cardID(ctx, t, s, 2), "fixes", "personal")
	})

	t.Run("pending link resolved for two team cards", func(t *testing.T) {
		ctx := t.Context()
		s := openImportStore(t)
		first := importBatch("alpha")
		first.Cards = first.Cards[:2]
		first.Files = first.Files[:2]
		if _, err := s.ApplyImport(ctx, first); err != nil {
			t.Fatalf("ApplyImport first: %v", err)
		}
		setTeam(ctx, t, s, "cards", cardID(ctx, t, s, 1), cardID(ctx, t, s, 2))

		// Card 1 changes and points to card 3, which is not here yet: the link waits.
		pending := importBatch("alpha")
		pending.Cards = pending.Cards[:1]
		pending.Files = nil
		pending.Cards[0].Hash = "hash-1-v2"
		pending.Cards[0].Links = []ImportLink{{Relation: "continues", UID: importUID(3), Origin: foreignInstanceID}}
		if _, err := s.ApplyImport(ctx, pending); err != nil {
			t.Fatalf("ApplyImport pending: %v", err)
		}
		// Card 3 arrives personal: the resolved link has a personal end.
		third := importBatch("alpha")
		third.Cards = third.Cards[2:3]
		third.Files = third.Files[2:3]
		if _, err := s.ApplyImport(ctx, third); err != nil {
			t.Fatalf("ApplyImport third: %v", err)
		}
		wantLinkScope(ctx, t, s, cardID(ctx, t, s, 1), cardID(ctx, t, s, 3), "continues", "personal")
	})
}

// TestApplyFileUpdateRepoChangeAcrossPasses checks that a later pass never replaces the stored
// repository of an item. The later repository joins item_repos, so a personal repository keeps
// the session personal in either order, and a session that stays in one team repository is team.
//
// @created-by review-phase-3
// @spec FR-014, FR-016
func TestApplyFileUpdateRepoChangeAcrossPasses(t *testing.T) {
	const personalRoot, teamRoot = "/w/p", "/w/t"
	tests := []struct {
		name         string
		first, next  string
		wantRepo     string
		wantItemRepo []string
		wantScope    string
		wantNewFacts bool
	}{
		{"personal then team", personalRoot, teamRoot, personalRoot, []string{personalRoot, teamRoot}, "personal", true},
		{"team then personal", teamRoot, personalRoot, teamRoot, []string{personalRoot, teamRoot}, "personal", true},
		{"team in both passes", teamRoot, teamRoot, teamRoot, []string{teamRoot}, "team", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			src := seedCollectorSource(t, s)
			u := testFileUpdate(src, "/p/s.jsonl", "s", 1)
			u.RepoRoot, u.Origin = tt.first, "github.com/acme/"+filepath.Base(tt.first)
			res, err := s.ApplyFileUpdate(ctx, u)
			if err != nil {
				t.Fatalf("first pass: %v", err)
			}
			if !res.NewRepoFacts {
				t.Error("first pass: NewRepoFacts = false, want true")
			}
			u2 := testFileUpdate(src, "/p/s.jsonl", "s", 2)
			u2.RepoRoot, u2.Origin = tt.next, "github.com/acme/"+filepath.Base(tt.next)
			res2, err := s.ApplyFileUpdate(ctx, u2)
			if err != nil {
				t.Fatalf("second pass: %v", err)
			}
			if res2.NewRepoFacts != tt.wantNewFacts {
				t.Errorf("second pass NewRepoFacts = %v, want %v", res2.NewRepoFacts, tt.wantNewFacts)
			}
			var repoRoot string
			if err := s.db.QueryRowContext(ctx,
				`SELECT r.root_path FROM items i JOIN scope_repos r ON r.id = i.repo_id WHERE i.id = ?`,
				res.ItemID).Scan(&repoRoot); err != nil {
				t.Fatalf("read repo_id: %v", err)
			}
			if repoRoot != tt.wantRepo {
				t.Errorf("repo_id repository = %q, want %q", repoRoot, tt.wantRepo)
			}
			if got := itemRepoRoots(ctx, t, s, res.ItemID); !slices.Equal(got, tt.wantItemRepo) {
				t.Errorf("item_repos = %v, want %v", got, tt.wantItemRepo)
			}
			repos, err := s.ListScopeRepos(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var targets []ScopeTarget
			for _, r := range repos {
				sc := "personal"
				if r.RootPath == teamRoot {
					sc = "team"
				}
				targets = append(targets, ScopeTarget{ID: r.ID, Origin: r.Origin, Scope: sc, Reason: "test"})
			}
			if _, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", Repos: targets}); err != nil {
				t.Fatalf("ApplyScope: %v", err)
			}
			if got := scopeOf(ctx, t, s, "items", res.ItemID); got != tt.wantScope {
				t.Errorf("item scope = %q, want %q", got, tt.wantScope)
			}
		})
	}
}

// TestApplyFileUpdateNewRepoFactsOnlyOnce checks that a pass that repeats stored facts reports
// none, and that touched_outside changing from 0 to 1 is a new fact.
//
// @created-by review-phase-3
// @spec FR-016
func TestApplyFileUpdateNewRepoFactsOnlyOnce(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedCollectorSource(t, s)
	u := testFileUpdate(src, "/p/s.jsonl", "s", 1)
	u.RepoRoot = "/w/a"
	if _, err := s.ApplyFileUpdate(ctx, u); err != nil {
		t.Fatal(err)
	}
	u2 := testFileUpdate(src, "/p/s.jsonl", "s", 2)
	u2.RepoRoot = "/w/a"
	res, err := s.ApplyFileUpdate(ctx, u2)
	if err != nil {
		t.Fatal(err)
	}
	if res.NewRepoFacts {
		t.Error("repeated facts: NewRepoFacts = true, want false")
	}
	u3 := testFileUpdate(src, "/p/s.jsonl", "s", 3)
	u3.TouchedOutside = true
	if res, err = s.ApplyFileUpdate(ctx, u3); err != nil {
		t.Fatal(err)
	}
	if !res.NewRepoFacts {
		t.Error("touched_outside 0 to 1: NewRepoFacts = false, want true")
	}
	u4 := testFileUpdate(src, "/p/s.jsonl", "s", 4)
	u4.TouchedOutside = true
	if res, err = s.ApplyFileUpdate(ctx, u4); err != nil {
		t.Fatal(err)
	}
	if res.NewRepoFacts {
		t.Error("touched_outside already set: NewRepoFacts = true, want false")
	}
}
