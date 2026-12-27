package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// moduleSteps builds a MapFS with the given files (name -> SQL) in dir "steps".
func moduleSteps(files map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for name, body := range files {
		out["steps/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	return out
}

// moduleTrack loads steps from files and returns a track that owns tables.
func moduleTrack(t *testing.T, name string, tables []string, files map[string]string) ModuleTrack {
	t.Helper()
	steps, err := LoadModuleSteps(moduleSteps(files), "steps")
	if err != nil {
		t.Fatalf("LoadModuleSteps: %v", err)
	}
	return ModuleTrack{Name: name, Steps: steps, Tables: tables}
}

// openModuleStore opens a read-write store with a fixed clock in a new folder.
func openModuleStore(ctx context.Context, t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	s, err := Open(ctx, filepath.Join(dir, "brain.sqlite"), ReadWrite, WithClock(fixedNow))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, dir
}

// moduleRows returns the "name" column of module_migrations for a track, ordered by version.
func moduleRows(ctx context.Context, t *testing.T, db *sql.DB, module string) []string {
	t.Helper()
	rows, err := db.QueryContext(ctx,
		`SELECT name FROM module_migrations WHERE module = ? ORDER BY version`, module)
	if err != nil {
		t.Fatalf("query module_migrations: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

const (
	stepOne = "CREATE TABLE m_a(id INTEGER PRIMARY KEY, v TEXT); INSERT INTO m_a(v) VALUES ('one');"
	stepTwo = "CREATE TABLE m_b(id INTEGER PRIMARY KEY); CREATE INDEX idx_m_a_v ON m_a(v);"
)

// TestLoadModuleSteps checks the file rules: sorted, numbers from 1, no gap.
//
// @created-by T011
// @spec FR-026b
func TestLoadModuleSteps(t *testing.T) {
	steps, err := LoadModuleSteps(moduleSteps(map[string]string{
		"0002_b.sql": stepTwo, "0001_a.sql": stepOne, "readme.txt": "x",
	}), "steps")
	if err != nil {
		t.Fatalf("LoadModuleSteps: %v", err)
	}
	if len(steps) != 2 || steps[0].Version != 1 || steps[0].Name != "0001_a.sql" || steps[1].Version != 2 {
		t.Fatalf("steps = %+v", steps)
	}
	for name, files := range map[string]map[string]string{
		"gap":          {"0001_a.sql": stepOne, "0003_c.sql": stepTwo},
		"starts at 2":  {"0002_b.sql": stepTwo},
		"bad prefix":   {"abc_a.sql": stepOne},
		"zero prefix":  {"0000_a.sql": stepOne},
		"duplicate no": {"0001_a.sql": stepOne, "0001_b.sql": stepTwo},
	} {
		if _, err := LoadModuleSteps(moduleSteps(files), "steps"); err == nil {
			t.Errorf("%s: LoadModuleSteps succeeded, want an error", name)
		}
	}
}

// TestApplyModuleTrackRunsOnceInOrder checks that steps run in order, rows are written,
// and a second call runs nothing.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackRunsOnceInOrder(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	track := moduleTrack(t, "mod", []string{"m_a", "m_b"},
		map[string]string{"0001_a.sql": stepOne, "0002_b.sql": stepTwo})

	if err := s.ApplyModuleTrack(ctx, track); err != nil {
		t.Fatalf("ApplyModuleTrack: %v", err)
	}
	if v, err := s.ModuleTrackVersion(ctx, "mod"); err != nil || v != 2 {
		t.Fatalf("ModuleTrackVersion = %d, %v; want 2", v, err)
	}
	if got := moduleRows(ctx, t, s.db, "mod"); strings.Join(got, ",") != "0001_a.sql,0002_b.sql" {
		t.Fatalf("rows = %v", got)
	}
	var appliedAt string
	if err := s.db.QueryRowContext(ctx,
		`SELECT applied_at FROM module_migrations WHERE module = 'mod' AND version = 1`).Scan(&appliedAt); err != nil {
		t.Fatal(err)
	}
	if appliedAt != formatTime(fixedNow()) {
		t.Errorf("applied_at = %q, want store clock %q", appliedAt, formatTime(fixedNow()))
	}

	// A second call must not run step 1 again: its INSERT would add a second row.
	if err := s.ApplyModuleTrack(ctx, track); err != nil {
		t.Fatalf("second ApplyModuleTrack: %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM m_a`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("m_a rows = %d, %v; want 1", n, err)
	}
	if v, _ := s.ModuleTrackVersion(ctx, "mod"); v != 2 {
		t.Errorf("version after second call = %d, want 2", v)
	}
}

// TestModuleTrackVersionUnknown checks that an unknown track has version 0.
//
// @created-by T011
func TestModuleTrackVersionUnknown(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	if v, err := s.ModuleTrackVersion(ctx, "nope"); err != nil || v != 0 {
		t.Fatalf("ModuleTrackVersion = %d, %v; want 0", v, err)
	}
}

// TestApplyModuleTrackFailedStepRollsBack checks that a failed step leaves the earlier
// steps, its own tables and the core data unchanged.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackFailedStepRollsBack(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	if _, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "keep", Enabled: true}); err != nil {
		t.Fatalf("seed core data: %v", err)
	}
	track := moduleTrack(t, "mod", []string{"m_a", "m_b"}, map[string]string{
		"0001_a.sql": stepOne,
		"0002_b.sql": "CREATE TABLE m_b(id INTEGER); INSERT INTO no_such_table VALUES (1);",
	})
	err := s.ApplyModuleTrack(ctx, track)
	if err == nil {
		t.Fatal("ApplyModuleTrack succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "mod") || !strings.Contains(err.Error(), "0002_b.sql") {
		t.Errorf("error %q must name the module and the step", err)
	}
	if v, _ := s.ModuleTrackVersion(ctx, "mod"); v != 1 {
		t.Errorf("version = %d, want 1 (earlier step kept)", v)
	}
	if !tableExists(ctx, t, s.db, "m_a") || tableExists(ctx, t, s.db, "m_b") {
		t.Error("m_a must exist and m_b must be rolled back")
	}
	if _, err := s.GetSourceByName(ctx, "keep"); err != nil {
		t.Errorf("core data lost: %v", err)
	}
}

// TestApplyModuleTrackOneBackup checks that one backup is made before the first pending
// step of an existing track, and none for a new track.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackOneBackup(t *testing.T) {
	ctx := t.Context()
	s, dir := openModuleStore(ctx, t)
	track := moduleTrack(t, "mod", []string{"m_a", "m_b", "m_c"}, map[string]string{
		"0001_a.sql": stepOne, "0002_b.sql": stepTwo,
		"0003_c.sql": "CREATE TABLE m_c(id INTEGER);",
	})
	first := track
	first.Steps = track.Steps[:1]
	if err := s.ApplyModuleTrack(ctx, first); err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Fatalf("new track made backups %v, want none", got)
	}
	if err := s.ApplyModuleTrack(ctx, track); err != nil {
		t.Fatalf("second apply: %v", err)
	}
	got := backups(t, dir)
	if len(got) != 1 || !strings.Contains(got[0], fixedStamp) {
		t.Fatalf("backups = %v, want exactly one with the clock stamp", got)
	}
	if err := s.ApplyModuleTrack(ctx, track); err != nil || len(backups(t, dir)) != 1 {
		t.Fatalf("a current track must make no backup: %v, %v", err, backups(t, dir))
	}
}

// TestApplyModuleTrackGuardsForeignTables checks that a step that touches a table
// outside Tables is rolled back, and indexes on a declared table are allowed.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackGuardsForeignTables(t *testing.T) {
	ctx := t.Context()
	cases := map[string]string{
		"index on cards":      "CREATE TABLE m_a(id INTEGER); CREATE INDEX idx_x ON cards(updated_at);",
		"alter core table":    "CREATE TABLE m_a(id INTEGER); ALTER TABLE items ADD COLUMN extra TEXT;",
		"undeclared table":    "CREATE TABLE m_other(id INTEGER);",
		"trigger on core":     "CREATE TABLE m_a(id INTEGER); CREATE TRIGGER trg_x AFTER INSERT ON cards BEGIN SELECT 1; END;",
		"drop core index":     "DROP INDEX idx_cards_updated;",
		"view over declared":  "CREATE TABLE m_a(id INTEGER); CREATE VIEW m_view AS SELECT id FROM m_a;",
		"drop core table row": "DROP TABLE module_items;",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s, _ := openModuleStore(ctx, t)
			track := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{"0001_bad.sql": body})
			err := s.ApplyModuleTrack(ctx, track)
			if err == nil {
				t.Fatal("ApplyModuleTrack succeeded, want an error")
			}
			if !strings.Contains(err.Error(), `"mod"`) || !strings.Contains(err.Error(), "0001_bad.sql") {
				t.Errorf("error %q must name the module and the step", err)
			}
			if strings.Contains(err.Error(), "CREATE") {
				t.Errorf("error %q must not hold step SQL", err)
			}
			if v, _ := s.ModuleTrackVersion(ctx, "mod"); v != 0 {
				t.Errorf("version = %d, want 0", v)
			}
			if tableExists(ctx, t, s.db, "m_a") {
				t.Error("m_a must be rolled back")
			}
		})
	}

	// Allowed: tables, indexes and triggers on declared tables.
	s, _ := openModuleStore(ctx, t)
	ok := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{
		"0001_ok.sql": "CREATE TABLE m_a(id INTEGER, v TEXT); CREATE INDEX idx_m_a ON m_a(v); " +
			"CREATE TRIGGER trg_m_a AFTER INSERT ON m_a BEGIN SELECT 1; END;",
	})
	ok.Tables = []string{"m_a"}
	if err := s.ApplyModuleTrack(ctx, ok); err != nil {
		t.Fatalf("allowed step failed: %v", err)
	}
}

// TestApplyModuleTrackExistingTableNeedsAdoption checks that a declared table that exists
// before step 1 is an error without adoption.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackExistingTableNeedsAdoption(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE m_a(id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	track := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{"0001_a.sql": "CREATE TABLE m_a2(id INTEGER);"})
	err := s.ApplyModuleTrack(ctx, track)
	if err == nil || !strings.Contains(err.Error(), `"mod"`) || !strings.Contains(err.Error(), "m_a") {
		t.Fatalf("error = %v, want one that names the module and the table", err)
	}
	if v, _ := s.ModuleTrackVersion(ctx, "mod"); v != 0 {
		t.Errorf("version = %d, want 0", v)
	}
}

// TestApplyModuleTrackAdoption checks that Adopt returning N writes rows 1..N without
// running those steps, and the later steps run.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackAdoption(t *testing.T) {
	ctx := t.Context()
	s, dir := openModuleStore(ctx, t)
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE m_a(id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	track := moduleTrack(t, "mod", []string{"m_a", "m_b"}, map[string]string{
		"0001_a.sql": stepOne, // would fail on the existing table if it ran
		"0002_b.sql": "CREATE TABLE m_b(id INTEGER);",
	})
	track.Adopt = func(ctx context.Context, tx *sql.Tx) (int, error) {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM m_a`).Scan(&n); err != nil {
			return 0, err
		}
		return 1, nil
	}
	if err := s.ApplyModuleTrack(ctx, track); err != nil {
		t.Fatalf("ApplyModuleTrack: %v", err)
	}
	if got := moduleRows(ctx, t, s.db, "mod"); strings.Join(got, ",") != "0001_a.sql,0002_b.sql" {
		t.Fatalf("rows = %v", got)
	}
	if !tableExists(ctx, t, s.db, "m_b") {
		t.Error("step 2 must run")
	}
	if got := backups(t, dir); len(got) != 1 {
		t.Errorf("backups = %v, want one before the pending step of an adopted track", got)
	}

	// Adopting every step runs nothing and makes no backup.
	s2, dir2 := openModuleStore(ctx, t)
	if _, err := s2.db.ExecContext(ctx, `CREATE TABLE m_a(id INTEGER PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	all := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{"0001_a.sql": stepOne})
	all.Adopt = func(context.Context, *sql.Tx) (int, error) { return 1, nil }
	if err := s2.ApplyModuleTrack(ctx, all); err != nil {
		t.Fatalf("adopt all: %v", err)
	}
	if v, _ := s2.ModuleTrackVersion(ctx, "mod"); v != 1 || len(backups(t, dir2)) != 0 {
		t.Errorf("version = %d, backups = %v; want 1 and none", v, backups(t, dir2))
	}
}

// TestApplyModuleTrackAdoptionErrors checks Adopt results that must stop the start.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackAdoptionErrors(t *testing.T) {
	boom := errors.New("unknown table set")
	cases := map[string]func(context.Context, *sql.Tx) (int, error){
		"more than the steps": func(context.Context, *sql.Tx) (int, error) { return 2, nil },
		"zero with tables":    func(context.Context, *sql.Tx) (int, error) { return 0, nil },
		"adopt error":         func(context.Context, *sql.Tx) (int, error) { return 0, boom },
	}
	for name, adopt := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			s, _ := openModuleStore(ctx, t)
			if _, err := s.db.ExecContext(ctx, `CREATE TABLE m_a(id INTEGER)`); err != nil {
				t.Fatal(err)
			}
			track := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{"0001_a.sql": "SELECT 1;"})
			track.Adopt = adopt
			err := s.ApplyModuleTrack(ctx, track)
			if err == nil || !strings.Contains(err.Error(), `"mod"`) {
				t.Fatalf("error = %v, want one that names the module", err)
			}
			if rows := moduleRows(ctx, t, s.db, "mod"); len(rows) != 0 {
				t.Errorf("rows = %v, want none after a failed adoption", rows)
			}
		})
	}
}

// TestApplyModuleTrackReadOnly checks that ReadOnly mode returns ErrReadOnly.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackReadOnly(t *testing.T) {
	ctx := t.Context()
	s, dir := openModuleStore(ctx, t)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := Open(ctx, filepath.Join(dir, "brain.sqlite"), ReadOnly)
	if err != nil {
		t.Fatalf("Open read-only: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })
	track := moduleTrack(t, "mod", []string{"m_a"}, map[string]string{"0001_a.sql": stepOne})
	if err := ro.ApplyModuleTrack(ctx, track); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("error = %v, want ErrReadOnly", err)
	}
	if v, err := ro.ModuleTrackVersion(ctx, "mod"); err != nil || v != 0 {
		t.Errorf("read-only ModuleTrackVersion = %d, %v; want 0", v, err)
	}
}

// TestApplyModuleTrackRejectsBadTracks checks input validation.
//
// @created-by T011
func TestApplyModuleTrackRejectsBadTracks(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	if err := s.ApplyModuleTrack(ctx, ModuleTrack{}); err == nil {
		t.Error("empty name: want an error")
	}
	gap := ModuleTrack{Name: "mod", Steps: []ModuleStep{{Version: 2, Name: "0002_x.sql", SQL: "SELECT 1;"}}}
	if err := s.ApplyModuleTrack(ctx, gap); err == nil {
		t.Error("step numbers with a gap: want an error")
	}
	// A database that is newer than the binary's track must stop.
	ok := moduleTrack(t, "mod", nil, map[string]string{"0001_a.sql": "SELECT 1;", "0002_b.sql": "SELECT 1;"})
	if err := s.ApplyModuleTrack(ctx, ok); err != nil {
		t.Fatal(err)
	}
	older := ModuleTrack{Name: "mod", Steps: ok.Steps[:1]}
	if err := s.ApplyModuleTrack(ctx, older); err == nil || !strings.Contains(err.Error(), `"mod"`) {
		t.Errorf("newer database: error = %v, want one that names the module", err)
	}
}

// TestApplyModuleTrackBackupsDoNotCollide checks that two tracks with pending steps on an
// existing database, applied in the same second, both succeed and each keeps its backup.
//
// @created-by T011
// @spec FR-026b
func TestApplyModuleTrackBackupsDoNotCollide(t *testing.T) {
	ctx := t.Context()
	s, dir := openModuleStore(ctx, t)
	one := moduleTrack(t, "alpha", []string{"alpha_a", "alpha_b"}, map[string]string{
		"0001_a.sql": "CREATE TABLE alpha_a(id INTEGER);", "0002_b.sql": "CREATE TABLE alpha_b(id INTEGER);",
	})
	two := moduleTrack(t, "beta", []string{"beta_a", "beta_b"}, map[string]string{
		"0001_a.sql": "CREATE TABLE beta_a(id INTEGER);", "0002_b.sql": "CREATE TABLE beta_b(id INTEGER);",
	})
	for _, tr := range []ModuleTrack{one, two} {
		first := tr
		first.Steps = tr.Steps[:1]
		if err := s.ApplyModuleTrack(ctx, first); err != nil {
			t.Fatalf("%s step 1: %v", tr.Name, err)
		}
	}
	for _, tr := range []ModuleTrack{one, two} {
		if err := s.ApplyModuleTrack(ctx, tr); err != nil {
			t.Fatalf("%s pending steps: %v", tr.Name, err)
		}
	}
	got := strings.Join(backups(t, dir), " ")
	for _, tag := range []string{".alpha.", ".beta."} {
		if !strings.Contains(got, tag) {
			t.Errorf("backups %q miss a file with %q", got, tag)
		}
	}
	if len(backups(t, dir)) != 2 {
		t.Errorf("backups = %v, want 2", backups(t, dir))
	}
}

// TestCoreTablesMatchMigratedSchema checks that CoreTables lists the tables of a migrated store.
func TestCoreTablesMatchMigratedSchema(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	rows, err := s.db.QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`)
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var want []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatalf("scan: %v", err)
		}
		want = append(want, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	got, err := CoreTables()
	if err != nil {
		t.Fatalf("CoreTables: %v", err)
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("CoreTables = %v, want %v", got, want)
	}
	for _, n := range []string{"cards", "cards_fts", "module_migrations"} {
		if !strings.Contains(","+strings.Join(got, ",")+",", ","+n+",") {
			t.Errorf("CoreTables has no %q", n)
		}
	}
}

// TestApplyModuleTrackRefusesCoreTable checks that a track cannot declare a core table: no step
// and no Adopt runs, and the error names the module and the table.
func TestApplyModuleTrackRefusesCoreTable(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	tr := moduleTrack(t, "grabber", []string{"m_a", "settings"}, map[string]string{
		"0001_one.sql": "CREATE TABLE m_a(id INTEGER PRIMARY KEY); DROP TABLE settings;",
	})
	adopted := false
	tr.Adopt = func(context.Context, *sql.Tx) (int, error) { adopted = true; return 1, nil }
	err := s.ApplyModuleTrack(ctx, tr)
	if err == nil || !strings.Contains(err.Error(), `"grabber"`) || !strings.Contains(err.Error(), `"settings"`) {
		t.Fatalf("error = %v, want one that names the module and the table", err)
	}
	if adopted {
		t.Error("Adopt ran for a track with a core table")
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE name IN ('m_a', 'settings')`).Scan(&n); err != nil || n != 1 {
		t.Errorf("objects = %d, %v; want only settings", n, err)
	}
}

// TestApplyModuleTrackAllowsAutoincrement checks that the schema guard ignores sqlite_sequence.
func TestApplyModuleTrackAllowsAutoincrement(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	tr := moduleTrack(t, "autoinc", []string{"auto_t"}, map[string]string{
		"0001_one.sql": "CREATE TABLE auto_t(id INTEGER PRIMARY KEY AUTOINCREMENT, v TEXT); INSERT INTO auto_t(v) VALUES ('a');",
		"0002_two.sql": "INSERT INTO auto_t(v) VALUES ('b');",
	})
	if err := s.ApplyModuleTrack(ctx, tr); err != nil {
		t.Fatalf("ApplyModuleTrack: %v", err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM auto_t`).Scan(&n); err != nil || n != 2 {
		t.Errorf("rows = %d, %v; want 2", n, err)
	}
}

// TestReaderIsSeparateAndReadOnly checks that Reader works while a WithTx is open and that it
// cannot write.
func TestReaderIsSeparateAndReadOnly(t *testing.T) {
	ctx := t.Context()
	s, _ := openModuleStore(ctx, t)
	err := s.WithTx(ctx, func(*sql.Tx) error {
		var n int
		return s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM cards`).Scan(&n)
	})
	if err != nil {
		t.Fatalf("read inside WithTx: %v", err)
	}
	if err := readAll(ctx, s.Reader(), `INSERT INTO settings(key, value) VALUES ('k', 'v') RETURNING key`); err == nil {
		t.Error("a write through Reader did not fail")
	}
}

// readAll runs a query and reads every row.
func readAll(ctx context.Context, q Querier, query string) error {
	rows, err := q.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
	}
	return rows.Err()
}

// TestWorkflowTablesAreNotCore checks that the core schema has none of the workflow tables
// since T063, so a module may declare them, and that a real core table is still refused.
// The exact table list of the open-source build is checked by TestOpenSourceSurface.
//
// @created-by T063
// @modified-by T074
// @spec FR-026b
func TestWorkflowTablesAreNotCore(t *testing.T) {
	ctx := t.Context()
	workflowTables := []string{
		"workflow_state", "workflows", "cases", "case_keys",
		"router_state", "router_workflows", "case_unassigned", "case_corrections",
	}
	core, err := CoreTables()
	if err != nil {
		t.Fatalf("CoreTables: %v", err)
	}
	for _, n := range workflowTables {
		if slices.Contains(core, n) {
			t.Errorf("CoreTables has the workflow table %q", n)
		}
	}
	if err := refuseCoreTables(ModuleTrack{Name: "workflows", Tables: workflowTables}); err != nil {
		t.Errorf("refuseCoreTables(workflow tables) = %v, want nil", err)
	}
	s, _ := openModuleStore(ctx, t)
	track := ModuleTrack{Name: "workflows", Tables: []string{"cases", "cards"}}
	err = refuseCoreTables(track)
	if err == nil || !strings.Contains(err.Error(), `"cards"`) {
		t.Fatalf("refuseCoreTables = %v, want an error with \"cards\"", err)
	}
	if err := s.ApplyModuleTrack(ctx, track); err == nil {
		t.Fatal("ApplyModuleTrack accepted a track that declares a core table")
	}
}
