package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// backfillHome is the home folder used by the backfill tests.
const backfillHome = `C:\Users\alex`

// openBackfillStore opens a file-backed ReadWrite store and returns it with its file path.
//
// @created-by T010
func openBackfillStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := Open(t.Context(), path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, path
}

// backfillSource inserts one source and returns its ID.
//
// @created-by T010
func backfillSource(t *testing.T, s *Store) int64 {
	t.Helper()
	res, err := s.db.ExecContext(t.Context(),
		`INSERT INTO sources(kind, name) VALUES ('manual', 'backfill-test')`)
	if err != nil {
		t.Fatalf("insert source: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("source id: %v", err)
	}
	return id
}

// cwdMeta builds a meta_json text with a cwd and optional extra string fields.
//
// @created-by T010
func cwdMeta(t *testing.T, cwd string, extra map[string]string) string {
	t.Helper()
	m := map[string]string{"cwd": cwd}
	for k, v := range extra {
		m[k] = v
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal meta: %v", err)
	}
	return string(raw)
}

// backfillItem inserts a session item. A zero project means NULL.
//
// @created-by T010
func backfillItem(t *testing.T, s *Store, src int64, ext, meta string, startedAt time.Time, project int64) int64 {
	t.Helper()
	var proj any
	if project != 0 {
		proj = project
	}
	stamp := startedAt.UTC().Format(time.RFC3339Nano)
	res, err := s.db.ExecContext(t.Context(),
		`INSERT INTO items(source_id, external_id, kind, project_id, meta_json, started_at, occurred_at)
		 VALUES (?, ?, 'session', ?, ?, ?, ?)`,
		src, ext, proj, meta, stamp, stamp)
	if err != nil {
		t.Fatalf("insert item %s: %v", ext, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("item id: %v", err)
	}
	return id
}

// backfillCard inserts a card for the item. A zero project means NULL.
//
// @created-by T010
func backfillCard(t *testing.T, s *Store, item int64, seq int, project int64) int64 {
	t.Helper()
	var proj any
	if project != 0 {
		proj = project
	}
	res, err := s.db.ExecContext(t.Context(),
		`INSERT INTO cards(item_id, seq, project_id, title, summary, occurred_at)
		 VALUES (?, ?, ?, 'title', 'summary', '2026-01-01T00:00:00Z')`,
		item, seq, proj)
	if err != nil {
		t.Fatalf("insert card: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("card id: %v", err)
	}
	return id
}

// projectOf returns the project_id of a row in items or cards; 0 means NULL.
//
// @created-by T010
func projectOf(t *testing.T, s *Store, table string, id int64) int64 {
	t.Helper()
	var p *int64
	// The table name is a constant of the test, never user input.
	err := s.db.QueryRowContext(t.Context(),
		"SELECT project_id FROM "+table+" WHERE id = ?", id).Scan(&p)
	if err != nil {
		t.Fatalf("read %s %d: %v", table, id, err)
	}
	if p == nil {
		return 0
	}
	return *p
}

// snapshotBackfill returns a text that covers every column the backfill may change.
//
// @created-by T010
func snapshotBackfill(t *testing.T, s *Store) string {
	t.Helper()
	var b strings.Builder
	queries := []string{
		`SELECT id, COALESCE(project_id, -1), updated_at FROM items ORDER BY id`,
		`SELECT id, COALESCE(project_id, -1), updated_at FROM cards ORDER BY id`,
		`SELECT id, slug, name, COALESCE(local_path, '') FROM projects ORDER BY id`,
	}
	for _, q := range queries {
		dumpRows(t, s, &b, q)
		b.WriteString("--\n")
	}
	return b.String()
}

// dumpRows writes every row of the query to the builder, one line per row.
//
// @created-by T010
func dumpRows(t *testing.T, s *Store, b *strings.Builder, q string) {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatalf("snapshot %q: %v", q, err)
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("columns: %v", err)
	}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scan snapshot: %v", err)
		}
		fmt.Fprintln(b, vals...)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("snapshot rows: %v", err)
	}
}

// preProjectsBackups lists the .pre-projects. backup files in the folder, sorted by name.
//
// @created-by T010
func preProjectsBackups(t *testing.T, dir string) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(dir, "*.pre-projects.*.bak"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	return got
}

// expectedBackupPath is the backup file name for the database and the clock (research R7).
//
// @created-by T010
func expectedBackupPath(dbPath string, now time.Time) string {
	return filepath.Join(filepath.Dir(dbPath),
		filepath.Base(dbPath)+".pre-projects."+now.UTC().Format(backupStamp)+".bak")
}

// mustBackfill runs the backfill and fails the test on error.
//
// @created-by T010
func mustBackfill(ctx context.Context, t *testing.T, s *Store, opts BackfillOptions) BackfillReport {
	t.Helper()
	rep, err := s.BackfillProjects(ctx, opts)
	if err != nil {
		t.Fatalf("BackfillProjects: %v", err)
	}
	return rep
}

// TestBackfillProjectsFromCwdFixture checks (a): one project per slug, the right
// project_id, name and path from the oldest item, and unusable cwd values stay NULL.
//
// @created-by T010
// @spec FR-006
func TestBackfillProjectsFromCwdFixture(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)

	raw, err := os.ReadFile("testdata/project_cwds.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var cases []projectCwdCase
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	type want struct{ name, path string }
	wantProject := map[string]want{} // slug -> name and path of the oldest item
	itemSlug := map[int64]string{}   // item -> slug ("" means stays NULL)
	var usable, skipped int
	// Insert in reverse order, so the oldest item has the highest ID.
	for i := len(cases) - 1; i >= 0; i-- {
		c := cases[i]
		id := backfillItem(t, s, src, fmt.Sprintf("fx-%d", i),
			cwdMeta(t, c.Cwd, nil), base.AddDate(0, 0, i), 0)
		if c.OK {
			itemSlug[id] = c.Slug
			usable++
		} else {
			itemSlug[id] = ""
			skipped++
		}
	}
	for _, c := range cases { // file order = age order
		if _, seen := wantProject[c.Slug]; c.OK && !seen {
			wantProject[c.Slug] = want{name: c.Name, path: c.Cwd}
		}
	}

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if rep.ProjectsCreated != len(wantProject) || rep.ItemsLinked != usable ||
		rep.ItemsSkipped != skipped || rep.CardsLinked != 0 {
		t.Errorf("report = %+v; want created %d, linked %d, skipped %d, cards 0",
			rep, len(wantProject), usable, skipped)
	}

	for id, slug := range itemSlug {
		got := projectOf(t, s, "items", id)
		if slug == "" {
			if got != 0 {
				t.Errorf("item %d has project %d; want NULL", id, got)
			}
			continue
		}
		p, err := s.GetProjectBySlug(ctx, slug)
		if err != nil {
			t.Errorf("project %q missing: %v", slug, err)
			continue
		}
		if got != p.ID {
			t.Errorf("item %d project = %d; want %d (%s)", id, got, p.ID, slug)
		}
	}
	for slug, w := range wantProject {
		p, err := s.GetProjectBySlug(ctx, slug)
		if err != nil {
			continue // reported above
		}
		if p.Name != w.name || p.LocalPath != w.path {
			t.Errorf("project %q = (%q, %q); want (%q, %q) from the oldest item",
				slug, p.Name, p.LocalPath, w.name, w.path)
		}
	}
	projects, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != len(wantProject) {
		t.Errorf("projects = %d; want %d", len(projects), len(wantProject))
	}
}

// TestBackfillProjectsSkipsItemsWithoutUsableCwd checks (d): a missing, empty, unusable or
// excluded cwd leaves the item NULL and counts it as skipped.
//
// @created-by T010
// @spec FR-004
func TestBackfillProjectsSkipsItemsWithoutUsableCwd(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	good := backfillItem(t, s, src, "good", cwdMeta(t, `C:\Projects\Good`, nil), at, 0)
	excludedMeta := cwdMeta(t, `C:\Projects\Secret`, map[string]string{"cwd_excluded": "true"})
	skipped := map[string]int64{
		"no cwd":     backfillItem(t, s, src, "nocwd", `{"gitBranch":"main"}`, at, 0),
		"empty":      backfillItem(t, s, src, "empty", cwdMeta(t, "", nil), at, 0),
		"drive":      backfillItem(t, s, src, "drive", cwdMeta(t, `C:\`, nil), at, 0),
		"home":       backfillItem(t, s, src, "home", cwdMeta(t, backfillHome, nil), at, 0),
		"redacted":   backfillItem(t, s, src, "redacted", cwdMeta(t, `C:\Projects\[REDACTED:token]`, nil), at, 0),
		"excluded":   backfillItem(t, s, src, "excluded", excludedMeta, at, 0),
		"empty json": backfillItem(t, s, src, "emptyjson", `{}`, at, 0),
	}

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if rep.ProjectsCreated != 1 || rep.ItemsLinked != 1 || rep.ItemsSkipped != len(skipped) {
		t.Errorf("report = %+v; want created 1, linked 1, skipped %d", rep, len(skipped))
	}
	if projectOf(t, s, "items", good) == 0 {
		t.Error("the good item has no project")
	}
	for name, id := range skipped {
		if got := projectOf(t, s, "items", id); got != 0 {
			t.Errorf("%s: item %d has project %d; want NULL", name, id, got)
		}
	}
	if _, err := s.GetProjectBySlug(ctx, "secret"); !errors.Is(err, ErrNotFound) {
		t.Errorf("project for an excluded folder exists: err = %v", err)
	}
}

// TestBackfillProjectsLinksCardsOfLinkedItems checks (b): a card without a project gets the
// project of its linked item.
//
// @created-by T010
// @spec FR-006
func TestBackfillProjectsLinksCardsOfLinkedItems(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	item := backfillItem(t, s, src, "a", cwdMeta(t, `C:\Projects\Alpha`, nil), at, 0)
	c1 := backfillCard(t, s, item, 0, 0)
	c2 := backfillCard(t, s, item, 1, 0)
	skippedItem := backfillItem(t, s, src, "b", `{}`, at, 0)
	c3 := backfillCard(t, s, skippedItem, 0, 0)

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if rep.ItemsLinked != 1 || rep.CardsLinked != 2 || rep.ItemsSkipped != 1 {
		t.Errorf("report = %+v; want linked 1, cards 2, skipped 1", rep)
	}
	p, err := s.GetProjectBySlug(ctx, "alpha")
	if err != nil {
		t.Fatalf("GetProjectBySlug: %v", err)
	}
	for _, id := range []int64{c1, c2} {
		if got := projectOf(t, s, "cards", id); got != p.ID {
			t.Errorf("card %d project = %d; want %d", id, got, p.ID)
		}
	}
	if got := projectOf(t, s, "cards", c3); got != 0 {
		t.Errorf("card %d of a skipped item has project %d; want NULL", c3, got)
	}
}

// TestBackfillProjectsKeepsExistingProjects checks (c): an item or card that already has a
// project is not changed, even when the card project differs from the item project.
//
// @created-by T010
// @spec FR-009
func TestBackfillProjectsKeepsExistingProjects(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	hand, err := s.EnsureProject(ctx, Project{Slug: "hand", Name: "Hand"})
	if err != nil {
		t.Fatalf("EnsureProject hand: %v", err)
	}
	hint, err := s.EnsureProject(ctx, Project{Slug: "hint", Name: "Hint"})
	if err != nil {
		t.Fatalf("EnsureProject hint: %v", err)
	}

	// Item with a project; its card has a different project.
	linked := backfillItem(t, s, src, "linked", cwdMeta(t, `C:\Projects\Beta`, nil), at, hand)
	differing := backfillCard(t, s, linked, 0, hint)
	// Item without a project; one card has an LLM-hint project, one has none.
	open := backfillItem(t, s, src, "open", cwdMeta(t, `C:\Projects\Beta`, nil), at.Add(time.Hour), 0)
	hinted := backfillCard(t, s, open, 0, hint)
	bare := backfillCard(t, s, open, 1, 0)

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if rep.ProjectsCreated != 1 || rep.ItemsLinked != 1 || rep.CardsLinked != 1 {
		t.Errorf("report = %+v; want created 1 (beta), linked 1, cards 1", rep)
	}
	beta, err := s.GetProjectBySlug(ctx, "beta")
	if err != nil {
		t.Fatalf("GetProjectBySlug beta: %v", err)
	}
	checks := []struct {
		table string
		id    int64
		want  int64
		what  string
	}{
		{"items", linked, hand, "item with a project"},
		{"cards", differing, hint, "card that differs from its item"},
		{"items", open, beta.ID, "item without a project"},
		{"cards", hinted, hint, "card with a hint project"},
		{"cards", bare, beta.ID, "card without a project"},
	}
	for _, c := range checks {
		if got := projectOf(t, s, c.table, c.id); got != c.want {
			t.Errorf("%s: project = %d; want %d", c.what, got, c.want)
		}
	}
}

// TestBackfillProjectsSecondRunWritesNothing checks (e): the second run returns zeros,
// makes no backup and changes nothing.
//
// @created-by T010
// @spec SC-002
func TestBackfillProjectsSecondRunWritesNothing(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	item := backfillItem(t, s, src, "a", cwdMeta(t, `C:\Projects\Alpha`, nil), at, 0)
	backfillCard(t, s, item, 0, 0)
	backfillItem(t, s, src, "b", `{}`, at, 0)

	first := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if first.ItemsLinked != 1 || first.BackupPath == "" {
		t.Fatalf("first report = %+v; want 1 item linked and a backup", first)
	}
	before := snapshotBackfill(t, s)
	backupsBefore := preProjectsBackups(t, filepath.Dir(path))

	later := func() time.Time { return fixedNow().Add(time.Hour) }
	second := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: later})
	// The item without a cwd stays skipped: it is not work, so nothing is written.
	if second.ProjectsCreated != 0 || second.ItemsLinked != 0 || second.CardsLinked != 0 || second.BackupPath != "" {
		t.Errorf("second report = %+v; want no work and no backup", second)
	}
	if after := snapshotBackfill(t, s); after != before {
		t.Errorf("second run changed the data:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if got := preProjectsBackups(t, filepath.Dir(path)); len(got) != len(backupsBefore) {
		t.Errorf("backups = %v; want %v (no new copy)", got, backupsBefore)
	}
}

// TestBackfillProjectsDryRunChangesNothing checks (f): a dry run returns the counts of a
// real run and changes nothing, with no backup.
//
// @created-by T010
// @spec FR-006
func TestBackfillProjectsDryRunChangesNothing(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	a := backfillItem(t, s, src, "a", cwdMeta(t, `C:\Projects\Alpha`, nil), at, 0)
	backfillItem(t, s, src, "a2", cwdMeta(t, `D:\Work\alpha`, nil), at.Add(time.Hour), 0)
	backfillItem(t, s, src, "b", cwdMeta(t, `C:\Projects\Beta`, nil), at, 0)
	backfillItem(t, s, src, "skip", `{}`, at, 0)
	backfillCard(t, s, a, 0, 0)

	before := snapshotBackfill(t, s)
	dry := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, DryRun: true, Now: fixedNow})
	if dry.BackupPath != "" {
		t.Errorf("dry run BackupPath = %q; want empty", dry.BackupPath)
	}
	if after := snapshotBackfill(t, s); after != before {
		t.Errorf("dry run changed the data:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if got := backups(t, filepath.Dir(path)); len(got) != 0 {
		t.Errorf("dry run made backups: %v", got)
	}

	applied := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if dry.ProjectsCreated != applied.ProjectsCreated || dry.ItemsLinked != applied.ItemsLinked ||
		dry.CardsLinked != applied.CardsLinked || dry.ItemsSkipped != applied.ItemsSkipped {
		t.Errorf("dry run = %+v; real run = %+v; counts must match", dry, applied)
	}
	if applied.ProjectsCreated != 2 || applied.ItemsLinked != 3 || applied.CardsLinked != 1 || applied.ItemsSkipped != 1 {
		t.Errorf("real run = %+v; want created 2, linked 3, cards 1, skipped 1", applied)
	}
}

// TestBackfillProjectsMakesBackupFirst checks (g): the backup has the UTC name, sits next to
// the database and holds the state before the first change.
//
// @created-by T010
// @spec FR-007
func TestBackfillProjectsMakesBackupFirst(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	item := backfillItem(t, s, src, "a", cwdMeta(t, `C:\Projects\Alpha`, nil), at, 0)
	backfillCard(t, s, item, 0, 0)

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	want := expectedBackupPath(path, fixedNow())
	if !strings.HasSuffix(want, ".pre-projects."+fixedStamp+".bak") {
		t.Fatalf("test bug: unexpected name %s", want)
	}
	if filepath.Clean(rep.BackupPath) != filepath.Clean(want) {
		t.Errorf("BackupPath = %q; want %q", rep.BackupPath, want)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("backup missing: %v", err)
	}

	bak := openRawDB(t, want)
	var linkedItems, linkedCards, projects, items int
	counts := []struct {
		query string
		dst   *int
	}{
		{`SELECT count(*) FROM items WHERE project_id IS NOT NULL`, &linkedItems},
		{`SELECT count(*) FROM cards WHERE project_id IS NOT NULL`, &linkedCards},
		{`SELECT count(*) FROM projects`, &projects},
		{`SELECT count(*) FROM items`, &items},
	}
	for _, c := range counts {
		if err := bak.QueryRowContext(ctx, c.query).Scan(c.dst); err != nil {
			t.Fatalf("query backup %q: %v", c.query, err)
		}
	}
	if items != 1 || linkedItems != 0 || linkedCards != 0 || projects != 0 {
		t.Errorf("backup state: items %d, linked items %d, linked cards %d, projects %d; want 1, 0, 0, 0",
			items, linkedItems, linkedCards, projects)
	}
	if projectOf(t, s, "items", item) == 0 {
		t.Error("the live database was not changed")
	}
}

// TestBackfillProjectsBackupFailureChangesNothing checks (h): when the backup fails, the
// call returns an error and the tables stay as they were.
//
// @created-by T010
// @spec FR-007
func TestBackfillProjectsBackupFailureChangesNothing(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	item := backfillItem(t, s, src, "a", cwdMeta(t, `C:\Projects\Alpha`, nil), at, 0)
	backfillCard(t, s, item, 0, 0)

	// A folder with the backup name makes VACUUM INTO fail.
	if err := os.Mkdir(expectedBackupPath(path, fixedNow()), 0o700); err != nil {
		t.Fatalf("mkdir blocker: %v", err)
	}
	before := snapshotBackfill(t, s)

	rep, err := s.BackfillProjects(ctx, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if err == nil {
		t.Fatal("BackfillProjects returned nil error although the backup failed")
	}
	if rep.BackupPath != "" {
		t.Errorf("BackupPath = %q on failure; want empty", rep.BackupPath)
	}
	if after := snapshotBackfill(t, s); after != before {
		t.Errorf("a failed backup changed the data:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestBackfillProjectsKeepsThreeNewestBackups checks (i): after 4 runs with work only the 3
// newest .pre-projects. copies stay, and migration backups are not touched.
//
// @created-by T010
// @spec FR-007
func TestBackfillProjectsKeepsThreeNewestBackups(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	dir := filepath.Dir(path)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)

	var migration []string
	for _, stamp := range []string{"20250101T000000", "20250102T000000", "20250103T000000", "20250104T000000"} {
		name := filepath.Join(dir, filepath.Base(path)+".v1."+stamp+".bak")
		if err := os.WriteFile(name, []byte("old"), 0o600); err != nil {
			t.Fatalf("write migration backup: %v", err)
		}
		migration = append(migration, name)
	}

	var stamps []time.Time
	for n := range 4 {
		now := fixedNow().Add(time.Duration(n) * time.Minute)
		stamps = append(stamps, now)
		backfillItem(t, s, src, fmt.Sprintf("run-%d", n),
			cwdMeta(t, fmt.Sprintf(`C:\Projects\Run%d`, n), nil), at.Add(time.Duration(n)*time.Hour), 0)
		rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: func() time.Time { return now }})
		if rep.ItemsLinked != 1 || rep.BackupPath == "" {
			t.Fatalf("run %d report = %+v; want 1 linked and a backup", n, rep)
		}
	}

	got := preProjectsBackups(t, dir)
	want := []string{
		expectedBackupPath(path, stamps[1]),
		expectedBackupPath(path, stamps[2]),
		expectedBackupPath(path, stamps[3]),
	}
	if len(got) != len(want) {
		t.Fatalf("pre-projects backups = %v; want %v", got, want)
	}
	for i := range want {
		if filepath.Clean(got[i]) != filepath.Clean(want[i]) {
			t.Errorf("backup[%d] = %s; want %s", i, got[i], want[i])
		}
	}
	for _, name := range migration {
		if _, err := os.Stat(name); err != nil {
			t.Errorf("migration backup %s was touched: %v", name, err)
		}
	}
}

// TestBackfillProjectsRollsBackOnFailure checks (j): a failure in the middle of the
// transaction that writes leaves no half state. The failure comes after the backup,
// so the backup file exists and the tables are as before.
//
// @created-by T010
// @modified-by review-phase-4
// @spec FR-007
func TestBackfillProjectsRollsBackOnFailure(t *testing.T) {
	ctx := t.Context()
	s, path := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for i, cwd := range []string{`C:\Projects\One`, `C:\Projects\Two`, `C:\Projects\Three`} {
		item := backfillItem(t, s, src, fmt.Sprintf("i%d", i), cwdMeta(t, cwd, nil), at.Add(time.Duration(i)*time.Hour), 0)
		backfillCard(t, s, item, 0, 0)
	}
	before := snapshotBackfill(t, s)

	boom := errors.New("injected failure")
	countPassCalls := 0
	backfillFailAfter = func(n int, commit bool) error {
		if !commit {
			countPassCalls++
			return nil
		}
		if n == 2 {
			return boom
		}
		return nil
	}
	t.Cleanup(func() { backfillFailAfter = nil })

	_, err := s.BackfillProjects(ctx, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v; want the injected failure", err)
	}
	if countPassCalls != 3 {
		t.Errorf("counting pass calls = %d; want 3 (the failure must come in the pass that writes)", countPassCalls)
	}
	if _, err := os.Stat(expectedBackupPath(path, fixedNow())); err != nil {
		t.Errorf("backup missing although the failure came after it: %v", err)
	}
	if after := snapshotBackfill(t, s); after != before {
		t.Errorf("a failed run left a half state:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// worktreeBackfillItems seeds the sessions of the 015 manual check: the 4 worktree folders
// of SC-001 and 3 plain folders. The worktree of stargazer is the oldest item of its project.
// It returns the item IDs by name.
//
// @created-by T012
func worktreeBackfillItems(t *testing.T, s *Store, src int64) map[string]int64 {
	t.Helper()
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	cwds := []struct{ name, cwd string }{
		{"stargazer-wt", `C:\Projects\stargazer\.claude\worktrees\infinite-loader-after-update-815539`},
		{"acme-claude-wt", `C:\Projects\acme-b2c\.claude\worktrees\daily-work-report-git-3b595f`},
		{"acme-herdr-wt", `C:\Users\alex\.herdr\worktrees\acme-b2c\worktree-green-meadow-5deb`},
		{"orca-wt", `C:\Work\orca\personal-devkit\Workflow`},
		{"stargazer", `C:\Projects\stargazer`},
		{"web", `C:\Projects\tripbot\web`},
		{"features", `C:\Projects\scribe\apps\mobile\lib\features`},
	}
	ids := map[string]int64{}
	for i, c := range cwds {
		ids[c.name] = backfillItem(t, s, src, c.name, cwdMeta(t, c.cwd, nil), at.Add(time.Duration(i)*time.Hour), 0)
	}
	return ids
}

// TestBackfillProjectsWorktreeFolders checks that worktree folders link to the main project
// and that the project created first from a worktree keeps the main folder path.
//
// @created-by T012
// @spec SC-001
func TestBackfillProjectsWorktreeFolders(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	ids := worktreeBackfillItems(t, s, src)
	cardWT := backfillCard(t, s, ids["stargazer-wt"], 0, 0)
	cardOrca := backfillCard(t, s, ids["orca-wt"], 0, 0)

	rules := ProjectRules{Home: backfillHome, WorktreeRoots: []string{`C:\Work\orca`}}
	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: rules, Now: fixedNow})
	if rep.ProjectsCreated != 5 || rep.ItemsLinked != len(ids) || rep.CardsLinked != 2 || rep.ItemsSkipped != 0 {
		t.Errorf("report = %+v; want created 5, linked %d, cards 2, skipped 0", rep, len(ids))
	}

	projects, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	got := map[string]bool{}
	for _, p := range projects {
		got[p.Slug] = true
	}
	wantSlugs := []string{"stargazer", "acme-b2c", "personal-devkit", "web", "features"}
	if len(projects) != len(wantSlugs) {
		t.Errorf("projects = %v; want exactly %v", got, wantSlugs)
	}
	byID := map[string]int64{}
	for _, slug := range wantSlugs {
		if !got[slug] {
			t.Errorf("project %q is missing", slug)
			continue
		}
		p, err := s.GetProjectBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("GetProjectBySlug %s: %v", slug, err)
		}
		byID[slug] = p.ID
	}

	wantItem := map[string]string{
		"stargazer-wt":   "stargazer",
		"acme-claude-wt": "acme-b2c",
		"acme-herdr-wt":  "acme-b2c",
		"orca-wt":        "personal-devkit",
		"stargazer":      "stargazer",
		"web":            "web",
		"features":       "features",
	}
	for name, slug := range wantItem {
		if p := projectOf(t, s, "items", ids[name]); p != byID[slug] {
			t.Errorf("item %s project = %d; want %d (%s)", name, p, byID[slug], slug)
		}
	}
	if p := projectOf(t, s, "cards", cardWT); p != byID["stargazer"] {
		t.Errorf("card of the stargazer worktree project = %d; want %d", p, byID["stargazer"])
	}
	if p := projectOf(t, s, "cards", cardOrca); p != byID["personal-devkit"] {
		t.Errorf("card of the orca worktree project = %d; want %d", p, byID["personal-devkit"])
	}

	// The worktree item is the oldest one, so the path must come from the main folder.
	stargazer, err := s.GetProjectBySlug(ctx, "stargazer")
	if err != nil {
		t.Fatalf("GetProjectBySlug stargazer: %v", err)
	}
	if stargazer.LocalPath != `C:\Projects\stargazer` {
		t.Errorf("stargazer path = %q; want %q", stargazer.LocalPath, `C:\Projects\stargazer`)
	}
}

// TestBackfillProjectsMaskedWorktreeName checks that a masked worktree name still links
// to the main project.
//
// @created-by T012
// @spec FR-001
func TestBackfillProjectsMaskedWorktreeName(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	masked := backfillItem(t, s, src, "masked",
		cwdMeta(t, `C:\Projects\stargazer\.claude\worktrees\[REDACTED:high_entropy]`, nil), at, 0)

	rep := mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	if rep.ProjectsCreated != 1 || rep.ItemsLinked != 1 || rep.ItemsSkipped != 0 {
		t.Errorf("report = %+v; want created 1, linked 1, skipped 0", rep)
	}
	p, err := s.GetProjectBySlug(ctx, "stargazer")
	if err != nil {
		t.Fatalf("GetProjectBySlug stargazer: %v", err)
	}
	if got := projectOf(t, s, "items", masked); got != p.ID {
		t.Errorf("masked item project = %d; want %d (stargazer)", got, p.ID)
	}
	if p.LocalPath != `C:\Projects\stargazer` {
		t.Errorf("stargazer path = %q; want %q", p.LocalPath, `C:\Projects\stargazer`)
	}
}

// TestBackfillProjectsOrcaWithoutRoots checks that with no configured roots the Orca
// worktree is a plain folder and gets the project of its last segment.
//
// @created-by T012
// @spec FR-004
func TestBackfillProjectsOrcaWithoutRoots(t *testing.T) {
	ctx := t.Context()
	s, _ := openBackfillStore(t)
	src := backfillSource(t, s)
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	orca := backfillItem(t, s, src, "orca", cwdMeta(t, `C:\Work\orca\personal-devkit\Workflow`, nil), at, 0)

	mustBackfill(ctx, t, s, BackfillOptions{Rules: ProjectRules{Home: backfillHome}, Now: fixedNow})
	p, err := s.GetProjectBySlug(ctx, "workflow")
	if err != nil {
		t.Fatalf("project workflow missing: %v", err)
	}
	if got := projectOf(t, s, "items", orca); got != p.ID {
		t.Errorf("orca item project = %d; want %d (workflow)", got, p.ID)
	}
	if _, err := s.GetProjectBySlug(ctx, "personal-devkit"); !errors.Is(err, ErrNotFound) {
		t.Errorf("project personal-devkit exists without roots: err = %v", err)
	}
}
