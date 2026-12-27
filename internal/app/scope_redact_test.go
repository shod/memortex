package app

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// scopeDumpTables are the scope tables that must never hold a secret.
var scopeDumpTables = []string{"scope_repos", "scope_changes", "scope_state"}

// dumpScopeTables returns every column of every row of the scope tables as one
// text, so a test can search it for a raw secret.
//
// @created-by T037
// @spec FR-025
func dumpScopeTables(t *testing.T, path string) string {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(path))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	var out strings.Builder
	for _, table := range scopeDumpTables {
		dumpScopeTable(t, db, table, &out)
	}
	return out.String()
}

// dumpScopeTable appends every row of one table to out.
//
// @created-by T037
func dumpScopeTable(t *testing.T, db *sql.DB, table string, out *strings.Builder) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "SELECT * FROM "+table)
	if err != nil {
		t.Fatalf("select %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %s: %v", table, err)
		}
		out.WriteString(table + ":")
		for i, c := range cols {
			out.WriteString(" " + c + "=" + vals[i].String)
		}
		out.WriteString("\n")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// writeSources replaces the sources.yaml of a bundle folder.
func writeSources(t *testing.T, dir string, patterns ...string) {
	t.Helper()
	src := "version: 1\nrepos:\n"
	for _, p := range patterns {
		src += "  - " + p + "\n"
	}
	src += "folders: []\n"
	if err := os.WriteFile(filepath.Join(dir, "sources.yaml"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestScopeRedactOriginAndBundleProblem checks that a token in a repository origin
// and a token quoted in a bundle problem never reach scope_repos, scope_changes,
// scope_state, the log or the status text and JSON unmasked, and that the matching
// still works on the clear origin.
//
// @created-by T037
// @spec FR-025
// @spec constitution II
func TestScopeRedactOriginAndBundleProblem(t *testing.T) {
	tok := "ghp_" + strings.Repeat("A1b2", 9)
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	ctx := context.Background()
	dbPath := config.StorePath(cfg.DataDir)
	s, err := store.Open(ctx, dbPath, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()

	repo := makeGitRepo(t, "kb", "https://"+tok+"@github.com/acme/kb.git")
	if _, err := s.UpsertScopeRepo(ctx, repo, ""); err != nil {
		t.Fatalf("UpsertScopeRepo: %v", err)
	}
	bundleDir := makeBundle(t, t.TempDir(), "github.com/acme/*")

	var buf exportLogBuffer
	r := newScopeRunner(newFakeExportClock(), s, bundleDir, nil, slog.New(slog.NewTextHandler(&buf, nil)))

	// Step 1: a valid bundle. The repository becomes team through the clear origin.
	r.recompute(ctx)
	dump := dumpScopeTables(t, dbPath)
	if !strings.Contains(dump, "origin=github.com/acme/kb") || !strings.Contains(dump, "new_scope=team") {
		t.Errorf("repository is not team with origin github.com/acme/kb:\n%s", dump)
	}

	// Step 2: a pattern that quotes a token. The problem message holds the token.
	writeSources(t, bundleDir, "github.com/"+tok)
	r.recompute(ctx)
	dump = dumpScopeTables(t, dbPath)
	if !strings.Contains(dump, "[REDACTED:") {
		t.Errorf("scope tables hold no [REDACTED:...] marker, so the bundle problem is missing:\n%s", dump)
	}

	text := statusText(t, cfg)
	rep, err := BuildStatus(ctx, cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	for name, body := range map[string]string{
		"scope tables":  dump,
		"log":           buf.text(),
		"status text":   text,
		"status --json": reportJSONString(t, rep),
	} {
		if strings.Contains(body, tok) {
			t.Errorf("%s holds the raw token:\n%s", name, body)
		}
	}
	if !strings.Contains(buf.text(), "[REDACTED:") {
		t.Errorf("log has no [REDACTED:...] marker:\n%s", buf.text())
	}
	if !strings.Contains(text, "[REDACTED:") {
		t.Errorf("status text has no [REDACTED:...] marker:\n%s", text)
	}
}
