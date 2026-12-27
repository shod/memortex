package markdown

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite" // the test reads columns that the store API does not return

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/redact"
)

// fakeProbe is a RepoProbe that knows one repository folder.
//
// @created-by T015
type fakeProbe struct {
	repo   string // slash path of the repository root
	origin string
}

// Root returns the repository when path is the repository folder or inside it.
//
// @created-by T015
func (f fakeProbe) Root(path string) (string, string, bool) {
	p := filepath.ToSlash(path)
	if p == f.repo || strings.HasPrefix(p, f.repo+"/") {
		return f.repo, f.origin, true
	}
	return "", "", false
}

// mdEnv is a real store, a source row and a database handle for raw reads.
//
// @created-by T015
type mdEnv struct {
	store *store.Store
	db    *sql.DB
	srcID int64
}

// newMDEnv opens a real store with a markdown source.
//
// @created-by T015
func newMDEnv(t *testing.T) *mdEnv {
	t.Helper()
	ctx := t.Context()
	// The test opens a real store itself, as the claudecode tests do.
	dbPath := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := store.Open(ctx, dbPath, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "obsidian", Name: "notes", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath)+"?mode=ro")
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return &mdEnv{store: s, db: db, srcID: srcID}
}

// newCollector builds a Collector for root. mutate may change the Options.
//
// @created-by T015
func (e *mdEnv) newCollector(t *testing.T, root string, cfg Config, mutate func(*Options)) *Collector {
	t.Helper()
	red := redact.Default()
	cfg.Root = root
	opts := Options{
		SourceID: e.srcID, Root: root, Config: cfg, Store: e.store, Redactor: red,
		Clock: func() time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) },
	}
	if mutate != nil {
		mutate(&opts)
	}
	c, err := New(opts)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

// itemRow is one items row as the tests read it.
//
// @created-by T015
type itemRow struct {
	ID         int64
	ExternalID string
	URL        string
	Title      string
	RepoID     sql.NullInt64
}

// items returns the items of the source keyed by items.url. An item without
// a url is keyed by "(null:" + external id + ")", so the failure is visible.
//
// @created-by T015
func (e *mdEnv) items(t *testing.T) map[string]itemRow {
	t.Helper()
	rows, err := e.db.QueryContext(t.Context(),
		`SELECT id, external_id, COALESCE(url, ''), title, repo_id FROM items WHERE source_id = ?`, e.srcID)
	if err != nil {
		t.Fatalf("query items: %v", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]itemRow{}
	for rows.Next() {
		var r itemRow
		if err := rows.Scan(&r.ID, &r.ExternalID, &r.URL, &r.Title, &r.RepoID); err != nil {
			t.Fatalf("scan item: %v", err)
		}
		key := r.URL
		if key == "" {
			key = "(null:" + r.ExternalID + ")"
		}
		out[key] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("items rows: %v", err)
	}
	return out
}

// segments returns the segments of one item ordered by seq.
//
// @created-by T015
func (e *mdEnv) segments(t *testing.T, itemID int64) []store.Segment {
	t.Helper()
	segs, err := e.store.ListSegmentsByItem(t.Context(), itemID)
	if err != nil {
		t.Fatalf("list segments: %v", err)
	}
	return segs
}

// syncFull runs a SyncFull and fails on an error.
//
// @created-by T015
func syncFull(t *testing.T, c *Collector) SyncResult {
	t.Helper()
	res, err := c.Sync(t.Context(), SyncFull)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	return res
}

// itemKeys returns the sorted keys of an item map.
//
// @created-by T015
func itemKeys(m map[string]itemRow) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// basicConfig is the config of the basic fixture tests: drafts are excluded.
//
// @created-by T015
func basicConfig() Config {
	return Config{Exclude: []string{"drafts/**", "*.tmp.md"}, MaxSegmentChars: 8000}
}

// TestSyncFullBasicMakesOneItemPerKeptFile checks the item set, the counters,
// the url, the title and the external id of the first SyncFull.
//
// @created-by T015
func TestSyncFullBasicMakesOneItemPerKeptFile(t *testing.T) {
	root := copyFixture(t, "basic")
	env := newMDEnv(t)
	c := env.newCollector(t, root, basicConfig(), nil)

	res := syncFull(t, c)

	items := env.items(t)
	if got, want := itemKeys(items), []string{"a.md", "b.txt"}; !slices.Equal(got, want) {
		t.Fatalf("items.url set = %v, want %v (c.pdf, drafts/d.md, x.tmp.md and .git/config.md make no item)", got, want)
	}
	if res.ItemsSeen != 2 || res.ItemsNew != 2 || res.ItemsUpdated != 0 {
		t.Errorf("result = %+v, want ItemsSeen 2, ItemsNew 2, ItemsUpdated 0", res)
	}
	if res.SegmentsNew != 2 || res.SegmentsSkipped != 0 || res.ParseErrors != 0 {
		t.Errorf("result = %+v, want SegmentsNew 2, SegmentsSkipped 0, ParseErrors 0", res)
	}
	if got := items["a.md"].Title; got != "Note A" {
		t.Errorf("a.md title = %q, want the first # heading %q", got, "Note A")
	}
	if got := items["b.txt"].Title; got != "b.txt" {
		t.Errorf("b.txt title = %q, want the file name", got)
	}
	for url, it := range items {
		if !strings.HasPrefix(it.ExternalID, "md:") {
			t.Errorf("%s external_id = %q, want the prefix md:", url, it.ExternalID)
		}
	}
}

// TestSyncFullBasicSegmentsArePendingDocs checks the kind, the status and the
// File header of the segments.
//
// @created-by T015
func TestSyncFullBasicSegmentsArePendingDocs(t *testing.T) {
	root := copyFixture(t, "basic")
	env := newMDEnv(t)
	c := env.newCollector(t, root, basicConfig(), nil)
	syncFull(t, c)

	items := env.items(t)
	for _, rel := range []string{"a.md", "b.txt"} {
		it, ok := items[rel]
		if !ok {
			t.Fatalf("no item with url %q, got %v", rel, itemKeys(items))
		}
		segs := env.segments(t, it.ID)
		if len(segs) != 1 {
			t.Fatalf("%s: %d segments, want 1", rel, len(segs))
		}
		g := segs[0]
		if g.Kind != "doc" || g.Status != "pending" {
			t.Errorf("%s segment kind/status = %q/%q, want doc/pending", rel, g.Kind, g.Status)
		}
		if !strings.HasPrefix(g.Text, "File: "+rel) {
			t.Errorf("%s segment text starts %.40q, want the prefix %q", rel, g.Text, "File: "+rel)
		}
	}
}

// TestSyncFullOccurredAtIsFileMTime checks that items.occurred_at is the mtime.
//
// @created-by T015
func TestSyncFullOccurredAtIsFileMTime(t *testing.T) {
	root := copyFixture(t, "basic")
	mtime := time.Date(2026, 5, 4, 10, 30, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(root, "a.md"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	env := newMDEnv(t)
	c := env.newCollector(t, root, basicConfig(), nil)
	syncFull(t, c)

	items := env.items(t)
	it, ok := items["a.md"]
	if !ok {
		t.Fatalf("no item with url a.md, got %v", itemKeys(items))
	}
	got, err := env.store.GetItem(t.Context(), it.ID)
	if err != nil {
		t.Fatalf("GetItem: %v", err)
	}
	if !got.OccurredAt.Equal(mtime) {
		t.Errorf("occurred_at = %v, want the file mtime %v", got.OccurredAt, mtime)
	}
}

// TestSyncFullRepoProbeSetsRepoID checks that a file inside a repository gets
// items.repo_id and a file outside does not.
//
// @created-by T015
func TestSyncFullRepoProbeSetsRepoID(t *testing.T) {
	root := copyFixture(t, "basic")
	writeFile(t, root, "proj/p.md", "# Project note\n\nText inside a repository.\n")
	probe := fakeProbe{repo: filepath.ToSlash(filepath.Join(root, "proj")), origin: "github.com/acme/proj"}
	env := newMDEnv(t)
	c := env.newCollector(t, root, basicConfig(), func(o *Options) { o.Repos = probe })
	syncFull(t, c)

	items := env.items(t)
	if p, ok := items["proj/p.md"]; !ok || !p.RepoID.Valid {
		t.Errorf("proj/p.md item = %+v (found %v), want repo_id set", p, ok)
	}
	if a, ok := items["a.md"]; !ok || a.RepoID.Valid {
		t.Errorf("a.md item = %+v (found %v), want repo_id NULL", a, ok)
	}
	repos, err := env.store.ListScopeRepos(t.Context())
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	if len(repos) != 1 || repos[0].Origin != "github.com/acme/proj" {
		t.Errorf("scope repos = %+v, want one with the probe origin", repos)
	}
}

// TestSyncFullLargeFileSplitsByMaxSegmentChars checks the sections of a large
// file and that the threshold comes from Config.MaxSegmentChars.
//
// @created-by T015
func TestSyncFullLargeFileSplitsByMaxSegmentChars(t *testing.T) {
	const small = 2000
	root := copyFixture(t, "large")
	env := newMDEnv(t)
	c := env.newCollector(t, root, Config{MaxSegmentChars: small}, nil)
	syncFull(t, c)

	items := env.items(t)
	it, ok := items["big.md"]
	if !ok {
		t.Fatalf("no item with url big.md, got %v", itemKeys(items))
	}
	segs := env.segments(t, it.ID)
	if len(segs) < 3 {
		t.Fatalf("big.md has %d segments, want at least 3 (one per section)", len(segs))
	}
	sections := 0
	for i, g := range segs {
		if !strings.HasPrefix(g.Text, "File: big.md") {
			t.Errorf("segment %d starts %.40q, want the prefix File: big.md", i+1, g.Text)
		}
		if strings.Contains(g.Text, "\nSection: ") {
			sections++
		}
		// The header adds a few lines on top of the threshold.
		if n := utf8.RuneCountInString(g.Text); n > small+500 {
			t.Errorf("segment %d has %d chars, want at most about %d", i+1, n, small)
		}
	}
	if sections == 0 {
		t.Error("no segment has a Section: line")
	}

	// A larger threshold must give fewer segments for the same file.
	env2 := newMDEnv(t)
	c2 := env2.newCollector(t, copyFixture(t, "large"), Config{MaxSegmentChars: 8000}, nil)
	syncFull(t, c2)
	items2 := env2.items(t)
	it2, ok := items2["big.md"]
	if !ok {
		t.Fatalf("no item with url big.md for the larger threshold, got %v", itemKeys(items2))
	}
	if n := len(env2.segments(t, it2.ID)); n >= len(segs) {
		t.Errorf("threshold 8000 gives %d segments, threshold %d gives %d: want fewer", n, small, len(segs))
	}
}

// pathMaskNames are the two file names of issue #73. The default redactor
// gives both the same masked path (a high_entropy false positive).
var pathMaskNames = []string{
	"plans/backlog-2-second-brain-research-for-memortex.md",
	"plans/backlog-3-company-workflows-for-memortex.md",
}

// shortRoot makes a short temp dir with the two files of issue #73. A long
// t.TempDir() name looks like a secret to pkg/redact.
//
// @created-by T002
func shortRoot(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	writeFile(t, root, pathMaskNames[0], "# Second brain research\n\nText of the research note.\n")
	writeFile(t, root, pathMaskNames[1], "# Company workflows\n\nText of the workflow note.\n")
	return root
}

// TestSyncFullPathRedactorKeepsNormalFileNames checks the repro of issue #73:
// with a separate PathRedactor (Secrets) the two long file names keep their
// real relative paths, and both files get an item.
//
// @created-by T002
func TestSyncFullPathRedactorKeepsNormalFileNames(t *testing.T) {
	root := shortRoot(t)
	if a, b := redact.Default().Redact(pathMaskNames[0]).Text, redact.Default().Redact(pathMaskNames[1]).Text; a != b || a == pathMaskNames[0] {
		t.Fatalf("the default redactor gives %q and %q, want one equal masked path (the repro of #73)", a, b)
	}
	env := newMDEnv(t)
	c := env.newCollector(t, root, Config{MaxSegmentChars: 8000}, func(o *Options) {
		o.Redactor = redact.Default()
		o.PathRedactor = redact.Secrets()
	})

	res := syncFull(t, c)

	items := env.items(t)
	if got, want := itemKeys(items), pathMaskNames; !slices.Equal(got, want) {
		t.Fatalf("items.url set = %v, want the raw relative paths %v", got, want)
	}
	if res.ItemsNew != 2 || res.ParseErrors != 0 {
		t.Errorf("result = %+v, want ItemsNew 2 and ParseErrors 0", res)
	}
}

// TestSyncFullNilPathRedactorUsesRedactor checks that a nil PathRedactor
// falls back to Options.Redactor: the stored paths stay masked.
//
// @created-by T002
func TestSyncFullNilPathRedactorUsesRedactor(t *testing.T) {
	root := shortRoot(t)
	env := newMDEnv(t)
	c := env.newCollector(t, root, Config{MaxSegmentChars: 8000}, func(o *Options) {
		o.Redactor = redact.Default()
		o.PathRedactor = nil
	})

	syncFull(t, c)

	items := env.items(t)
	if len(items) == 0 {
		t.Fatal("no item was stored")
	}
	for url := range items {
		if slices.Contains(pathMaskNames, url) {
			t.Errorf("stored path %q is raw, want the masked path of the Redactor", url)
		}
		if !strings.HasPrefix(url, "plans/[REDACTED:high_entropy]") {
			t.Errorf("stored path %q, want the prefix %q", url, "plans/[REDACTED:high_entropy]")
		}
	}
}
