package store

import (
	"context"
	"database/sql"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// migrationsUpTo returns a copy of the embedded migrations with the steps above maxVersion removed.
func migrationsUpTo(t *testing.T, maxVersion int) fstest.MapFS {
	t.Helper()
	steps, err := loadMigrations(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	out := fstest.MapFS{}
	for _, m := range steps {
		if m.version > maxVersion {
			continue
		}
		data, err := fs.ReadFile(migrationsFS, "migrations/"+m.name)
		if err != nil {
			t.Fatalf("read %s: %v", m.name, err)
		}
		out["migrations/"+m.name] = &fstest.MapFile{Data: data}
	}
	return out
}

// namedObjectExists reports whether sqlite_master holds an object of the given type and name.
func namedObjectExists(ctx context.Context, t *testing.T, db *sql.DB, typ, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = ? AND name = ?`, typ, name).Scan(&n); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	return n > 0
}

// TestModulesMigrationOnDatabaseWithIndexes checks that step 16 passes on a database of the old
// schema version 15: that database has idx_cards_updated (old step 14) and idx_cards_segment
// (old step 15), and the core has no file for the numbers 11, 12, 14 and 15 any more. The test
// builds that state from step 13 and the two indexes. Step 16 creates the module objects.
//
// @created-by T010 (044)
// @modified-by T063
// @spec FR-026b
func TestModulesMigrationOnDatabaseWithIndexes(t *testing.T) {
	ctx := t.Context()
	db := openRawDB(t, filepath.Join(t.TempDir(), "brain.sqlite"))
	if err := migrate(ctx, db, migrationsUpTo(t, 13), "migrations"); err != nil {
		t.Fatalf("migrate to 13: %v", err)
	}
	for _, stmt := range []string{
		`CREATE INDEX idx_cards_updated ON cards(updated_at, id)`,
		`CREATE INDEX idx_cards_segment ON cards(segment_id)`,
		`PRAGMA user_version = 15`,
	} {
		if _, err := db.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("old database state %q: %v", stmt, err)
		}
	}
	if v := userVersion(ctx, t, db); v != 15 {
		t.Fatalf("user_version = %d, want 15", v)
	}
	for _, idx := range []string{"idx_cards_updated", "idx_cards_segment"} {
		if !namedObjectExists(ctx, t, db, "index", idx) {
			t.Fatalf("index %s is missing before step 16", idx)
		}
	}

	if err := migrate(ctx, db, migrationsFS, "migrations"); err != nil {
		t.Fatalf("migrate to the newest version: %v", err)
	}
	if v := userVersion(ctx, t, db); v != SchemaVersion {
		t.Errorf("user_version = %d, want %d", v, SchemaVersion)
	}
	for _, obj := range []struct{ typ, name string }{
		{"table", "module_migrations"},
		{"table", "module_items"},
		{"view", "ext_cards"},
		{"index", "idx_cards_updated"},
		{"index", "idx_cards_segment"},
	} {
		if !namedObjectExists(ctx, t, db, obj.typ, obj.name) {
			t.Errorf("%s %s is missing after step 16", obj.typ, obj.name)
		}
	}
}

// TestExtCardsViewColumns checks the columns of the view ext_cards and the project slug.
//
// @created-by T010 (044)
// @spec FR-026a
func TestExtCardsViewColumns(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM ext_cards LIMIT 0`)
	if err != nil {
		t.Fatalf("select ext_cards: %v", err)
	}
	defer func() {
		if err := rows.Close(); err != nil {
			t.Errorf("close rows: %v", err)
		}
	}()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	const want = "id,item_id,segment_id,card_type,project,scope,occurred_at,updated_at"
	if got := strings.Join(cols, ","); got != want {
		t.Errorf("ext_cards columns = %s, want %s", got, want)
	}
}
