package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// openRawDB opens a plain SQLite connection without migrations.
func openRawDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// userVersion reads PRAGMA user_version.
func userVersion(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatalf("read user_version: %v", err)
	}
	return v
}

// tableExists reports whether a table with the given name exists.
func tableExists(ctx context.Context, t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	return n > 0
}

// TestOpenReopensExistingStore checks that a second Open of a v1 store succeeds,
// keeps the data and does not apply 0001_init.sql again.
//
// @spec FR-002
func TestOpenReopensExistingStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")

	s, err := Open(ctx, path, ReadWrite)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if _, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "keep", Enabled: true}); err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	s, err = Open(ctx, path, ReadWrite)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Errorf("Version = %d, %v; want %d", v, err, SchemaVersion)
	}
	if _, err := s.GetSourceByName(ctx, "keep"); err != nil {
		t.Errorf("GetSourceByName after reopen: %v", err)
	}
}

// TestOpenRejectsNewerSchema checks that a database with a newer user_version
// gives ErrSchemaTooNew.
//
// @spec FR-003
func TestOpenRejectsNewerSchema(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	db := openRawDB(t, path)
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	s, err := Open(ctx, path, ReadWrite)
	if err == nil {
		_ = s.Close()
	}
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("Open error = %v; want ErrSchemaTooNew", err)
	}
}

// TestLoadMigrationsRejectsBadFiles checks the file name and version rules.
//
// @spec FR-002
func TestLoadMigrationsRejectsBadFiles(t *testing.T) {
	tests := []struct {
		name string
		fsys fstest.MapFS
	}{
		{"no number", fstest.MapFS{"m/init.sql": {Data: []byte("SELECT 1;")}}},
		{"zero version", fstest.MapFS{"m/0000_init.sql": {Data: []byte("SELECT 1;")}}},
		{"duplicate version", fstest.MapFS{
			"m/0001_a.sql": {Data: []byte("SELECT 1;")},
			"m/0001_b.sql": {Data: []byte("SELECT 1;")},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := loadMigrations(tc.fsys, "m"); err == nil {
				t.Error("loadMigrations returned nil error")
			}
		})
	}
}

// TestLoadMigrationsRejectsReservedVersions checks that a file with a reserved number is an
// error, and that the first number above the reserved ones is allowed.
//
// @created-by T063
// @spec FR-024
func TestLoadMigrationsRejectsReservedVersions(t *testing.T) {
	for _, v := range reservedVersions {
		name := fmt.Sprintf("m/%04d_x.sql", v)
		_, err := loadMigrations(fstest.MapFS{name: {Data: []byte("SELECT 1;")}}, "m")
		if err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("version %d: err = %v; want a reserved version error", v, err)
		}
	}
	if _, err := loadMigrations(fstest.MapFS{"m/0017_x.sql": {Data: []byte("SELECT 1;")}}, "m"); err != nil {
		t.Errorf("version 17: %v; want nil", err)
	}
}

// TestEmbeddedMigrationsSkipReservedVersions checks that the embedded folder has no file with a
// reserved number, that the versions rise to SchemaVersion, and that a new database reaches
// SchemaVersion although the reserved numbers are missing.
//
// @created-by T063
// @spec FR-024
func TestEmbeddedMigrationsSkipReservedVersions(t *testing.T) {
	steps, err := loadMigrations(migrationsFS, "migrations")
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	for _, m := range steps {
		if slices.Contains(reservedVersions, m.version) {
			t.Errorf("embedded file %s uses a reserved version", m.name)
		}
	}
	if got := steps[len(steps)-1].version; got != SchemaVersion {
		t.Errorf("newest embedded version = %d, want SchemaVersion %d", got, SchemaVersion)
	}
	db := openRawDB(t, filepath.Join(t.TempDir(), "brain.sqlite"))
	if err := migrate(t.Context(), db, migrationsFS, "migrations"); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if v := userVersion(t.Context(), t, db); v != SchemaVersion {
		t.Errorf("user_version = %d, want %d", v, SchemaVersion)
	}
}

// TestLoadMigrationsSortsAndSkips checks the version order and that non-SQL files
// are ignored.
//
// @spec FR-002
func TestLoadMigrationsSortsAndSkips(t *testing.T) {
	fsys := fstest.MapFS{
		"m/0002_b.sql": {Data: []byte("SELECT 2;")},
		"m/0001_a.sql": {Data: []byte("SELECT 1;")},
		"m/README.md":  {Data: []byte("notes")},
		"m/0010_c.sql": {Data: []byte("SELECT 10;")},
		"m/sub/x.sql":  {Data: []byte("SELECT 0;")},
	}
	got, err := loadMigrations(fsys, "m")
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	var versions []int
	for _, m := range got {
		versions = append(versions, m.version)
	}
	if len(versions) != 3 || versions[0] != 1 || versions[1] != 2 || versions[2] != 10 {
		t.Errorf("versions = %v; want [1 2 10]", versions)
	}
}

// TestMigrateRollsBackFailedStep checks that a failing step leaves no partial
// changes and keeps user_version at the last good step.
//
// @spec FR-002
func TestMigrateRollsBackFailedStep(t *testing.T) {
	ctx := t.Context()
	db := openRawDB(t, filepath.Join(t.TempDir(), "brain.sqlite"))
	fsys := fstest.MapFS{
		"m/0001_ok.sql":  {Data: []byte("CREATE TABLE one(x INTEGER);")},
		"m/0002_bad.sql": {Data: []byte("CREATE TABLE two(x INTEGER); INSERT INTO nope VALUES (1);")},
	}

	if err := migrate(ctx, db, fsys, "m"); err == nil {
		t.Fatal("migrate returned nil error for a bad step")
	}
	if v := userVersion(ctx, t, db); v != 1 {
		t.Errorf("user_version = %d; want 1", v)
	}
	if !tableExists(ctx, t, db, "one") {
		t.Error("table one is missing; step 0001 must stay applied")
	}
	if tableExists(ctx, t, db, "two") {
		t.Error("table two exists; step 0002 must roll back")
	}
}

// upgradeSQL is the test-only step 0002: it adds one table.
const upgradeSQL = "CREATE TABLE two(x INTEGER);"

// testMigrations returns an injected set: the real 0001 plus a test 0002.
func testMigrations(t *testing.T, step2 string) fstest.MapFS {
	t.Helper()
	real, err := migrationsFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatalf("read real 0001: %v", err)
	}
	return fstest.MapFS{
		"0001_init.sql":    {Data: real},
		"0002_upgrade.sql": {Data: []byte(step2)},
	}
}

// fixedNow is the backup clock. The zone is not UTC on purpose: the file name
// must still carry UTC time.
func fixedNow() time.Time {
	return time.Date(2026, 3, 4, 7, 6, 5, 0, time.FixedZone("test", 2*3600))
}

const fixedStamp = "20260304T050605" // fixedNow in UTC

// seedV1Store creates a store at version 1 (only migration 0001) with one source.
func seedV1Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	real, err := migrationsFS.ReadFile("migrations/0001_init.sql")
	if err != nil {
		t.Fatalf("read real 0001: %v", err)
	}
	only1 := fstest.MapFS{"0001_init.sql": {Data: real}}
	s, err := Open(ctx, path, ReadWrite, withMigrations(only1))
	if err != nil {
		t.Fatalf("seed Open: %v", err)
	}
	if _, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "keep", Enabled: true}); err != nil {
		t.Fatalf("seed UpsertSource: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("seed Close: %v", err)
	}
}

// countKeep returns how many seeded sources the raw database holds.
func countKeep(ctx context.Context, t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sources WHERE name = 'keep'`).Scan(&n); err != nil {
		t.Fatalf("count sources: %v", err)
	}
	return n
}

// backups lists the .bak files next to the database, in name order.
func backups(t *testing.T, dir string) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(dir, "*.bak"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	return got
}

// TestUpgradeKeepsDataAndBacksUp checks (a) and (e): a v1 store with data moves to
// v2, the data stays, and a valid v1 backup with the UTC name exists.
//
// @spec FR-004
// @spec FR-005
func TestUpgradeKeepsDataAndBacksUp(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	seedV1Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow))
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	if v, err := s.Version(ctx); err != nil || v != 2 {
		t.Errorf("Version = %d, %v; want 2", v, err)
	}
	if _, err := s.GetSourceByName(ctx, "keep"); err != nil {
		t.Errorf("seeded source lost after upgrade: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	wantBackup := filepath.Join(dir, "brain.sqlite.v1."+fixedStamp+".bak")
	if _, err := os.Stat(wantBackup); err != nil {
		t.Fatalf("backup %s missing: %v (found %v)", wantBackup, err, backups(t, dir))
	}
	bak := openRawDB(t, wantBackup)
	if v := userVersion(ctx, t, bak); v != 1 {
		t.Errorf("backup user_version = %d; want 1 (made before step 2)", v)
	}
	if tableExists(ctx, t, bak, "two") {
		t.Error("backup holds table two; it must be the pre-upgrade state")
	}
	if n := countKeep(ctx, t, bak); n != 1 {
		t.Errorf("backup holds %d seeded sources; want 1", n)
	}
}

// TestCurrentVersionMakesNoBackup checks (b): a store at the newest version is
// not changed and no backup is made.
//
// @spec FR-005
func TestCurrentVersionMakesNoBackup(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	opts := []Option{withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow)}

	s, err := Open(ctx, path, ReadWrite, opts...)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s, err = Open(ctx, path, ReadWrite, opts...)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	if v, err := s.Version(ctx); err != nil || v != 2 {
		t.Errorf("Version = %d, %v; want 2", v, err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Errorf("backups = %v; want none", got)
	}
}

// TestNewerSchemaLeavesFileUnchanged checks (c): refusing a newer version does
// not change the database file.
//
// @spec FR-003
func TestNewerSchemaLeavesFileUnchanged(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	// Use WAL up front so that opening the file does not rewrite its header.
	db := openRawDB(t, path)
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		t.Fatalf("set WAL: %v", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}

	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow))
	if err == nil {
		_ = s.Close()
	}
	if !errors.Is(err, ErrSchemaTooNew) {
		t.Fatalf("Open error = %v; want ErrSchemaTooNew", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if !bytes.Equal(before, after) {
		t.Error("database file changed after a refused Open")
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Errorf("backups = %v; want none", got)
	}
}

// TestFailedUpgradeKeepsVersionAndData checks (d): a SQL error in step 2 keeps
// version 1 and the data, returns the error, and the backup from before step 2
// is still there.
//
// @spec FR-004
// @spec FR-005
func TestFailedUpgradeKeepsVersionAndData(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	seedV1Store(ctx, t, path)

	bad := "CREATE TABLE two(x INTEGER); INSERT INTO nope VALUES (1);"
	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, bad)), WithClock(fixedNow))
	if err == nil {
		_ = s.Close()
		t.Fatal("Open returned nil error for a bad step")
	}

	db := openRawDB(t, path)
	if v := userVersion(ctx, t, db); v != 1 {
		t.Errorf("user_version = %d; want 1", v)
	}
	if tableExists(ctx, t, db, "two") {
		t.Error("table two exists; step 2 must roll back")
	}
	if n := countKeep(ctx, t, db); n != 1 {
		t.Errorf("seeded sources = %d; want 1", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "brain.sqlite.v1."+fixedStamp+".bak")); err != nil {
		t.Errorf("backup missing after failed upgrade: %v", err)
	}
}

// TestBackupRotationKeepsThreeNewest checks (f): with 3 old backups, a new
// upgrade leaves the 3 newest by name.
//
// @spec FR-005a
func TestBackupRotationKeepsThreeNewest(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	seedV1Store(ctx, t, path)

	old := []string{
		"brain.sqlite.v1.20250101T000000.bak",
		"brain.sqlite.v1.20250102T000000.bak",
		"brain.sqlite.v1.20250103T000000.bak",
	}
	for _, name := range old {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o600); err != nil {
			t.Fatalf("write old backup: %v", err)
		}
	}

	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow))
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	want := []string{
		filepath.Join(dir, old[1]),
		filepath.Join(dir, old[2]),
		filepath.Join(dir, "brain.sqlite.v1."+fixedStamp+".bak"),
	}
	got := backups(t, dir)
	if len(got) != len(want) {
		t.Fatalf("backups = %v; want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("backups[%d] = %s; want %s", i, got[i], want[i])
		}
	}
}

// TestBackupFailureAbortsUpgrade checks (g): when the backup cannot be written
// (its path is a directory) the upgrade does not start and Open returns an error.
//
// @spec FR-005
func TestBackupFailureAbortsUpgrade(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	seedV1Store(ctx, t, path)

	blocker := filepath.Join(dir, "brain.sqlite.v1."+fixedStamp+".bak")
	if err := os.Mkdir(blocker, 0o700); err != nil {
		t.Fatalf("mkdir blocker: %v", err)
	}

	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow))
	if err == nil {
		_ = s.Close()
		t.Fatal("Open returned nil error although the backup failed")
	}

	db := openRawDB(t, path)
	if v := userVersion(ctx, t, db); v != 1 {
		t.Errorf("user_version = %d; want 1 (no upgrade without a backup)", v)
	}
	if tableExists(ctx, t, db, "two") {
		t.Error("table two exists; the upgrade must not run")
	}
	if n := countKeep(ctx, t, db); n != 1 {
		t.Errorf("seeded sources = %d; want 1", n)
	}
}

// TestNewStoreMakesNoBackup checks (h): creating a new store applies all steps
// and makes no backup (FR-005b).
//
// @spec FR-005b
func TestNewStoreMakesNoBackup(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")

	s, err := Open(ctx, path, ReadWrite, withMigrations(testMigrations(t, upgradeSQL)), WithClock(fixedNow))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if v, err := s.Version(ctx); err != nil || v != 2 {
		t.Errorf("Version = %d, %v; want 2", v, err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if got := backups(t, dir); len(got) != 0 {
		t.Errorf("backups = %v; want none for a new store", got)
	}
}

// TestNewStoreHasMCPFailuresTable checks that a new store is at user_version 5
// and has the mcp_failures table with its columns and time index.
//
// @created-by T004
// @modified-by T007
func TestNewStoreHasMCPFailuresTable(t *testing.T) {
	ctx := t.Context()
	s, _ := openCardsStore(t)

	if v := userVersion(ctx, t, s.db); v != SchemaVersion {
		t.Errorf("user_version = %d; want %d", v, SchemaVersion)
	}
	if !tableExists(ctx, t, s.db, "mcp_failures") {
		t.Fatal("table mcp_failures does not exist")
	}
	cols := tableColumns(ctx, t, s, "mcp_failures")
	for _, name := range []string{"id", "tool", "error", "failed_at"} {
		if _, ok := cols[name]; !ok {
			t.Errorf("mcp_failures has no column %q", name)
		}
	}
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master
		 WHERE type = 'index' AND name = 'idx_mcp_failures_time' AND tbl_name = 'mcp_failures'`).Scan(&n); err != nil {
		t.Fatalf("sqlite_master: %v", err)
	}
	if n != 1 {
		t.Errorf("index idx_mcp_failures_time count = %d; want 1", n)
	}
}

// seedV4Store creates a store at version 4 (migrations 0001..0004) with one card.
//
// @created-by T007
func seedV4Store(ctx context.Context, t *testing.T, path string) {
	t.Helper()
	old := fstest.MapFS{}
	for _, name := range []string{"0001_init.sql", "0002_collector.sql", "0003_carder.sql", "0004_mcp_failures.sql"} {
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatalf("read real %s: %v", name, err)
		}
		old[name] = &fstest.MapFile{Data: body}
	}
	s, err := Open(ctx, path, ReadWrite, withMigrations(old))
	if err != nil {
		t.Fatalf("seed Open: %v", err)
	}
	stmts := []string{
		`INSERT INTO sources (kind, name) VALUES ('manual', 'v4-src')`,
		`INSERT INTO items (source_id, external_id, kind, occurred_at)
		 VALUES (1, 'ext-1', 'note', '2026-01-02T03:04:05Z')`,
		`INSERT INTO cards (item_id, title, summary, occurred_at)
		 VALUES (1, 'v4 card', 'kept across the upgrade', '2026-01-02T03:04:05Z')`,
	}
	for _, q := range stmts {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("seed Close: %v", err)
	}
}

// TestUpgradeV4ToV5KeepsCardsAndBacksUp checks that a v4 store with a card moves
// to v5, keeps the card (uid/origin/sync_hash NULL), gets the sync tables and
// has a v4 backup file.
//
// @created-by T007
// @spec FR-003
func TestUpgradeV4ToV5KeepsCardsAndBacksUp(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	path := filepath.Join(dir, "brain.sqlite")
	seedV4Store(ctx, t, path)

	s, err := Open(ctx, path, ReadWrite, WithClock(fixedNow))
	if err != nil {
		t.Fatalf("upgrade Open: %v", err)
	}
	defer func() { _ = s.Close() }()
	if v, err := s.Version(ctx); err != nil || v != SchemaVersion {
		t.Errorf("Version = %d, %v; want 5", v, err)
	}

	var title string
	var uid, origin, syncHash sql.NullString
	if err := s.db.QueryRowContext(ctx,
		`SELECT title, uid, origin, sync_hash FROM cards`).Scan(&title, &uid, &origin, &syncHash); err != nil {
		t.Fatalf("read card after upgrade: %v", err)
	}
	if title != "v4 card" || uid.Valid || origin.Valid || syncHash.Valid {
		t.Errorf("card = %q uid=%v origin=%v sync_hash=%v; want the old card with NULL identity",
			title, uid, origin, syncHash)
	}
	for _, name := range []string{
		"sync_instances", "sync_files", "sync_tombstones",
		"sync_pending_links", "exchange_state", "exchange_warnings",
	} {
		if !tableExists(ctx, t, s.db, name) {
			t.Errorf("table %s does not exist after the upgrade", name)
		}
	}

	wantBackup := filepath.Join(dir, "brain.sqlite.v4."+fixedStamp+".bak")
	if _, err := os.Stat(wantBackup); err != nil {
		t.Fatalf("backup %s missing: %v (found %v)", wantBackup, err, backups(t, dir))
	}
	bak := openRawDB(t, wantBackup)
	if v := userVersion(ctx, t, bak); v != 4 {
		t.Errorf("backup user_version = %d; want 4", v)
	}
	if tableExists(ctx, t, bak, "sync_files") {
		t.Error("backup holds sync_files; it must be the pre-upgrade state")
	}
	var n int
	if err := bak.QueryRowContext(ctx, `SELECT count(*) FROM cards`).Scan(&n); err != nil || n != 1 {
		t.Errorf("backup cards = %d, %v; want 1", n, err)
	}
}

// TestScopeMCPMigration checks that migration 0013 is applied (the current build is at the
// current version), creates scope_deletions with its columns, CHECK and time index, and
// changes no row.
//
// @created-by T001 (034)
// @modified-by T009 (038)
// @spec FR-024
func TestScopeMCPMigration(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	requireSchemaVersion(t, s)
	if !tableExists(ctx, t, s.db, "scope_deletions") {
		t.Fatal("table scope_deletions does not exist")
	}
	cols := tableColumns(ctx, t, s, "scope_deletions")
	for _, name := range []string{"id", "source_kind", "source_key", "reason", "items", "cards", "deleted_at"} {
		if _, ok := cols[name]; !ok {
			t.Errorf("scope_deletions has no column %s", name)
		}
	}
	idx := tableSQL(t, s, "idx_scope_deletions_time")
	if !strings.Contains(idx, "deleted_at DESC") {
		t.Errorf("idx_scope_deletions_time = %q; want an index on deleted_at DESC", idx)
	}
	// The migration adds the table only: it holds no row.
	if n := countRows(t, s, `SELECT COUNT(*) FROM scope_deletions`); n != 0 {
		t.Errorf("scope_deletions has %d rows after migration; want 0", n)
	}
	// The kind CHECK accepts repo and folder and refuses any other value.
	insert := `INSERT INTO scope_deletions(source_kind, source_key, reason, items, cards, deleted_at)
		VALUES (?, 'k', 'no match', 1, 1, '2026-11-29T10:00:00Z')`
	for _, kind := range []string{"repo", "folder"} {
		if _, err := s.db.ExecContext(ctx, insert, kind); err != nil {
			t.Errorf("insert kind %q: %v", kind, err)
		}
	}
	if _, err := s.db.ExecContext(ctx, insert, "other"); err == nil {
		t.Error("insert kind \"other\" succeeded; want a CHECK failure")
	}
}
