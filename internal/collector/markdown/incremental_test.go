package markdown

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// countingStore wraps a real store and counts the calls of the methods that
// change documents. The collector sees it through the docStore interface.
//
// @created-by T024
type countingStore struct {
	docStore

	mu    sync.Mutex
	calls map[string]int
}

// newCountingStore wraps s.
//
// @created-by T024
func newCountingStore(s docStore) *countingStore {
	return &countingStore{docStore: s, calls: map[string]int{}}
}

// hit counts one call of the named method.
//
// @created-by T024
func (c *countingStore) hit(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls[name]++
}

// n returns how many times the named method was called since the last reset.
//
// @created-by T024
func (c *countingStore) n(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[name]
}

// reset clears all counters.
//
// @created-by T024
func (c *countingStore) reset() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = map[string]int{}
}

// ApplyDocUpdate counts the call and forwards it.
//
// @created-by T024
func (c *countingStore) ApplyDocUpdate(ctx context.Context, u store.DocUpdate) (store.DocUpdateResult, error) {
	c.hit("ApplyDocUpdate")
	return c.docStore.ApplyDocUpdate(ctx, u)
}

// UpsertSourceFile counts the call and forwards it.
//
// @created-by T024
func (c *countingStore) UpsertSourceFile(ctx context.Context, f store.SourceFile) (int64, error) {
	c.hit("UpsertSourceFile")
	return c.docStore.UpsertSourceFile(ctx, f)
}

// MoveDoc counts the call and forwards it.
//
// @created-by T024
func (c *countingStore) MoveDoc(ctx context.Context, itemID, newSourceID int64, newPath, repoRoot, origin string) error {
	c.hit("MoveDoc")
	return c.docStore.MoveDoc(ctx, itemID, newSourceID, newPath, repoRoot, origin)
}

// MarkDocsStale counts the call and forwards it.
//
// @created-by T024
func (c *countingStore) MarkDocsStale(ctx context.Context, sourceID int64, paths []string, at time.Time) (int, error) {
	c.hit("MarkDocsStale")
	return c.docStore.MarkDocsStale(ctx, sourceID, paths, at)
}

// readLog records the files that the collector opens, as slash paths relative
// to the root.
//
// @created-by T024
type readLog struct {
	mu    sync.Mutex
	files []string
}

// trackReads replaces the file opener of the package for the test. The hook
// is a package variable, so a test that uses it must not run in parallel.
//
// @created-by T024
func trackReads(t *testing.T, roots ...string) *readLog {
	t.Helper()
	rl := &readLog{}
	old := readFile
	readFile = func(name string) ([]byte, error) {
		rl.add(name, roots)
		return os.ReadFile(name)
	}
	t.Cleanup(func() { readFile = old })
	return rl
}

// add records name relative to the first root that holds it.
//
// @created-by T024
func (r *readLog) add(name string, roots []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, root := range roots {
		if rel, err := filepath.Rel(root, name); err == nil && !strings.HasPrefix(rel, "..") {
			r.files = append(r.files, filepath.ToSlash(rel))
			return
		}
	}
	r.files = append(r.files, filepath.ToSlash(name))
}

// got returns the sorted list of files read since the last reset.
//
// @created-by T024
func (r *readLog) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := slices.Clone(r.files)
	slices.Sort(out)
	return out
}

// reset forgets the recorded reads.
//
// @created-by T024
func (r *readLog) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files = nil
}

// fakeClock is a clock that tests set by hand.
//
// @created-by T024
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the fake time.
//
// @created-by T024
func (f *fakeClock) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

// set moves the clock to t.
//
// @created-by T024
func (f *fakeClock) set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = t
}

// incEnv is a real store behind a counting wrapper, a fake clock and a read
// log for one collector over one root.
//
// @created-by T024
type incEnv struct {
	*mdEnv

	root  string
	cs    *countingStore
	reads *readLog
	clock *fakeClock
	c     *Collector
}

// incClockStart is the first time of the fake clock.
var incClockStart = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)

// newIncEnv copies the fixture, builds a collector over the copy and runs the
// first SyncFull. It resets the counters and the read log afterwards, so a
// test sees only what its own steps do.
//
// @created-by T024
func newIncEnv(t *testing.T, fixture string, cfg Config) *incEnv {
	t.Helper()
	root := copyFixture(t, fixture)
	mdenv := newMDEnv(t)
	e := &incEnv{
		mdEnv: mdenv, root: root, cs: newCountingStore(mdenv.store),
		reads: trackReads(t, root), clock: &fakeClock{t: incClockStart},
	}
	e.c = e.collector(t, e.srcID, root, cfg, nil)
	syncFull(t, e.c)
	e.cs.reset()
	e.reads.reset()
	return e
}

// collector builds one more collector over the same counting store.
//
// @created-by T024
func (e *incEnv) collector(t *testing.T, srcID int64, root string, cfg Config, logger *slog.Logger) *Collector {
	t.Helper()
	return e.newCollector(t, root, cfg, func(o *Options) {
		o.SourceID = srcID
		o.Store = e.cs
		o.Clock = e.clock.Now
		o.Logger = logger
	})
}

// path returns the absolute path of a slash path inside the root.
//
// @created-by T024
func (e *incEnv) path(rel string) string {
	return filepath.Join(e.root, filepath.FromSlash(rel))
}

// item returns the item with the given url and fails the test when it is missing.
//
// @created-by T024
func (e *incEnv) item(t *testing.T, url string) itemRow {
	t.Helper()
	items := e.items(t)
	it, ok := items[url]
	if !ok {
		t.Fatalf("no item with url %q, got %v", url, itemKeys(items))
	}
	return it
}

// staleAt returns items.stale_at of the item; an empty string stands for NULL.
//
// @created-by T024
func (e *incEnv) staleAt(t *testing.T, itemID int64) string {
	t.Helper()
	var v string
	err := e.db.QueryRowContext(t.Context(), `SELECT COALESCE(stale_at, '') FROM items WHERE id = ?`, itemID).Scan(&v)
	if err != nil {
		t.Fatalf("read stale_at of item %d: %v", itemID, err)
	}
	return v
}

// itemSource returns items.source_id of the item.
//
// @created-by T024
func (e *incEnv) itemSource(t *testing.T, itemID int64) int64 {
	t.Helper()
	var v int64
	if err := e.db.QueryRowContext(t.Context(), `SELECT source_id FROM items WHERE id = ?`, itemID).Scan(&v); err != nil {
		t.Fatalf("read source_id of item %d: %v", itemID, err)
	}
	return v
}

// segmentIDs returns the ids of the segments of the item.
//
// @created-by T024
func (e *incEnv) segmentIDs(t *testing.T, itemID int64) []int64 {
	t.Helper()
	var ids []int64
	for _, g := range e.segments(t, itemID) {
		ids = append(ids, g.ID)
	}
	return ids
}

// sourceFile returns the stored file row of the source at the masked path.
//
// @created-by T024
func (e *incEnv) sourceFile(t *testing.T, srcID int64, path string) store.SourceFile {
	t.Helper()
	files, err := e.store.ListSourceFiles(t.Context(), srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}
	for _, f := range files {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("no source file %q", path)
	return store.SourceFile{}
}

// addSource adds one more enabled source to the store and returns its id.
//
// @created-by T024
func (e *incEnv) addSource(t *testing.T, name string) int64 {
	t.Helper()
	id, err := e.store.UpsertSource(t.Context(), store.Source{Kind: "obsidian", Name: name, Enabled: true})
	if err != nil {
		t.Fatalf("add source %s: %v", name, err)
	}
	return id
}

// readText returns the text of a file of the root.
//
// @created-by T024
func (e *incEnv) readText(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(e.path(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// assertCalls fails when a document method ran a different number of times than want says (missing = 0).
//
// @created-by T024
func (e *incEnv) assertCalls(t *testing.T, want map[string]int) {
	t.Helper()
	for _, name := range []string{"ApplyDocUpdate", "MoveDoc", "MarkDocsStale"} {
		if got := e.cs.n(name); got != want[name] {
			t.Errorf("%s was called %d times, want %d", name, got, want[name])
		}
	}
}

// TestIncrementalSecondSyncWithoutChangeReadsNothing checks that a second
// SyncFull with equal size and mtime reads no file and writes nothing.
//
// @created-by T024
func TestIncrementalSecondSyncWithoutChangeReadsNothing(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())

	res := syncFull(t, e.c)

	if got := e.reads.got(); len(got) != 0 {
		t.Errorf("read files = %v, want none", got)
	}
	e.assertCalls(t, nil)
	if res.ItemsNew != 0 || res.ItemsUpdated != 0 || res.SegmentsNew != 0 {
		t.Errorf("result = %+v, want no new item, no update and no new segment", res)
	}
	if res.ItemsSeen != 2 {
		t.Errorf("ItemsSeen = %d, want 2", res.ItemsSeen)
	}
}

// TestIncrementalNewMTimeSameBytesUpdatesOnlyStat checks that a changed mtime
// with equal bytes updates only size and mtime: no parse, no new segment.
//
// @created-by T024
func TestIncrementalNewMTimeSameBytesUpdatesOnlyStat(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	it := e.item(t, "a.md")
	before := e.segmentIDs(t, it.ID)
	newMTime := time.Date(2026, 6, 1, 8, 15, 0, 0, time.UTC)
	if err := os.Chtimes(e.path("a.md"), newMTime, newMTime); err != nil {
		t.Fatal(err)
	}

	res := syncFull(t, e.c)

	if got := e.reads.got(); !slices.Equal(got, []string{"a.md"}) {
		t.Errorf("read files = %v, want only a.md (the hash check)", got)
	}
	e.assertCalls(t, nil)
	if res.SegmentsNew != 0 {
		t.Errorf("SegmentsNew = %d, want 0", res.SegmentsNew)
	}
	if after := e.segmentIDs(t, it.ID); !slices.Equal(before, after) {
		t.Errorf("segment ids = %v, want the same %v", after, before)
	}
	f := e.sourceFile(t, e.srcID, "a.md")
	if f.MTime == nil || !f.MTime.Equal(newMTime) {
		t.Errorf("stored mtime = %v, want %v", f.MTime, newMTime)
	}
	if f.State != "active" {
		t.Errorf("stored state = %q, want active", f.State)
	}
}

// TestIncrementalChangedSectionKeepsOtherSegments checks that a change in one
// section of big.md keeps the other segments and adds one.
//
// @created-by T024
func TestIncrementalChangedSectionKeepsOtherSegments(t *testing.T) {
	e := newIncEnv(t, "large", Config{MaxSegmentChars: 2000})
	it := e.item(t, "big.md")
	before := e.segmentIDs(t, it.ID)
	if len(before) < 3 {
		t.Fatalf("big.md has %d segments, want at least 3", len(before))
	}

	// Add one line under the second heading, so only that section changes.
	text := e.readText(t, "big.md")
	first := strings.Index(text, "\n## ")
	second := strings.Index(text[first+1:], "\n## ")
	if first < 0 || second < 0 {
		t.Fatal("big.md needs two level-2 headings")
	}
	eol := first + 1 + second + 1 + strings.Index(text[first+1+second+1:], "\n")
	changed := text[:eol+1] + "\nA new fact line for the test.\n" + text[eol+1:]
	writeFile(t, e.root, "big.md", changed)

	res := syncFull(t, e.c)

	if res.SegmentsNew != 1 {
		t.Errorf("SegmentsNew = %d, want 1", res.SegmentsNew)
	}
	if n := e.cs.n("ApplyDocUpdate"); n != 1 {
		t.Errorf("ApplyDocUpdate was called %d times, want 1", n)
	}
	after := e.segmentIDs(t, it.ID)
	var kept, added int
	for _, id := range after {
		if slices.Contains(before, id) {
			kept++
		} else {
			added++
		}
	}
	if kept != len(before)-1 || added != 1 {
		t.Errorf("kept %d and added %d segments, want %d kept and 1 added (before %v, after %v)",
			kept, added, len(before)-1, before, after)
	}
}

// TestIncrementalMoveToSubfolderCallsMoveDoc checks that a file moved to a
// subfolder is a move: same item id, MoveDoc, no document update.
//
// @created-by T024
func TestIncrementalMoveToSubfolderCallsMoveDoc(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	if err := os.MkdirAll(e.path("sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.path("a.md"), e.path("sub/a.md")); err != nil {
		t.Fatal(err)
	}

	syncFull(t, e.c)

	e.assertCalls(t, map[string]int{"MoveDoc": 1})
	moved := e.item(t, "sub/a.md")
	if moved.ID != old.ID {
		t.Errorf("moved item id = %d, want the old id %d", moved.ID, old.ID)
	}
	if got := e.items(t); len(got) != 2 {
		t.Errorf("items = %v, want 2 (no copy of the moved file)", itemKeys(got))
	}
}

// TestIncrementalMoveToOtherSourceCallsMoveDoc checks that a file that leaves
// one source and appears in another source of the same store is a move.
//
// @created-by T024
func TestIncrementalMoveToOtherSourceCallsMoveDoc(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	otherID := e.addSource(t, "other")
	otherRoot := t.TempDir()
	other := e.collector(t, otherID, otherRoot, basicConfig(), nil)

	writeFile(t, otherRoot, "a.md", e.readText(t, "a.md"))
	if err := os.Remove(e.path("a.md")); err != nil {
		t.Fatal(err)
	}

	syncFull(t, e.c) // the first source marks the file gone
	if _, err := other.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("Sync of the other source: %v", err)
	}

	if n := e.cs.n("MoveDoc"); n != 1 {
		t.Errorf("MoveDoc was called %d times, want 1", n)
	}
	if n := e.cs.n("ApplyDocUpdate"); n != 0 {
		t.Errorf("ApplyDocUpdate was called %d times, want 0", n)
	}
	if got := e.itemSource(t, old.ID); got != otherID {
		t.Errorf("item source = %d, want the other source %d", got, otherID)
	}
	if got := e.staleAt(t, old.ID); got != "" {
		t.Errorf("stale_at = %q after the move, want NULL", got)
	}
}

// TestIncrementalDeletedFileMarksStale checks that a deleted file gets
// MarkDocsStale with the time of the clock and no other item changes.
//
// @created-by T024
func TestIncrementalDeletedFileMarksStale(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	gone := e.item(t, "b.txt")
	live := e.item(t, "a.md")
	if err := os.Remove(e.path("b.txt")); err != nil {
		t.Fatal(err)
	}
	e.clock.set(time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC))

	syncFull(t, e.c)

	e.assertCalls(t, map[string]int{"MarkDocsStale": 1})
	if got := e.staleAt(t, gone.ID); !strings.HasPrefix(got, "2026-12-01T09:30") {
		t.Errorf("stale_at of the deleted file = %q, want the clock time 2026-12-01T09:30", got)
	}
	if got := e.staleAt(t, live.ID); got != "" {
		t.Errorf("stale_at of the other file = %q, want NULL", got)
	}
	if f := e.sourceFile(t, e.srcID, "b.txt"); f.State != "gone" {
		t.Errorf("deleted file state = %q, want gone", f.State)
	}
}

// TestIncrementalDeletedFileComesBackIsRevived checks that a deleted file that
// returns with the same bytes keeps its item id and loses the stale mark.
//
// @created-by T024
func TestIncrementalDeletedFileComesBackIsRevived(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	text := e.readText(t, "a.md")
	if err := os.Remove(e.path("a.md")); err != nil {
		t.Fatal(err)
	}
	syncFull(t, e.c)
	if got := e.staleAt(t, old.ID); got == "" {
		t.Fatal("the deleted file is not stale after the first pass")
	}
	e.cs.reset()

	writeFile(t, e.root, "a.md", text)
	syncFull(t, e.c)

	e.assertCalls(t, map[string]int{"MoveDoc": 1})
	back := e.item(t, "a.md")
	if back.ID != old.ID {
		t.Errorf("revived item id = %d, want the old id %d", back.ID, old.ID)
	}
	if got := e.staleAt(t, old.ID); got != "" {
		t.Errorf("stale_at = %q after the revive, want NULL", got)
	}
	if got := e.items(t); len(got) != 2 {
		t.Errorf("items = %v, want 2", itemKeys(got))
	}
}

// TestIncrementalRenameWithTextChangeGivesStaleAndNew checks that a file with
// a new name and a new text is one stale item and one new item.
//
// @created-by T024
func TestIncrementalRenameWithTextChangeGivesStaleAndNew(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	text := e.readText(t, "a.md")
	if err := os.Remove(e.path("a.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, e.root, "renamed.md", text+"\nOne more sentence, so the hash differs.\n")

	syncFull(t, e.c)

	e.assertCalls(t, map[string]int{"ApplyDocUpdate": 1, "MarkDocsStale": 1})
	fresh := e.item(t, "renamed.md")
	if fresh.ID == old.ID {
		t.Errorf("the renamed file reused item id %d, want a new item", old.ID)
	}
	if got := e.staleAt(t, old.ID); got == "" {
		t.Error("the old item is not stale")
	}
	if got := e.staleAt(t, fresh.ID); got != "" {
		t.Errorf("the new item has stale_at = %q, want NULL", got)
	}
}

// TestIncrementalCopiesKeepTwoItems checks that two copies of one file keep
// two items, and that deleting one copy makes only its item stale.
//
// @created-by T024
func TestIncrementalCopiesKeepTwoItems(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	writeFile(t, e.root, "copy/a.md", e.readText(t, "a.md"))
	syncFull(t, e.c)
	orig, dup := e.item(t, "a.md"), e.item(t, "copy/a.md")
	if orig.ID == dup.ID {
		t.Fatalf("both copies share item id %d, want two items", orig.ID)
	}
	e.cs.reset()

	if err := os.Remove(e.path("copy/a.md")); err != nil {
		t.Fatal(err)
	}
	syncFull(t, e.c)

	e.assertCalls(t, map[string]int{"MarkDocsStale": 1})
	if got := e.staleAt(t, dup.ID); got == "" {
		t.Error("the deleted copy is not stale")
	}
	if got := e.staleAt(t, orig.ID); got != "" {
		t.Errorf("the kept copy has stale_at = %q, want NULL", got)
	}
}

// TestIncrementalSyncDirtyReadsOnlyDirtyPaths checks that SyncDirty with a
// list of paths reads only those paths.
//
// @created-by T024
func TestIncrementalSyncDirtyReadsOnlyDirtyPaths(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	a, b := e.item(t, "a.md"), e.item(t, "b.txt")
	bBefore := e.segmentIDs(t, b.ID)
	writeFile(t, e.root, "a.md", e.readText(t, "a.md")+"\nA changed line.\n")
	writeFile(t, e.root, "b.txt", e.readText(t, "b.txt")+"\nA changed line.\n")

	e.c.MarkDirty([]string{e.path("a.md")})
	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if got := e.reads.got(); !slices.Equal(got, []string{"a.md"}) {
		t.Errorf("read files = %v, want only a.md", got)
	}
	if n := e.cs.n("ApplyDocUpdate"); n != 1 {
		t.Errorf("ApplyDocUpdate was called %d times, want 1", n)
	}
	if got := e.segmentIDs(t, b.ID); !slices.Equal(got, bBefore) {
		t.Errorf("b.txt segments = %v, want the old %v (b.txt is not dirty)", got, bBefore)
	}
	if len(e.segmentIDs(t, a.ID)) == 0 {
		t.Error("a.md has no segment")
	}
}

// TestIncrementalSyncDirtyChecksMoves checks that SyncDirty with the old and
// the new path of a moved file reads only the new path and calls MoveDoc.
//
// @created-by T024
func TestIncrementalSyncDirtyChecksMoves(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	if err := os.MkdirAll(e.path("sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.path("a.md"), e.path("sub/a.md")); err != nil {
		t.Fatal(err)
	}

	e.c.MarkDirty([]string{e.path("a.md"), e.path("sub/a.md")})
	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if got := e.reads.got(); !slices.Equal(got, []string{"sub/a.md"}) {
		t.Errorf("read files = %v, want only sub/a.md", got)
	}
	e.assertCalls(t, map[string]int{"MoveDoc": 1})
	if moved := e.item(t, "sub/a.md"); moved.ID != old.ID {
		t.Errorf("moved item id = %d, want the old id %d", moved.ID, old.ID)
	}
}

// TestIncrementalSecretNameIsNotReadAgain checks the masked compare: a file
// whose name holds a token-like string is not read again, not moved and not
// marked stale on a second SyncFull with no change.
//
// @created-by T024
func TestIncrementalSecretNameIsNotReadAgain(t *testing.T) {
	const rel = "AKIAIOSFODNN7EXAMPLE-notes.md"
	if masked := redact.Default().Redact(rel).Text; masked == rel {
		t.Fatalf("the redactor does not mask %q, so the test proves nothing", rel)
	}
	e := newIncEnv(t, "secrets", Config{})
	if got := len(e.items(t)); got != 2 {
		t.Fatalf("items = %v, want 2 (the secrets fixture has two files)", itemKeys(e.items(t)))
	}

	syncFull(t, e.c)

	if got := e.reads.got(); len(got) != 0 {
		t.Errorf("read files = %v, want none", got)
	}
	e.assertCalls(t, nil)
	for url, it := range e.items(t) {
		if got := e.staleAt(t, it.ID); got != "" {
			t.Errorf("item %q has stale_at = %q, want NULL", url, got)
		}
	}
}

// TestIncrementalMoveLogsMaskedPathAndSourceNames checks the log line of a
// move: the message, the masked path, the two source names and no raw token.
// Attribute names are path, from_source and to_source.
//
// @created-by T024
func TestIncrementalMoveLogsMaskedPathAndSourceNames(t *testing.T) {
	const rel = "AKIAIOSFODNN7EXAMPLE-notes.md"
	masked := redact.Default().Redact(rel).Text
	if masked == rel {
		t.Fatalf("the redactor does not mask %q, so the test proves nothing", rel)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	e := newIncEnv(t, "secrets", Config{})
	otherID := e.addSource(t, "other")
	otherRoot := t.TempDir()
	other := e.collector(t, otherID, otherRoot, Config{}, logger)
	e.c = e.collector(t, e.srcID, e.root, Config{}, logger)

	writeFile(t, otherRoot, rel, e.readText(t, rel))
	if err := os.Remove(e.path(rel)); err != nil {
		t.Fatal(err)
	}
	syncFull(t, e.c)
	if _, err := other.Sync(t.Context(), SyncFull); err != nil {
		t.Fatalf("Sync of the other source: %v", err)
	}

	out := buf.String()
	for _, want := range []string{`msg="markdown file moved"`, "from_source=notes", "to_source=other"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "path="+masked) && !strings.Contains(out, "path="+strconv.Quote(masked)) {
		t.Errorf("log lacks the masked path %q:\n%s", masked, out)
	}
	if strings.Contains(out, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("log holds the raw token:\n%s", out)
	}
}

// TestIncrementalRestoredSourceLogsRestored checks the log of a source that was removed from
// the config and added back: its files come back to their own source and path, so the log says
// "restored" and not "moved".
//
// @created-by T002
func TestIncrementalRestoredSourceLogsRestored(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	e.c = e.collector(t, e.srcID, e.root, basicConfig(), logger)

	// The daemon calls this for a source that is no longer in the config.
	if err := e.store.DisableMarkdownSource(t.Context(), e.srcID, incClockStart); err != nil {
		t.Fatalf("DisableMarkdownSource: %v", err)
	}
	syncFull(t, e.c)

	out := buf.String()
	for _, want := range []string{`msg="markdown file restored"`, "path=a.md", "source=notes"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `msg="markdown file moved"`) {
		t.Errorf("log says moved for a restored file:\n%s", out)
	}
	if got := e.staleAt(t, old.ID); got != "" {
		t.Errorf("stale_at = %q after the restore, want NULL", got)
	}
}

// TestIncrementalRenameInOneSourceLogsMoved checks that a new path inside the same source is
// still logged as a move.
//
// @created-by T002
func TestIncrementalRenameInOneSourceLogsMoved(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	e := newIncEnv(t, "basic", basicConfig())
	e.c = e.collector(t, e.srcID, e.root, basicConfig(), logger)
	if err := os.MkdirAll(e.path("sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.path("a.md"), e.path("sub/a.md")); err != nil {
		t.Fatal(err)
	}
	syncFull(t, e.c)

	out := buf.String()
	for _, want := range []string{`msg="markdown file moved"`, "path=sub/a.md", "from_source=notes", "to_source=notes"} {
		if !strings.Contains(out, want) {
			t.Errorf("log lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, `msg="markdown file restored"`) {
		t.Errorf("log says restored for a renamed file:\n%s", out)
	}
}

// folderEnv builds an env with a folder "proj" that holds two files of different text, synced
// once. It returns the env and the item ids of proj/x.md and proj/y.md.
//
// @created-by phase-4-review
func folderEnv(t *testing.T) (*incEnv, int64, int64) {
	t.Helper()

	e := newIncEnv(t, "basic", basicConfig())
	writeFile(t, e.root, "proj/x.md", "# X note\n\nText of the first note.\n")
	writeFile(t, e.root, "proj/y.md", "# Y note\n\nText of the second note.\n")
	syncFull(t, e.c)

	x, y := e.item(t, "proj/x.md"), e.item(t, "proj/y.md")
	e.cs.reset()
	e.reads.reset()

	return e, x.ID, y.ID
}

// assertFolderMoved checks that both items of the folder test moved to archive/proj with the same
// ids and segments, with no new item and no stale mark.
//
// @created-by phase-4-review
func assertFolderMoved(t *testing.T, e *incEnv, xID, yID int64, segsBefore map[int64][]int64) {
	t.Helper()

	e.assertCalls(t, map[string]int{"MoveDoc": 2})

	for rel, id := range map[string]int64{"archive/proj/x.md": xID, "archive/proj/y.md": yID} {
		if got := e.item(t, rel); got.ID != id {
			t.Errorf("item %s has id %d, want the old id %d", rel, got.ID, id)
		}

		if got := e.segmentIDs(t, id); !slices.Equal(got, segsBefore[id]) {
			t.Errorf("segments of %s = %v, want the old %v", rel, got, segsBefore[id])
		}

		if got := e.staleAt(t, id); got != "" {
			t.Errorf("stale_at of %s = %q, want NULL", rel, got)
		}
	}

	if got := e.items(t); len(got) != 4 {
		t.Errorf("items = %v, want 4 (no copy of a moved file)", itemKeys(got))
	}
}

// renameFolder moves proj to archive/proj on disk.
//
// @created-by phase-4-review
func renameFolder(t *testing.T, e *incEnv) {
	t.Helper()

	if err := os.MkdirAll(e.path("archive"), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.Rename(e.path("proj"), e.path("archive/proj")); err != nil {
		t.Fatal(err)
	}
}

// TestIncrementalFolderRenameSyncDirtyWithOldFolderPath checks that a renamed folder is a move
// when the dirty set holds the old folder path and the new file paths: no new item, no new
// segment (FR-015, SC-003).
//
// @created-by phase-4-review
// @spec FR-015
func TestIncrementalFolderRenameSyncDirtyWithOldFolderPath(t *testing.T) {
	e, xID, yID := folderEnv(t)
	segs := map[int64][]int64{xID: e.segmentIDs(t, xID), yID: e.segmentIDs(t, yID)}
	renameFolder(t, e)

	e.c.MarkDirty([]string{e.path("proj"), e.path("archive/proj/x.md"), e.path("archive/proj/y.md")})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	assertFolderMoved(t, e, xID, yID, segs)
	e.assertCalls(t, map[string]int{"MoveDoc": 2})
}

// TestIncrementalFolderRenameSyncDirtyOnlyNewPaths checks the order independence: when the
// old folder event has not arrived, the new file paths alone are still a move, because the
// old files no longer exist on disk.
//
// @created-by phase-4-review
// @spec FR-015
func TestIncrementalFolderRenameSyncDirtyOnlyNewPaths(t *testing.T) {
	e, xID, yID := folderEnv(t)
	segs := map[int64][]int64{xID: e.segmentIDs(t, xID), yID: e.segmentIDs(t, yID)}
	renameFolder(t, e)

	e.c.MarkDirty([]string{e.path("archive/proj/x.md"), e.path("archive/proj/y.md")})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	assertFolderMoved(t, e, xID, yID, segs)

	// The late event of the old folder changes nothing.
	e.cs.reset()
	e.c.MarkDirty([]string{e.path("proj")})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync of the late event: %v", err)
	}

	e.assertCalls(t, map[string]int{})
}

// TestIncrementalRealCopyStaysNewItem checks that a new path with the hash of an active file
// that still exists is a copy: a new item, no move (research R12).
//
// @created-by phase-4-review
// @spec FR-015
func TestIncrementalRealCopyStaysNewItem(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	orig := e.item(t, "a.md")
	writeFile(t, e.root, "copy/a.md", e.readText(t, "a.md"))

	e.c.MarkDirty([]string{e.path("copy/a.md")})

	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	e.assertCalls(t, map[string]int{"ApplyDocUpdate": 1})

	dup := e.item(t, "copy/a.md")
	if dup.ID == orig.ID {
		t.Errorf("the copy shares item id %d, want a new item", dup.ID)
	}

	if got := e.staleAt(t, orig.ID); got != "" {
		t.Errorf("stale_at of the original = %q, want NULL", got)
	}
}

// TestIncrementalMoveToOtherSourceNewSourceFirst checks that a move between two sources is
// found when the new source runs before the old one (review warning: no fixed job order).
//
// @created-by phase-4-review
// @spec FR-015
func TestIncrementalMoveToOtherSourceNewSourceFirst(t *testing.T) {
	e := newIncEnv(t, "basic", basicConfig())
	old := e.item(t, "a.md")
	otherRoot := t.TempDir()

	// The daemon stores the root of each markdown source in its config; the move check reads it.
	if _, err := e.store.UpsertSource(t.Context(), store.Source{
		Kind: "obsidian", Name: "notes", Enabled: true,
		ConfigJSON: `{"root":` + strconv.Quote(e.root) + `}`,
	}); err != nil {
		t.Fatalf("set root of the first source: %v", err)
	}

	otherID, err := e.store.UpsertSource(t.Context(), store.Source{
		Kind: "markdown", Name: "other", Enabled: true,
		ConfigJSON: `{"root":` + strconv.Quote(otherRoot) + `}`,
	})
	if err != nil {
		t.Fatalf("add source: %v", err)
	}

	other := e.collector(t, otherID, otherRoot, basicConfig(), nil)

	writeFile(t, otherRoot, "a.md", e.readText(t, "a.md"))

	if err := os.Remove(e.path("a.md")); err != nil {
		t.Fatal(err)
	}

	if _, err := other.Sync(t.Context(), SyncFull); err != nil { // the new source runs first
		t.Fatalf("Sync of the other source: %v", err)
	}

	if n := e.cs.n("MoveDoc"); n != 1 {
		t.Errorf("MoveDoc was called %d times, want 1", n)
	}

	if n := e.cs.n("ApplyDocUpdate"); n != 0 {
		t.Errorf("ApplyDocUpdate was called %d times, want 0", n)
	}

	syncFull(t, e.c) // the old source runs second

	if got := e.itemSource(t, old.ID); got != otherID {
		t.Errorf("item source = %d, want the other source %d", got, otherID)
	}

	if got := e.staleAt(t, old.ID); got != "" {
		t.Errorf("stale_at = %q after the move, want NULL", got)
	}
}

// TestIncrementalOldMaskedPathBecomesMove checks requirement 6 of the path
// masking fix: a file stored under an old masked path, with unchanged text,
// becomes a move to its real path. It keeps the item id, makes no new item,
// and no active file stays under an old masked path.
//
// @created-by T002
func TestIncrementalOldMaskedPathBecomesMove(t *testing.T) {
	root := shortRoot(t)
	env := newMDEnv(t)
	cfg := Config{MaxSegmentChars: 8000}
	first := env.newCollector(t, root, cfg, func(o *Options) {
		o.Redactor = redact.Default()
		o.PathRedactor = redact.Default()
	})
	syncFull(t, first)

	// Item ids of the first pass by title: the pass may skip one of the files.
	titles := map[string]string{
		"Second brain research": pathMaskNames[0],
		"Company workflows":     pathMaskNames[1],
	}
	before := map[string]int64{} // raw path -> item id
	for url, it := range env.items(t) {
		if slices.Contains(pathMaskNames, url) {
			t.Fatalf("first pass stored the raw path %q, so the test proves nothing", url)
		}
		raw, ok := titles[it.Title]
		if !ok {
			t.Fatalf("unexpected item %q with title %q", url, it.Title)
		}
		before[raw] = it.ID
	}
	if len(before) == 0 {
		t.Fatal("first pass stored no item")
	}

	second := env.newCollector(t, root, cfg, func(o *Options) {
		o.Redactor = redact.Default()
		o.PathRedactor = redact.Secrets()
	})
	syncFull(t, second)

	items := env.items(t)
	if got := itemKeys(items); !slices.Equal(got, pathMaskNames) {
		t.Fatalf("items.url set = %v, want the raw relative paths %v", got, pathMaskNames)
	}
	for raw, id := range before {
		if got := items[raw].ID; got != id {
			t.Errorf("item of %q has id %d, want the old id %d (a move, not a new item)", raw, got, id)
		}
	}
	files, err := env.store.ListSourceFiles(t.Context(), env.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}
	for _, f := range files {
		if f.State == "active" && !slices.Contains(pathMaskNames, f.Path) {
			t.Errorf("active file under the old masked path %q, want only the raw paths", f.Path)
		}
	}
}

// maskedIncEnv builds an incEnv over a short temp root with the given files, a PathRedactor of
// redact.Secrets() and a log buffer. It runs the first SyncFull. The root is short, because a
// long temp name looks like a secret to pkg/redact.
//
// @created-by T001
func maskedIncEnv(t *testing.T, files map[string]string) (*incEnv, *bytes.Buffer) {
	t.Helper()
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	for rel, text := range files {
		writeFile(t, root, rel, text)
	}
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	mdenv := newMDEnv(t)
	e := &incEnv{
		mdEnv: mdenv, root: root, cs: newCountingStore(mdenv.store),
		reads: trackReads(t, root), clock: &fakeClock{t: incClockStart},
	}
	e.c = e.newCollector(t, root, Config{MaxSegmentChars: 8000}, func(o *Options) {
		o.SourceID = e.srcID
		o.Store = e.cs
		o.Clock = e.clock.Now
		o.Logger = logger
		o.PathRedactor = redact.Secrets()
	})
	syncFull(t, e.c)
	e.cs.reset()
	e.reads.reset()
	return e, &buf
}

// storedPaths returns the paths of all stored source files of the source.
//
// @created-by T001
func (e *incEnv) storedPaths(t *testing.T) []string {
	t.Helper()
	files, err := e.store.ListSourceFiles(t.Context(), e.srcID)
	if err != nil {
		t.Fatalf("ListSourceFiles: %v", err)
	}
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	slices.Sort(out)
	return out
}

// TestIncrementalDirtyMaskedFileKeepsItemAndPath checks that a dirty pass over a changed file
// with a token in its name keeps the item id and the suffixed path of the full pass, and adds
// no item.
//
// @created-by T001
func TestIncrementalDirtyMaskedFileKeepsItemAndPath(t *testing.T) {
	const rel = "AKIAIOSFODNN7EXAMPLE-notes.md"
	if redact.Secrets().Redact(rel).Text == rel {
		t.Fatalf("the Secrets redactor does not mask %q, so the test proves nothing", rel)
	}
	e, logs := maskedIncEnv(t, map[string]string{rel: "# Notes\n\nFirst text.\n"})
	items := e.items(t)
	if len(items) != 1 {
		t.Fatalf("items = %v, want 1", itemKeys(items))
	}
	var url string
	var before itemRow
	for url, before = range items {
	}
	if !strings.Contains(url, "#") || strings.Contains(url, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("stored path %q, want a masked path with a hash suffix", url)
	}
	storedBefore := e.storedPaths(t)

	writeFile(t, e.root, rel, "# Notes\n\nFirst text.\n\nA new second paragraph with more words.\n")
	e.c.MarkDirty([]string{e.path(rel)})
	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	after := e.items(t)
	if len(after) != 1 {
		t.Fatalf("items after the dirty pass = %v, want 1 (no new item)", itemKeys(after))
	}
	if got, ok := after[url]; !ok || got.ID != before.ID {
		t.Errorf("item at %q = %+v (found %v), want the same id %d", url, got, ok, before.ID)
	}
	if got := e.storedPaths(t); !slices.Equal(got, storedBefore) {
		t.Errorf("stored paths = %v, want the same %v", got, storedBefore)
	}
	if n := e.cs.n("ApplyDocUpdate"); n != 1 {
		t.Errorf("ApplyDocUpdate was called %d times, want 1", n)
	}
	assertNoRawToken(t, "AKIAIOSFODNN7EXAMPLE", logs.String(), e.storedPaths(t), itemKeys(after))
}

// TestIncrementalDirtyDeletedMaskedFolderMarksFilesGone checks that a dirty pass over a deleted
// folder with a token in its name marks the files under it as gone.
//
// @created-by T001
func TestIncrementalDirtyDeletedMaskedFolderMarksFilesGone(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1", 18)
	if redact.Secrets().Redact(token).Text == token {
		t.Fatalf("the Secrets redactor does not mask the run-time token, so the test proves nothing")
	}
	e, logs := maskedIncEnv(t, map[string]string{token + "/in.md": "# Inside\n\nText inside the folder.\n"})
	stored := e.storedPaths(t)
	if len(stored) != 1 || strings.Contains(stored[0], token) {
		t.Fatalf("stored paths = %v, want one masked path", stored)
	}
	if err := os.RemoveAll(e.path(token)); err != nil {
		t.Fatal(err)
	}

	e.c.MarkDirty([]string{e.path(token)})
	if _, err := e.c.Sync(t.Context(), SyncDirty); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if f := e.sourceFile(t, e.srcID, stored[0]); f.State != "gone" {
		t.Errorf("file state = %q, want gone", f.State)
	}
	assertNoRawToken(t, token, logs.String(), e.storedPaths(t), itemKeys(e.items(t)))
}

// assertNoRawToken fails when the raw token is in the log or in any stored path.
//
// @created-by T001
func assertNoRawToken(t *testing.T, token, log string, lists ...[]string) {
	t.Helper()
	if strings.Contains(log, token) {
		t.Errorf("log holds the raw token:\n%s", log)
	}
	for _, l := range lists {
		for _, p := range l {
			if strings.Contains(p, token) {
				t.Errorf("stored path %q holds the raw token", p)
			}
		}
	}
}
