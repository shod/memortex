package app

import (
	"bytes"
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, for the read-only checks on a second connection

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// folderTeamName is the allowlisted folder name of the folder-scope fixtures.
const folderTeamName = "team-notes"

// folderSnapshot returns an ok bundle snapshot that maps folderTeamName to teamPath.
func folderSnapshot(t *testing.T, teamPath string) bundle.Snapshot {
	t.Helper()
	return bundle.Snapshot{
		State:   bundle.StateOK,
		ID:      "test-team",
		Root:    t.TempDir(),
		Folders: map[string]string{folderTeamName: teamPath},
	}
}

// folderTarget returns the target of the folder id from the input.
func folderTarget(t *testing.T, in store.ScopeInput, id int64) store.ScopeTarget {
	t.Helper()
	for _, f := range in.Folders {
		if f.ID == id {
			return f
		}
	}
	t.Fatalf("no folder target for id %d in %+v", id, in.Folders)
	return store.ScopeTarget{}
}

// TestScopeFolderTargets checks the scope and the reason of a folder for each place of its root
// relative to the mapped path of an allowlisted folder name (research R14).
//
// @created-by T040
// @spec FR-026
func TestScopeFolderTargets(t *testing.T) {
	mapped := filepath.Join(t.TempDir(), "team")
	cases := []struct {
		name       string
		root       string
		wantScope  string
		wantReason string
	}{
		{"root equals the mapped path", mapped, scopeTeam, "folder " + folderTeamName},
		{"root inside the mapped path", filepath.Join(mapped, "sub", "deeper"), scopeTeam, "folder " + folderTeamName},
		{"sibling with the same name prefix", mapped + "-private", scopePersonal, scopeReasonNoMatch},
		{"parent of the mapped path", filepath.Dir(mapped), scopePersonal, scopeReasonNoMatch},
		{"unrelated root", filepath.Join(t.TempDir(), "other"), scopePersonal, scopeReasonNoMatch},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in, _ := computeScope(folderSnapshot(t, mapped), "bundle", nil,
				[]store.ScopeFolder{{ID: 7, SourceID: 1, RootPath: c.root, Scope: scopePersonal, Reason: scopeReasonNoMatch}})
			got := folderTarget(t, in, 7)
			if got.Scope != c.wantScope || got.Reason != c.wantReason {
				t.Errorf("target = %s / %q, want %s / %q", got.Scope, got.Reason, c.wantScope, c.wantReason)
			}
		})
	}
}

// TestScopeFolderCaseIgnoredOnWindows checks that the comparison of the root and the mapped path
// ignores case on Windows only.
//
// @created-by T040
// @spec FR-026
func TestScopeFolderCaseIgnoredOnWindows(t *testing.T) {
	mapped := filepath.Join(t.TempDir(), "Team")
	upper := strings.ToUpper(mapped)
	in, _ := computeScope(folderSnapshot(t, mapped), "bundle", nil,
		[]store.ScopeFolder{{ID: 3, SourceID: 1, RootPath: upper, Scope: scopePersonal, Reason: scopeReasonNoMatch}})
	got := folderTarget(t, in, 3)
	want := scopePersonal
	if runtime.GOOS == "windows" {
		want = scopeTeam
	}
	if got.Scope != want {
		t.Errorf("scope of %q under %q on %s = %s, want %s", upper, mapped, runtime.GOOS, got.Scope, want)
	}
}

// TestScopeFolderFailClosed checks that a missing or invalid bundle gives every folder the scope
// personal, even when the folder was team and the mapping would match.
//
// @created-by T040
// @spec FR-026
func TestScopeFolderFailClosed(t *testing.T) {
	mapped := filepath.Join(t.TempDir(), "team")
	for _, tc := range []struct {
		name   string
		snap   bundle.Snapshot
		reason string
	}{
		{"no bundle", bundle.Snapshot{State: bundle.StateNone}, scopeReasonNoBundle},
		{"invalid bundle", bundle.Snapshot{State: bundle.StateInvalid, Folders: map[string]string{folderTeamName: mapped}}, scopeReasonInvalid},
		{"unknown state", bundle.Snapshot{State: bundle.State("bogus"), Folders: map[string]string{folderTeamName: mapped}}, scopeReasonNoBundle},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in, changes := computeScope(tc.snap, "bundle", nil,
				[]store.ScopeFolder{{ID: 5, SourceID: 1, RootPath: mapped, Scope: scopeTeam, Reason: "folder " + folderTeamName}})
			got := folderTarget(t, in, 5)
			if got.Scope != scopePersonal || got.Reason != tc.reason {
				t.Errorf("target = %s / %q, want %s / %q", got.Scope, got.Reason, scopePersonal, tc.reason)
			}
			if len(changes) != 1 || changes[0].kind != "folder" || changes[0].from != scopeTeam || changes[0].to != scopePersonal {
				t.Errorf("changes = %+v, want one folder change team -> personal", changes)
			}
		})
	}
}

// TestScopeFolderChangeKind checks that a folder whose scope changes is reported as a change of
// kind "folder", and that an unchanged folder is not reported.
//
// @created-by T040
// @spec FR-026
func TestScopeFolderChangeKind(t *testing.T) {
	mapped := filepath.Join(t.TempDir(), "team")
	in, changes := computeScope(folderSnapshot(t, mapped), "bundle", nil, []store.ScopeFolder{
		{ID: 1, SourceID: 1, RootPath: mapped, Scope: scopePersonal, Reason: scopeReasonNoMatch},
		{ID: 2, SourceID: 2, RootPath: filepath.Join(t.TempDir(), "mine"), Scope: scopePersonal, Reason: scopeReasonNoMatch},
	})
	if len(in.Folders) != 2 {
		t.Fatalf("folder targets = %d, want 2 (one per known folder)", len(in.Folders))
	}
	if len(changes) != 1 {
		t.Fatalf("changes = %+v, want exactly one", changes)
	}
	c := changes[0]
	if c.kind != "folder" || c.from != scopePersonal || c.to != scopeTeam || c.reason != "folder "+folderTeamName {
		t.Errorf("change = %+v, want folder personal -> team (folder %s)", c, folderTeamName)
	}
}

// writeFolderBundle writes a valid bundle that allowlists the folder name folderTeamName and
// no repository.
func writeFolderBundle(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "bundle")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"bundle.yaml":  "version: 1\nid: test-team\n",
		"sources.yaml": "version: 1\nrepos: []\nfolders:\n  - " + folderTeamName + "\n",
	}
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// scopeQuery runs a read-only query on a second connection and returns the rows as strings.
func scopeQuery(t *testing.T, cfg config.Config, q string) [][]string {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open second connection: %v", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]string
	for rows.Next() {
		vals := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan %q: %v", q, err)
		}
		row := make([]string, len(cols))
		for i, v := range vals {
			row[i] = v.String
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// useConfigStore opens the store at the data folder of cfg and puts it in env, so a read-only
// query on config.StorePath(cfg.DataDir) sees what the test writes. mdLifeConfig makes its own
// temp data folder, which is not the folder of the store that newMdLifeEnv opens.
//
// @created-by T043
func useConfigStore(t *testing.T, env *mdLifeEnv, cfg config.Config) {
	t.Helper()
	st, err := store.Open(t.Context(), config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	env.st = st
}

// TestScopeFolderChangeLoggedAsFolder runs the real runner on the real store: a folder source
// whose root is the mapped path becomes team, the log line carries source_kind=folder, and the
// store gets one scope_changes row of kind folder.
//
// @created-by T040
// @spec FR-026
func TestScopeFolderChangeLoggedAsFolder(t *testing.T) {
	env := newMdLifeEnv(t)
	root := mdLifeRoot(t)
	cfg := mdLifeConfig(t, map[string]string{"notes": root})
	useConfigStore(t, env, cfg)
	env.start(t, cfg) // the production path stores the folder row

	var logBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logBuf, nil))
	runner := newScopeRunner(newFakeExportClock(), env.st, writeFolderBundle(t),
		map[string]string{folderTeamName: root}, log)
	runner.recompute(t.Context())

	var line string
	for _, l := range strings.Split(logBuf.String(), "\n") {
		if strings.Contains(l, `msg="scope changed"`) && strings.Contains(l, "source_kind=folder") {
			line = l
		}
	}
	if line == "" {
		t.Fatalf("no \"scope changed\" line with source_kind=folder in the log:\n%s", logBuf.String())
	}
	for _, want := range []string{"from=personal", "to=team", `reason="folder ` + folderTeamName + `"`} {
		if !strings.Contains(line, want) {
			t.Errorf("log line %q lacks %q", line, want)
		}
	}

	rows := scopeQuery(t, cfg, `SELECT source_kind, old_scope, new_scope, reason FROM scope_changes WHERE source_kind = 'folder'`)
	if len(rows) != 1 || strings.Join(rows[0], "|") != "folder|personal|team|folder "+folderTeamName {
		t.Errorf("folder scope_changes rows = %v, want one row folder|personal|team|folder %s", rows, folderTeamName)
	}
}

// TestScopeFolderMovedFileFollowsNewSource moves a file from a team folder source to a personal
// folder source. After the next recompute the item is personal, and the move adds no
// scope_changes row (FR-027).
//
// @created-by T040
// @spec FR-027
func TestScopeFolderMovedFileFollowsNewSource(t *testing.T) {
	env := newMdLifeEnv(t)
	teamRoot, personalRoot := mdLifeRoot(t), mdLifeRoot(t)
	cfg := mdLifeConfig(t, map[string]string{"team": teamRoot, "mine": personalRoot})
	useConfigStore(t, env, cfg)
	rows := env.start(t, cfg)
	teamJob, personalJob := env.job(t, cfg, rows["team"]), env.job(t, cfg, rows["mine"])

	mdLifeWrite(t, teamRoot, "plan.md", "zqmoved")
	env.run(t, teamJob)
	env.run(t, personalJob)

	runner := newScopeRunner(newFakeExportClock(), env.st, writeFolderBundle(t),
		map[string]string{folderTeamName: teamRoot}, discardLog())
	runner.recompute(t.Context())

	itemScope := func() (scope, sourceID string) {
		t.Helper()
		got := scopeQuery(t, cfg, `SELECT scope, source_id FROM items`)
		if len(got) != 1 {
			t.Fatalf("items = %v, want exactly one", got)
		}
		return got[0][0], got[0][1]
	}
	scope, sourceBefore := itemScope()
	if scope != scopeTeam {
		t.Fatalf("scope of the item in the team source = %s, want team", scope)
	}
	changesBefore := scopeQuery(t, cfg, `SELECT COUNT(*) FROM scope_changes`)[0][0]

	// Move the file to the personal source and let the collector see it.
	if err := os.Rename(filepath.Join(teamRoot, "plan.md"), filepath.Join(personalRoot, "plan.md")); err != nil {
		t.Fatalf("move file: %v", err)
	}
	env.run(t, teamJob)
	env.run(t, personalJob)

	_, sourceAfter := itemScope()
	if sourceAfter == sourceBefore {
		t.Fatalf("item source = %s after the move, want a different source (the move was not detected)", sourceAfter)
	}
	runner.recompute(t.Context())

	if scope, _ := itemScope(); scope != scopePersonal {
		t.Errorf("scope of the moved item = %s, want personal", scope)
	}
	if got := scopeQuery(t, cfg, `SELECT COUNT(*) FROM scope_changes`)[0][0]; got != changesBefore {
		t.Errorf("scope_changes rows = %s after the move, want %s (the move adds none)", got, changesBefore)
	}
}
