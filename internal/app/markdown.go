package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/collector/markdown"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/redact"
)

// markdownKind is the kind of the markdown source rows.
//
// @created-by T019
// @spec FR-007
const markdownKind = "markdown"

// markdownNamePrefix starts the name of every markdown source row.
//
// @created-by T020
const markdownNamePrefix = "markdown:"

// markdownIntervalS is the sync interval of a markdown source in seconds.
//
// @created-by T020
const markdownIntervalS = 120

// markdownRowConfig is the wire shape of the config_json of a markdown row.
//
// @created-by T020
type markdownRowConfig struct {
	Root            string   `json:"root"`
	Exclude         []string `json:"exclude,omitempty"`
	MaxSegmentChars int      `json:"max_segment_chars,omitempty"`
	MaxFileBytes    int      `json:"max_file_bytes,omitempty"`
	// NoSync keeps the last known sync = false on the row. The export reads it, so the
	// cards of the source stay out of the sync folder after the entry is broken, renamed
	// or removed. The collector parser ignores this key.
	NoSync bool `json:"no_sync,omitempty"`
}

// syncMarkdownSources makes one sources row for each [[markdown.sources]]
// entry of cfg. The row follows the config file: a changed path, namespace or
// exclude list updates the row, and the ID stays the same.
//
// @created-by T019
// @modified-by T020
// @modified-by phase-1-review
// @spec FR-007
func syncMarkdownSources(ctx context.Context, st *store.Store, cfg config.Config) error {
	for _, e := range cfg.MarkdownSources {
		raw, err := json.Marshal(markdownRowConfig{
			Root: e.Path, Exclude: e.Exclude,
			MaxSegmentChars: cfg.MarkdownMaxSegmentChars, MaxFileBytes: cfg.MarkdownMaxFileBytes,
			NoSync: !e.Sync,
		})
		if err != nil {
			return fmt.Errorf("sync markdown sources: encode %q: %w", e.Name, err)
		}

		_, err = st.UpsertSource(ctx, store.Source{
			Kind:          markdownKind,
			Name:          markdownNamePrefix + e.Name,
			Namespace:     e.Namespace,
			ConfigJSON:    string(raw),
			Enabled:       true,
			SyncIntervalS: markdownIntervalS,
		})
		if err != nil {
			return fmt.Errorf("sync markdown sources: %w", err)
		}
	}

	return nil
}

// prepareMarkdownSources is the markdown part of the daemon start. It makes one row per
// [[markdown.sources]] entry, then disables the rows that have no entry. It runs before the
// scheduler and the watchers start, so a removed source is never read or watched (FR-021).
// runDaemonWith and the lifecycle tests call this one function.
//
// @created-by phase-4-review
// @modified-by T043
// @spec FR-021
func prepareMarkdownSources(ctx context.Context, st *store.Store, cfg config.Config, now time.Time) error {
	if err := syncMarkdownSources(ctx, st, cfg); err != nil {
		return err
	}

	if err := upsertMarkdownFolders(ctx, st, cfg); err != nil {
		return err
	}

	return disableRemovedMarkdownSources(ctx, st, cfg, now)
}

// upsertMarkdownFolders makes one scope_folders row for each [[markdown.sources]] entry. It runs
// after syncMarkdownSources, so every entry has a sources row. A new row starts as personal;
// the scope runner sets the scope (FR-026). The root is stored with the key redactor
// redact.Secrets (no high_entropy rule), as the Claude Code collector stores repository roots:
// a long plain folder name must stay equal to the raw mapped path. A real secret in the path is
// still masked; the scope runner then gives the folder personal with the reason "root masked".
//
// @created-by T043
// @spec FR-026
func upsertMarkdownFolders(ctx context.Context, st *store.Store, cfg config.Config) error {
	srcs, err := st.ListSources(ctx)
	if err != nil {
		return fmt.Errorf("upsert markdown folders: %w", err)
	}

	ids := make(map[string]int64, len(srcs))
	for _, src := range srcs {
		if src.Kind == markdownKind {
			ids[src.Name] = src.ID
		}
	}

	for _, e := range cfg.MarkdownSources {
		id, ok := ids[markdownNamePrefix+e.Name]
		if !ok {
			continue
		}

		if _, err := st.UpsertScopeFolder(ctx, id, redact.Secrets().Redact(e.Path).Text); err != nil {
			return fmt.Errorf("upsert markdown folders: %w", err)
		}
	}

	return nil
}

// disableRemovedMarkdownSources runs at daemon start, after syncMarkdownSources, from
// prepareMarkdownSources (runDaemonWith calls that). It calls
// DisableMarkdownSource for each enabled markdown source row that has no [[markdown.sources]]
// entry in cfg. The cards of such a source stay and become stale (FR-021).
//
// @created-by T027
// @modified-by T032
// @modified-by phase-4-review
// @spec FR-021
func disableRemovedMarkdownSources(ctx context.Context, st *store.Store, cfg config.Config, now time.Time) error {
	srcs, err := st.ListSources(ctx)
	if err != nil {
		return fmt.Errorf("disable removed markdown sources: %w", err)
	}

	wanted := make(map[string]struct{}, len(cfg.MarkdownSources))
	for _, e := range cfg.MarkdownSources {
		wanted[markdownNamePrefix+e.Name] = struct{}{}
	}

	for _, src := range srcs {
		if src.Kind != markdownKind || !src.Enabled {
			continue
		}

		if _, ok := wanted[src.Name]; ok {
			continue
		}

		if err := st.DisableMarkdownSource(ctx, src.ID, now); err != nil {
			return fmt.Errorf("disable removed markdown sources: %w", err)
		}
	}

	return nil
}

// markdownOptions returns the folders the collector of entry skips (the bundle,
// the export folder and the exchange folder) and the roots of the other
// entries. A folder that is not set is left out.
//
// @created-by T019
// @modified-by T020
// @spec FR-007
func markdownOptions(cfg config.Config, entry config.MarkdownSource) (skipRoots, otherSources []string) {
	for _, p := range []string{cfg.BundlePath, cfg.ObsidianDir, cfg.SyncDir} {
		if p != "" {
			skipRoots = append(skipRoots, p)
		}
	}

	for _, e := range cfg.MarkdownSources {
		if e.Name != entry.Name {
			otherSources = append(otherSources, e.Path)
		}
	}

	return skipRoots, otherSources
}

// markdownSet holds one long-lived Collector per markdown source. The job
// factory and the watcher of a source use the same Collector, so the dirty
// paths that the watcher marks reach the next job run.
//
// @created-by T032
type markdownSet struct {
	st     *store.Store
	cfg    config.Config
	logger *slog.Logger
	probe  *repoProbe // one probe for all markdown sources

	mu   sync.Mutex
	byID map[int64]*markdown.Collector
	wake func() // wakes the scope runner; set after the runner exists (T043)
	// gate is the scope gate of team-only mode; nil in normal mode (T031).
	gate *scopeGate
	// watch holds the watcher state of each source (see watchState).
	watch map[int64]*watchState
}

// watchState is what the full pass needs to know to clear watch_failed: whether the watcher
// cannot watch every folder, and when the last watcher error came.
//
// @created-by phase-8-review
type watchState struct {
	down   bool      // the watcher cannot start or cannot watch a folder
	lostAt time.Time // time of the last watcher error
}

// markWatchError records a watcher error of source id. down keeps the warning until a watcher
// start that added every watch.
//
// @created-by phase-8-review
func (s *markdownSet) markWatchError(id int64, down bool, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws := s.watchOf(id)
	ws.lostAt = at
	ws.down = ws.down || down
}

// markWatchStarted records that the watcher of source id added every watch.
//
// @created-by phase-8-review
func (s *markdownSet) markWatchStarted(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.watchOf(id).down = false
}

// canClearWatch reports whether a full pass that began at started may clear watch_failed of
// source id: the watcher is not down, and no watcher error came after the pass began.
//
// @created-by phase-8-review
func (s *markdownSet) canClearWatch(id int64, started time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	ws := s.watchOf(id)

	return !ws.down && !ws.lostAt.After(started)
}

// watchOf returns the watch state of id. The caller holds s.mu.
func (s *markdownSet) watchOf(id int64) *watchState {
	ws := s.watch[id]
	if ws == nil {
		ws = &watchState{}
		s.watch[id] = ws
	}

	return ws
}

// setWake sets the function that the collectors call after a sync that stored a new
// repository fact. It is late-bound: the scope runner is built after the collectors.
//
// @created-by T043
func (s *markdownSet) setWake(f func()) {
	s.mu.Lock()
	s.wake = f
	s.mu.Unlock()
}

// setGate sets the scope gate of team-only mode. Call it before the first collector is built.
//
// @created-by T031
// @spec FR-020
func (s *markdownSet) setGate(g *scopeGate) {
	s.mu.Lock()
	s.gate = g
	s.mu.Unlock()
}

// wakeScope calls the wake function when one is set. It never blocks.
//
// @created-by T043
func (s *markdownSet) wakeScope() {
	s.mu.Lock()
	f := s.wake
	s.mu.Unlock()

	if f != nil {
		f()
	}
}

// wakingStore is the store of a markdown collector. It wakes the scope runner after a write
// that adds a new repository fact (a new scope_repos row, DocUpdateResult.NewRepoFact), as the
// Claude Code collector does with NewRepoFacts. A move with a repository root also wakes: moves
// are rare, and MoveDoc already sets the scope of the moved item itself.
//
// @created-by T043
// @spec FR-026
type wakingStore struct {
	*store.Store
	wake func()
}

// ApplyDocUpdate stores the update and wakes the scope runner only for a new repository fact.
//
// @created-by T043
// @modified-by phase-6-review
func (w wakingStore) ApplyDocUpdate(ctx context.Context, u store.DocUpdate) (store.DocUpdateResult, error) {
	res, err := w.Store.ApplyDocUpdate(ctx, u)
	if err == nil && res.NewRepoFact {
		w.wake()
	}

	return res, err
}

// MoveDoc moves the document and wakes the scope runner when the new path has a repository root.
//
// @created-by T043
func (w wakingStore) MoveDoc(ctx context.Context, itemID, newSourceID int64, newPath, repoRoot, origin string) error {
	err := w.Store.MoveDoc(ctx, itemID, newSourceID, newPath, repoRoot, origin)
	if err == nil && repoRoot != "" {
		w.wake()
	}

	return err
}

// newMarkdownSet makes an empty set.
//
// @created-by T032
func newMarkdownSet(st *store.Store, cfg config.Config, logger *slog.Logger) *markdownSet {
	return &markdownSet{
		st: st, cfg: cfg, logger: logger, probe: newRepoProbe(nil),
		byID: map[int64]*markdown.Collector{}, watch: map[int64]*watchState{},
	}
}

// collector returns the Collector of src and builds it once. A bad source
// config becomes a JobError of kind "config" with a safe text.
//
// @created-by T019
// @modified-by T020
// @modified-by T032
// @modified-by T043
// @spec FR-007
func (s *markdownSet) collector(src store.Source) (*markdown.Collector, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if c, ok := s.byID[src.ID]; ok {
		return c, nil
	}

	mcfg, err := markdown.ParseConfig(src.ConfigJSON)
	if err != nil {
		return nil, &scheduler.JobError{Kind: "config", SafeMsg: "invalid markdown source config"}
	}

	var entry config.MarkdownSource

	for _, e := range s.cfg.MarkdownSources {
		if markdownNamePrefix+e.Name == src.Name {
			entry = e

			break
		}
	}

	skip, other := markdownOptions(s.cfg, entry)

	opts := markdown.Options{
		SourceID:     src.ID,
		Root:         mcfg.Root,
		Config:       mcfg,
		Store:        wakingStore{Store: s.st, wake: s.wakeScope},
		Redactor:     redact.Default(),
		PathRedactor: redact.Secrets(),
		Repos:        s.probe,
		SkipRoots:    skip,
		OtherSources: other,
		Logger:       s.logger,
	}
	if s.gate != nil {
		opts.Gate = s.gate.markdown()
	}
	c, err := markdown.New(opts)
	if err != nil {
		return nil, &scheduler.JobError{Kind: "config", SafeMsg: "cannot build markdown collector", Err: err}
	}

	s.byID[src.ID] = c

	return c, nil
}

// factory returns the scheduler factory of the markdown kind.
//
// @created-by T032
func (s *markdownSet) factory() scheduler.Factory {
	return func(src store.Source) (scheduler.Job, error) {
		c, err := s.collector(src)
		if err != nil {
			return nil, err
		}

		return markdownJob{c: c, onFullOK: s.fullPassCleared(src.ID)}, nil
	}
}

// fullPassCleared returns the hook that markdownJob calls after a successful full pass of
// source id. It clears watch_failed when the watcher is healthy and no error came during the
// pass: the pass has found the changes whose events were lost.
//
// @created-by phase-8-review
// @spec FR-013
func (s *markdownSet) fullPassCleared(id int64) func(ctx context.Context, started time.Time) {
	return func(ctx context.Context, started time.Time) {
		if !s.canClearWatch(id, started) {
			return
		}

		if err := s.st.ClearWarning(ctx, id, markdownWatchFailed); err != nil {
			s.logger.Warn("clear watch_failed warning failed", "source_id", id, "error", err.Error())
		}
	}
}

// markdownFactory builds the scheduler factory of the markdown kind over a
// new set of collectors.
//
// @created-by T019
// @modified-by T020
// @modified-by T032
// @spec FR-007
func markdownFactory(st *store.Store, cfg config.Config, logger *slog.Logger) scheduler.Factory {
	return newMarkdownSet(st, cfg, logger).factory()
}

// startMarkdownWatchers starts one watcher for each enabled markdown source.
// The watcher marks the dirty paths in the shared Collector and asks the
// scheduler for a "watcher" run (a dirty sync). Every watcher error raises watch_failed and
// asks for a full run, because it may mean lost events. The periodic full check keeps working;
// a full pass or a watcher start that added every watch clears watch_failed. The returned function stops the watchers
// and waits for them; call it before the store closes. opts are passed to
// every watcher (tests set a short debounce).
//
// @created-by T032
// @spec FR-006
func startMarkdownWatchers(
	ctx context.Context, st *store.Store, sched *scheduler.Scheduler,
	set *markdownSet, logger *slog.Logger, opts ...markdown.WatcherOption,
) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)

	var wg sync.WaitGroup

	srcs, err := st.ListSources(ctx)
	if err != nil {
		logger.Warn("markdown watchers not started: cannot list sources", "error", err.Error())

		srcs = nil
	}

	for _, src := range srcs {
		if src.Kind != markdownKind || !src.Enabled {
			continue
		}

		c, err := set.collector(src)
		if err != nil {
			logger.Warn("markdown watcher not started: no collector", "source_id", src.ID)

			continue
		}

		id := src.ID
		onErr := markdownErrorHandler(ctx, st, sched, set, logger, id)
		onStarted := func() {
			set.markWatchStarted(id)

			if ctx.Err() != nil {
				return
			}

			if err := st.ClearWarning(ctx, id, markdownWatchFailed); err != nil {
				logger.Warn("clear watch_failed warning failed", "source_id", id, "error", err.Error())
			}
		}
		wopts := append([]markdown.WatcherOption{
			markdown.WithErrorHandler(onErr), markdown.WithStartedHandler(onStarted),
		}, opts...)

		w, err := markdown.NewWatcher(c.Root(), c.WatchRules(), func(paths []string) {
			c.MarkDirty(paths)
			sched.TriggerWith(id, scheduler.TriggerWatcher)
		}, wopts...)
		if err != nil {
			logger.Warn("markdown watcher not started", "source_id", id)

			continue
		}

		wg.Add(1)

		go func() {
			defer wg.Done()

			if err := w.Run(ctx); err != nil {
				// The watcher cannot start: the full check still works.
				set.markWatchError(id, true, time.Now())
				raiseMarkdownWatchFailed(ctx, st, logger, id, err)
			}
		}()
	}

	return func() {
		cancel()
		wg.Wait()
	}
}

// markdownTrigger is the part of the scheduler that the watcher error handler uses.
//
// @created-by phase-8-review
type markdownTrigger interface {
	TriggerWith(sourceID int64, trig scheduler.Trigger)
}

// markdownErrorHandler returns the error handler of the watcher of source id. Every runtime
// error of the watcher may mean lost events, so each one raises watch_failed and asks for a
// full run. The request can be merged into a run that is already active; the timer full check
// (every 2 minutes) is the fallback. A folder that could not be watched keeps the warning until
// the next watcher start.
//
// @created-by phase-8-review
// @spec FR-013
func markdownErrorHandler(
	ctx context.Context, st *store.Store, trig markdownTrigger, set *markdownSet,
	logger *slog.Logger, id int64,
) func(error) {
	return func(err error) {
		set.markWatchError(id, errors.Is(err, markdown.ErrWatchFolder), time.Now())
		raiseMarkdownWatchFailed(ctx, st, logger, id, err)
		trig.TriggerWith(id, scheduler.TriggerManual)
	}
}

// markdownWatchFailed is the warning kind of a watcher that cannot start or lost events.
//
// @created-by phase-8-review
const markdownWatchFailed = "watch_failed"

// logMarkdownProblems logs every problem of the [markdown] config at warn level, with the file,
// the line and the column. The text is config text, masked with the key redactor like the
// folder roots. A broken entry is disabled; the log line says so.
//
// @created-by phase-8-review
// @spec FR-007
func logMarkdownProblems(logger *slog.Logger, cfg config.Config) {
	for _, text := range markdownProblemTexts(cfg) {
		logger.Warn("markdown config problem; the broken entry is disabled", "problem", text)
	}
}

// raiseMarkdownWatchFailed raises the watch_failed warning of a source and logs
// at warn level. The text has no path and no file text.
//
// @created-by T032
func raiseMarkdownWatchFailed(ctx context.Context, st *store.Store, logger *slog.Logger, sourceID int64, cause error) {
	msg := "file watcher failed; the periodic full check still runs"
	if errors.Is(cause, markdown.ErrEventOverflow) {
		msg = "file watcher lost events; a full check was requested"
	}

	logger.Warn("markdown watcher failed", "source_id", sourceID, "message", msg)

	if ctx.Err() != nil {
		return // the daemon is stopping; the store may close soon
	}

	err := st.RaiseWarning(ctx, store.SourceWarning{
		SourceID: sourceID,
		Kind:     markdownWatchFailed,
		Message:  msg,
		RaisedAt: time.Now().UTC(),
	})
	if err != nil {
		logger.Warn("raise watch_failed warning failed", "source_id", sourceID, "error", err.Error())
	}
}

// markdownSyncer is the part of the markdown Collector the job uses.
//
// @created-by T019
type markdownSyncer interface {
	Sync(ctx context.Context, mode markdown.SyncMode) (markdown.SyncResult, error)
}

// markdownJob adapts a markdown Collector to scheduler.Job.
//
// @created-by T019
type markdownJob struct {
	c markdownSyncer
	// onFullOK, when set, is called after a full pass that ended without error. started is the
	// time the pass began.
	onFullOK func(ctx context.Context, started time.Time)
}

// Run syncs the dirty paths for a watcher trigger and the whole root for any
// other trigger, then copies the counters.
//
// @created-by T019
// @modified-by T020
// @modified-by T032
func (j markdownJob) Run(ctx context.Context, trig scheduler.Trigger) (scheduler.Result, error) {
	mode := markdown.SyncFull
	if trig == scheduler.TriggerWatcher {
		mode = markdown.SyncDirty
	}

	started := time.Now()

	r, err := j.c.Sync(ctx, mode)
	if err == nil && mode == markdown.SyncFull && j.onFullOK != nil {
		j.onFullOK(ctx, started)
	}

	return scheduler.Result{
		ItemsSeen:       r.ItemsSeen,
		ItemsNew:        r.ItemsNew,
		ItemsUpdated:    r.ItemsUpdated,
		SegmentsNew:     r.SegmentsNew,
		SegmentsSkipped: r.SegmentsSkipped,
		ParseErrors:     r.ParseErrors,
	}, err
}
