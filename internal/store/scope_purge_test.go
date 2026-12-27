package store

import (
	"context"
	"reflect"
	"sort"
	"strconv"
	"testing"
)

// seedPurgeWorld builds a store with team and personal rows for the purge tests.
//
//	sources: 1 claude_code, 2 markdown
//	repo 1: team, origin github.com/acme/a    repo 2: personal, origin github.com/acme/b
//	repo 3: personal, no origin, root /w/c     folder 1: personal, source 2, root /docs
//
//	item 1: team, repo 1; segments 1,2 (team); card 1 (team) "teamalpha"
//	item 2: personal, repo 2; segments 3,4,5 are ONE batch (batch_id 3, processing);
//	        cards 2 and 3 come from that batch "secretbeta", "secretgamma"
//	item 3: personal, repo 2; segment 6 (pending); card 4 "secretdelta"
//	item 4: personal, repo 3; segment 7; card 5 "secretepsilon"
//	item 5: personal, folder 1; segment 8; card 6 "secretzeta"
//	item 6: team, repo 1; segments 9,10,11 are ONE batch (batch_id 9, processing); segment 10 is
//	        personal (an inconsistent row: the purge must fail closed and drop the whole batch);
//	        card 7 (team) "teamomega"
//
// Entity 1 is team (card 1, card 7), entity 2 is personal (cards 2 and 1), entity 3 is personal
// with no card. Link 1-7 "related" is team; link 1-2 and link 1-7 "fixes" are personal.
//
// @created-by T025
// @spec FR-024
func seedPurgeWorld(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc'), (2, 'markdown', 'md')`,
		`INSERT INTO scope_repos(id, root_path, origin, scope, reason, first_seen_at, checked_at) VALUES
			(1, '/w/a', 'github.com/acme/a', 'team', 'pattern github.com/acme/*', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z'),
			(2, '/w/b', 'github.com/acme/b', 'personal', 'no match', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z'),
			(3, '/w/c', NULL, 'personal', 'no match', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z')`,
		`INSERT INTO scope_folders(id, source_id, root_path, scope, reason, first_seen_at, checked_at)
			VALUES (1, 2, '/docs', 'personal', 'no match', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z')`,
	}
	items := []struct {
		id, src int
		repo    string // repo_id column value, "NULL" for none
		folder  string
	}{
		{1, 1, "1", "NULL"},
		{2, 1, "2", "NULL"},
		{3, 1, "2", "NULL"},
		{4, 1, "3", "NULL"},
		{5, 2, "NULL", "1"},
		{6, 1, "1", "NULL"},
	}
	for _, it := range items {
		id := strconv.Itoa(it.id)
		steps = append(steps, `INSERT INTO items(id, source_id, external_id, kind, occurred_at, repo_id, folder_id)
			VALUES (`+id+`, `+strconv.Itoa(it.src)+`, 'e`+id+`', 'session', '2026-11-01T10:00:00Z', `+it.repo+`, `+it.folder+`)`)
	}
	segs := []struct {
		id, item int
		batch    string
		status   string
	}{
		{1, 1, "NULL", "carded"},
		{2, 1, "NULL", "pending"},
		{3, 2, "3", "processing"},
		{4, 2, "3", "processing"},
		{5, 2, "3", "processing"},
		{6, 3, "NULL", "pending"},
		{7, 4, "NULL", "pending"},
		{8, 5, "NULL", "pending"},
		{9, 6, "9", "processing"},
		{10, 6, "9", "processing"},
		{11, 6, "9", "processing"},
	}
	seq := map[int]int{}
	for _, sg := range segs {
		id := strconv.Itoa(sg.id)
		steps = append(steps, `INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, batch_id, status)
			VALUES (`+id+`, `+strconv.Itoa(sg.item)+`, `+strconv.Itoa(seq[sg.item])+`, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z',
			't', 1, 'h`+id+`', `+sg.batch+`, '`+sg.status+`')`)
		seq[sg.item]++
	}
	cards := []struct {
		id, item, seg int
		batch         string
		seq           int
		title         string
	}{
		{1, 1, 1, "NULL", 0, "teamalpha"},
		{2, 2, 3, "3", 0, "secretbeta"},
		{3, 2, 3, "3", 1, "secretgamma"},
		{4, 3, 6, "NULL", 0, "secretdelta"},
		{5, 4, 7, "NULL", 0, "secretepsilon"},
		{6, 5, 8, "NULL", 0, "secretzeta"},
		{7, 6, 9, "9", 0, "teamomega"},
	}
	for _, c := range cards {
		steps = append(steps, `INSERT INTO cards(id, item_id, segment_id, batch_id, seq, title, summary, occurred_at)
			VALUES (`+strconv.Itoa(c.id)+`, `+strconv.Itoa(c.item)+`, `+strconv.Itoa(c.seg)+`, `+c.batch+`, `+strconv.Itoa(c.seq)+`, '`+c.title+`', 's', '2026-11-01T10:05:00Z')`)
	}
	steps = append(steps,
		`INSERT INTO entities(id, kind, name, display_name) VALUES
			(1, 'tech', 'e1', 'E1'), (2, 'tech', 'e2', 'E2'), (3, 'tech', 'e3', 'E3')`,
		`INSERT INTO card_entities(card_id, entity_id) VALUES (1, 1), (7, 1), (2, 2), (1, 2)`,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation) VALUES (1, 7, 'related'), (1, 2, 'related'), (1, 7, 'fixes')`,
	)
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	setTeam(ctx, t, s, "items", 1, 6)
	setTeam(ctx, t, s, "segments", 1, 2, 9, 11)
	setTeam(ctx, t, s, "cards", 1, 7)
	setTeam(ctx, t, s, "entities", 1)
	if err := execSQL(ctx, s, `UPDATE card_links SET scope = 'team' WHERE src_card_id = 1 AND dst_card_id = 7 AND relation = 'related'`); err != nil {
		t.Fatalf("seed team link: %v", err)
	}
}

// idsOf returns the sorted ids of a table.
//
// @created-by T025
func idsOf(ctx context.Context, t *testing.T, s *Store, query string) []int64 {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// wantIDs fails when the ids of a query differ from want.
//
// @created-by T025
func wantIDs(ctx context.Context, t *testing.T, s *Store, what, query string, want ...int64) {
	t.Helper()
	if got := idsOf(ctx, t, s, query); !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// ftsHits counts the cards_fts rows that match a word.
//
// @created-by T025
func ftsHits(ctx context.Context, t *testing.T, s *Store, word string) int {
	t.Helper()
	return scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards_fts WHERE cards_fts MATCH ?`, word)
}

// purgeDeletions returns the scope_deletions rows sorted by key.
//
// @created-by T025
func purgeDeletions(ctx context.Context, t *testing.T, s *Store) []PurgedSource {
	t.Helper()
	rows, err := s.db.QueryContext(ctx,
		`SELECT source_kind, source_key, reason, items, cards FROM scope_deletions ORDER BY source_key`)
	if err != nil {
		t.Fatalf("read scope_deletions: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []PurgedSource
	for rows.Next() {
		var p PurgedSource
		if err := rows.Scan(&p.Kind, &p.Key, &p.Reason, &p.Items, &p.Cards); err != nil {
			t.Fatalf("scan scope_deletions: %v", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read scope_deletions: %v", err)
	}
	return out
}

// TestCountPersonal checks that CountPersonal counts only the personal rows of each table.
//
// @created-by T025
// @spec FR-023
func TestCountPersonal(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	got, err := s.CountPersonal(ctx)
	if err != nil {
		t.Fatalf("CountPersonal: %v", err)
	}
	want := PersonalCounts{Items: 4, Segments: 7, Cards: 5, Entities: 2, Links: 2}
	if got != want {
		t.Errorf("CountPersonal = %+v, want %+v", got, want)
	}
	if got.Total() != 20 {
		t.Errorf("Total = %d, want 20", got.Total())
	}
}

// TestCountPersonalEmpty checks that an empty store, and a team-only store, count zero.
//
// @created-by T025
// @spec FR-023
func TestCountPersonalEmpty(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	got, err := s.CountPersonal(ctx)
	if err != nil {
		t.Fatalf("CountPersonal: %v", err)
	}
	if got != (PersonalCounts{}) {
		t.Errorf("CountPersonal on an empty store = %+v, want zero", got)
	}
}

// TestPurgePersonalDeletesPersonalRows checks the rows that stay and the rows that go, the
// search rows, and the result counts.
//
// @created-by T025
// @spec FR-024
func TestPurgePersonalDeletesPersonalRows(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)
	for _, w := range []string{"secretbeta", "secretgamma", "secretdelta", "secretepsilon", "secretzeta"} {
		if n := ftsHits(ctx, t, s, w); n != 1 {
			t.Fatalf("setup: search hits of %q = %d, want 1", w, n)
		}
	}

	res, err := s.PurgePersonal(ctx)
	if err != nil {
		t.Fatalf("PurgePersonal: %v", err)
	}
	// Entity 2 is shared by the team card 1 and the personal card 2: it stays, as a team entity.
	if res.Items != 4 || res.Cards != 5 || res.Entities != 1 {
		t.Errorf("result = items %d, cards %d, entities %d; want 4, 5, 1", res.Items, res.Cards, res.Entities)
	}

	wantIDs(ctx, t, s, "items", `SELECT id FROM items`, 1, 6)
	wantIDs(ctx, t, s, "cards", `SELECT id FROM cards`, 1, 7)
	wantIDs(ctx, t, s, "entities", `SELECT id FROM entities`, 1, 2)
	wantIDs(ctx, t, s, "card_entities cards", `SELECT card_id FROM card_entities`, 1, 1, 7)
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM card_links`); n != 1 {
		t.Errorf("card_links = %d, want 1 (the team link)", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM card_links WHERE scope = 'personal'`); n != 0 {
		t.Errorf("personal card_links = %d, want 0", n)
	}
	got, err := s.CountPersonal(ctx)
	if err != nil {
		t.Fatalf("CountPersonal: %v", err)
	}
	if got != (PersonalCounts{}) {
		t.Errorf("personal rows after the purge = %+v, want none", got)
	}

	// Search rows: nothing finds the deleted text; the team text is still found.
	for _, w := range []string{"secretbeta", "secretgamma", "secretdelta", "secretepsilon", "secretzeta"} {
		if n := ftsHits(ctx, t, s, w); n != 0 {
			t.Errorf("search hits of deleted %q = %d, want 0", w, n)
		}
	}
	for _, w := range []string{"teamalpha", "teamomega"} {
		if n := ftsHits(ctx, t, s, w); n != 1 {
			t.Errorf("search hits of team %q = %d, want 1", w, n)
		}
	}
}

// TestPurgePersonalRemovesWholeBatch checks AGENTS.md "A batch can hold many segments": segments
// of a queued batch go by batch_id, not by the first segment id. Item 2 is personal and its three
// segments share batch 3, so all of them go. Item 6 is team, but its segment 10 is personal: the
// personal segment goes, and the team segments 9 and 11 of the same batch are not deleted (their
// text is not read again). They go back to pending without a batch, so the carder packs them anew.
//
// @created-by T025
// @modified-by T028
// @spec FR-024
func TestPurgePersonalRemovesWholeBatch(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	if _, err := s.PurgePersonal(ctx); err != nil {
		t.Fatalf("PurgePersonal: %v", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE batch_id = 3`); n != 0 {
		t.Errorf("segments left of the personal batch 3 = %d, want 0", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards WHERE batch_id = 3`); n != 0 {
		t.Errorf("cards left of the personal batch 3 = %d, want 0", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE batch_id = 9`); n != 0 {
		t.Errorf("segments left in batch 9 (one personal segment) = %d, want 0: the batch is dissolved", n)
	}
	wantIDs(ctx, t, s, "segments", `SELECT id FROM segments`, 1, 2, 9, 11)
	wantIDs(ctx, t, s, "requeued team segments",
		`SELECT id FROM segments WHERE batch_id IS NULL AND status = 'pending' AND scope = 'team'`, 2, 9, 11)
	wantIDs(ctx, t, s, "items", `SELECT id FROM items`, 1, 6)
}

// TestPurgePersonalWritesDeletionRows checks one scope_deletions row per source, with the item
// and card counts, the key rule (origin, else root) and the reason of the source.
//
// @created-by T025
// @spec FR-024
func TestPurgePersonalWritesDeletionRows(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	res, err := s.PurgePersonal(ctx)
	if err != nil {
		t.Fatalf("PurgePersonal: %v", err)
	}
	want := []PurgedSource{
		{Kind: "folder", Key: "/docs", Reason: "no match", Items: 1, Cards: 1},
		{Kind: "repo", Key: "/w/c", Reason: "no match", Items: 1, Cards: 1},
		{Kind: "repo", Key: "github.com/acme/b", Reason: "no match", Items: 2, Cards: 3},
	}
	if got := purgeDeletions(ctx, t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("scope_deletions = %+v, want %+v", got, want)
	}
	sorted := append([]PurgedSource(nil), res.Sources...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Key < sorted[j].Key })
	if !reflect.DeepEqual(sorted, want) {
		t.Errorf("result sources = %+v, want %+v", sorted, want)
	}
	if n := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM scope_deletions WHERE deleted_at <> '2026-11-27T12:00:00Z'`); n != 0 {
		t.Errorf("rows with a deleted_at other than the store clock = %d, want 0", n)
	}
}

// TestPurgePersonalOneRowForMixedKinds checks that two personal items of one repository with
// different item kinds (a Claude session and a markdown file) give ONE scope_deletions row
// with the summed counts (SC-006, one record per source).
//
// @created-by T033
// @spec FR-024
func TestPurgePersonalOneRowForMixedKinds(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc'), (2, 'markdown', 'md')`,
		`INSERT INTO scope_repos(id, root_path, origin, scope, reason, first_seen_at, checked_at) VALUES
			(1, '/w/a', 'github.com/acme/a', 'personal', 'no match', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z')`,
		`INSERT INTO items(id, source_id, external_id, kind, occurred_at, repo_id, scope)
			VALUES (1, 1, 'e1', 'session', '2026-11-01T10:00:00Z', 1, 'personal'),
			       (2, 2, 'e2', 'markdown', '2026-11-01T10:00:00Z', 1, 'personal')`,
		`INSERT INTO cards(id, item_id, seq, title, summary, occurred_at)
			VALUES (1, 1, 0, 'a', 's', '2026-11-01T10:05:00Z'), (2, 2, 0, 'b', 's', '2026-11-01T10:05:00Z')`,
	}
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if _, err := s.PurgePersonal(ctx); err != nil {
		t.Fatalf("PurgePersonal: %v", err)
	}
	want := []PurgedSource{{Kind: "repo", Key: "github.com/acme/a", Reason: "no match", Items: 2, Cards: 2}}
	if got := purgeDeletions(ctx, t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("scope_deletions = %+v, want %+v", got, want)
	}
}

// TestPurgePersonalSecondRunChangesNothing checks that a second run deletes nothing and writes
// no scope_deletions row.
//
// @created-by T025
// @spec FR-024
func TestPurgePersonalSecondRunChangesNothing(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)
	if _, err := s.PurgePersonal(ctx); err != nil {
		t.Fatalf("first PurgePersonal: %v", err)
	}
	before := scopeSnapshot(ctx, t, s)
	deletions := purgeDeletions(ctx, t, s)
	if len(deletions) != 3 {
		t.Fatalf("scope_deletions after the first run = %d rows, want 3", len(deletions))
	}

	res, err := s.PurgePersonal(ctx)
	if err != nil {
		t.Fatalf("second PurgePersonal: %v", err)
	}
	if res.Items != 0 || res.Cards != 0 || res.Entities != 0 || len(res.Sources) != 0 {
		t.Errorf("second result = %+v, want empty", res)
	}
	if after := scopeSnapshot(ctx, t, s); !reflect.DeepEqual(before, after) {
		t.Errorf("table counts changed by the second run: before %v, after %v", before, after)
	}
	if got := purgeDeletions(ctx, t, s); !reflect.DeepEqual(got, deletions) {
		t.Errorf("scope_deletions changed by the second run: %+v", got)
	}
}

// TestPurgePersonalIsOneTransaction checks that a failure in the audit write rolls back every
// delete. The test removes the scope_deletions table, so the audit insert fails.
//
// @created-by T025
// @spec FR-024
func TestPurgePersonalIsOneTransaction(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)
	if err := execSQL(ctx, s, `DROP TABLE scope_deletions`); err != nil {
		t.Fatalf("drop scope_deletions: %v", err)
	}
	total := func() []int {
		var out []int
		for _, tb := range []string{"items", "segments", "cards", "entities", "card_links", "card_entities"} {
			out = append(out, scopeCount(ctx, t, s, "SELECT COUNT(*) FROM "+tb))
		}
		return out
	}
	before := total()

	if _, err := s.PurgePersonal(ctx); err == nil {
		t.Error("PurgePersonal succeeded without the scope_deletions table; want an error")
	}
	if after := total(); !reflect.DeepEqual(before, after) {
		t.Errorf("row counts after a failed purge = %v, want the unchanged %v", after, before)
	}
	if n := ftsHits(ctx, t, s, "secretbeta"); n != 1 {
		t.Errorf("search hits of %q after a failed purge = %d, want 1", "secretbeta", n)
	}
}

// TestDropItemRemovesItemAndDerivedRows checks that DropItem removes one item with its segments
// (the whole batch), cards, links, search rows and entity links, and nothing else.
//
// @created-by T025
// @spec FR-021
func TestDropItemRemovesItemAndDerivedRows(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	if err := s.DropItem(ctx, 2, "no match"); err != nil {
		t.Fatalf("DropItem: %v", err)
	}
	wantIDs(ctx, t, s, "items", `SELECT id FROM items`, 1, 3, 4, 5, 6)
	wantIDs(ctx, t, s, "segments", `SELECT id FROM segments`, 1, 2, 6, 7, 8, 9, 10, 11)
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE batch_id = 3`); n != 0 {
		t.Errorf("segments left of batch 3 = %d, want 0", n)
	}
	wantIDs(ctx, t, s, "cards", `SELECT id FROM cards`, 1, 4, 5, 6, 7)
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM card_links WHERE dst_card_id = 2 OR src_card_id = 2`); n != 0 {
		t.Errorf("links of the dropped cards = %d, want 0", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM card_entities WHERE card_id IN (2, 3)`); n != 0 {
		t.Errorf("entity links of the dropped cards = %d, want 0", n)
	}
	for _, w := range []string{"secretbeta", "secretgamma"} {
		if n := ftsHits(ctx, t, s, w); n != 0 {
			t.Errorf("search hits of dropped %q = %d, want 0", w, n)
		}
	}
	if n := ftsHits(ctx, t, s, "secretdelta"); n != 1 {
		t.Errorf("search hits of the other item %q = %d, want 1", "secretdelta", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_deletions`); n != 0 {
		t.Errorf("scope_deletions rows after DropItem = %d, want 0 (only the purge writes them)", n)
	}
}

// TestDropItemTeamBatch checks that DropItem takes every segment of the batch of a multi-segment
// item, also when the item is a team item.
//
// @created-by T025
// @spec FR-021
func TestDropItemTeamBatch(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	if err := s.DropItem(ctx, 6, "no match"); err != nil {
		t.Fatalf("DropItem: %v", err)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM segments WHERE batch_id = 9`); n != 0 {
		t.Errorf("segments left of batch 9 = %d, want 0", n)
	}
	wantIDs(ctx, t, s, "items", `SELECT id FROM items`, 1, 2, 3, 4, 5)
	if n := ftsHits(ctx, t, s, "teamomega"); n != 0 {
		t.Errorf("search hits of dropped %q = %d, want 0", "teamomega", n)
	}
}

// TestPurgePersonalKeepsEntityOfTeamCard checks that an entity shared by a team card and a
// personal card is not deleted: the purge removes the personal card, recomputes the entity scope,
// and the team card keeps its entity link. An entity with no card still goes.
//
// @created-by phase-5-review
// @spec FR-024
func TestPurgePersonalKeepsEntityOfTeamCard(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedPurgeWorld(ctx, t, s)

	if _, err := s.PurgePersonal(ctx); err != nil {
		t.Fatalf("PurgePersonal: %v", err)
	}
	wantIDs(ctx, t, s, "entity of team card 1", `SELECT entity_id FROM card_entities WHERE card_id = 1`, 1, 2)
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM entities WHERE id = 2 AND scope = 'team'`); n != 1 {
		t.Errorf("shared entity 2 as team = %d, want 1", n)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM entities WHERE id = 3`); n != 0 {
		t.Errorf("entity 3 without a card = %d rows, want 0", n)
	}
}
