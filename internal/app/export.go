package app

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
)

// exportLockName is the lock file in the export folder. The daemon and the
// export command both take it (research R11).
const exportLockName = ".memortex-export.lock"

// Export timing from research R9.
const (
	// exportDebounce is the quiet time after the last Wake before a run starts.
	exportDebounce = 30 * time.Second
	// exportInterval is the time between two runs when no Wake arrives.
	exportInterval = 60 * time.Minute
)

// exportFunc runs one export and returns its report. It returns an error that
// wraps platform.ErrLocked when another process holds the export lock; the
// Runner then skips the run and waits for the next trigger (research R11).
//
// @created-by T019
// @spec FR-013
type exportFunc func(ctx context.Context) (obsidian.Report, error)

// exportRunner runs the Obsidian export in the daemon: once at start, 30 s
// after the last Wake and every 60 min (research R9). It is a Runner.
//
// @created-by T019
// @spec FR-013, FR-016
//
// @modified-by T020
type exportRunner struct {
	clock carder.Clock
	run   exportFunc
	log   *slog.Logger

	wake chan struct{} // buffered (1): a pending Wake is never lost and never blocks
	wg   sync.WaitGroup
}

// maxNoteFailureLogs caps the export.note_failed records of one run, so a
// broken folder cannot flood the log.
const maxNoteFailureLogs = 20

// newExportRunner returns a Runner that calls run on the triggers above. The
// clock gives time and timers; log receives export.finished and
// export.failed records.
//
// @created-by T019
// @modified-by T020
// @modified-by phase-5-review
// @spec FR-013, FR-016
func newExportRunner(clock carder.Clock, run exportFunc, log *slog.Logger) *exportRunner {
	r := &exportRunner{clock: clock, run: run, log: log, wake: make(chan struct{}, 1)}
	// Add here, not in Run: Wait must see a Runner that is about to start.
	r.wg.Add(1)
	return r
}

// Run exports once at start, then 30 s after the last Wake and every 60 min.
// It uses only the injected clock. A failed run never stops the loop. Run
// returns nil when ctx ends.
//
// @created-by T019
// @modified-by T020
// @modified-by phase-5-review
// @spec FR-013, FR-016
func (r *exportRunner) Run(ctx context.Context) error {
	defer r.wg.Done()

	var debounce <-chan time.Time // nil until a Wake; a nil channel never fires
	r.runOnce(ctx)
	hourly := r.clock.After(exportInterval)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.wake:
			// A new Wake restarts the quiet time; the old timer is dropped.
			debounce = r.clock.After(exportDebounce)
		case <-debounce:
			debounce = nil
			r.runOnce(ctx)
			hourly = r.clock.After(exportInterval)
		case <-hourly:
			debounce = nil
			r.runOnce(ctx)
			hourly = r.clock.After(exportInterval)
		}
	}
}

// runOnce runs one export and logs the result. It logs only counts and the
// error class, never an error text, a path or a title (research R12).
//
// @created-by T020
// @modified-by phase-5-review
// @spec FR-013, FR-016
func (r *exportRunner) runOnce(ctx context.Context) {
	rep, err := r.run(ctx)
	switch {
	case err == nil:
		r.logNoteFailures(rep.Failures)
		r.log.Info("export.finished",
			"written", rep.Written, "updated", rep.Updated, "removed", rep.Removed,
			"unchanged", rep.Unchanged, "failed", rep.Failed,
			"duration_ms", rep.Duration.Milliseconds())
	case errors.Is(err, platform.ErrLocked), ctx.Err() != nil:
		// Another export holds the folder (R11), or the daemon is stopping:
		// skip the run and wait for the next trigger.
	case errors.Is(err, errExportHidden):
		// Team-only mode hides all items: nothing to export. One fixed message at debug level,
		// not a failure on every cycle.
		r.log.Debug("export.hidden")
	default:
		r.log.Warn("export.failed", "error_class", errorClass(err))
	}
}

// logNoteFailures logs one export.note_failed warning per failed note: kind,
// id and error class only, never a path, a title or an error text (R12).
// After maxNoteFailureLogs records it logs one record with the dropped count.
//
// @created-by phase-5-review
// @spec FR-016
func (r *exportRunner) logNoteFailures(failures []obsidian.NoteFailure) {
	for i, f := range failures {
		if i == maxNoteFailureLogs {
			r.log.Warn("export.note_failures_dropped", "dropped", len(failures)-i)
			return
		}
		r.log.Warn("export.note_failed", "kind", f.Kind, "id", f.ID, "error_class", f.Class)
	}
}

// errorClass returns a stable short class of a run error for logs. Errors are
// wrapped with %w, so the class comes from the cause, not from the wrapper.
//
// @created-by phase-5-review
// @spec FR-016
func errorClass(err error) string {
	if errors.Is(err, platform.ErrLocked) {
		return "locked"
	}
	return obsidian.ErrorClass(err)
}

// Wait blocks until Run has returned or the timeout passes. It reports true
// when Run ended (or never started).
//
// @created-by T019
// @modified-by T020
func (r *exportRunner) Wait(timeout time.Duration) bool {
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
// @created-by T019
// @modified-by T020
func (r *exportRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// The steps of runExport that can fail before the notes are written.
//
// @created-by phase-6-review
// @spec FR-016
const (
	exportStepFolder   = "create folder"
	exportStepLock     = "take lock"
	exportStepOpen     = "open store"
	exportStepSnapshot = "read snapshot"
)

// exportStepError tells which step of runExport failed. The text is the same
// as before: "export: <step>: <cause>". It wraps the cause, so errors.Is and
// the error class still see it. An error from obsidian.Export has no step.
//
// @created-by phase-6-review
// @spec FR-016
type exportStepError struct {
	step string
	err  error
}

func (e *exportStepError) Error() string { return "export: " + e.step + ": " + e.err.Error() }
func (e *exportStepError) Unwrap() error { return e.err }

// runExport takes the export lock, reads one snapshot from a read-only store
// and writes the notes into dir. The store is opened per run, after the lock,
// and closed on every path, so the daemon holds no extra connection between
// runs (research R10). A failure to open the store is an error of this run;
// the Runner logs it and tries again on the next trigger. The lock error wraps
// platform.ErrLocked. Errors may hold paths: callers log only the class.
//
// @created-by T020
// @spec FR-013, FR-016
func runExport(ctx context.Context, dir string, open func() (*store.Store, error)) (obsidian.Report, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return obsidian.Report{}, &exportStepError{step: exportStepFolder, err: err}
	}
	lock, err := platform.AcquireLock(filepath.Join(dir, exportLockName))
	if err != nil {
		return obsidian.Report{}, &exportStepError{step: exportStepLock, err: err}
	}
	defer func() { _ = lock.Release() }()

	st, err := open()
	if err != nil {
		return obsidian.Report{}, &exportStepError{step: exportStepOpen, err: err}
	}
	defer func() { _ = st.Close() }()

	snap, err := st.ExportSnapshot(ctx)
	if err != nil {
		return obsidian.Report{}, &exportStepError{step: exportStepSnapshot, err: err}
	}

	return obsidian.Export(ctx, snap, dir)
}

// errExportHidden is the error of an export that team-only mode hides: the allowlist state is
// not ok, so the export writes nothing (FR-025).
//
// @created-by T032
// @spec FR-025
var errExportHidden = errors.New("export: all items are hidden in team-only mode")

// guardExportOpen wraps the store opener of an export run. In team-only mode with an allowlist
// state that is not ok it closes the store and returns errExportHidden, so no card leaves the
// database (FR-025).
//
// @created-by T032
// @spec FR-025
func guardExportOpen(ctx context.Context, cfg config.Config, open func() (*store.Store, error)) func() (*store.Store, error) {
	return func() (*store.Store, error) {
		st, err := open()
		if err != nil {
			return nil, err
		}
		hidden, err := teamOnlyHidesAll(ctx, cfg, st)
		if err == nil && !hidden {
			return st, nil
		}
		_ = st.Close()
		if err != nil {
			return nil, err
		}
		return nil, errExportHidden
	}
}

// buildExportRunner returns the export Runner, or nil when export.obsidian_dir
// is not set: then no Runner starts and no file is written (FR-001). Each run
// opens its own read-only store (research R10), never the daemon connection.
// The clock is the real one unless a test injects hooks.exportClock.
//
// @created-by T021
// @modified-by T032
// @spec FR-001, FR-013
func buildExportRunner(ctx context.Context, cfg config.Config, logger *slog.Logger, hooks *runHooks, instOpt store.Option) *exportRunner {
	if cfg.ObsidianDir == "" {
		return nil
	}
	clock := hooks.exportClock
	if clock == nil {
		clock = newCarderClock(scheduler.RealClock(), ctx.Done())
	}
	dir := cfg.ObsidianDir
	run := func(runCtx context.Context) (obsidian.Report, error) {
		return runExport(runCtx, dir, guardExportOpen(runCtx, cfg, func() (*store.Store, error) {
			return store.Open(runCtx, config.StorePath(cfg.DataDir), store.ReadOnly, store.WithLogger(logger), instOpt)
		}))
	}
	return newExportRunner(clock, run, logger)
}
