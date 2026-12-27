package app

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the version 7 fixture and the checks

	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// noBundleQueries is the fixed query set of the no-bundle regression test. All
// queries use the default flags: no scope, no project, no type.
var noBundleQueries = []string{"invoice", "deploy migration", "sqlite", "export", "nothing-matches-this"}

// buildV7Database creates a database at schema version 7. The store can only open at the
// newest version, so the test applies the migration files 0001..0007 itself and sets
// user_version, the same way the store migration runner does. It then seeds cards with
// plain SQL that does not name any scope column. It returns the card ids.
func buildV7Database(t *testing.T, path string) []int64 {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open v7 database: %v", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	files, err := filepath.Glob(filepath.Join("..", "store", "migrations", "000[1-7]_*.sql"))
	if err != nil || len(files) != 7 {
		t.Fatalf("migration files 0001..0007: got %d, err %v", len(files), err)
	}
	slices.Sort(files)
	for _, f := range files {
		body, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			t.Fatalf("read %s: %v", f, err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("apply %s: %v", f, err)
		}
	}
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 7"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}

	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'claude_code', 'cc')`,
		`INSERT INTO items(id, source_id, external_id, kind, occurred_at)
			VALUES (1, 1, 'sess-1', 'session', '2026-11-01T10:00:00Z'),
			       (2, 1, 'sess-2', 'session', '2026-11-02T10:00:00Z')`,
		`INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash)
			VALUES (1, 1, 0, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 'text', 4, 'h1'),
			       (2, 2, 0, '2026-11-02T10:00:00Z', '2026-11-02T10:05:00Z', 'text', 4, 'h2')`,
		`INSERT INTO cards(id, item_id, segment_id, seq, title, summary, keywords, occurred_at) VALUES
			(1, 1, 1, 0, 'Invoice export', 'The invoice export was checked', 'invoice, export', '2026-11-01T10:05:00Z'),
			(2, 1, 1, 1, 'Deploy script', 'The deploy script and the migration plan', 'deploy, migration', '2026-11-01T10:06:00Z'),
			(3, 2, 2, 0, 'Invoice deploy', 'The invoice deploy needs a migration', 'invoice, deploy, migration', '2026-11-02T10:05:00Z'),
			(4, 2, 2, 1, 'SQLite notes', 'SQLite FTS5 notes', 'sqlite, fts5', '2026-11-02T10:06:00Z')`,
		`INSERT INTO entities(id, kind, name, display_name) VALUES (1, 'tech', 'sqlite', 'SQLite')`,
		`INSERT INTO card_entities(card_id, entity_id) VALUES (3, 1), (4, 1)`,
		`INSERT INTO card_links(src_card_id, dst_card_id) VALUES (3, 1)`,
	}
	for _, q := range steps {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil || v != 7 {
		t.Fatalf("fixture version = %d, %v; want 7", v, err)
	}
	return []int64{1, 2, 3, 4}
}

// noBundleRun runs the fixed query set with the default flags and returns the card
// ids of each query, in the result order.
func noBundleRun(t *testing.T, st *store.Store) [][]int64 {
	t.Helper()
	fixed := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	s := search.New(st, search.WithClock(func() time.Time { return fixed }))
	out := make([][]int64, 0, len(noBundleQueries))
	for _, q := range noBundleQueries {
		res, err := s.Search(context.Background(), search.Query{Text: q})
		if err != nil {
			t.Fatalf("search %q: %v", q, err)
		}
		ids := make([]int64, 0, len(res))
		for _, r := range res {
			ids = append(ids, r.CardID)
		}
		out = append(out, ids)
	}
	return out
}

// TestScopeNoBundleRegression checks that a database that migrates from version 7 to 8
// and runs one scope cycle without a bundle behaves like version 7: the same search
// results in the same order, every row personal, no scope change.
//
// The search cannot run on a version 7 file, because the store migrates on open. The
// "before" results are therefore taken right after the migration, before the scope
// cycle, and the version 7 card ids are compared with the cards after the cycle.
//
// @created-by T026
// @spec SC-002
func TestScopeNoBundleRegression(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memortex.db")
	v7Cards := buildV7Database(t, path)

	st, err := store.Open(ctx, path, store.ReadWrite)
	if err != nil {
		t.Fatalf("open and migrate: %v", err)
	}
	defer func() { _ = st.Close() }()
	if v, err := st.Version(ctx); err != nil || v != store.SchemaVersion {
		t.Fatalf("version after open = %d, %v; want %d", v, err, store.SchemaVersion)
	}

	// A repository that stays personal is not a change.
	if _, err := st.UpsertScopeRepo(ctx, t.TempDir(), "github.com/acme/app"); err != nil {
		t.Fatalf("upsert scope repo: %v", err)
	}

	before := noBundleRun(t, st)
	nonEmpty := 0
	for _, ids := range before {
		if len(ids) > 0 {
			nonEmpty++
		}
	}
	if nonEmpty < 3 {
		t.Fatalf("fixture is too weak: only %d of %d queries return cards", nonEmpty, len(noBundleQueries))
	}

	runner := newScopeRunner(newFakeExportClock(), st, "", nil, discardLog())
	runner.recompute(ctx)

	after := noBundleRun(t, st)
	for i, q := range noBundleQueries {
		if !slices.Equal(before[i], after[i]) {
			t.Errorf("query %q: card ids %v before the cycle, %v after; want the same order", q, before[i], after[i])
		}
	}

	status, err := st.ScopeState(ctx)
	if err != nil {
		t.Fatalf("scope state: %v", err)
	}
	if status.BundleState != "none" {
		t.Errorf("scope_state.bundle_state = %q, want none", status.BundleState)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	// Plain SQL checks on the file: every row personal, the v7 cards kept, no change row.
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open for checks: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, table := range []string{"items", "segments", "cards", "entities", "card_links"} {
		var total, personal int
		q := `SELECT COUNT(*), COALESCE(SUM(scope = 'personal'), 0) FROM ` + table
		if err := db.QueryRowContext(ctx, q).Scan(&total, &personal); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if total == 0 || total != personal {
			t.Errorf("%s: %d rows, %d personal; want every row personal", table, total, personal)
		}
	}
	var repoScope string
	if err := db.QueryRowContext(ctx, `SELECT scope FROM scope_repos`).Scan(&repoScope); err != nil || repoScope != "personal" {
		t.Errorf("scope_repos scope = %q, %v; want personal", repoScope, err)
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM cards ORDER BY id`)
	if err != nil {
		t.Fatalf("list cards: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var gotCards []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan card id: %v", err)
		}
		gotCards = append(gotCards, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("cards rows: %v", err)
	}
	if !slices.Equal(gotCards, v7Cards) {
		t.Errorf("cards after migration = %v, want the version 7 cards %v", gotCards, v7Cards)
	}
	var changes int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM scope_changes`).Scan(&changes); err != nil {
		t.Fatalf("count scope_changes: %v", err)
	}
	if changes != 0 {
		t.Errorf("scope_changes has %d rows, want 0", changes)
	}
}
