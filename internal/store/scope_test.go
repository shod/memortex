package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"
)

// scopeClockAt is the fixed clock of the scope tests.
var scopeClockAt = time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)

// openScopeStore opens a store with a fixed clock.
//
// @created-by T013
func openScopeStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite,
		testInstance(), WithClock(func() time.Time { return scopeClockAt }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// scopeOf returns the scope column of one row.
//
// @created-by T013
func scopeOf(ctx context.Context, t *testing.T, s *Store, table string, id int64) string {
	t.Helper()
	var v string
	if err := s.db.QueryRowContext(ctx, "SELECT scope FROM "+table+" WHERE id = ?", id).Scan(&v); err != nil {
		t.Fatalf("scope of %s %d: %v", table, id, err)
	}
	return v
}

// scopeCount runs a COUNT query.
//
// @created-by T013
func scopeCount(ctx context.Context, t *testing.T, s *Store, query string, args ...any) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// seedScopeWorld inserts two repositories and seven items with one segment and one
// card each, plus entities and links. Repository 1 ("A") and 2 ("B") start personal.
//
//	item 1: repo A, inside                     -> team
//	item 2: repo A, touched_outside = 1        -> personal
//	item 3: repo A, item_repos has B           -> personal
//	item 4: repo B                             -> personal
//	item 5: no repository                      -> personal
//	item 6: repo A, item_repos has A           -> team
//	item 7: source of kind 'manual', repo A    -> personal (not a Claude Code item)
//
// Entity 1 is on cards 1 and 6, entity 2 on cards 1 and 2, entity 3 on no card.
// Link 1-6 joins two team cards; link 1-2 joins a team and a personal card.
// The collector columns (repo_id, touched_outside, item_repos) have no API before
// phase 3, so the fixture uses plain SQL.
//
// @created-by T013
func seedScopeWorld(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc'), (2, 'manual', 'manual-src')`,
		`INSERT INTO scope_repos(id, root_path, origin, first_seen_at, checked_at, reason) VALUES
			(1, '/w/a', 'github.com/acme/a', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'no bundle'),
			(2, '/w/b', 'github.com/acme/b', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'no bundle')`,
	}
	for i := 1; i <= 7; i++ {
		n := strconv.Itoa(i)
		src := "1"
		if i == 7 {
			src = "2"
		}
		steps = append(steps,
			`INSERT INTO items(id, source_id, external_id, kind, occurred_at)
				VALUES (`+n+`, `+src+`, 'e`+n+`', 'session', '2026-11-01T10:00:00Z')`,
			`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash)
				VALUES (`+n+`, `+n+`, 0, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, 'h`+n+`')`,
			`INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at)
				VALUES (`+n+`, `+n+`, `+n+`, 0, 'C`+n+`', 's', '2026-11-01T10:05:00Z')`)
	}
	steps = append(steps,
		`UPDATE items SET repo_id = 1 WHERE id IN (1, 2, 3, 6, 7)`,
		`UPDATE items SET repo_id = 2 WHERE id = 4`,
		`UPDATE items SET touched_outside = 1 WHERE id = 2`,
		`INSERT INTO item_repos(item_id, repo_id) VALUES (3, 2), (6, 1)`,
		`INSERT INTO entities(id, kind, name, display_name) VALUES
			(1, 'tech', 'e1', 'E1'), (2, 'tech', 'e2', 'E2'), (3, 'tech', 'e3', 'E3')`,
		`INSERT INTO card_entities(card_id, entity_id) VALUES (1, 1), (6, 1), (1, 2), (2, 2)`,
		`INSERT INTO card_links(src_card_id, dst_card_id) VALUES (1, 6), (1, 2)`,
	)
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
}

// teamTargets marks repository A as team and B as personal.
//
// @created-by T013
func teamTargets() []ScopeTarget {
	return []ScopeTarget{
		{ID: 1, Origin: "github.com/acme/a", Scope: "team", Reason: "pattern github.com/acme/*"},
		{ID: 2, Origin: "github.com/acme/b", Scope: "personal", Reason: "no match"},
	}
}

// TestApplyScopeRecompute checks the rules of data-model.md "Recompute": the scope of
// repositories, items, segments, cards, entities and links, and the changed counts.
//
// Rule for "an item of the Claude Code source": sources.kind = 'claude_code'. An item of
// any other source kind stays personal even when its repo_id is a team repository.
//
// @created-by T013
// @spec FR-016
func TestApplyScopeRecompute(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedScopeWorld(ctx, t, s)

	res, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", Repos: teamTargets()})
	if err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	want := ScopeResult{Repos: 1, Items: 2, Cards: 2, Entities: 1, Links: 1}
	if res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}

	wantTeam := map[int64]bool{1: true, 6: true}
	for id := int64(1); id <= 7; id++ {
		exp := "personal"
		if wantTeam[id] {
			exp = "team"
		}
		for _, table := range []string{"items", "segments", "cards"} {
			if got := scopeOf(ctx, t, s, table, id); got != exp {
				t.Errorf("%s %d scope = %q, want %q", table, id, got, exp)
			}
		}
	}
	for id, exp := range map[int64]string{1: "team", 2: "personal", 3: "personal"} {
		if got := scopeOf(ctx, t, s, "entities", id); got != exp {
			t.Errorf("entity %d scope = %q, want %q", id, got, exp)
		}
	}
	linkTeam := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM card_links WHERE src_card_id = 1 AND dst_card_id = 6 AND scope = 'team'`)
	linkPersonal := scopeCount(ctx, t, s,
		`SELECT COUNT(*) FROM card_links WHERE src_card_id = 1 AND dst_card_id = 2 AND scope = 'personal'`)
	if linkTeam != 1 || linkPersonal != 1 {
		t.Errorf("links: team link rows = %d, personal link rows = %d; want 1 and 1", linkTeam, linkPersonal)
	}

	var scope, reason, checked string
	err = s.db.QueryRowContext(ctx, `SELECT scope, reason, checked_at FROM scope_repos WHERE id = 1`).
		Scan(&scope, &reason, &checked)
	if err != nil {
		t.Fatalf("read repo: %v", err)
	}
	if scope != "team" || reason != "pattern github.com/acme/*" || checked != scopeClockAt.Format(time.RFC3339) {
		t.Errorf("repo 1 = %q %q %q", scope, reason, checked)
	}
}

// TestApplyScopeKeepsOtherPathsPersonal checks FR-016: notes, outcomes, profile cards and
// imported cards stay personal even when their item points to a team repository.
//
// @created-by T013
// @spec FR-016
func TestApplyScopeKeepsOtherPathsPersonal(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	if err := execSQL(ctx, s, `INSERT INTO scope_repos(id, root_path, origin, first_seen_at, checked_at, reason)
		VALUES (1, '/w/a', 'github.com/acme/a', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z', 'no bundle')`); err != nil {
		t.Fatalf("seed repo: %v", err)
	}
	ids, err := s.RecordNote(ctx, noteRecord("scope"))
	if err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	out, err := s.RecordOutcome(ctx, outcomeRecord("proj", "scope"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	// A profile card (source kind manual, name profile, as in profile.go) and an imported
	// card (source kind brain_sync, as in syncimport.go): items with cards.
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (50, 'manual', 'profile'), (51, 'brain_sync', 'import-src')`,
		`INSERT INTO items(id, source_id, external_id, kind, occurred_at) VALUES
			(50, 50, 'p1', 'note', '2026-11-01T10:00:00Z'), (51, 51, 'i1', 'note', '2026-11-01T10:00:00Z')`,
		`INSERT INTO cards(id, item_id, seq, title, summary, occurred_at) VALUES
			(50, 50, 0, 'Profile', 's', '2026-11-01T10:05:00Z'), (51, 51, 0, 'Imported', 's', '2026-11-01T10:05:00Z')`,
		`UPDATE items SET repo_id = 1`,
	}
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}

	in := ScopeInput{BundleState: "ok", Repos: []ScopeTarget{
		{ID: 1, Origin: "github.com/acme/a", Scope: "team", Reason: "bundle repository"},
	}}
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	for _, id := range []int64{ids.CardID, out.OutcomeCardID, 50, 51} {
		if got := scopeOf(ctx, t, s, "cards", id); got != "personal" {
			t.Errorf("card %d scope = %q, want personal", id, got)
		}
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items WHERE scope <> 'personal'`); n != 0 {
		t.Errorf("%d non-personal items (note, outcome, profile, import), want 0", n)
	}
}

// TestApplyScopeIdempotent checks FR-021: a second run with the same input changes
// nothing and adds no history. A later demotion goes back to personal.
//
// @created-by T013
// @spec FR-021
func TestApplyScopeIdempotent(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedScopeWorld(ctx, t, s)
	in := ScopeInput{BundleState: "ok", Repos: teamTargets()}
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("first ApplyScope: %v", err)
	}
	res, err := s.ApplyScope(ctx, in)
	if err != nil {
		t.Fatalf("second ApplyScope: %v", err)
	}
	if res != (ScopeResult{}) {
		t.Errorf("second result = %+v, want all zero", res)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM scope_changes`); n != 1 {
		t.Errorf("scope_changes rows = %d, want 1", n)
	}

	in.Repos[0].Scope, in.Repos[0].Reason = "personal", "no match"
	res, err = s.ApplyScope(ctx, in)
	if err != nil {
		t.Fatalf("demote ApplyScope: %v", err)
	}
	if want := (ScopeResult{Repos: 1, Items: 2, Cards: 2, Entities: 1, Links: 1}); res != want {
		t.Errorf("demote result = %+v, want %+v", res, want)
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM items WHERE scope = 'team'`); n != 0 {
		t.Errorf("%d team items after demotion, want 0", n)
	}
}

// TestApplyScopeWritesChanges checks one scope_changes row per changed repository:
// old scope personal for a new repository, then team to personal on demotion, and the
// source key (origin, or root path when the origin is NULL).
//
// @created-by T013
// @spec FR-022
func TestApplyScopeWritesChanges(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedScopeWorld(ctx, t, s)
	if err := execSQL(ctx, s, `UPDATE scope_repos SET origin = NULL WHERE id = 2`); err != nil {
		t.Fatalf("clear origin: %v", err)
	}
	in := ScopeInput{BundleState: "ok", Repos: []ScopeTarget{
		{ID: 1, Origin: "github.com/acme/a", Scope: "team", Reason: "pattern github.com/acme/*"},
		{ID: 2, Origin: "", Scope: "team", Reason: "bundle repository"},
	}}
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	in.Repos[1].Scope, in.Repos[1].Reason = "personal", "no origin"
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("demote ApplyScope: %v", err)
	}

	type change struct{ kind, key, oldScope, newScope, reason, at string }
	rows, err := s.db.QueryContext(ctx, `SELECT source_kind, source_key, old_scope, new_scope, reason, changed_at
		FROM scope_changes ORDER BY id`)
	if err != nil {
		t.Fatalf("query changes: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var got []change
	for rows.Next() {
		var c change
		if err := rows.Scan(&c.kind, &c.key, &c.oldScope, &c.newScope, &c.reason, &c.at); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	at := scopeClockAt.Format(time.RFC3339)
	first := change{"repo", "github.com/acme/a", "personal", "team", "pattern github.com/acme/*", at}
	second := change{"repo", "/w/b", "personal", "team", "bundle repository", at}
	third := change{"repo", "/w/b", "team", "personal", "no origin", at}
	if len(got) != 3 {
		t.Fatalf("changes = %+v, want 3 rows", got)
	}
	inOrder := got[0] == first && got[1] == second
	swapped := got[0] == second && got[1] == first
	if got[2] != third || (!inOrder && !swapped) {
		t.Errorf("changes = %+v, want %+v, %+v and last %+v", got, first, second, third)
	}
}

// scopeStateRow is one read of scope_state.
type scopeStateRow struct {
	state, path, message, problems string
	lastOK, checked                *string
}

// readScopeState reads the single scope_state row.
//
// @created-by T013
func readScopeState(ctx context.Context, t *testing.T, s *Store) scopeStateRow {
	t.Helper()
	var st scopeStateRow
	var path, msg *string
	err := s.db.QueryRowContext(ctx, `SELECT bundle_state, bundle_path, message, problems_json, last_ok_read_at, checked_at
		FROM scope_state WHERE id = 1`).Scan(&st.state, &path, &msg, &st.problems, &st.lastOK, &st.checked)
	if err != nil {
		t.Fatalf("read scope_state: %v", err)
	}
	if path != nil {
		st.path = *path
	}
	if msg != nil {
		st.message = *msg
	}
	return st
}

// TestApplyScopeWritesState checks scope_state: the state, the path, the message,
// the problems and checked_at; last_ok_read_at only moves for state ok.
//
// @created-by T013
// @spec FR-021
func TestApplyScopeWritesState(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	stamp := scopeClockAt.Format(time.RFC3339)

	if _, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", BundlePath: "/b/bundle.yaml"}); err != nil {
		t.Fatalf("ok ApplyScope: %v", err)
	}
	st := readScopeState(ctx, t, s)
	if st.state != "ok" || st.path != "/b/bundle.yaml" || st.problems != "[]" ||
		st.lastOK == nil || *st.lastOK != stamp || st.checked == nil || *st.checked != stamp {
		t.Errorf("ok state = %+v", st)
	}

	probs := []ScopeProblem{{File: "bundle.yaml", Line: 3, Column: 5, Message: "unknown key"}}
	in := ScopeInput{
		BundleState: "invalid", BundlePath: "/b/bundle.yaml",
		Message: "bundle.yaml:3:5: unknown key", Problems: probs,
	}
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("invalid ApplyScope: %v", err)
	}
	st = readScopeState(ctx, t, s)
	var back []ScopeProblem
	if err := json.Unmarshal([]byte(st.problems), &back); err != nil {
		t.Fatalf("problems_json %q: %v", st.problems, err)
	}
	if st.state != "invalid" || st.message != in.Message || !reflect.DeepEqual(back, probs) {
		t.Errorf("invalid state = %+v, problems %+v", st, back)
	}
	if st.lastOK == nil || *st.lastOK != stamp {
		t.Errorf("last_ok_read_at changed on invalid: %v", st.lastOK)
	}

	// A fresh store never saw state ok: invalid must leave last_ok_read_at NULL.
	s2 := openScopeStore(t)
	if _, err := s2.ApplyScope(ctx, in); err != nil {
		t.Fatalf("invalid on fresh store: %v", err)
	}
	if got := readScopeState(ctx, t, s2); got.lastOK != nil {
		t.Errorf("last_ok_read_at = %q after invalid only, want NULL", *got.lastOK)
	}
}

// TestUpsertAndListScopeRepos checks that a new repository starts personal, that the
// same root returns the same id, and that the list is ordered by id.
//
// @created-by T013
// @spec FR-016
func TestUpsertAndListScopeRepos(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	a, err := s.UpsertScopeRepo(ctx, "/w/a", "github.com/acme/a")
	if err != nil {
		t.Fatalf("UpsertScopeRepo a: %v", err)
	}
	b, err := s.UpsertScopeRepo(ctx, "/w/b", "")
	if err != nil {
		t.Fatalf("UpsertScopeRepo b: %v", err)
	}
	again, err := s.UpsertScopeRepo(ctx, "/w/a", "github.com/acme/a")
	if err != nil || again != a || b == a {
		t.Fatalf("again = %d, %v; a = %d, b = %d", again, err, a, b)
	}
	repos, err := s.ListScopeRepos(ctx)
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	if len(repos) != 2 || repos[0].ID != a || repos[1].ID != b {
		t.Fatalf("repos = %+v", repos)
	}
	if repos[0].RootPath != "/w/a" || repos[0].Origin != "github.com/acme/a" ||
		repos[0].Scope != "personal" || repos[1].Origin != "" {
		t.Errorf("repos = %+v", repos)
	}
}

// TestScopeStateAndCardCounts checks the read methods used by status.
//
// @created-by T014
// @spec FR-021
func TestScopeStateAndCardCounts(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)

	st, err := s.ScopeState(ctx)
	if err != nil {
		t.Fatalf("ScopeState initial: %v", err)
	}
	if st.BundleState != "none" || len(st.Problems) != 0 || st.LastOKReadAt != nil || st.CheckedAt != nil {
		t.Errorf("initial state = %+v", st)
	}

	seedScopeWorld(ctx, t, s)
	probs := []ScopeProblem{{File: "bundle.yaml", Line: 3, Column: 5, Message: "unknown key"}}
	okIn := ScopeInput{BundleState: "ok", BundlePath: "/b/bundle.yaml", Repos: teamTargets()}
	if _, err := s.ApplyScope(ctx, okIn); err != nil {
		t.Fatalf("ok ApplyScope: %v", err)
	}
	bad := ScopeInput{
		BundleState: "invalid", BundlePath: "/b/bundle.yaml", Message: "bundle.yaml:3:5: unknown key",
		Problems: probs, Repos: teamTargets(),
	}
	if _, err := s.ApplyScope(ctx, bad); err != nil {
		t.Fatalf("invalid ApplyScope: %v", err)
	}
	st, err = s.ScopeState(ctx)
	if err != nil {
		t.Fatalf("ScopeState: %v", err)
	}
	if st.BundleState != "invalid" || st.BundlePath != "/b/bundle.yaml" || st.Message != bad.Message ||
		!reflect.DeepEqual(st.Problems, probs) {
		t.Errorf("state = %+v", st)
	}
	if st.LastOKReadAt == nil || !st.LastOKReadAt.Equal(scopeClockAt) || st.CheckedAt == nil || !st.CheckedAt.Equal(scopeClockAt) {
		t.Errorf("times = %v, %v", st.LastOKReadAt, st.CheckedAt)
	}

	counts, err := s.CardCountsByScope(ctx)
	if err != nil {
		t.Fatalf("CardCountsByScope: %v", err)
	}
	if counts != (ScopeCardCounts{Personal: 5, Team: 2}) {
		t.Errorf("counts = %+v, want 5 personal and 2 team", counts)
	}
	empty, err := openScopeStore(t).CardCountsByScope(ctx)
	if err != nil || empty != (ScopeCardCounts{}) {
		t.Errorf("empty counts = %+v, %v", empty, err)
	}
}

// TestApplyScopeStoresBundleID checks that the bundle id is stored for state ok only and
// that ScopeState returns it (fail closed: an invalid bundle has no trusted id).
//
// @created-by T030
// @spec FR-021
func TestApplyScopeStoresBundleID(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)

	if _, err := s.ApplyScope(ctx, ScopeInput{BundleState: "ok", BundlePath: "/b", BundleID: "acme-team"}); err != nil {
		t.Fatalf("ok ApplyScope: %v", err)
	}
	st, err := s.ScopeState(ctx)
	if err != nil || st.BundleID != "acme-team" {
		t.Fatalf("ok: bundle id = %q, err = %v; want acme-team", st.BundleID, err)
	}

	bad := ScopeInput{BundleState: "invalid", BundlePath: "/b", BundleID: "acme-team", Message: "bundle.yaml:1:1: x"}
	if _, err := s.ApplyScope(ctx, bad); err != nil {
		t.Fatalf("invalid ApplyScope: %v", err)
	}
	if st, err = s.ScopeState(ctx); err != nil || st.BundleID != "" {
		t.Errorf("invalid: bundle id = %q, err = %v; want empty", st.BundleID, err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM scope_state WHERE bundle_id IS NULL`); n != 1 {
		t.Error("an invalid bundle must store NULL, not an empty string")
	}
}

// TestItemScopeCountsBySource checks the item counts by scope for each source. A stale item
// (its file is gone) is not counted, and a source without live items has no entry.
//
// @created-by T003
func TestItemScopeCountsBySource(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	// Sources: 1 only team, 2 only personal, 3 both, 4 no item, 5 only a stale item.
	for _, step := range []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'markdown', 'md-team'), (2, 'markdown', 'md-personal'),
			(3, 'markdown', 'md-mixed'), (4, 'markdown', 'md-empty'), (5, 'markdown', 'md-gone')`,
		`INSERT INTO items(source_id, external_id, kind, occurred_at, scope, stale_at) VALUES
			(1, 't1', 'file', '2026-11-01T10:00:00Z', 'team', NULL),
			(1, 't2', 'file', '2026-11-01T10:00:00Z', 'team', NULL),
			(1, 't3', 'file', '2026-11-01T10:00:00Z', 'personal', '2026-11-02T10:00:00Z'),
			(2, 'p1', 'file', '2026-11-01T10:00:00Z', 'personal', NULL),
			(3, 'm1', 'file', '2026-11-01T10:00:00Z', 'team', NULL),
			(3, 'm2', 'file', '2026-11-01T10:00:00Z', 'personal', NULL),
			(3, 'm3', 'file', '2026-11-01T10:00:00Z', 'personal', NULL),
			(5, 'g1', 'file', '2026-11-01T10:00:00Z', 'team', '2026-11-02T10:00:00Z')`,
	} {
		if _, err := s.db.ExecContext(ctx, step); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	got, err := s.ItemScopeCountsBySource(ctx)
	if err != nil {
		t.Fatalf("ItemScopeCountsBySource: %v", err)
	}
	want := map[int64]ScopeItemCounts{
		1: {Team: 2},
		2: {Personal: 1},
		3: {Personal: 2, Team: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("counts = %+v, want %+v", got, want)
	}
}
