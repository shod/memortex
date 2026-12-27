package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
)

// exchangeLockName is the lock file in the own instance folder. One run at a
// time takes it (research R11).
const exchangeLockName = ".memortex-exchange.lock"

// Exchange timing: a run at start, every 15 minutes, 30 s after the last Wake.
const (
	// exchangeDebounce is the quiet time after the last Wake before a run starts.
	exchangeDebounce = 30 * time.Second
	// exchangeInterval is the time between two runs when no Wake arrives.
	exchangeInterval = 15 * time.Minute
)

// exchangeFunc runs one exchange and returns its report. It returns an error
// that wraps platform.ErrLocked when another process holds the lock.
//
// @created-by T032
// @spec FR-006
type exchangeFunc func(ctx context.Context) (brainsync.Report, error)

// exchangeRunner runs the card exchange in the daemon. It is a Runner and
// has the same structure as exportRunner.
//
// @created-by T032
// @spec FR-006
type exchangeRunner struct {
	clock carder.Clock
	run   exchangeFunc
	log   *slog.Logger
	// state receives the state and the warnings after each run. It is the
	// daemon store; nil (in tests of the loop) records nothing.
	state *store.Store

	wake chan struct{} // buffered (1): a pending Wake is never lost and never blocks
	wg   sync.WaitGroup
}

// newExchangeRunner returns a Runner that calls run on the triggers above.
//
// @created-by T032
// @spec FR-006
func newExchangeRunner(clock carder.Clock, run exchangeFunc, log *slog.Logger) *exchangeRunner {
	r := &exchangeRunner{clock: clock, run: run, log: log, wake: make(chan struct{}, 1)}
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// Run exchanges once at start, then 30 s after the last Wake and every 15 min.
// A failed run never stops the loop. Run returns nil when ctx ends.
//
// @created-by T032
// @spec FR-006
func (r *exchangeRunner) Run(ctx context.Context) error {
	defer r.wg.Done()

	var debounce <-chan time.Time // nil until a Wake; a nil channel never fires
	r.runOnce(ctx, "start")
	timer := r.clock.After(exchangeInterval)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
			// A new Wake restarts the quiet time; the old timer is dropped.
			debounce = r.clock.After(exchangeDebounce)
		case <-debounce:
			debounce = nil
			r.runOnce(ctx, "card")
			timer = r.clock.After(exchangeInterval)
		case <-timer:
			debounce = nil
			r.runOnce(ctx, "timer")
			timer = r.clock.After(exchangeInterval)
		}
	}
}

// runOnce runs one exchange and logs the result: counts and the error class
// only, never an error text, a path or a title.
//
// After a finished or failed run, the state and the warnings go to the store
// through record. A run that was skipped (lock busy, daemon stopping) records
// nothing.
//
// @created-by T032
// @modified-by T050
// @spec FR-006, FR-017
func (r *exchangeRunner) runOnce(ctx context.Context, trigger string) {
	started := time.Now()
	rep, err := r.run(ctx)
	if err == nil || (!errors.Is(err, platform.ErrLocked) && ctx.Err() == nil) {
		r.recordRun(ctx, trigger, started, rep, err)
	}
	switch {
	case err == nil:
		r.log.Info("exchange.finished",
			"created", rep.Import.Created, "updated", rep.Import.Updated,
			"unchanged", rep.Import.Unchanged, "refused", rep.Import.Refused, "filtered", rep.Filtered,
			"export_failed", rep.Export.Notes.Failed, "warnings", len(rep.Warnings),
			"duration_ms", rep.Duration.Milliseconds())
	case errors.Is(err, platform.ErrLocked), ctx.Err() != nil:
		// Another run holds the folder, or the daemon is stopping: skip the run.
	default:
		r.log.Warn("exchange.failed", "error_class", errorClass(err))
	}
}

// recordRun writes the state and the warnings of one run. A store error is
// logged as a class only and never stops the loop.
//
// @created-by T050
// @spec FR-017, FR-021
func (r *exchangeRunner) recordRun(ctx context.Context, trigger string, started time.Time, rep brainsync.Report, runErr error) {
	if r.state == nil {
		return
	}
	if err := recordExchange(ctx, r.state, trigger, started, time.Now(), rep, runErr); err != nil {
		r.log.Warn("exchange.record_failed", "error_class", errorClass(err))
	}
}

// exchangeStatus maps a run result to the status of exchange_state: failed when
// the run stopped with an error, partial when a note failed or a warning was
// raised, ok otherwise.
//
// @created-by T050
// @modified-by T052
// @spec FR-021, FR-022
func exchangeStatus(rep brainsync.Report, runErr error) string {
	switch {
	case runErr != nil:
		return "failed"
	case rep.Skipped:
		return "skipped"
	case rep.Export.Notes.Failed > 0 || rep.Import.Invalid > 0 || len(rep.Warnings) > 0:
		return "partial"
	default:
		return "ok"
	}
}

// recordExchange writes the state row and replaces the warnings. The counts
// follow the CLI contract: skipped is the late, refused and filtered cards and the bad files;
// failed is the notes that were not written and the cards that failed the rules.
// A failed run keeps the old warnings. A skipped run keeps the file warnings and
// adds the folder_unavailable warning; any other run replaces all warnings. The error text is the error class only,
// and warning messages come from brainsync and never hold card text.
//
// @created-by T050
// @modified-by T052
// @modified-by T016
// @spec FR-017, FR-020, FR-021, FR-022
func recordExchange(ctx context.Context, st *store.Store, trigger string, started, finished time.Time, rep brainsync.Report, runErr error) error {
	state := store.ExchangeState{
		StartedAt: started, FinishedAt: finished,
		Trigger: trigger, Status: exchangeStatus(rep, runErr),

		Written: rep.Export.Notes.Written, Updated: rep.Export.Notes.Updated,
		Removed: rep.Export.Notes.Removed, TombstonesWritten: rep.Export.Tombstones,

		Imported: rep.Import.Created, ImportUpdated: rep.Import.Updated, Deleted: rep.Import.Deleted,
		Unchanged: rep.Import.Unchanged,
		Skipped:   rep.Import.Blocked + rep.Import.Refused + rep.Filtered + rep.SkippedBad,
		Failed:    rep.Export.Notes.Failed + rep.Import.Invalid,
	}
	if runErr != nil {
		state.Error = errorClass(runErr)
	}
	if err := st.SetExchangeState(ctx, state); err != nil {
		return err
	}
	if runErr != nil {
		return nil
	}
	ws := make([]store.ExchangeWarning, 0, len(rep.Warnings))
	for _, w := range rep.Warnings {
		ws = append(ws, store.ExchangeWarning{
			Folder: w.Folder, RelPath: w.RelPath, Kind: w.Kind, Message: w.Message, RaisedAt: finished,
		})
	}
	if rep.Skipped {
		// The folder is not available, so the run saw no files. Keep the file
		// warnings and write the folder_unavailable row ("", "").
		return st.ReplaceExchangeWarnings(ctx, ws, []store.ExchangeFile{{}})
	}
	// A finished run reports every current problem again, so the new set replaces
	// the old one: a warning of a deleted file or a fixed header goes away.
	return st.SetExchangeWarnings(ctx, ws)
}

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended (or never started).
//
// @created-by T032
func (r *exchangeRunner) Wait(timeout time.Duration) bool {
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

// Wake asks for a run after the quiet time. It is safe from any goroutine and
// never blocks: when a Wake is already pending, the new one merges with it.
//
// @created-by T032
func (r *exchangeRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// runExchange takes the exchange lock in the own instance folder and runs one
// brainsync exchange. The snapshot store is opened per run, after the lock,
// and closed on every path. The snapshot reads links and entities only for the
// cards that deps.ExportFilter selects; brainsync still applies the filter to
// the result. Errors may hold paths: callers log only the class.
//
// @created-by T032
// @modified-by T052
// @modified-by T003
// @spec FR-006, FR-022
func runExchange(ctx context.Context, deps brainsync.Deps, open func() (*store.Store, error)) (brainsync.Report, error) {
	// Check the sync folder first: MkdirAll below must not create a missing one.
	if skipped, ok := brainsync.SkipUnavailable(deps.SyncDir); ok {
		return skipped, nil
	}
	dir := filepath.Join(deps.SyncDir, brainsync.FolderName(deps.Self))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return brainsync.Report{}, fmt.Errorf("exchange: create folder: %w", err)
	}
	lock, err := platform.AcquireLock(filepath.Join(dir, exchangeLockName))
	if err != nil {
		return brainsync.Report{}, fmt.Errorf("exchange: take lock: %w", err)
	}
	defer func() { _ = lock.Release() }()

	st, err := open()
	if err != nil {
		return brainsync.Report{}, fmt.Errorf("exchange: open store: %w", err)
	}
	defer func() { _ = st.Close() }()
	deps.Snapshot = func(c context.Context) (store.ExportSnapshot, error) {
		return st.ExportSnapshot(c, store.ExportOptions{
			OwnOnly:        true,
			Projects:       deps.ExportFilter.Projects,
			ExcludeSources: deps.ExportFilter.ExcludeSources,
		})
	}
	return brainsync.Run(ctx, deps)
}

// exportFilterFor builds the export filter: the export projects, and the source name of
// every Markdown source that opts out of the sync. A source opts out when its config entry
// has sync = false, or when a broken entry has a sync key that is not true
// (cfg.MarkdownSyncOffNames), or when its row keeps no_sync (the last known flag; the entry may be
// broken, renamed or removed since). Enabled and disabled rows count the same.
// A markdown row whose config_json does not decode is excluded too: the scope is unclear,
// so it fails closed. The config text is never logged. The daemon runner and the exchange
// command both use it, so they filter the same way.
//
// @created-by T003
// @modified-by phase-1-review
// @spec FR-006
func exportFilterFor(cfg config.Config, rows []store.Source) brainsync.ExportFilter {
	f := brainsync.ExportFilter{Projects: cfg.SyncExportProjects}
	seen := map[string]bool{}
	exclude := func(name string) {
		if !seen[name] {
			seen[name] = true
			f.ExcludeSources = append(f.ExcludeSources, name)
		}
	}
	for _, src := range cfg.MarkdownSources {
		if !src.Sync {
			exclude(markdownNamePrefix + src.Name)
		}
	}
	for _, name := range cfg.MarkdownSyncOffNames {
		exclude(markdownNamePrefix + name)
	}
	for _, row := range rows {
		if row.Kind != markdownKind {
			continue
		}
		var rc markdownRowConfig
		if err := json.Unmarshal([]byte(row.ConfigJSON), &rc); err != nil || rc.NoSync {
			exclude(row.Name)
		}
	}
	return f
}

// buildExchangeRunner returns the exchange Runner, or nil when sync.dir is not
// set. The writer is the daemon store; the snapshot comes from a read-only
// store opened per run. The clock is real unless a test sets hooks.exchangeClock.
//
// @created-by T032
// @modified-by phase-1-review
// @spec FR-006
func buildExchangeRunner(ctx context.Context, writer *store.Store, inst brainsync.Instance, instOpt store.Option, cfg config.Config, logger *slog.Logger, hooks *runHooks) *exchangeRunner {
	if cfg.SyncDir == "" {
		return nil
	}
	if isTeamOnly(cfg) {
		// Team-only mode imports no card (FR-021): imported cards would get the
		// column default scope personal. The simplest safe option is no runner at
		// all, so the daemon neither imports nor exports through the folder.
		return nil
	}
	clock := hooks.exchangeClock
	if clock == nil {
		clock = newCarderClock(scheduler.RealClock(), ctx.Done())
	}
	deps := brainsync.Deps{
		Self:    inst,
		SyncDir: cfg.SyncDir,
		Filter:  brainsync.Filter{Projects: cfg.SyncImportProjects, Namespaces: cfg.SyncImportNamespaces},
		Writer:  writer,
	}
	run := func(runCtx context.Context) (brainsync.Report, error) {
		// The rows are read on every run, so the filter follows the last known flag of each
		// source. A read error fails the run: no export without the rows (fail closed).
		rows, err := writer.ListSources(runCtx)
		if err != nil {
			return brainsync.Report{}, fmt.Errorf("exchange: list sources: %w", err)
		}
		deps := deps
		deps.ExportFilter = exportFilterFor(cfg, rows)
		return runExchange(runCtx, deps, func() (*store.Store, error) {
			return store.Open(runCtx, config.StorePath(cfg.DataDir), store.ReadOnly, store.WithLogger(logger), instOpt)
		})
	}
	r := newExchangeRunner(clock, run, logger)
	r.state = writer
	return r
}
