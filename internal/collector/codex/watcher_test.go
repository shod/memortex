package codex

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T022
// @spec FR-005, FR-006

const (
	// cwPollTimeout is the real-time limit for events from the operating system.
	cwPollTimeout = 10 * time.Second
	// cwQuiet is the quiet time of the watcher (watcherQuiet in claudecode).
	cwQuiet = 5 * time.Second
	// cwSyncLimit is the limit from a write to its sync (SC-001).
	cwSyncLimit = 10 * time.Second

	cwNewDateDir = "2026/11/28"
)

// cwClock is the clock of a test Watcher. step moves the time and runs the
// watcher check. No test waits for a real second of quiet time.
type cwClock struct {
	mu    sync.Mutex
	t     time.Time
	ticks chan time.Time
}

func newCWClock() *cwClock {
	return &cwClock{t: fixtureStart, ticks: make(chan time.Time)}
}

func (f *cwClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

// step moves the clock by d and runs the check. The ticks channel has no
// buffer: the second send returns only when the first check has finished.
func (f *cwClock) step(t *testing.T, d time.Duration) {
	t.Helper()
	f.mu.Lock()
	f.t = f.t.Add(d)
	now := f.t
	f.mu.Unlock()
	for range 2 {
		select {
		case f.ticks <- now:
		case <-time.After(cwPollTimeout):
			t.Fatal("the watcher does not read the check ticks")
		}
	}
}

// cwEnv is a running watcher over a Codex collector. Its trigger runs a dirty
// sync, as the scheduler does, and keeps the results.
type cwEnv struct {
	*e2eEnv
	archived string // the flat archived_sessions root
	clock    *cwClock
	events   chan string
	done     chan struct{}
	runErr   error

	mu       sync.Mutex
	watched  map[string]bool // folders added to the watch
	syncs    []claudecode.SyncResult
	syncedAt []time.Time // clock time of each triggered sync
}

// newCWEnv makes a home with the two Codex roots, a collector over both and
// the fixture thresholds. The watcher is not started yet.
func newCWEnv(t *testing.T) *cwEnv {
	t.Helper()
	e := newE2EEnv(t, "sessions")
	archived := filepath.Join(e.home, "archived_sessions")
	for _, dir := range []string{e.root, archived} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	b, err := json.Marshal(map[string][]string{"roots": {e.root, archived}})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"CODEX_HOME": e.home, "USERPROFILE": e.home, "HOME": e.home}
	c, err := New(claudecode.Options{
		SourceID: e.srcID,
		Store:    e.st,
		Now:      func() time.Time { return fixtureStart },
		Getenv:   func(k string) string { return env[k] },
	}, string(b))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	e.c = c
	e.lowThresholds()
	return &cwEnv{
		e2eEnv:   e,
		archived: archived,
		clock:    newCWClock(),
		events:   make(chan string, 256),
		watched:  map[string]bool{},
		done:     make(chan struct{}),
	}
}

// start runs the watcher over the roots of the collector and waits until the
// roots and the folders below them are watched.
func (we *cwEnv) start(t *testing.T, wantWatched ...string) {
	t.Helper()
	trigger := func() {
		res, err := we.c.Sync(context.Background(), claudecode.SyncDirty)
		if err != nil {
			t.Errorf("dirty sync: %v", err)
			return
		}
		we.mu.Lock()
		we.syncs = append(we.syncs, res)
		we.syncedAt = append(we.syncedAt, we.clock.now())
		we.mu.Unlock()
	}
	w, err := claudecode.NewWatcher(we.c, we.c.Roots(), trigger,
		claudecode.WithWatcherClock(we.clock.now, we.clock.ticks),
		claudecode.WithEventHook(func(p string) {
			select {
			case we.events <- p:
			default:
			}
		}),
		claudecode.WithWatchHook(func(d string) {
			we.mu.Lock()
			we.watched[filepath.Clean(d)] = true
			we.mu.Unlock()
		}),
	)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		defer close(we.done)
		we.runErr = w.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-we.done:
		case <-time.After(cwPollTimeout):
		}
	})
	we.waitWatched(t, we.root)
	we.waitWatched(t, we.archived)
	for _, dir := range wantWatched {
		we.waitWatched(t, dir)
	}
}

// waitWatched blocks until dir was added to the watch.
func (we *cwEnv) waitWatched(t *testing.T, dir string) {
	t.Helper()
	deadline := time.After(cwPollTimeout)
	for {
		we.mu.Lock()
		ok := we.watched[filepath.Clean(dir)]
		we.mu.Unlock()
		if ok {
			return
		}
		select {
		case <-we.done:
			t.Fatalf("Run returned early: %v", we.runErr)
		case <-deadline:
			t.Fatalf("folder %s was not watched within %s", dir, cwPollTimeout)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// waitEvent blocks until the watcher marked path dirty.
func (we *cwEnv) waitEvent(t *testing.T, path string) {
	t.Helper()
	deadline := time.After(cwPollTimeout)
	for {
		select {
		case p := <-we.events:
			if filepath.Clean(p) == filepath.Clean(path) {
				return
			}
		case <-deadline:
			t.Fatalf("the watcher did not mark %s dirty within %s", path, cwPollTimeout)
		}
	}
}

// settle drains events until none arrives for a short real time, because one
// write can give more than one event on some systems.
func (we *cwEnv) settle() {
	for {
		select {
		case <-we.events:
		case <-time.After(200 * time.Millisecond):
			return
		}
	}
}

// syncCount returns the number of dirty syncs the trigger ran.
func (we *cwEnv) syncCount() int {
	we.mu.Lock()
	defer we.mu.Unlock()
	return len(we.syncs)
}

// wantSyncs checks the number of dirty syncs.
func (we *cwEnv) wantSyncs(t *testing.T, want int, when string) {
	t.Helper()
	if got := we.syncCount(); got != want {
		t.Fatalf("%s: dirty syncs = %d, want %d", when, got, want)
	}
}

// lastSync returns the result and the clock time of the last dirty sync.
func (we *cwEnv) lastSync(t *testing.T) (claudecode.SyncResult, time.Time) {
	t.Helper()
	we.mu.Lock()
	defer we.mu.Unlock()
	if len(we.syncs) == 0 {
		t.Fatal("no dirty sync ran")
	}
	n := len(we.syncs) - 1
	return we.syncs[n], we.syncedAt[n]
}

// flatPath returns the path of a rollout file directly in the archived root.
func (we *cwEnv) flatPath(id string) string {
	return filepath.Join(we.archived, "rollout-2026-11-27T09-00-00-"+id+".jsonl")
}

// putFlat writes a rollout file directly in the archived root.
func (we *cwEnv) putFlat(t *testing.T, id string, data []byte) {
	t.Helper()
	if err := os.WriteFile(we.flatPath(id), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// wantSyncWithinSLA moves the clock by the quiet time, checks that exactly one
// dirty sync ran and that it came less than cwSyncLimit after wroteAt (SC-001).
func (we *cwEnv) wantSyncWithinSLA(t *testing.T, wroteAt time.Time) claudecode.SyncResult {
	t.Helper()
	we.clock.step(t, cwQuiet-time.Second)
	we.wantSyncs(t, 0, "before the quiet time ended")
	we.clock.step(t, time.Second)
	we.wantSyncs(t, 1, "after the quiet time")
	res, at := we.lastSync(t)
	if d := at.Sub(wroteAt); d >= cwSyncLimit {
		t.Errorf("sync came %s after the write, want less than %s", d, cwSyncLimit)
	}
	return res
}

// A line written to a session file that exists is marked dirty and synced
// within the quiet time (FR-005, SC-001).
func TestCodexWatcherLineInExistingFileIsSynced(t *testing.T) {
	part, full, id := resumeParts(t)
	we := newCWEnv(t)
	we.put(incrDateDir, id, part)
	we.syncRes()
	before := we.segments(we.item(id))
	if len(before) == 0 {
		t.Fatal("the first sync made no segments")
	}
	we.start(t, filepath.Dir(we.pathOf(incrDateDir, id)))

	wroteAt := we.clock.now()
	appendBytes(t, we.pathOf(incrDateDir, id), full[len(part):])
	we.waitEvent(t, we.pathOf(incrDateDir, id))
	we.settle()

	res := we.wantSyncWithinSLA(t, wroteAt)
	if res.LinesTotal == 0 {
		t.Error("the dirty sync did not read the appended lines")
	}
	if after := we.segments(we.item(id)); len(after) <= len(before) {
		t.Errorf("segments = %d after the dirty sync, want more than %d", len(after), len(before))
	}
	we.clock.step(t, 30*time.Second)
	we.wantSyncs(t, 1, "30 s later without a write")
}

// A file in a day folder that is created after Run started gets watched and
// synced within the quiet time (FR-005, SC-001).
func TestCodexWatcherNewDayFolderIsSynced(t *testing.T) {
	we := newCWEnv(t)
	we.putFixture(incrDateDir, uuid(1), "codex_dialog.jsonl")
	we.syncRes()
	we.start(t, filepath.Join(we.root, "2026", "11", "27"))

	wroteAt := we.clock.now()
	id := uuid(2)
	we.putFixture(cwNewDateDir, id, "codex_desktop_chat.jsonl")
	path := we.pathOf(cwNewDateDir, id)
	we.waitWatched(t, filepath.Dir(path))
	we.waitEvent(t, path)
	we.settle()

	res := we.wantSyncWithinSLA(t, wroteAt)
	if res.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1 for the file of the new day folder", res.ItemsNew)
	}
}

// A whole new year/month/day tree that appears at once is watched too, and a
// later write in it is synced (FR-005).
func TestCodexWatcherNewMonthTreeIsWatched(t *testing.T) {
	we := newCWEnv(t)
	we.start(t)

	dayDir := "2026/12/01"
	if err := os.MkdirAll(filepath.Join(we.root, filepath.FromSlash(dayDir)), 0o750); err != nil {
		t.Fatal(err)
	}
	we.waitWatched(t, filepath.Join(we.root, filepath.FromSlash(dayDir)))

	wroteAt := we.clock.now()
	id := uuid(3)
	we.putFixture(dayDir, id, "codex_dialog.jsonl")
	we.waitEvent(t, we.pathOf(dayDir, id))
	we.settle()

	res := we.wantSyncWithinSLA(t, wroteAt)
	if res.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1", res.ItemsNew)
	}
}

// A full scan finds a file that changed while no watcher ran, and a file that
// no watcher saw being created (FR-005, FR-006).
func TestCodexFullScanFindsChangesWithoutWatcher(t *testing.T) {
	part, full, id := resumeParts(t)
	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, part)
	e.syncRes()
	before := e.segments(e.item(id))

	// No watcher exists in this test: the next two changes are silent.
	appendBytes(t, e.pathOf(incrDateDir, id), full[len(part):])
	e.putFixture(cwNewDateDir, uuid(4), "codex_dialog.jsonl")

	res := e.syncRes()
	if res.LinesTotal == 0 {
		t.Error("the full scan did not read the appended lines")
	}
	if res.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1 for the file of the new day folder", res.ItemsNew)
	}
	if after := e.segments(e.item(id)); len(after) <= len(before) {
		t.Errorf("segments = %d after the full scan, want more than %d", len(after), len(before))
	}
}

// The archived_sessions root is flat: a rollout file written directly in the
// root folder (depth 0) is marked dirty and synced (FR-005, Phase 2 review W1).
func TestCodexWatcherFlatArchivedNewFileIsSynced(t *testing.T) {
	we := newCWEnv(t)
	we.start(t)

	wroteAt := we.clock.now()
	id := uuid(5)
	we.putFlat(t, id, readFixture(t, "codex_dialog.jsonl"))
	we.waitEvent(t, we.flatPath(id))
	we.settle()

	res := we.wantSyncWithinSLA(t, wroteAt)
	if res.ItemsNew != 1 {
		t.Errorf("ItemsNew = %d, want 1 for the file in the archived root", res.ItemsNew)
	}
}

// A line appended to a rollout file that sits directly in the flat archived
// root is marked dirty and synced (FR-005, Phase 2 review W1).
func TestCodexWatcherFlatArchivedChangedFileIsSynced(t *testing.T) {
	part, full, id := resumeParts(t)
	we := newCWEnv(t)
	we.putFlat(t, id, part)
	we.syncRes()
	before := we.segments(we.item(id))
	if len(before) == 0 {
		t.Fatal("the first sync made no segments")
	}
	we.start(t)

	wroteAt := we.clock.now()
	appendBytes(t, we.flatPath(id), full[len(part):])
	we.waitEvent(t, we.flatPath(id))
	we.settle()

	res := we.wantSyncWithinSLA(t, wroteAt)
	if res.LinesTotal == 0 {
		t.Error("the dirty sync did not read the appended lines")
	}
	if after := we.segments(we.item(id)); len(after) <= len(before) {
		t.Errorf("segments = %d after the dirty sync, want more than %d", len(after), len(before))
	}
}

// runMissingRootWatcher runs a watcher over a codex collector whose roots do not
// exist. It returns the watch_failed warnings in the store and the log text after
// the watcher has tried the roots (a clock step is read only after Run added them).
func runMissingRootWatcher(t *testing.T, rawConfig string) (warnings []store.SourceWarning, logs string) {
	t.Helper()
	return runMissingRootWatcherWith(t, rawConfig, false)
}

// runMissingRootWatcherWith is runMissingRootWatcher; with oldWarning set, the
// store holds a watch_failed warning of an earlier run before the watcher starts.
func runMissingRootWatcherWith(t *testing.T, rawConfig string, oldWarning bool) (warnings []store.SourceWarning, logs string) {
	t.Helper()
	home, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	ctx := t.Context()
	st, err := store.Open(ctx, filepath.Join(home, "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "codex", Name: "codex", Enabled: true})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	if oldWarning {
		if err := st.RaiseWarning(ctx, store.SourceWarning{
			SourceID: srcID,
			Kind:     "watch_failed",
			Message:  "cannot watch an old root",
			RaisedAt: time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC),
		}); err != nil {
			t.Fatalf("raise old warning: %v", err)
		}
	}
	var buf bytes.Buffer
	env := map[string]string{"CODEX_HOME": home, "USERPROFILE": home, "HOME": home}
	c, err := New(claudecode.Options{
		SourceID: srcID,
		Store:    st,
		Logger:   slog.New(slog.NewTextHandler(&buf, nil)),
		Getenv:   func(k string) string { return env[k] },
	}, rawConfig)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	clock := newCWClock()
	w, err := claudecode.NewWatcher(c, c.Roots(), func() {}, claudecode.WithWatcherClock(clock.now, clock.ticks))
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = w.Run(runCtx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(cwPollTimeout):
		}
	})
	clock.step(t, time.Second)
	clock.step(t, 2*time.Minute) // the idle tick retries the roots; no second warning

	all, err := st.ListWarnings(ctx)
	if err != nil {
		t.Fatalf("ListWarnings: %v", err)
	}
	for _, w := range all {
		if w.Kind == "watch_failed" {
			warnings = append(warnings, w)
		}
	}
	return warnings, buf.String()
}

// Default roots that do not exist raise no watch_failed warning and no log
// warning when the watcher starts (FR-004).
func TestCodexWatcherMissingDefaultRootsNoWarning(t *testing.T) {
	warnings, logs := runMissingRootWatcher(t, DefaultConfigJSON)
	if len(warnings) != 0 {
		t.Errorf("watch_failed warnings = %v, want none for missing default roots", warnings)
	}
	if strings.Contains(logs, "cannot be watched") {
		t.Errorf("log has a root warning for missing default roots: %s", logs)
	}
}

// A watch_failed warning of an earlier run is cleared when the only roots that
// are not watched are quiet missing default roots: they never raised the warning,
// so they must not keep it alive (FR-004, review of phase 4).
func TestCodexWatcherQuietRootsClearOldWarning(t *testing.T) {
	warnings, _ := runMissingRootWatcherWith(t, DefaultConfigJSON, true)
	if len(warnings) != 0 {
		t.Errorf("watch_failed warnings = %v, want the old warning cleared", warnings)
	}
}

// A root that the user wrote by hand and that does not exist raises exactly one
// watch_failed warning, also after a retry (FR-004).
func TestCodexWatcherMissingConfiguredRootWarnsOnce(t *testing.T) {
	raw, err := json.Marshal(map[string][]string{"roots": {filepath.Join(os.TempDir(), "kb-no-such-codex-root")}})
	if err != nil {
		t.Fatal(err)
	}
	warnings, _ := runMissingRootWatcher(t, string(raw))
	if len(warnings) != 1 {
		t.Errorf("watch_failed warnings = %d, want 1 for a missing configured root", len(warnings))
	}
}
