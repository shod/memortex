package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// insertScopeFolder inserts a scope_folders row for the given source id.
func insertScopeFolder(ctx context.Context, s *Store, id, sourceID int, scope string) error {
	return execSQL(ctx, s, `INSERT INTO scope_folders(id, source_id, root_path, scope, reason, first_seen_at, checked_at)
		VALUES (?, ?, ?, ?, 'no match', '2026-11-01T10:00:00Z', '2026-11-01T10:00:00Z')`,
		id, sourceID, `C:\notes\folder`+strings.Repeat("x", id), scope)
}

// foreignKeyOnDelete returns the ON DELETE action of the foreign key from table.column to refTable.
func foreignKeyOnDelete(ctx context.Context, t *testing.T, s *Store, table, column, refTable string) string {
	t.Helper()
	var onDelete string
	err := s.db.QueryRowContext(ctx,
		`SELECT on_delete FROM pragma_foreign_key_list(?) WHERE "from" = ? AND "table" = ?`,
		table, column, refTable).Scan(&onDelete)
	if err != nil {
		t.Errorf("foreign key %s.%s -> %s: %v", table, column, refTable, err)
		return ""
	}
	return onDelete
}

// TestMarkdownMigrationSchemaVersion checks that migration 0009 moves the schema to version 9.
//
// @created-by T004
func TestMarkdownMigrationSchemaVersion(t *testing.T) {
	s := openProjectsStore(t)
	requireSchemaVersion(t, s)
}

// TestMarkdownNewColumns checks items.stale_at, items.folder_id and source_files.file_hash.
//
// @created-by T004
func TestMarkdownNewColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)

	items := tableColumns(ctx, t, s, "items")
	if c, ok := items["stale_at"]; !ok || !strings.EqualFold(c.typ, "TEXT") || c.notNull {
		t.Errorf("items.stale_at = %+v (present %v), want a nullable TEXT", c, ok)
	}
	if c, ok := items["folder_id"]; !ok || !strings.EqualFold(c.typ, "INTEGER") || c.notNull {
		t.Errorf("items.folder_id = %+v (present %v), want a nullable INTEGER", c, ok)
	}
	files := tableColumns(ctx, t, s, "source_files")
	if c, ok := files["file_hash"]; !ok || !strings.EqualFold(c.typ, "TEXT") || c.notNull {
		t.Errorf("source_files.file_hash = %+v (present %v), want a nullable TEXT", c, ok)
	}

	// New columns are NULL on a plain insert.
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE stale_at IS NULL AND folder_id IS NULL`); n != 1 {
		t.Errorf("seeded item: %d rows with stale_at and folder_id NULL, want 1", n)
	}
}

// TestMarkdownItemsFolderForeignKey checks the items.folder_id foreign key and its SET NULL action.
//
// @created-by T004
func TestMarkdownItemsFolderForeignKey(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)

	if err := execSQL(ctx, s, `UPDATE items SET folder_id = 99`); err == nil {
		t.Error("items.folder_id accepted an unknown folder, want a foreign key failure")
	}
	if err := insertScopeFolder(ctx, s, 5, 1, "personal"); err != nil {
		t.Fatalf("insert scope_folders: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE items SET folder_id = 5`); err != nil {
		t.Fatalf("set items.folder_id: %v", err)
	}
	if err := execSQL(ctx, s, `DELETE FROM scope_folders WHERE id = 5`); err != nil {
		t.Fatalf("delete scope_folders: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE folder_id IS NULL`); n != 1 {
		t.Errorf("items with folder_id NULL after the folder was deleted = %d, want 1 (ON DELETE SET NULL)", n)
	}
	if got := foreignKeyOnDelete(ctx, t, s, "items", "folder_id", "scope_folders"); got != "SET NULL" {
		t.Errorf("items.folder_id ON DELETE = %q, want SET NULL", got)
	}
}

// TestMarkdownScopeFoldersColumns checks the columns of scope_folders against data-model.md.
//
// @created-by T004
func TestMarkdownScopeFoldersColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	want := map[string]columnInfo{
		"id":            {typ: "INTEGER"},
		"source_id":     {typ: "INTEGER", notNull: true},
		"root_path":     {typ: "TEXT", notNull: true},
		"scope":         {typ: "TEXT", notNull: true},
		"reason":        {typ: "TEXT", notNull: true},
		"first_seen_at": {typ: "TEXT", notNull: true},
		"checked_at":    {typ: "TEXT", notNull: true},
	}
	got := tableColumns(ctx, t, s, "scope_folders")
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("scope_folders.%s is missing", name)
			continue
		}
		if !strings.EqualFold(g.typ, w.typ) {
			t.Errorf("scope_folders.%s type = %q, want %q", name, g.typ, w.typ)
		}
		if w.notNull && !g.notNull {
			t.Errorf("scope_folders.%s is nullable, want NOT NULL", name)
		}
		if !w.notNull && g.notNull && name != "id" {
			t.Errorf("scope_folders.%s is NOT NULL, want nullable", name)
		}
	}
	if len(got) != len(want) {
		t.Errorf("scope_folders has %d columns, want %d", len(got), len(want))
	}
	// The scope column defaults to 'personal'.
	var dflt string
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(dflt_value, '') FROM pragma_table_info('scope_folders') WHERE name = 'scope'`).Scan(&dflt)
	if err != nil || dflt != "'personal'" {
		t.Errorf("scope_folders.scope default = %q, %v; want 'personal'", dflt, err)
	}
}

// TestMarkdownScopeFoldersConstraints checks the UNIQUE source_id, the scope CHECK and the
// cascade from sources.
//
// @created-by T004
func TestMarkdownScopeFoldersConstraints(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	seedScopeRows(ctx, t, s)
	if err := execSQL(ctx, s, `INSERT INTO sources(id, kind, name) VALUES (2, 'markdown', 'markdown:notes')`); err != nil {
		t.Fatalf("insert second source: %v", err)
	}

	if err := insertScopeFolder(ctx, s, 1, 1, "personal"); err != nil {
		t.Fatalf("insert scope_folders: %v", err)
	}
	if err := insertScopeFolder(ctx, s, 2, 1, "personal"); err == nil {
		t.Error("a second folder row for the same source was accepted, want a UNIQUE failure")
	}
	if err := insertScopeFolder(ctx, s, 3, 99, "personal"); err == nil {
		t.Error("scope_folders accepted an unknown source, want a foreign key failure")
	}
	if err := insertScopeFolder(ctx, s, 4, 2, "work"); err == nil {
		t.Error("scope_folders.scope accepted 'work', want a CHECK failure")
	}
	if err := insertScopeFolder(ctx, s, 5, 2, "team"); err != nil {
		t.Errorf("scope_folders.scope rejected 'team': %v", err)
	}
	if got := foreignKeyOnDelete(ctx, t, s, "scope_folders", "source_id", "sources"); got != "CASCADE" {
		t.Errorf("scope_folders.source_id ON DELETE = %q, want CASCADE", got)
	}
	if err := execSQL(ctx, s, `DELETE FROM sources WHERE id = 2`); err != nil {
		t.Fatalf("delete source: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM scope_folders WHERE source_id = 2`); n != 0 {
		t.Errorf("scope_folders rows of the deleted source = %d, want 0 (CASCADE)", n)
	}
}

// TestMarkdownScopeChangesSourceKind checks that scope_changes accepts 'repo' and 'folder'
// and rejects 'file'.
//
// @created-by T004
func TestMarkdownScopeChangesSourceKind(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	const ins = `INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
		VALUES (?, 'key', ?, ?, 'a reason', '2026-11-01T10:00:00Z')`
	for _, kind := range []string{"repo", "folder"} {
		if err := execSQL(ctx, s, ins, kind, "personal", "team"); err != nil {
			t.Errorf("source_kind %q rejected: %v", kind, err)
		}
	}
	for _, kind := range []string{"file", "", "FOLDER"} {
		if err := execSQL(ctx, s, ins, kind, "personal", "team"); err == nil {
			t.Errorf("source_kind %q was accepted, want a CHECK failure", kind)
		}
	}
	// The two scope CHECK constraints survive the table rebuild.
	if err := execSQL(ctx, s, ins, "folder", "work", "team"); err == nil {
		t.Error("old_scope 'work' was accepted, want a CHECK failure")
	}
	if err := execSQL(ctx, s, ins, "folder", "personal", "work"); err == nil {
		t.Error("new_scope 'work' was accepted, want a CHECK failure")
	}
}

// TestMarkdownIndexes checks the three new indexes and the rebuilt scope_changes index.
//
// @created-by T004
func TestMarkdownIndexes(t *testing.T) {
	s := openProjectsStore(t)
	for _, c := range []struct {
		name, table, column string
	}{
		{"idx_scope_changes_time", "scope_changes", "changed_at"},
		{"idx_items_stale", "items", "stale_at"},
		{"idx_source_files_hash", "source_files", "file_hash"},
	} {
		ddl := tableSQL(t, s, c.name)
		if ddl == "" {
			t.Errorf("index %s does not exist", c.name)
			continue
		}
		if !hasIndex(t, s, c.table, []string{c.column}) {
			t.Errorf("%s has no index on %s", c.table, c.column)
		}
	}
	// The two new indexes are partial: they skip NULL values.
	for name, cond := range map[string]string{
		"idx_items_stale":       "stale_at IS NOT NULL",
		"idx_source_files_hash": "file_hash IS NOT NULL",
	} {
		if ddl := tableSQL(t, s, name); !strings.Contains(strings.ToUpper(ddl), strings.ToUpper(cond)) {
			t.Errorf("index %s = %q, want a partial index with WHERE %s", name, ddl, cond)
		}
	}
}

// TestMarkdownSettings checks the three settings that migration 0009 adds.
//
// @created-by T004
func TestMarkdownSettings(t *testing.T) {
	s := openProjectsStore(t)
	for key, want := range map[string]string{
		"search.stale_pct":           "30",
		"markdown.max_segment_chars": "8000",
		"markdown.max_file_bytes":    "1048576",
	} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM settings WHERE key = ?`, key); n != 1 {
			t.Errorf("setting %s: %d rows, want 1", key, n)
			continue
		}
		if got := sqlOne(t, s, `SELECT value FROM settings WHERE key = ?`, key); got != want {
			t.Errorf("setting %s = %q, want %q", key, got, want)
		}
	}
}

// seedV8Store creates a store at version 8 (real migrations 0001 to 0008) with rows in
// items, cards, source_files and scope_changes. One item and one card are team scope, so
// the upgrade has non-default values to keep.
func seedV8Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	fsys := fstest.MapFS{}
	for _, name := range []string{
		"0001_init.sql", "0002_collector.sql", "0003_carder.sql", "0004_mcp_failures.sql",
		"0005_brain_sync.sql", "0006_contradictions.sql", "0007_card_quality.sql", "0008_scope.sql",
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
	if v, err := s.Version(ctx); err != nil || v != 8 {
		t.Fatalf("seed Version = %d, %v; want 8", v, err)
	}
	if _, ok := tableColumns(ctx, t, s, "items")["stale_at"]; ok {
		t.Fatalf("a version 8 database has items.stale_at, the fixture is wrong")
	}
	seedScopeRows(ctx, t, s)
	steps := []string{
		`UPDATE items SET scope = 'team', touched_outside = 1 WHERE id = 1`,
		`UPDATE cards SET scope = 'team' WHERE id = 2`,
		`INSERT INTO source_files(id, source_id, path, size_bytes, mtime, item_id, state)
			VALUES (1, 1, 'C:\logs\a.jsonl', 120, '2026-11-01T10:00:00Z', 1, 'gone')`,
		`INSERT INTO scope_changes(id, source_kind, source_key, old_scope, new_scope, reason, changed_at)
			VALUES (1, 'repo', 'github.com/acme/app', 'personal', 'team', 'pattern github.com/acme/*', '2026-11-01T10:00:00Z')`,
		`INSERT INTO scope_changes(id, source_kind, source_key, old_scope, new_scope, reason, changed_at)
			VALUES (2, 'repo', 'github.com/acme/lib', 'team', 'personal', 'no match', '2026-11-02T10:00:00Z')`,
	}
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
}

// TestUpgradeV8ToV9KeepsData checks that a version 8 database with items, cards and
// scope_changes rows moves to version 9 without data loss: every old row keeps its values
// and no item becomes stale.
//
// @created-by T004
func TestUpgradeV8ToV9KeepsData(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	seedV8Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	requireSchemaVersion(t, s)
	wantRows := map[string]int{
		"sources": 1, "items": 1, "segments": 1, "cards": 2, "entities": 1, "card_entities": 2,
		"card_links": 1, "source_files": 1, "scope_changes": 2, "scope_folders": 0,
	}
	for table, want := range wantRows {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table); n != want {
			t.Errorf("%s rows after the upgrade = %d, want %d", table, n, want)
		}
	}

	// Old values stay as they were.
	if n := countRows(t, s,
		`SELECT COUNT(*) FROM items WHERE id = 1 AND source_id = 1 AND external_id = 'sess-1'
			AND scope = 'team' AND touched_outside = 1 AND repo_id IS NULL`); n != 1 {
		t.Error("the migrated item lost a value")
	}
	if title := sqlOne(t, s, `SELECT title FROM cards WHERE id = 2`); title != "Second" {
		t.Errorf("card 2 title = %q after the upgrade, want Second", title)
	}
	if sc := sqlOne(t, s, `SELECT scope FROM cards WHERE id = 2`); sc != "team" {
		t.Errorf("card 2 scope = %q after the upgrade, want team", sc)
	}
	if n := countRows(t, s,
		`SELECT COUNT(*) FROM source_files WHERE id = 1 AND path = 'C:\logs\a.jsonl' AND size_bytes = 120
			AND state = 'gone' AND item_id = 1`); n != 1 {
		t.Error("the migrated source_files row lost a value")
	}
	if n := countRows(t, s,
		`SELECT COUNT(*) FROM scope_changes WHERE
			(id = 1 AND source_kind = 'repo' AND source_key = 'github.com/acme/app'
				AND old_scope = 'personal' AND new_scope = 'team'
				AND reason = 'pattern github.com/acme/*' AND changed_at = '2026-11-01T10:00:00Z')
			OR (id = 2 AND source_kind = 'repo' AND source_key = 'github.com/acme/lib'
				AND old_scope = 'team' AND new_scope = 'personal'
				AND reason = 'no match' AND changed_at = '2026-11-02T10:00:00Z')`); n != 2 {
		t.Errorf("scope_changes rows with the old values = %d, want 2", n)
	}

	// New columns are NULL and no item is stale.
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE stale_at IS NOT NULL`); n != 0 {
		t.Errorf("%d items are stale after the upgrade, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items WHERE folder_id IS NOT NULL`); n != 0 {
		t.Errorf("%d items have a folder after the upgrade, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM source_files WHERE file_hash IS NOT NULL`); n != 0 {
		t.Errorf("%d source_files rows have a hash after the upgrade, want 0", n)
	}

	// The rebuilt scope_changes table accepts the new kind and keeps its index.
	if err := execSQL(ctx, s, `INSERT INTO scope_changes(source_kind, source_key, old_scope, new_scope, reason, changed_at)
		VALUES ('folder', 'notes', 'personal', 'team', 'folder notes', '2026-11-03T10:00:00Z')`); err != nil {
		t.Errorf("source_kind 'folder' rejected after the upgrade: %v", err)
	}
	if !hasIndex(t, s, "scope_changes", []string{"changed_at"}) {
		t.Error("scope_changes has no index on changed_at after the upgrade")
	}
	for key, want := range map[string]string{
		"search.stale_pct": "30", "markdown.max_segment_chars": "8000", "markdown.max_file_bytes": "1048576",
	} {
		if got := sqlOne(t, s, `SELECT value FROM settings WHERE key = ?`, key); got != want {
			t.Errorf("setting %s = %q after the upgrade, want %q", key, got, want)
		}
	}
}
