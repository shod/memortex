package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// @created-by T025
// @spec FR-003, FR-015

// pollTimeout is the real-time limit for events from the operating system.
const pollTimeout = 10 * time.Second

// fakeWatchClock is the clock of a test Watcher. step moves the time and runs
// the watcher checks. No test waits for a real second.
type fakeWatchClock struct {
	mu    sync.Mutex
	t     time.Time
	ticks chan time.Time
}

func newFakeWatchClock() *fakeWatchClock {
	return &fakeWatchClock{t: fixtureStart(), ticks: make(chan time.Time)}
}

func (f *fakeWatchClock) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

// step moves the clock by d and runs the watcher check. The ticks channel has
// no buffer: the second send returns only when the first check has finished.
func (f *fakeWatchClock) step(t *testing.T, d time.Duration) {
	t.Helper()
	f.mu.Lock()
	f.t = f.t.Add(d)
	now := f.t
	f.mu.Unlock()
	for range 2 {
		select {
		case f.ticks <- now:
		case <-time.After(pollTimeout):
			t.Fatal("the watcher does not read the check ticks")
		}
	}
}

// watcherEnv is a running Watcher with a counting trigger.
type watcherEnv struct {
	*collectorEnv
	clock    *fakeWatchClock
	triggers atomic.Int32
	events   chan string
	watched  chan string
	done     chan struct{} // closed when Run returned
	runErr   error         // the Run result, valid after done is closed
	cancel   context.CancelFunc
}

func newWatcherEnv(t *testing.T, e *collectorEnv, roots []string) *watcherEnv {
	t.Helper()
	we := &watcherEnv{
		collectorEnv: e,
		clock:        newFakeWatchClock(),
		events:       make(chan string, 256),
		watched:      make(chan string, 256),
		done:         make(chan struct{}),
	}
	w, err := NewWatcher(e.c, roots, func() { we.triggers.Add(1) },
		WithWatcherClock(we.clock.now, we.clock.ticks),
		WithEventHook(func(p string) {
			select {
			case we.events <- p:
			default:
			}
		}),
		WithWatchHook(func(d string) {
			select {
			case we.watched <- d:
			default:
			}
		}),
	)
	if err != nil {
		t.Fatalf("NewWatcher: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	we.cancel = cancel
	go func() {
		defer close(we.done)
		we.runErr = w.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-we.done:
		case <-time.After(pollTimeout):
		}
	})
	return we
}

// waitWatched blocks until dir was added to the watch.
func (we *watcherEnv) waitWatched(t *testing.T, dir string) {
	t.Helper()
	deadline := time.After(pollTimeout)
	for {
		select {
		case d := <-we.watched:
			if filepath.Clean(d) == filepath.Clean(dir) {
				return
			}
		case <-we.done:
			t.Fatalf("Run returned early: %v", we.runErr)
		case <-deadline:
			t.Fatalf("folder %s was not watched within %s", dir, pollTimeout)
		}
	}
}

// waitEvent blocks until an event for path arrives.
func (we *watcherEnv) waitEvent(t *testing.T, path string) {
	t.Helper()
	deadline := time.After(pollTimeout)
	for {
		select {
		case p := <-we.events:
			if filepath.Clean(p) == filepath.Clean(path) {
				return
			}
		case <-deadline:
			t.Fatalf("no event for %s within %s", path, pollTimeout)
		}
	}
}

// settle drains events until none arrives for a short real time, because one
// write can give more than one event on some systems.
func (we *watcherEnv) settle() {
	for {
		select {
		case <-we.events:
		case <-time.After(200 * time.Millisecond):
			return
		}
	}
}

// writeAndWait appends a line to path and waits for its event.
func (we *watcherEnv) writeAndWait(t *testing.T, path string) {
	t.Helper()
	appendLine(t, path)
	we.waitEvent(t, path)
	we.settle()
}

func (we *watcherEnv) wantTriggers(t *testing.T, want int32, when string) {
	t.Helper()
	if got := we.triggers.Load(); got != want {
		t.Fatalf("%s: trigger calls = %d, want %d", when, got, want)
	}
}

func appendLine(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{}\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// startedWatcher makes a root with one project folder and a running Watcher
// that already watches both.
func startedWatcher(t *testing.T) (*watcherEnv, string) {
	t.Helper()
	e := newEnv(t, nil)
	dir := filepath.Join(e.root, demoFolder)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	we := newWatcherEnv(t, e, []string{e.root})
	we.waitWatched(t, e.root)
	we.waitWatched(t, dir)
	return we, dir
}

func TestWatcherTriggersAfterQuiet(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	we.writeAndWait(t, path)

	we.clock.step(t, 4*time.Second)
	we.wantTriggers(t, 0, "4 s after the write")
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 1, "5 s after the write")

	// The sync clears the dirty set. No new event means no new call.
	we.c.takeDirty([]string{we.root})
	we.clock.step(t, 30*time.Second)
	we.wantTriggers(t, 1, "30 s later without a write")
}

func TestWatcherMarksFileDirty(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	we.writeAndWait(t, path)

	got := we.c.takeDirty([]string{we.root})
	if len(got) != 1 || filepath.Clean(got[0]) != filepath.Clean(path) {
		t.Errorf("dirty paths = %v, want [%s]", got, path)
	}
}

func TestWatcherFastWritesGiveOneTrigger(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	for range 5 {
		appendLine(t, path)
	}
	we.waitEvent(t, path)
	we.settle()

	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "after five fast writes")
	we.c.takeDirty([]string{we.root}) // the sync takes the path
	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "the next check")
}

func TestWatcherNewWriteRestartsQuietTime(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	we.writeAndWait(t, path)
	we.clock.step(t, 3*time.Second)
	we.writeAndWait(t, path)

	we.clock.step(t, 3*time.Second) // 6 s after the first write, 3 s after the second
	we.wantTriggers(t, 0, "3 s after the second write")
	we.clock.step(t, 2*time.Second)
	we.wantTriggers(t, 1, "5 s after the second write")
}

func TestWatcherWatchesNewProjectFolder(t *testing.T) {
	we, _ := startedWatcher(t)
	newDir := filepath.Join(we.root, "C--Projects-newer")
	path := filepath.Join(newDir, "sess-n.jsonl")

	if err := os.MkdirAll(newDir, 0o750); err != nil {
		t.Fatal(err)
	}
	we.waitWatched(t, newDir)
	we.writeAndWait(t, path)

	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "5 s after a write in the new folder")
}

func TestWatcherIgnoresSubFolders(t *testing.T) {
	we, dir := startedWatcher(t)
	sub := filepath.Join(dir, "0b6f2c1e-1111-4222-8333-444455556666")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	appendLine(t, filepath.Join(sub, "sub-agent.jsonl"))
	// A session file written after the sub-folder file is the marker: when its
	// event arrives, the earlier sub-folder event had its chance to arrive.
	marker := filepath.Join(dir, "sess-m.jsonl")
	appendLine(t, marker)
	we.waitEvent(t, marker)
	we.settle()

	for _, p := range we.c.takeDirty([]string{we.root}) {
		if strings.Contains(p, "sub-agent") {
			t.Errorf("sub-folder file %s was marked dirty", p)
		}
	}
	for {
		select {
		case p := <-we.events:
			if strings.Contains(p, "sub-agent") {
				t.Errorf("event hook got the sub-folder file %s", p)
			}
		default:
			return
		}
	}
}

// A .jsonl file directly in a Claude Code root is not a session file: the
// dialect rejects it, so the watcher must not mark it dirty.
//
// @created-by T024
// @spec FR-026
func TestWatcherIgnoresFileDirectlyInRoot(t *testing.T) {
	we, dir := startedWatcher(t)
	stray := filepath.Join(we.root, "stray.jsonl")
	appendLine(t, stray)
	// A session file written after the stray file is the marker.
	marker := filepath.Join(dir, "sess-m.jsonl")
	appendLine(t, marker)
	we.waitEvent(t, marker)
	we.settle()

	for _, p := range we.c.takeDirty([]string{we.root}) {
		if strings.Contains(p, "stray") {
			t.Errorf("root-level file %s was marked dirty", p)
		}
	}
	for {
		select {
		case p := <-we.events:
			if strings.Contains(p, "stray") {
				t.Errorf("event hook got the root-level file %s", p)
			}
		default:
			return
		}
	}
}

func TestWatcherSubFolderWriteDoesNotTrigger(t *testing.T) {
	we, dir := startedWatcher(t)
	sub := filepath.Join(dir, "0b6f2c1e-1111-4222-8333-444455556666")
	appendLine(t, filepath.Join(sub, "sub-agent.jsonl"))
	appendLine(t, filepath.Join(dir, "notes.txt"))
	time.Sleep(300 * time.Millisecond) // real time for the operating system events

	we.clock.step(t, 2*watcherQuiet)
	we.wantTriggers(t, 0, "after writes outside session files")
}

func TestWatcherIdleTickWithOpenSegments(t *testing.T) {
	e := newEnv(t, nil)
	e.lowFilter()
	e.idleSession("sess-open")
	if has, err := e.c.HasOpenSegments(t.Context()); err != nil || !has {
		t.Fatalf("setup: HasOpenSegments = %v, %v", has, err)
	}
	we := newWatcherEnv(t, e, []string{e.root})
	we.waitWatched(t, e.root)

	we.clock.step(t, 59*time.Second)
	we.wantTriggers(t, 0, "59 s")
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 1, "60 s")
	we.clock.step(t, 59*time.Second)
	we.wantTriggers(t, 1, "119 s")
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 2, "120 s")
}

func TestWatcherNoIdleTickWithoutOpenSegments(t *testing.T) {
	e := newEnv(t, nil)
	we := newWatcherEnv(t, e, []string{e.root})
	we.waitWatched(t, e.root)

	for range 3 {
		we.clock.step(t, watcherIdleEvery)
	}
	we.wantTriggers(t, 0, "three idle periods without open segments")
}

func TestWatcherRunStopsOnCancel(t *testing.T) {
	we, dir := startedWatcher(t)

	we.cancel()
	select {
	case <-we.done:
		if we.runErr != nil {
			t.Errorf("Run returned %v after cancel, want nil", we.runErr)
		}
	case <-time.After(pollTimeout):
		t.Fatal("Run did not return after the context was cancelled")
	}

	// The fsnotify watcher is closed: a write gives no event.
	appendLine(t, filepath.Join(dir, "after.jsonl"))
	select {
	case p := <-we.events:
		t.Errorf("event for %s after Run returned", p)
	case <-time.After(300 * time.Millisecond):
	}
	// On Windows an open directory watch blocks the removal of the folder.
	if err := os.RemoveAll(dir); err != nil {
		t.Errorf("remove watched folder after Run returned: %v", err)
	}
}

func TestWatcherUnwatchableRootRaisesWarning(t *testing.T) {
	e := newEnv(t, nil)
	dir := filepath.Join(e.root, demoFolder)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "no-such-root")
	we := newWatcherEnv(t, e, []string{missing, e.root})

	deadline := time.Now().Add(pollTimeout)
	var found *store.SourceWarning
	for found == nil && time.Now().Before(deadline) {
		ws, err := e.store.ListWarnings(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for i := range ws {
			if ws[i].SourceID == e.srcID && ws[i].Kind == "watch_failed" {
				found = &ws[i]
			}
		}
		if found == nil {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if found == nil {
		t.Fatal("no watch_failed warning for the unwatchable root")
	}
	if !strings.Contains(found.Message, missing) {
		t.Errorf("warning message %q does not name the root %q", found.Message, missing)
	}

	// Run keeps working for the other root.
	we.waitWatched(t, e.root)
	we.waitWatched(t, dir)
	we.writeAndWait(t, filepath.Join(dir, "sess-a.jsonl"))
	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "write under the good root")
	select {
	case <-we.done:
		t.Fatalf("Run returned %v, want it to keep running", we.runErr)
	default:
	}
}

// A trigger that did not clear the dirty set (the scheduler merged it into a
// running sync, or dropped it) is repeated once per quiet period until the
// dirty set is empty (SC-001).
//
// @created-by T030
// @spec FR-003
func TestWatcherRetriggersWhileDirtyRemains(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	we.writeAndWait(t, path)
	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, 1, "5 s after the write")

	// No sync took the dirty path.
	we.clock.step(t, watcherQuiet-time.Second)
	we.wantTriggers(t, 1, "4 s after the trigger")
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 2, "5 s after the trigger, the path is still dirty")
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 2, "1 s after the second trigger")

	// A sync takes the path: no more triggers.
	we.c.takeDirty([]string{we.root})
	for range 3 {
		we.clock.step(t, watcherQuiet)
	}
	we.wantTriggers(t, 2, "after the dirty set is empty")
}

// A path that is still written waits for its own quiet time: the re-trigger
// does not cut the debounce short.
//
// @created-by T030
// @spec FR-003
func TestWatcherRetriggerWaitsForWrittenPath(t *testing.T) {
	we, dir := startedWatcher(t)
	path := filepath.Join(dir, "sess-a.jsonl")

	we.clock.step(t, time.Minute) // a long time after the start, no trigger yet
	we.writeAndWait(t, path)
	we.clock.step(t, time.Second)
	we.wantTriggers(t, 0, "1 s after the first write")
}

// hasWatchWarning tells whether the env source has the watch_failed warning.
func hasWatchWarning(t *testing.T, e *collectorEnv) bool {
	t.Helper()
	ws, err := e.store.ListWarnings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		if w.SourceID == e.srcID && w.Kind == warnWatchFailed {
			return true
		}
	}
	return false
}

// A root that is missing at start is tried again on the idle tick. Once it is
// watched, the watch_failed warning is deleted and its files trigger a sync.
//
// @created-by T030
// @spec FR-003
func TestWatcherRetriesMissingRoot(t *testing.T) {
	e := newEnv(t, nil)
	missing := filepath.Join(t.TempDir(), "later-root")
	we := newWatcherEnv(t, e, []string{missing})

	deadline := time.Now().Add(pollTimeout)
	for !hasWatchWarning(t, e) {
		if time.Now().After(deadline) {
			t.Fatal("no watch_failed warning for the missing root")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Not there yet at the first idle tick: the warning stays.
	we.clock.step(t, watcherIdleEvery)
	if !hasWatchWarning(t, e) {
		t.Fatal("warning deleted while the root is still missing")
	}

	dir := filepath.Join(missing, demoFolder)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	we.clock.step(t, watcherIdleEvery)
	we.waitWatched(t, missing)
	we.waitWatched(t, dir)
	if hasWatchWarning(t, e) {
		t.Error("watch_failed warning kept after the root is watched")
	}

	before := we.triggers.Load()
	we.writeAndWait(t, filepath.Join(dir, "sess-a.jsonl"))
	we.clock.step(t, watcherQuiet)
	we.wantTriggers(t, before+1, "5 s after a write under the late root")
}
