package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// scopeTables are the tables that get the scope column in migration 0008.
var scopeTables = []string{"items", "segments", "cards", "entities", "card_links"}

// seedScopeRows adds one source, one item, one segment, two cards, one entity and one
// link with plain SQL. The statements do not name the scope column, so they work
// before and after migration 0008 and the new column takes its default.
func seedScopeRows(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc')`,
		`INSERT INTO items(id, source_id, external_id, kind, occurred_at)
			VALUES (1, 1, 'sess-1', 'session', '2026-11-01T10:00:00Z')`,
		`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash)
			VALUES (1, 1, 0, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 'text', 4, 'h1')`,
		`INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at)
			VALUES (1, 1, 1, 0, 'First', 'first card', '2026-11-01T10:05:00Z')`,
		`INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at)
			VALUES (2, 1, 1, 1, 'Second', 'second card', '2026-11-01T10:05:00Z')`,
		`INSERT INTO entities(id, kind, name, display_name) VALUES (1, 'tech', 'sqlite', 'SQLite')`,
		`INSERT INTO card_entities(card_id, entity_id) VALUES (1, 1), (2, 1)`,
		`INSERT INTO card_links(src_card_id, dst_card_id) VALUES (1, 2)`,
	}
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
}

// insertScopeRepo inserts a scope_repos row with the given id and root path.
func insertScopeRepo(ctx context.Context, s *Store, id int, root string) error {
	return execSQL(ctx, s, `INSERT INTO scope_repos(id, root_path, origin, scope, reason, first_seen_at, checked_at)
		VALUES (?, ?, 'github.com/acme/app', 'personal', 'no bundle', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z')`,
		id, root)
}

// TestScopeMigrationSchemaVersion checks that migration 0008 moves the schema to
// version 8 and the current build is at the current version; it creates the four tables and the index.
//
// @created-by T005
func TestScopeMigrationSchemaVersion(t *testing.T) {
	s := openProjectsStore(t)
	requireSchemaVersion(t, s)
	for _, table := range []string{"scope_repos", "item_repos", "scope_changes", "scope_state"} {
		if tableSQL(t, s, table) == "" {
			t.Errorf("table %s does not exist", table)
		}
	}
	if tableSQL(t, s, "idx_scope_changes_time") == "" {
		t.Error("index idx_scope_changes_time does not exist")
	}
	if !hasIndex(t, s, "scope_changes", []string{"changed_at"}) {
		t.Error("scope_changes has no index on changed_at")
	}
}

// TestScopeColumnOnFiveTables checks the scope column of the five changed tables:
// type, NOT NULL, default, the two-value CHECK and the default on a plain insert.
//
// @created-by T005
func TestScopeColumnOnFiveTables(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)

	for _, table := range scopeTables {
		var typ, dflt string
		var notNull int
		err := s.db.QueryRowContext(ctx,
			`SELECT type, "notnull", COALESCE(dflt_value, '') FROM pragma_table_info(?) WHERE name = 'scope'`,
			table).Scan(&typ, &notNull, &dflt)
		if err != nil {
			t.Errorf("%s.scope: %v", table, err)
			continue
		}
		if !strings.EqualFold(typ, "TEXT") || notNull != 1 || dflt != "'personal'" {
			t.Errorf("%s.scope = %s notnull=%d default=%s; want TEXT notnull=1 default='personal'",
				table, typ, notNull, dflt)
		}
		// The seeded row did not name the column, so it holds the default.
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table+` WHERE scope = 'personal'`); n == 0 {
			t.Errorf("%s has no row with the default scope personal", table)
		}
		if err := execSQL(ctx, s, `UPDATE `+table+` SET scope = 'work'`); err == nil {
			t.Errorf("%s.scope accepted 'work', want a CHECK failure", table)
		}
		if err := execSQL(ctx, s, `UPDATE `+table+` SET scope = 'team'`); err != nil {
			t.Errorf("%s.scope rejected 'team': %v", table, err)
		}
		if err := execSQL(ctx, s, `UPDATE `+table+` SET scope = NULL`); err == nil {
			t.Errorf("%s.scope accepted NULL, want a NOT NULL failure", table)
		}
	}
}

// TestScopeInsertWithInvalidValue checks that a new row with scope 'work' is refused.
//
// @created-by T005
func TestScopeInsertWithInvalidValue(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)

	bad := []string{
		`INSERT INTO items(id, source_id, external_id, kind, occurred_at, scope)
			VALUES (2, 1, 'sess-2', 'session', '2026-11-01T10:00:00Z', 'work')`,
		`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, scope)
			VALUES (2, 1, 1, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, 'h2', 'work')`,
		`INSERT INTO cards(id, item_id, seq, title, summary, occurred_at, scope)
			VALUES (3, 1, 2, 'Third', 'third', '2026-11-01T10:05:00Z', 'work')`,
		`INSERT INTO entities(id, kind, name, display_name, scope) VALUES (2, 'tech', 'fts5', 'FTS5', 'work')`,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, scope) VALUES (2, 1, 'related', 'work')`,
	}
	for _, q := range bad {
		if err := execSQL(ctx, s, q); err == nil {
			t.Errorf("insert with scope 'work' was accepted, want a CHECK failure: %s", q)
		}
	}
}

// TestScopeItemsColumns checks repo_id and touched_outside on items.
//
// @created-by T005
func TestScopeItemsColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)

	cols := tableColumns(ctx, t, s, "items")
	if c, ok := cols["repo_id"]; !ok || !strings.EqualFold(c.typ, "INTEGER") || c.notNull {
		t.Errorf("items.repo_id = %+v (present %v), want a nullable INTEGER", c, ok)
	}
	if c, ok := cols["touched_outside"]; !ok || !strings.EqualFold(c.typ, "INTEGER") || !c.notNull {
		t.Errorf("items.touched_outside = %+v (present %v), want a NOT NULL INTEGER", c, ok)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE repo_id IS NULL AND touched_outside = 0`); n != 1 {
		t.Errorf("seeded item defaults: %d rows with repo_id NULL and touched_outside 0, want 1", n)
	}
	for _, v := range []string{"2", "-1", "NULL"} {
		if err := execSQL(ctx, s, `UPDATE items SET touched_outside = `+v); err == nil {
			t.Errorf("items.touched_outside accepted %s, want a failure", v)
		}
	}
	if err := execSQL(ctx, s, `UPDATE items SET touched_outside = 1`); err != nil {
		t.Errorf("items.touched_outside rejected 1: %v", err)
	}

	// repo_id points to scope_repos and is set to NULL when the repository goes.
	if err := execSQL(ctx, s, `UPDATE items SET repo_id = 99`); err == nil {
		t.Error("items.repo_id accepted an unknown repository, want a foreign key failure")
	}
	if err := insertScopeRepo(ctx, s, 5, `C:\Projects\app`); err != nil {
		t.Fatalf("insert scope_repos: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE items SET repo_id = 5`); err != nil {
		t.Fatalf("set items.repo_id: %v", err)
	}
	if err := execSQL(ctx, s, `DELETE FROM scope_repos WHERE id = 5`); err != nil {
		t.Fatalf("delete scope_repos: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE repo_id IS NULL`); n != 1 {
		t.Errorf("items with repo_id NULL after the repository was deleted = %d, want 1 (ON DELETE SET NULL)", n)
	}
	var onDelete string
	err := s.db.QueryRowContext(ctx,
		`SELECT on_delete FROM pragma_foreign_key_list('items') WHERE "from" = 'repo_id' AND "table" = 'scope_repos'`).
		Scan(&onDelete)
	if err != nil || onDelete != "SET NULL" {
		t.Errorf("items.repo_id foreign key = %q, %v; want scope_repos ON DELETE SET NULL", onDelete, err)
	}
}

// TestScopeTableColumns checks the columns of the four new tables against data-model.md.
//
// @created-by T005
func TestScopeTableColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]map[string]columnInfo{
		"scope_repos": {
			"id": {typ: "INTEGER"}, "root_path": {typ: "TEXT", notNull: true}, "origin": {typ: "TEXT"},
			"scope": {typ: "TEXT", notNull: true}, "reason": {typ: "TEXT", notNull: true},
			"first_seen_at": {typ: "TEXT", notNull: true}, "checked_at": {typ: "TEXT", notNull: true},
		},
		"item_repos": {
			"item_id": {typ: "INTEGER", notNull: true}, "repo_id": {typ: "INTEGER", notNull: true},
		},
		"scope_changes": {
			"id": {typ: "INTEGER"}, "source_kind": {typ: "TEXT", notNull: true},
			"source_key": {typ: "TEXT", notNull: true}, "old_scope": {typ: "TEXT", notNull: true},
			"new_scope": {typ: "TEXT", notNull: true}, "reason": {typ: "TEXT", notNull: true},
			"changed_at": {typ: "TEXT", notNull: true},
		},
		"scope_state": {
			"id": {typ: "INTEGER"}, "bundle_state": {typ: "TEXT", notNull: true},
			"bundle_path": {typ: "TEXT"}, "bundle_id": {typ: "TEXT"}, "message": {typ: "TEXT"},
			"problems_json": {typ: "TEXT", notNull: true}, "last_ok_read_at": {typ: "TEXT"},
			"checked_at": {typ: "TEXT"},
		},
	}
	for table, cols := range want {
		got := tableColumns(ctx, t, s, table)
		for name, w := range cols {
			g, ok := got[name]
			if !ok {
				t.Errorf("%s.%s is missing", table, name)
				continue
			}
			if !strings.EqualFold(g.typ, w.typ) {
				t.Errorf("%s.%s type = %q, want %q", table, name, g.typ, w.typ)
			}
			// A PRIMARY KEY column may report notnull = 0, so only the NOT NULL columns are checked.
			if w.notNull && !g.notNull {
				t.Errorf("%s.%s is nullable, want NOT NULL", table, name)
			}
			if !w.notNull && g.notNull && name != "id" {
				t.Errorf("%s.%s is NOT NULL, want nullable", table, name)
			}
		}
		if len(got) != len(cols) {
			t.Errorf("%s has %d columns, want %d", table, len(got), len(cols))
		}
	}
}

// TestScopeReposConstraints checks the scope CHECK and the UNIQUE root path of scope_repos.
//
// @created-by T005
func TestScopeReposConstraints(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if err := insertScopeRepo(ctx, s, 1, `C:\Projects\app`); err != nil {
		t.Fatalf("insert scope_repos: %v", err)
	}
	if err := insertScopeRepo(ctx, s, 2, `C:\Projects\app`); err == nil {
		t.Error("a second repository with the same root_path was accepted, want a UNIQUE failure")
	}
	if err := execSQL(ctx, s, `UPDATE scope_repos SET scope = 'work'`); err == nil {
		t.Error("scope_repos.scope accepted 'work', want a CHECK failure")
	}
	if err := execSQL(ctx, s, `UPDATE scope_repos SET scope = 'team'`); err != nil {
		t.Errorf("scope_repos.scope rejected 'team': %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE scope_repos SET origin = NULL`); err != nil {
		t.Errorf("scope_repos.origin rejected NULL: %v", err)
	}
}

// TestItemReposKeys checks the composite key and the two cascading foreign keys of item_repos.
//
// @created-by T005
func TestItemReposKeys(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)
	if err := insertScopeRepo(ctx, s, 1, `C:\Projects\app`); err != nil {
		t.Fatalf("insert scope_repos: %v", err)
	}
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (1, 1)`); err != nil {
		t.Fatalf("insert item_repos: %v", err)
	}
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (1, 1)`); err == nil {
		t.Error("a duplicate (item_id, repo_id) pair was accepted, want a primary key failure")
	}
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (1, 99)`); err == nil {
		t.Error("item_repos accepted an unknown repository, want a foreign key failure")
	}
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (99, 1)`); err == nil {
		t.Error("item_repos accepted an unknown item, want a foreign key failure")
	}

	// Deleting the repository removes the link rows.
	if err := execSQL(ctx, s, `DELETE FROM scope_repos WHERE id = 1`); err != nil {
		t.Fatalf("delete scope_repos: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM item_repos`); n != 0 {
		t.Errorf("item_repos rows after the repository was deleted = %d, want 0 (CASCADE)", n)
	}

	// Deleting the item removes the link rows too.
	if err := insertScopeRepo(ctx, s, 1, `C:\Projects\app`); err != nil {
		t.Fatalf("insert scope_repos again: %v", err)
	}
	if err := execSQL(ctx, s, `INSERT INTO item_repos(item_id, repo_id) VALUES (1, 1)`); err != nil {
		t.Fatalf("insert item_repos again: %v", err)
	}
	if err := execSQL(ctx, s, `DELETE FROM items WHERE id = 1`); err != nil {
		t.Fatalf("delete item: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM item_repos`); n != 0 {
		t.Errorf("item_repos rows after the item was deleted = %d, want 0 (CASCADE)", n)
	}
}

// TestScopeChangesSourceKind checks that scope_changes keeps accepting the source kind 'repo',
// accepts 'folder' since migration 0009, still rejects 'file' and other values, and that its scope
// columns take the two scope values only.
//
// @created-by T005
func TestScopeChangesSourceKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	const ins = `INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
		VALUES (?, 'github.com/acme/app', ?, ?, 'pattern github.com/acme/*', '2026-11-01T10:00:00Z')`
	if err := execSQL(ctx, s, ins, "repo", "personal", "team"); err != nil {
		t.Errorf("source_kind 'repo' rejected: %v", err)
	}
	if err := execSQL(ctx, s, ins, "folder", "personal", "team"); err != nil {
		t.Errorf("source_kind 'folder' rejected: %v", err)
	}
	for _, kind := range []string{"file", "", "REPO"} {
		if err := execSQL(ctx, s, ins, kind, "personal", "team"); err == nil {
			t.Errorf("source_kind %q was accepted, want a CHECK failure", kind)
		}
	}
	if err := execSQL(ctx, s, ins, "repo", "work", "team"); err == nil {
		t.Error("old_scope 'work' was accepted, want a CHECK failure")
	}
	if err := execSQL(ctx, s, ins, "repo", "personal", "work"); err == nil {
		t.Error("new_scope 'work' was accepted, want a CHECK failure")
	}
}

// TestScopeStateSeedRow checks the single seeded scope_state row and its single-row rule.
//
// @created-by T005
func TestScopeStateSeedRow(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if n := countRows(t, s, `SELECT COUNT(*) FROM scope_state`); n != 1 {
		t.Fatalf("scope_state rows = %d, want 1", n)
	}
	if st := sqlOne(t, s, `SELECT bundle_state FROM scope_state WHERE id = 1`); st != "none" {
		t.Errorf("bundle_state = %q, want none", st)
	}
	if p := sqlOne(t, s, `SELECT problems_json FROM scope_state WHERE id = 1`); p != "[]" {
		t.Errorf("problems_json = %q, want []", p)
	}
	if n := countRows(t, s,
		`SELECT COUNT(*) FROM scope_state WHERE bundle_path IS NULL AND message IS NULL
			AND last_ok_read_at IS NULL AND checked_at IS NULL`); n != 1 {
		t.Error("the seed row must have NULL bundle_path, message, last_ok_read_at and checked_at")
	}
	if err := execSQL(ctx, s, `INSERT INTO scope_state(id) VALUES (2)`); err == nil {
		t.Error("a second scope_state row (id = 2) was accepted, want a CHECK failure")
	}
	for _, st := range []string{"ok", "invalid", "none"} {
		if err := execSQL(ctx, s, `UPDATE scope_state SET bundle_state = ?`, st); err != nil {
			t.Errorf("bundle_state %q rejected: %v", st, err)
		}
	}
	if err := execSQL(ctx, s, `UPDATE scope_state SET bundle_state = 'broken'`); err == nil {
		t.Error("bundle_state 'broken' was accepted, want a CHECK failure")
	}
}

// seedV7Store creates a store at version 7 (real migrations 0001 to 0007) with rows in
// every table that gets the scope column.
func seedV7Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{
		"0001_init.sql", "0002_collector.sql", "0003_carder.sql", "0004_mcp_failures.sql",
		"0005_brain_sync.sql", "0006_contradictions.sql", "0007_card_quality.sql",
	} {
		data, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("read real %s: %v", name, err)
		}
		fsys[name] = &fstest.MapFile{Data: data}
	}
	s, err := Open(ctx, path, ReadWrite, withMigrations(fsys))
	if err != nil {
		t.Fatalf("seed Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	if v, err := s.Version(ctx); err != nil || v != 7 {
		t.Fatalf("seed Version = %d, %v; want 7", v, err)
	}
	if _, ok := tableColumns(ctx, t, s, "items")["scope"]; ok {
		t.Fatalf("a version 7 database has items.scope, the fixture is wrong")
	}
	seedScopeRows(ctx, t, s)
}

// TestUpgradeV7ToV8KeepsData checks that a version 7 database with rows moves on without data loss
// (Open applies all later migrations, so the final version is the current one) and that every
// existing row is personal.
//
// @created-by T005
func TestUpgradeV7ToV8KeepsData(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedV7Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	requireSchemaVersion(t, s)
	wantRows := map[string]int{
		"sources": 1, "items": 1, "segments": 1, "cards": 2, "entities": 1, "card_entities": 2, "card_links": 1,
	}
	for table, want := range wantRows {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table); n != want {
			t.Errorf("%s rows after the upgrade = %d, want %d", table, n, want)
		}
	}
	for _, table := range scopeTables {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table+` WHERE scope <> 'personal'`); n != 0 {
			t.Errorf("%s has %d rows that are not personal after the upgrade, want 0", table, n)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE repo_id IS NULL AND touched_outside = 0`); n != 1 {
		t.Errorf("the migrated item must have repo_id NULL and touched_outside 0")
	}
	if title := sqlOne(t, s, `SELECT title FROM cards WHERE id = 2`); title != "Second" {
		t.Errorf("card 2 title = %q after the upgrade, want Second", title)
	}
	for _, table := range []string{"scope_repos", "item_repos", "scope_changes"} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s has %d rows after the upgrade, want 0", table, n)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM scope_state WHERE id = 1 AND bundle_state = 'none'`); n != 1 {
		t.Error("the upgrade did not seed the scope_state row")
	}
}
