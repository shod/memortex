package markdown

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fsnotify/fsnotify"
)

// defaultDebounce is the quiet time per path before onDirty is called
// (research R8).
const defaultDebounce = 2 * time.Second

// watchBufferBytes is the size of the buffer of one watched folder. On Windows fsnotify
// allocates one buffer per folder (64 KB by default, so 2,000 folders take about 128 MB);
// the option has no effect on other systems. A small buffer can overflow on a burst of
// events (for example a git pull). An overflow asks the daemon for a full check
// (ErrEventOverflow), which is cheap: about 0.6 s for 10,000 unchanged files. The request can
// be merged into a run that is already active, so the timer full check (every 2 minutes) is
// the fallback.
//
// @created-by T048
const watchBufferBytes = 4096

// ErrEventOverflow tells that the operating system dropped file events. The
// watcher passes it to the error handler; the caller raises watch_failed and
// falls back to a full sync. It is the fsnotify error under another name.
//
// @created-by T025
var ErrEventOverflow = fsnotify.ErrEventOverflow

// ErrWatchFolder tells that one folder below the root could not be added to the watch. The
// watcher passes it (wrapped) to the error handler; the root itself is not covered by it, Run
// returns that error. Events of such a folder are lost until the next full check.
//
// @created-by phase-8-review
var ErrWatchFolder = errors.New("markdown: folder not watched")

// Watcher watches a markdown root and reports changed paths.
//
// It watches the root and each folder that the rules do not skip, adds a new
// folder when it is created, and calls onDirty with absolute paths after the
// debounce time of a path has passed. A watcher error goes to the error
// handler (WithErrorHandler); it never stops Run by itself.
//
// @created-by T025
type Watcher struct {
	root     string
	rules    Rules
	onDirty  func(paths []string)
	debounce time.Duration
	onError  func(error)
	// onStarted is called once, after the first walk added a watch for every folder.
	onStarted func()
	// failedAdds counts the folders that the running walk could not watch. Only the Run
	// goroutine reads and writes it.
	failedAdds int
	// injected carries errors that tests push into the error path, because
	// fsnotify cannot raise ErrEventOverflow on demand.
	injected chan error
}

// WatcherOption changes a Watcher at construction.
//
// @created-by T025
type WatcherOption func(*Watcher)

// WithDebounce sets the quiet time per path. The default is two seconds.
//
// @created-by T025
func WithDebounce(d time.Duration) WatcherOption {
	return func(w *Watcher) { w.debounce = d }
}

// WithErrorHandler sets the callback for watcher errors, such as
// ErrEventOverflow. The caller uses it to raise watch_failed.
//
// @created-by T025
func WithErrorHandler(fn func(error)) WatcherOption {
	return func(w *Watcher) { w.onError = fn }
}

// WithStartedHandler sets the callback that Run calls once, after the first walk of the root
// added a watch for every folder (none failed). The caller clears watch_failed there.
//
// @created-by phase-8-review
func WithStartedHandler(fn func()) WatcherOption {
	return func(w *Watcher) { w.onStarted = fn }
}

// NewWatcher builds a Watcher for root. It does not watch until Run.
//
// @created-by T025
func NewWatcher(root string, rules Rules, onDirty func(paths []string), opts ...WatcherOption) (*Watcher, error) {
	// A source that holds the root or lies around it is not nested: drop it,
	// as Walk does.
	rules.OtherSources = nestedRoots(root, rules.OtherSources)

	w := &Watcher{
		root:     root,
		rules:    rules,
		onDirty:  onDirty,
		debounce: defaultDebounce,
		injected: make(chan error, 1),
	}
	for _, opt := range opts {
		opt(w)
	}

	return w, nil
}

// Run watches until ctx ends, then closes the fsnotify watcher and returns.
// It returns an error only when the watcher cannot start.
//
// @created-by T025
// @modified-by T030
// @spec FR-006
func (w *Watcher) Run(ctx context.Context) error {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("markdown: create watcher: %w", err)
	}

	defer func() { _ = fsw.Close() }()

	w.failedAdds = 0

	if err := w.addTree(fsw, w.root, nil); err != nil {
		return err
	}

	if w.failedAdds == 0 && w.onStarted != nil {
		w.onStarted()
	}

	pending := make(map[string]time.Time)
	timer := time.NewTimer(time.Hour)
	timer.Stop()

	defer timer.Stop()

	// arm points the timer at the earliest due time of the pending paths.
	arm := func() {
		timer.Stop()

		select {
		case <-timer.C:
		default:
		}

		var first time.Time

		for _, due := range pending {
			if first.IsZero() || due.Before(first) {
				first = due
			}
		}

		if !first.IsZero() {
			timer.Reset(max(time.Until(first), 0))
		}
	}

	mark := func(p string) {
		pending[p] = time.Now().Add(w.debounce)
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-fsw.Events:
			if !ok {
				return nil
			}

			w.handle(fsw, ev, mark)
			arm()
		case err, ok := <-fsw.Errors:
			if !ok {
				return nil
			}

			w.report(err)
		case err := <-w.injected:
			w.report(err)
		case <-timer.C:
			w.flush(pending)
			arm()
		}
	}
}

// report passes an error to the error handler, if there is one.
//
// @created-by T030
func (w *Watcher) report(err error) {
	if w.onError != nil {
		w.onError(err)
	}
}

// flush calls onDirty with the paths whose debounce time has passed, sorted,
// and removes them from pending.
//
// @created-by T030
func (w *Watcher) flush(pending map[string]time.Time) {
	now := time.Now()

	var due []string

	for p, t := range pending {
		if !t.After(now) {
			due = append(due, p)
			delete(pending, p)
		}
	}

	if len(due) == 0 {
		return
	}

	slices.Sort(due)
	w.onDirty(due)
}

// handle reacts to one fsnotify event. A new folder gets a watch and its
// files are marked dirty. Write, Create, Remove and Rename of a wanted file
// mark it dirty; the collector treats a missing dirty path as gone. Remove and
// Rename of any other allowed path mark it too, as it may be a folder.
//
// @created-by T030
// @modified-by phase-4-review
// @spec FR-006
func (w *Watcher) handle(fsw *fsnotify.Watcher, ev fsnotify.Event, mark func(string)) {
	if ev.Has(fsnotify.Create) {
		if info, err := os.Lstat(ev.Name); err == nil && info.IsDir() {
			if w.watchable(ev.Name) {
				// A folder that vanishes during the walk is left to the next full check.
				_ = w.addTree(fsw, ev.Name, mark)
			}

			return
		}
	}

	if ev.Has(fsnotify.Write|fsnotify.Create|fsnotify.Remove|fsnotify.Rename) && w.reportable(ev.Name) {
		mark(ev.Name)

		return
	}

	// A removed or renamed path that is not a wanted file may be a folder. Its
	// old files are gone too, so report the folder path: the collector treats a
	// missing dirty path as a folder prefix. fsnotify drops the watch of a
	// removed folder itself.
	if ev.Has(fsnotify.Remove|fsnotify.Rename) && w.reportableFolder(ev.Name) {
		mark(ev.Name)
	}
}

// reportableFolder reports whether a removed path may be a folder that the
// rules allow: inside the root, not the root itself, and watchable.
//
// @created-by phase-4-review
// @spec FR-015
func (w *Watcher) reportableFolder(p string) bool {
	// insideRoot(w.root, p) is true when p is the root or a folder above it.
	return insideRoot(p, w.root) && !insideRoot(w.root, p) && !wantedExtension(p) && w.watchable(p)
}

// addTree adds a watch for dir and for each folder below it that the rules
// do not skip. With a non-nil mark it also marks the wanted files it meets,
// because they may exist before the watch. Links and junctions are not
// followed.
//
// @created-by T030
// @modified-by T048
func (w *Watcher) addTree(fsw *fsnotify.Watcher, dir string, mark func(string)) error {
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}

			return nil
		}

		if p != w.root && isLink(p, d) {
			return skipEntry(d)
		}

		if d.IsDir() {
			if p != w.root && !w.watchable(p) {
				return filepath.SkipDir
			}

			if addErr := fsw.AddWith(p, fsnotify.WithBufferSize(watchBufferBytes)); addErr != nil {
				if p == w.root {
					return fmt.Errorf("markdown: watch %s: %w", p, addErr)
				}

				w.failedAdds++
				w.report(fmt.Errorf("%w: %s: %w", ErrWatchFolder, p, addErr))
			}

			return nil
		}

		if mark != nil && w.reportable(p) {
			mark(p)
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("markdown: watch tree %s: %w", dir, err)
	}

	return nil
}

// watchable reports whether the rules allow a folder below the root: it is
// not .git, a skip root, another source or an excluded folder, and neither
// is any folder above it.
//
// @created-by T030
func (w *Watcher) watchable(dir string) bool {
	for d := filepath.Clean(dir); !insideRoot(w.root, d); d = filepath.Dir(d) {
		rel, err := filepath.Rel(w.root, d)
		if err != nil || !insideRoot(d, w.root) {
			return false
		}

		if skipDir(d, filepath.Base(d), filepath.ToSlash(rel), w.rules) {
			return false
		}
	}

	return true
}

// reportable reports whether a changed path is a candidate file: it lies in
// a watchable folder, has a wanted extension and no exclude glob matches it.
//
// @created-by T030
func (w *Watcher) reportable(p string) bool {
	if !wantedExtension(p) || !insideRoot(p, w.root) {
		return false
	}

	rel, err := filepath.Rel(w.root, p)
	if err != nil || w.rules.Exclude.Match(filepath.ToSlash(rel), false) {
		return false
	}

	return w.watchable(filepath.Dir(p))
}

// injectError pushes err into the error path. Test seam only.
//
// @created-by T025
func (w *Watcher) injectError(err error) {
	select {
	case w.injected <- err:
	default:
	}
}
