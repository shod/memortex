package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (research R1)
)

// openSchemaDB executes the SQL files at paths, in order, into a fresh temporary database.
//
// @created-by T005
// @modified-by T049
func openSchemaDB(t *testing.T, paths ...string) *sql.DB {
	t.Helper()
	var script []byte
	for _, path := range paths {
		part, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		script = append(script, part...)
		script = append(script, '\n')
	}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "schema.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(t.Context(), string(script)); err != nil {
		t.Fatalf("execute %v: %v", paths, err)
	}
	return db
}

// schemaObjects returns the sorted "type:name" list of schema objects in db.
//
// @created-by T005
func schemaObjects(ctx context.Context, t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		`SELECT type, name FROM sqlite_master
		 WHERE type IN ('table','index','trigger','view') AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var typ, name string
		if err := rows.Scan(&typ, &name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, typ+":"+name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	slices.Sort(out)
	return out
}

// wantSchemaVersion is the schema version the tests expect. A new migration changes only this
// constant; every schema version test calls requireSchemaVersion.
//
// @created-by T009 (038)
// @modified-by T010 (044)
// @modified-by T003 (261216-limit-auto-links)
const wantSchemaVersion = 18

// requireSchemaVersion fails the test when the build constant or the stored version of s
// differs from wantSchemaVersion.
//
// @created-by T009 (038)
func requireSchemaVersion(t *testing.T, s *Store) {
	t.Helper()
	if SchemaVersion != wantSchemaVersion {
		t.Errorf("SchemaVersion = %d, want %d", SchemaVersion, wantSchemaVersion)
	}
	if v, err := s.Version(t.Context()); err != nil || v != wantSchemaVersion {
		t.Errorf("Version = %d, %v; want %d", v, err, wantSchemaVersion)
	}
}

// TestMigrationMatchesDesignSchema checks that the migrations 0001..0018 (without the reserved numbers) create the same
// schema objects as docs/design/schema.sql and that the default settings rows exist.
//
// @created-by T005
// @modified-by T049
// @modified-by T006
// @modified-by T062
// @modified-by T006 (030)
// @modified-by T005 (031)
// @modified-by T005 (032)
// @modified-by T007 (035)
// @modified-by T004 (036)
// @modified-by T009 (038)
// @modified-by T015 (039)
// @modified-by T010 (044)
// @modified-by T063
// @spec FR-001, FR-005
func TestMigrationMatchesDesignSchema(t *testing.T) {
	ctx := t.Context()
	migDB := openSchemaDB(t,
		filepath.Join("migrations", "0001_init.sql"),
		filepath.Join("migrations", "0002_collector.sql"),
		filepath.Join("migrations", "0003_carder.sql"),
		filepath.Join("migrations", "0004_mcp_failures.sql"),
		filepath.Join("migrations", "0005_brain_sync.sql"),
		filepath.Join("migrations", "0006_contradictions.sql"),
		filepath.Join("migrations", "0007_card_quality.sql"),
		filepath.Join("migrations", "0008_scope.sql"),
		filepath.Join("migrations", "0009_markdown.sql"),
		filepath.Join("migrations", "0010_card_profiles.sql"),
		filepath.Join("migrations", "0013_scope_mcp.sql"),
		filepath.Join("migrations", "0016_modules.sql"),
		filepath.Join("migrations", "0018_status_indexes.sql"))
	designDB := openSchemaDB(t, filepath.Join("..", "..", "docs", "design", "schema.sql"))

	got := schemaObjects(ctx, t, migDB)
	want := schemaObjects(ctx, t, designDB)
	if len(got) == 0 {
		t.Fatal("migration created no schema objects")
	}
	if !slices.Equal(got, want) {
		t.Fatalf("schema objects differ:\nmigration: %v\ndesign:    %v", got, want)
	}

	defaults := map[string]string{
		"search.half_life_days": "120",
		"search.top_k":          "8",
		"search.candidates":     "50",
		"llm.provider":          "claude-cli",
		"llm.model":             "haiku",
		"llm.max_card_chars":    "12000",
		"cc.idle_minutes":       "30",
		"cc.run_min_tool_calls": "40",
		"cc.run_min_minutes":    "30",
		"cc.min_user_turns":     "2",
		"cc.min_chars":          "500",
		"budget.daily_cards":    "300",
		"budget.daily_usd":      "1.00",

		"llm.timeout_s":              "300",
		"llm.price_in_usd_per_mtok":  "0.10",
		"llm.price_out_usd_per_mtok": "0.50",

		"contradict.max_pairs": "3",
		"contradict.daily_usd": "0.20",

		"quality.thin_chars":         "40",
		"quality.dup_threshold_pct":  "80",
		"quality.unused_days":        "30",
		"quality.worst_limit":        "20",
		"search.feedback_wrong_pct":  "30",
		"search.feedback_useful_pct": "120",
		"feedback.reason_max":        "500",

		"search.stale_pct":           "30",
		"markdown.max_segment_chars": "8000",
		"markdown.max_file_bytes":    "1048576",
	}
	for key, want := range defaults {
		var value string
		err := migDB.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
		if err != nil {
			t.Errorf("default setting %q: %v", key, err)
			continue
		}
		if value != want {
			t.Errorf("setting %q = %q, want %q", key, value, want)
		}
	}
	var n int
	if err := migDB.QueryRowContext(ctx, `SELECT count(*) FROM settings`).Scan(&n); err != nil {
		t.Fatalf("count settings: %v", err)
	}
	if n != len(defaults) {
		t.Errorf("settings rows = %d, want %d", n, len(defaults))
	}
}

// TestMigration0005AddsSyncSchema checks that migration 0005 adds the identity
// columns, the unique index and the six sync tables on top of 0001..0004.
// docs/design/schema.sql is updated in T062, so it is not compared here.
//
// @created-by T007
func TestMigration0005AddsSyncSchema(t *testing.T) {
	ctx := t.Context()
	files := []string{"0001_init.sql", "0002_collector.sql", "0003_carder.sql", "0004_mcp_failures.sql"}
	var paths []string
	for _, f := range files {
		paths = append(paths, filepath.Join("migrations", f))
	}
	before := schemaObjects(ctx, t, openSchemaDB(t, paths...))
	db := openSchemaDB(t, append(paths, filepath.Join("migrations", "0005_brain_sync.sql"))...)
	after := schemaObjects(ctx, t, db)

	var added []string
	for _, o := range after {
		if !slices.Contains(before, o) {
			added = append(added, o)
		}
	}
	wantAdded := []string{
		"index:idx_cards_origin_uid",
		"table:exchange_state",
		"table:exchange_warnings",
		"table:sync_files",
		"table:sync_instances",
		"table:sync_pending_links",
		"table:sync_tombstones",
	}
	// Auto indexes are not listed (sqlite_% is excluded); explicit ones are.
	if !slices.Equal(added, wantAdded) {
		t.Fatalf("objects added by 0005 = %v; want %v", added, wantAdded)
	}

	cols := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT name FROM pragma_table_info('cards')`)
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		cols[n] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	for _, c := range []string{"uid", "origin", "sync_hash"} {
		if !cols[c] {
			t.Errorf("cards has no column %q", c)
		}
	}

	// exchange_state holds one row only.
	if _, err := db.ExecContext(ctx, `INSERT INTO exchange_state (id) VALUES (2)`); err == nil {
		t.Error("exchange_state accepted id = 2; want the CHECK (id = 1) to refuse it")
	}
	// exchange_warnings is unique per (folder, rel_path).
	ins := `INSERT INTO exchange_warnings (folder, rel_path, kind, message, raised_at) VALUES ('f', 'a.md', 'partial', 'm', 't')`
	if _, err := db.ExecContext(ctx, ins); err != nil {
		t.Fatalf("first warning: %v", err)
	}
	if _, err := db.ExecContext(ctx, ins); err == nil {
		t.Error("exchange_warnings accepted a duplicate (folder, rel_path)")
	}
}
