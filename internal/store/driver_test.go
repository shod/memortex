package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite" // pure-Go SQLite driver (research R1)
)

// TestDriverFTS5BM25 verifies that the modernc.org/sqlite driver supports FTS5 with the
// tokenizer, prefix indexes and bm25() ranking that the store relies on (research R1, R4).
// It also records whether unicode61 folds the Cyrillic letter yo to ye.
//
// @created-by T003
func TestDriverFTS5BM25(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "driver.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	_, err = db.ExecContext(ctx, `CREATE VIRTUAL TABLE cards_fts USING fts5(
		title, keywords, questions, summary, atoms_text,
		tokenize = "unicode61 remove_diacritics 2",
		prefix = '2 3'
	)`)
	if err != nil {
		t.Fatalf("create fts5 table (FTS5 unavailable?): %v", err)
	}

	rows := [][]string{
		{"User authorization", "authorization", "how to log in", "Sign in with a token", "token session"},
		{"Service deploy", "deploy", "how to release", "Release to production", "ёлка"},
	}
	for _, r := range rows {
		if _, err := db.ExecContext(ctx,
			`INSERT INTO cards_fts(title, keywords, questions, summary, atoms_text) VALUES (?,?,?,?,?)`,
			r[0], r[1], r[2], r[3], r[4],
		); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	// Prefix match plus bm25 with per-column weights.
	var title string
	var rank float64
	err = db.QueryRowContext(ctx,
		`SELECT title, bm25(cards_fts, 5.0, 4.0, 3.0, 2.0, 1.0) AS r
		 FROM cards_fts WHERE cards_fts MATCH '"authori"*' ORDER BY r LIMIT 1`,
	).Scan(&title, &rank)
	if err != nil {
		t.Fatalf("prefix match with bm25: %v", err)
	}
	if title != "User authorization" {
		t.Fatalf("unexpected title %q", title)
	}
	t.Logf("prefix match OK: title=%q bm25=%v", title, rank)

	// Cyrillic on purpose: does unicode61 remove_diacritics 2 fold yo to ye? Log only; the result drives T004.
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM cards_fts WHERE cards_fts MATCH '"елка"'`,
	).Scan(&n); err != nil {
		t.Fatalf("yo/ye query: %v", err)
	}
	t.Logf("YO_FOLD_RESULT: query \"елка\" matched %d row(s) for stored \"ёлка\" (folded=%t)", n, n > 0)
}
