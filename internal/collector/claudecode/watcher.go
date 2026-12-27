package claudecode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/shod/memortex/internal/store"
)

// Watcher timing (research R1, R2). Tests move a fake clock by these steps.
const (
	// watcherQuiet is how long a path must have no events before the watcher
	// asks for a sync.
	watcherQuiet = 5 * time.Second
	// watcherIdleEvery is the period of the extra sync request while the
	// collector has open segments, so idle segments get closed (FR-015).
	watcherIdleEvery = 60 * time.Second
)

// warnWatchFailed is the kind of the warning raised for a root that cannot be watched.
const warnWatchFailed = "watch_failed"

// watcherCheckEvery is the period of the real check ticker (research R1).
const watcherCheckEvery = time.Second

// WatcherOption changes the behavior of a Watcher. The options exist for tests.
//
// @created-by T025
type WatcherOption func(*Watcher)

// WithWatcherClock replaces the real clock and the 1 s check ticker.
// now gives the current time. Every value received from ticks runs one check:
// the quiet-path check and the idle check. The idle period starts at the
// NewWatcher time, read from now.
//
// @created-by T025
func WithWatcherClock(now func() time.Time, ticks <-chan time.Time) WatcherOption {
	return func(w *Watcher) { w.now, w.ticks = now, ticks }
}

// WithEventHook sets a function that Run calls after it recorded an event of a
// session file (<root>/<project folder>/*.jsonl). It is not called for files in
// deeper folders.
//
// @created-by T025
func WithEventHook(fn func(path string)) WatcherOption {
	return func(w *Watcher) { w.onEvent = fn }
}

// WithWatchHook sets a function that Run calls after a folder was added to the
// fsnotify watch.
//
// @created-by T025
func WithWatchHook(fn func(dir string)) WatcherOption {
	return func(w *Watcher) { w.onWatch = fn }
}

// Watcher watches the roots and the project folders under them with fsnotify,
// marks changed session files dirty in the Collector and calls trigger when a
// path was quiet for watcherQuiet. While the Collector has open segments it
// also calls trigger every watcherIdleEvery.
//
// @created-by T025
// @spec FR-003, FR-015
type Watcher struct {
	c       *Collector
	roots   []string
	trigger func()

	now     func() time.Time
	ticks   <-chan time.Time
	onEvent func(path string)
	onWatch func(dir string)

	fs          *fsnotify.Watcher
	lastSeen    map[string]time.Time // last event time per session file, not yet triggered
	lastIdle    time.Time            // start of the current idle period
	lastTrigger time.Time            // time of the last trigger call
	unwatched   map[string]bool      // roots that could not be watched yet; true when the root raised watch_failed, false for a quiet missing default root
}

// NewWatcher makes a Watcher. It does not touch the file system: Run adds the
// watches, and a root that cannot be watched raises the watch_failed warning.
//
// @created-by T025
// @spec FR-003
func NewWatcher(c *Collector, roots []string, trigger func(), opts ...WatcherOption) (*Watcher, error) {
	w := &Watcher{c: c, roots: roots, trigger: trigger, now: time.Now}
	for _, opt := range opts {
		opt(w)
	}
	w.lastSeen = map[string]time.Time{}
	w.unwatched = map[string]bool{}
	w.lastIdle = w.now()
	return w, nil
}

// Run watches until ctx is cancelled, then closes the fsnotify watcher and
// returns. A root that cannot be watched raises the watch_failed warning; the
// other roots still run, and the root is tried again every watcherIdleEvery.
// When every root is watched, the warning is deleted.
//
// @created-by T025
// @modified-by T030
// @spec FR-003, FR-015
func (w *Watcher) Run(ctx context.Context) error {
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("claudecode: create watcher: %w", err)
	}
	w.fs = fs
	defer func() { _ = fs.Close() }()

	for _, root := range w.roots {
		w.addRoot(ctx, root)
	}
	if !w.anyWarnedRoot() {
		w.clearWatchWarning(ctx) // a warning of an earlier run is gone
	}

	ticks := w.ticks
	if ticks == nil {
		ticker := time.NewTicker(watcherCheckEvery)
		defer ticker.Stop()
		ticks = ticker.C
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-fs.Events:
			if !ok {
				return nil
			}
			w.handle(ev)
		case err, ok := <-fs.Errors:
			if !ok {
				return nil
			}
			w.c.opts.Logger.Warn(w.c.logName()+" watcher error", "error", err)
		case <-ticks:
			w.check(ctx)
		}
	}
}

// addRoot watches the root and the folders below it down to the dialect depth. A failure on the
// root raises the watch_failed warning once and keeps the root for a retry.
//
// @created-by T030
// @spec FR-003
func (w *Watcher) addRoot(ctx context.Context, root string) {
	if err := w.watchDir(root); err != nil {
		quiet := w.c.opts.QuietMissingRoots && errors.Is(err, os.ErrNotExist)
		warned, known := w.unwatched[root]
		if known && (warned || quiet) {
			return // nothing new to report; the next idle tick tries again
		}
		if quiet {
			w.unwatched[root] = false // a default root that does not exist is normal (FR-004)
			return
		}
		w.unwatched[root] = true
		w.c.opts.Logger.Warn(w.c.logName()+" root cannot be watched", "root", root, "error", err)
		werr := w.c.opts.Store.RaiseWarning(ctx, store.SourceWarning{
			SourceID: w.c.opts.SourceID,
			Kind:     warnWatchFailed,
			Message:  fmt.Sprintf("cannot watch %s: %v", root, err),
			RaisedAt: w.c.opts.Now(),
		})
		if werr != nil {
			w.c.opts.Logger.Warn("raise watch_failed warning", "error", werr)
		}
		return
	}
	delete(w.unwatched, root)
	w.watchBelow(root, 0, false)
}

// watchBelow watches the sub-folders of dir down to the dialect depth. depth is
// the depth of dir below its root. With record set, a session file that is
// already in a folder is marked dirty, because the file can be written before
// the watch of its new folder exists.
//
// @created-by T006
// @spec FR-005
func (w *Watcher) watchBelow(dir string, depth int, record bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if depth == 0 { // the root keeps its old text and key
			w.c.opts.Logger.Warn(w.c.logName()+" root cannot be listed", "root", dir, "error", err)
			return
		}
		w.c.opts.Logger.Warn(w.c.logName()+" folder cannot be listed", "dir", dir, "error", err)
		return
	}
	for _, e := range entries {
		child := filepath.Join(dir, e.Name())
		switch {
		case e.IsDir():
			if depth+1 <= w.c.dialect().MaxDepth() {
				w.addProject(child)
				w.watchBelow(child, depth+1, record)
			}
		case record && e.Type().IsRegular():
			w.record(child)
		}
	}
}

// depthBelowRoot returns the folder depth of path below the watched root that
// holds it (the root itself is 0), or -1 when no root holds path.
//
// @created-by T006
func (w *Watcher) depthBelowRoot(path string) int {
	for _, r := range w.roots {
		rel, err := filepath.Rel(r, path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if rel == "." {
			return 0
		}
		return strings.Count(rel, string(filepath.Separator)) + 1
	}
	return -1
}

// retryRoots tries again the roots that could not be watched. When all roots
// are watched, the watch_failed warning is deleted.
//
// @created-by T030
// @spec FR-003
func (w *Watcher) retryRoots(ctx context.Context) {
	if len(w.unwatched) == 0 {
		return
	}
	warned := w.anyWarnedRoot()
	for _, root := range w.roots {
		if _, ok := w.unwatched[root]; ok {
			w.addRoot(ctx, root)
		}
	}
	if warned && !w.anyWarnedRoot() {
		w.clearWatchWarning(ctx)
	}
}

// anyWarnedRoot reports whether a root that raised watch_failed is still not
// watched. A quiet missing default root does not count: it never raised the
// warning, so it must not keep the warning alive.
//
// @created-by T024
// @spec FR-003, FR-004
func (w *Watcher) anyWarnedRoot() bool {
	for _, warned := range w.unwatched {
		if warned {
			return true
		}
	}
	return false
}

// clearWatchWarning deletes the watch_failed warning of the source.
//
// @created-by T030
func (w *Watcher) clearWatchWarning(ctx context.Context) {
	if err := w.c.opts.Store.ClearWarning(ctx, w.c.opts.SourceID, warnWatchFailed); err != nil {
		w.c.opts.Logger.Warn("clear watch_failed warning", "error", err)
	}
}

// watchDir adds one folder to the fsnotify watch and calls the watch hook.
//
// @created-by T030
func (w *Watcher) watchDir(dir string) error {
	if err := w.fs.Add(dir); err != nil {
		return fmt.Errorf("watch %s: %w", dir, err)
	}
	if w.onWatch != nil {
		w.onWatch(dir)
	}
	return nil
}

// addProject watches a project folder. Files written before the watch started
// are left to the next full sync.
//
// @created-by T030
func (w *Watcher) addProject(dir string) {
	if err := w.watchDir(dir); err != nil {
		w.c.opts.Logger.Warn(w.c.logName()+" project folder cannot be watched", "dir", dir, "error", err)
	}
}

// handle reacts to one fsnotify event: a new folder within the dialect depth
// gets a watch, a changed session file is marked dirty.
//
// @created-by T030
// @modified-by T006
// @spec FR-003
func (w *Watcher) handle(ev fsnotify.Event) {
	if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Write) {
		return
	}
	if ev.Has(fsnotify.Create) {
		if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
			// A new folder gets a watch while it is within the dialect depth.
			// Its sub-folders can exist already: watch them too (FR-005).
			if d := w.depthBelowRoot(ev.Name); d > 0 && d <= w.c.dialect().MaxDepth() {
				w.addProject(ev.Name)
				w.watchBelow(ev.Name, d, true)
			}
			return
		}
	}
	// A file directly in a root is not skipped here: the dialect decides in
	// record (Claude Code rejects it, a flat root such as Codex archived
	// sessions accepts it).
	w.record(ev.Name)
}

// record marks a session file dirty and remembers the time of the event.
//
// @created-by T030
func (w *Watcher) record(path string) {
	if !w.c.isSessionPath(path, w.roots) {
		return
	}
	w.c.MarkDirty(path)
	w.lastSeen[path] = w.now()
	if w.onEvent != nil {
		w.onEvent(path)
	}
}

// check runs on every tick: it asks for a sync when a file was quiet for
// watcherQuiet, while segments are open once per watcherIdleEvery, and while
// dirty paths are left after a trigger once per watcherQuiet (SC-001). Every
// watcherIdleEvery it also tries again the roots that could not be watched.
//
// @created-by T030
// @spec FR-003, FR-015
func (w *Watcher) check(ctx context.Context) {
	now := w.now()
	fire := false
	for p, t := range w.lastSeen {
		if now.Sub(t) >= watcherQuiet {
			delete(w.lastSeen, p)
			fire = true
		}
	}
	if now.Sub(w.lastIdle) >= watcherIdleEvery {
		w.lastIdle = now
		w.retryRoots(ctx)
		has, err := w.c.HasOpenSegments(ctx)
		if err != nil {
			w.c.opts.Logger.Warn(w.c.logName()+" watcher idle check failed", "error", err)
		} else if has {
			fire = true
		}
	}
	// A trigger can be merged into a running sync or dropped by the scheduler,
	// and a failed file is marked again. Ask again, at most once per quiet time.
	if !fire && now.Sub(w.lastTrigger) >= watcherQuiet && w.dirtyLeft() {
		fire = true
	}
	if fire {
		w.lastTrigger = now
		w.trigger()
	}
}

// dirtyLeft tells whether the Collector has a dirty path that no later event
// keeps in its own quiet time: a path a sync has not taken yet.
//
// @created-by T030
// @spec FR-003
func (w *Watcher) dirtyLeft() bool {
	for _, p := range w.c.dirtyPaths() {
		if _, waiting := w.lastSeen[p]; !waiting {
			return true
		}
	}
	return false
}
