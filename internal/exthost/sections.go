package exthost

import (
	"context"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/pkg/redact"
)

// Timing of the section runner. It is the timing of the workflow runner: a quiet time after the
// last file event, and a poll that loads only when the fingerprint changed.
const (
	// sectionDebounce is the quiet time after the last file event before the runner loads.
	sectionDebounce = 2 * time.Second
	// sectionPollInterval is the time between two poll ticks.
	sectionPollInterval = 2 * time.Minute
	// sectionWatchBuffer is the size of the buffer of one watched folder on Windows.
	sectionWatchBuffer = 4096
)

// SectionOption changes a SectionRunner. Tests use the options; the daemon passes none.
//
// @created-by T031
type SectionOption func(*SectionRunner)

// WithSectionDebounce sets the quiet time of the file watch. It uses real time, not the clock;
// a test passes a short value.
//
// @created-by T031
func WithSectionDebounce(d time.Duration) SectionOption {
	return func(r *SectionRunner) { r.debounce = d }
}

// WithoutSectionWatch turns the file watch off: the runner loads only at start and on a poll
// tick whose fingerprint changed.
//
// @created-by T031
func WithoutSectionWatch() SectionOption {
	return func(r *SectionRunner) { r.noWatch = true }
}

// SectionRunner passes the files of one bundle folder to the Load function of a module. It loads
// at start, on file events (after a quiet time) and on a poll tick when the fingerprint of the
// files changed. The core does not parse the files.
//
// @created-by T031
// @spec FR-019
type SectionRunner struct {
	module string
	folder string
	load   func(ctx context.Context, d ext.Daemon, in ext.BundleLoad) error
	d      ext.Daemon
	clock  JobClock
	root   string // bundle.path
	log    *slog.Logger

	debounce time.Duration
	noWatch  bool

	// The watch state. SectionRunners builds it before Run starts; after that only Run uses it.
	fsw         *fsnotify.Watcher
	watched     map[string]struct{}
	watchWarned bool
	lastPrint   []string // fingerprint of the last successful load, nil when unknown
	poll        <-chan time.Time

	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
}

// SectionRunners builds one runner for each bundle section of the enabled modules and loads
// each section once before it returns, so the module has its data when the daemon starts the
// other runners. Call it once, after Prepare. It returns nothing when bundlePath is empty. The
// first poll tick is armed here, so a clock move after the return always reaches the runner.
//
// It logs one line with the number of bundle folders that no module registered; a folder like
// that is not an error.
//
// @created-by T031
// @spec FR-019
func (h *Host) SectionRunners(ctx context.Context, deps DaemonDeps, bundlePath string, clock JobClock, opts ...SectionOption) []*SectionRunner {
	if h == nil || bundlePath == "" {
		return nil
	}
	if clock == nil {
		clock = RealJobClock()
	}
	log := deps.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	var known []string
	var out []*SectionRunner
	for _, it := range h.modules {
		d, _ := h.Daemon(it.Module, deps)
		for _, s := range it.BundleSections {
			known = append(known, s.Folder)
			if s.Load == nil {
				continue
			}
			r := &SectionRunner{
				module: it.Module, folder: s.Folder, load: s.Load, d: d, clock: clock,
				root: bundlePath, log: log, debounce: sectionDebounce, stop: make(chan struct{}),
			}
			for _, opt := range opts {
				opt(r)
			}
			out = append(out, r)
		}
	}
	if n := len(bundle.UnknownFolders(bundlePath, known)); n > 0 {
		log.Info("bundle folders that no module reads", "count", n)
	}
	for _, r := range out {
		r.start(ctx)
	}
	return out
}

// start builds the watch, arms the poll and loads once.
func (r *SectionRunner) start(ctx context.Context) {
	// Add here, not in Run: Wait must see a runner that is about to start.
	r.wg.Add(1)
	if !r.noWatch {
		r.startWatch()
	}
	r.poll = r.clock.After(sectionPollInterval)
	// The fingerprint is read before the load: a file that changes during the load shows up as
	// a change on the next tick.
	prints, ok := r.fingerprint()
	if r.reload(ctx) && ok {
		r.lastPrint = prints
	}
}

// Run works until ctx is done or Stop is called. It loads after the quiet time that follows a
// file event, and on each poll tick; both load only when the fingerprint changed. A watch error
// is logged once and the poll continues.
//
// @created-by T031
// @spec FR-019
func (r *SectionRunner) Run(ctx context.Context) error {
	defer r.wg.Done()
	if r.fsw != nil {
		defer func() { _ = r.fsw.Close() }()
	}
	var events <-chan fsnotify.Event
	var errs <-chan error
	if r.fsw != nil {
		events, errs = r.fsw.Events, r.fsw.Errors
	}
	var quiet *time.Timer // real time
	var quietC <-chan time.Time
	defer func() {
		if quiet != nil {
			quiet.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.stop:
			return nil
		case ev, ok := <-events:
			if !ok {
				events, errs = nil, nil
				r.warnWatch()
				continue
			}
			if !r.relevant(ev) {
				continue
			}
			r.rebuildWatch(ev)
			if quiet == nil {
				quiet = time.NewTimer(r.debounce)
			} else {
				if !quiet.Stop() {
					select {
					case <-quiet.C:
					default:
					}
				}
				quiet.Reset(r.debounce)
			}
			quietC = quiet.C
		case _, ok := <-errs:
			if !ok {
				events, errs = nil, nil
			}
			r.warnWatch()
		case <-quietC:
			quietC = nil
			r.cycle(ctx)
		case <-r.poll:
			// Arm the next tick first, so a caller that sees the load can move the clock again.
			r.poll = r.clock.After(sectionPollInterval)
			r.cycle(ctx)
		}
	}
}

// cycle loads when the fingerprint changed or is unknown.
func (r *SectionRunner) cycle(ctx context.Context) {
	r.rebuildWatch(fsnotify.Event{})
	prints, ok := r.fingerprint()
	if ok && r.lastPrint != nil && slices.Equal(prints, r.lastPrint) {
		return
	}
	if r.reload(ctx) && ok {
		r.lastPrint = prints
		return
	}
	// Load again on the next cycle: the load failed or the files could not be listed.
	r.lastPrint = nil
}

// reload reads the section and calls Load. It reports whether Load succeeded. A failure or a
// panic is logged with a fixed message and the module name; the error text of the module is
// logged only when it is safe (ext.SafeText).
func (r *SectionRunner) reload(ctx context.Context) (ok bool) {
	files, problems := bundle.ReadSection(r.root, r.folder)
	in := ext.BundleLoad{
		Files:    make([]ext.BundleFile, 0, len(files)),
		Problems: make([]ext.BundleProblem, 0, len(problems)),
	}
	for _, f := range files {
		in.Files = append(in.Files, ext.BundleFile{Layer: string(f.Layer), Order: f.Order, Path: f.Path, Data: f.Data})
	}
	secrets := redact.Secrets()
	for _, p := range problems {
		in.Problems = append(in.Problems, ext.BundleProblem{
			Layer: string(bundle.LayerOfPath(p.File)), Path: secrets.Redact(p.File).Text, Message: p.Message,
		})
	}
	defer func() {
		if rec := recover(); rec != nil {
			r.log.ErrorContext(ctx, "module bundle section panicked", "module", r.module)
			ok = false
		}
	}()
	if err := r.load(ctx, r.d, in); err != nil {
		if ctx.Err() != nil {
			return false
		}
		if text, safe := ext.SafeText(err); safe {
			r.log.ErrorContext(ctx, "module bundle section failed", "module", r.module, "reason", text)
		} else {
			r.log.ErrorContext(ctx, "module bundle section failed", "module", r.module)
		}
		return false
	}
	r.log.Info("bundle section loaded", "module", r.module, "files", len(in.Files), "problems", len(in.Problems))
	return true
}

// warnWatch logs a watch error once, with a fixed message. The poll continues.
func (r *SectionRunner) warnWatch() {
	if r.watchWarned {
		return
	}
	r.watchWarned = true
	r.log.Warn("bundle section: file watch failed, the poll continues", "module", r.module)
}

// startWatch creates the watcher and builds the first watch list. A failure is logged once; the
// runner then works with the poll only.
func (r *SectionRunner) startWatch() {
	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		r.warnWatch()
		return
	}
	r.fsw = fsw
	r.watched = make(map[string]struct{})
	r.rebuildWatch(fsnotify.Event{})
}

// layerDirs returns the root of each layer: the bundle root first, then each pack folder (every
// pack folder, not only the enabled ones). Links are not followed.
func (r *SectionRunner) layerDirs() []string {
	layers := []string{r.root}
	packsDir := filepath.Join(r.root, "packs")
	if entries, err := os.ReadDir(packsDir); err == nil {
		for _, e := range entries {
			if p := filepath.Join(packsDir, e.Name()); isPlainDir(p) {
				layers = append(layers, p)
			}
		}
	}
	return layers
}

// wantedWatch returns the folders that the watch list should hold: the bundle root, packs/,
// each pack folder and each existing section folder of the bundle and of the packs.
func (r *SectionRunner) wantedWatch() []string {
	layers := r.layerDirs()
	want := slices.Clone(layers)
	if packs := filepath.Join(r.root, "packs"); isPlainDir(packs) {
		want = append(want, packs)
	}
	for _, l := range layers {
		if d := filepath.Join(l, r.folder); isPlainDir(d) {
			want = append(want, d)
		}
	}
	return want
}

// isPlainDir reports whether p is a folder and not a link.
func isPlainDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.IsDir()
}

// rebuildWatch adds the missing folders to the watch list and drops the ones that are gone. ev
// is the event that caused the call; a removed or renamed folder is dropped first, so a folder
// that is created again gets a new watch.
func (r *SectionRunner) rebuildWatch(ev fsnotify.Event) {
	if r.fsw == nil {
		return
	}
	if ev.Name != "" && ev.Has(fsnotify.Remove|fsnotify.Rename) {
		name := filepath.Clean(ev.Name)
		if _, ok := r.watched[name]; ok {
			_ = r.fsw.Remove(name)
			delete(r.watched, name)
		}
	}
	want := make(map[string]struct{})
	for _, d := range r.wantedWatch() {
		want[filepath.Clean(d)] = struct{}{}
	}
	for d := range r.watched {
		if _, ok := want[d]; !ok {
			_ = r.fsw.Remove(d)
			delete(r.watched, d)
		}
	}
	for d := range want {
		if _, ok := r.watched[d]; ok {
			continue
		}
		if err := r.fsw.AddWith(d, fsnotify.WithBufferSize(sectionWatchBuffer)); err != nil {
			r.warnWatch()
			continue
		}
		r.watched[d] = struct{}{}
	}
}

// relevant reports whether an event can change the section: bundle.yaml, the section folder or
// a file in it, packs/, a pack folder, or the section folder of a pack or a file in it.
func (r *SectionRunner) relevant(ev fsnotify.Event) bool {
	rel, err := filepath.Rel(r.root, ev.Name)
	if err != nil {
		return false
	}
	seg := strings.Split(filepath.ToSlash(rel), "/")
	switch {
	case seg[0] == r.folder:
		return true
	case len(seg) == 1:
		return seg[0] == "bundle.yaml" || seg[0] == "packs"
	case seg[0] != "packs":
		return false
	case len(seg) == 2:
		return true // a pack folder
	default:
		return seg[2] == r.folder
	}
}

// fingerprint returns the path, the size and the modification time of bundle.yaml and of each
// entry of the section folders (bundle and packs). It reports false when the walk fails: the
// caller then loads.
func (r *SectionRunner) fingerprint() ([]string, bool) {
	prints := []string{}
	line := func(rel string, info fs.FileInfo) string {
		s := filepath.ToSlash(rel)
		if !info.IsDir() {
			s += "|" + strconv.FormatInt(info.Size(), 10) + "|" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
		}
		return s
	}
	if info, err := os.Lstat(filepath.Join(r.root, "bundle.yaml")); err == nil {
		prints = append(prints, line("bundle.yaml", info))
	} else if !os.IsNotExist(err) {
		return nil, false
	}
	for _, l := range r.layerDirs() {
		dir := filepath.Join(l, r.folder)
		if !isPlainDir(dir) {
			continue
		}
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(r.root, p)
			if err != nil {
				return err
			}
			prints = append(prints, line(rel, info))
			return nil
		})
		if err != nil {
			return nil, false
		}
	}
	return prints, true
}

// Wait blocks until Run has returned or the timeout passes. It reports true when Run ended.
//
// @created-by T031
func (r *SectionRunner) Wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}

// Stop ends the runner. It is safe to call more than once.
//
// @created-by T031
func (r *SectionRunner) Stop() {
	r.stopOnce.Do(func() { close(r.stop) })
}
