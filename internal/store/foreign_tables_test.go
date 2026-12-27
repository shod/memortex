package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// moduleTablesSQL is a version 15 database with rows in foreign tables (mod_*). The tables
// point at cards, items and segments with SET NULL and CASCADE rules.
const moduleTablesSQL = "testdata/module-tables.sql"

// foreignRule is one foreign key from a mod_* table to a core table.
//
// @created-by T075
type foreignRule struct {
	table, column, parent, onDelete string
}

// wantForeignRules are the rules that the test checks by hand below. The test compares them
// with the rules that the database declares, so a changed dump fails here first.
//
// @created-by T075
var wantForeignRules = []foreignRule{
	{"mod_cases", "item_id", "items", "SET NULL"},
	{"mod_corrections", "card_id", "cards", "SET NULL"},
	{"mod_corrections", "segment_id", "segments", "SET NULL"},
	{"mod_events", "card_id", "cards", "SET NULL"},
	{"mod_events", "segment_id", "segments", "SET NULL"},
	{"mod_unassigned", "card_id", "cards", "CASCADE"},
}

// seedModuleTablesDB writes the dump into a new database file and returns its path. The
// folder is short, so the path stays below the secret filters.
//
// @created-by T075
func seedModuleTablesDB(ctx context.Context, t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("temp folder: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	dump, err := os.ReadFile(moduleTablesSQL)
	if err != nil {
		t.Fatalf("read dump: %v", err)
	}
	path := filepath.Join(dir, "brain.sqlite")
	db := openRawDB(t, path)
	if _, err := db.ExecContext(ctx, string(dump)); err != nil {
		t.Fatalf("load dump: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw database: %v", err)
	}
	return path
}

// modTableNames lists the mod_* tables of a database in name order.
//
// @created-by T075
func modTableNames(ctx context.Context, t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name LIKE 'mod\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		t.Fatalf("list mod tables: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("list mod tables: %v", err)
	}
	return names
}

// tableFingerprint hashes the schema (table and its indexes) and all rows of one table in
// rowid order.
//
// @created-by T075
func tableFingerprint(ctx context.Context, t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	h := sha256.New()
	for _, s := range queryRows(ctx, t, db,
		`SELECT sql FROM sqlite_master WHERE tbl_name = ? AND sql IS NOT NULL ORDER BY type, name`, []any{table}) {
		_, _ = fmt.Fprintf(h, "%v\n", s)
	}
	for _, r := range queryRows(ctx, t, db, `SELECT * FROM `+table+` ORDER BY rowid`, nil) {
		_, _ = fmt.Fprintf(h, "%v\n", r)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// queryRows runs a query and returns every row as a slice of column values.
//
// @created-by T075
func queryRows(ctx context.Context, t *testing.T, db *sql.DB, query string, args []any) [][]any {
	t.Helper()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns of %q: %v", query, err)
	}
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %q: %v", query, err)
		}
		out = append(out, vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows of %q: %v", query, err)
	}
	return out
}

// fingerprints maps every mod_* table to its fingerprint.
//
// @created-by T075
func fingerprints(ctx context.Context, t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, n := range modTableNames(ctx, t, db) {
		out[n] = tableFingerprint(ctx, t, db, n)
	}
	return out
}

// declaredRules reads the foreign keys of the mod_* tables that point at the core tables.
//
// @created-by T075
func declaredRules(ctx context.Context, t *testing.T, db *sql.DB) []foreignRule {
	t.Helper()
	var out []foreignRule
	for _, table := range modTableNames(ctx, t, db) {
		for _, r := range queryRows(ctx, t, db,
			`SELECT "from", "table", on_delete FROM pragma_foreign_key_list(?) ORDER BY id`, []any{table}) {
			rule := foreignRule{table: table, column: fmt.Sprint(r[0]), parent: fmt.Sprint(r[1]), onDelete: fmt.Sprint(r[2])}
			switch rule.parent {
			case "cards", "items", "segments":
				out = append(out, rule)
			}
		}
	}
	return out
}

// countWhere counts the rows of a table that match the condition.
//
// @created-by T075
func countWhere(ctx context.Context, t *testing.T, db *sql.DB, table, where string) int {
	t.Helper()
	var n int
	q := `SELECT count(*) FROM ` + table + ` WHERE ` + where
	if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// TestForeignTablesSurviveCoreMigration opens a version 15 database with foreign mod_* tables
// in the open-source store. The open must reach the newest version, leave every mod_* table as it was,
// follow the ON DELETE rules of those tables and keep the search working.
//
// @created-by T075
// @spec FR-026
func TestForeignTablesSurviveCoreMigration(t *testing.T) {
	ctx := t.Context()
	path := seedModuleTablesDB(ctx, t)

	raw := openRawDB(t, path)
	if v := userVersion(ctx, t, raw); v != 15 {
		t.Fatalf("seed user_version = %d; want 15", v)
	}
	before := fingerprints(ctx, t, raw)
	if len(before) == 0 {
		t.Fatal("the dump has no mod_* table")
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close raw database: %v", err)
	}

	s, err := Open(ctx, path, ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Fatalf("Version = %d, %v; want %d", v, err, SchemaVersion)
	}

	after := fingerprints(ctx, t, s.db)
	if len(after) != len(before) {
		t.Fatalf("mod_* tables after = %d; before = %d", len(after), len(before))
	}
	for table, want := range before {
		if got := after[table]; got != want {
			t.Errorf("fingerprint of %s changed: %s -> %s", table, want, got)
		}
	}

	got := declaredRules(ctx, t, s.db)
	sort.Slice(got, func(i, j int) bool { return fmt.Sprint(got[i]) < fmt.Sprint(got[j]) })
	if fmt.Sprint(got) != fmt.Sprint(wantForeignRules) {
		t.Fatalf("foreign rules = %v; want %v", got, wantForeignRules)
	}

	// Search finds a card of the old database.
	hits, err := s.SearchCandidates(ctx, CandidateQuery{Match: "segment", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(hits) == 0 {
		t.Error("search found no card of the old database")
	}

	// Card 5 is the evidence of an event and of a correction: both rules SET NULL.
	if err := s.DeleteCard(ctx, 5); err != nil {
		t.Fatalf("DeleteCard 5: %v", err)
	}
	if n := countWhere(ctx, t, s.db, "mod_events", "id = 5 AND card_id IS NULL"); n != 1 {
		t.Errorf("mod_events row 5 with card_id NULL = %d; want 1", n)
	}
	if n := countWhere(ctx, t, s.db, "mod_corrections", "id = 1 AND card_id IS NULL"); n != 1 {
		t.Errorf("mod_corrections row 1 with card_id NULL = %d; want 1", n)
	}

	// Card 8 owns a mod_unassigned row: the rule CASCADE removes the row.
	if n := countWhere(ctx, t, s.db, "mod_unassigned", "card_id = 8"); n != 1 {
		t.Fatalf("mod_unassigned rows of card 8 before delete = %d; want 1", n)
	}
	if err := s.DeleteCard(ctx, 8); err != nil {
		t.Fatalf("DeleteCard 8: %v", err)
	}
	if n := countWhere(ctx, t, s.db, "mod_unassigned", "card_id = 8"); n != 0 {
		t.Errorf("mod_unassigned rows of card 8 after delete = %d; want 0", n)
	}

	// Item 6 is referenced by a mod_cases row: the rule SET NULL keeps the row.
	if _, err := s.db.ExecContext(ctx, `DELETE FROM items WHERE id = 6`); err != nil {
		t.Fatalf("delete item 6: %v", err)
	}
	if n := countWhere(ctx, t, s.db, "mod_cases", "item_id IS NULL"); n < 1 {
		t.Errorf("mod_cases rows with item_id NULL = %d; want at least 1", n)
	}
	if n := countWhere(ctx, t, s.db, "mod_cases", "1 = 1"); n != 2 {
		t.Errorf("mod_cases rows = %d; want 2", n)
	}

	// Search still works after the deletes.
	if _, err := s.SearchCandidates(ctx, CandidateQuery{Match: "segment", Limit: 10}); err != nil {
		t.Errorf("SearchCandidates after delete: %v", err)
	}
}
