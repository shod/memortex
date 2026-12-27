package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/export/obsidian"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
)

// exportLockWait is how long the export command waits for the export lock
// before it gives up (research R11). Tests set a short value.
//
// @created-by T022
// @spec FR-013
var exportLockWait = 60 * time.Second

// exportLockRetry is the pause between two tries to take the export lock.
//
// @created-by T023
// @spec FR-013
const exportLockRetry = 100 * time.Millisecond

// exportRun is the export function the command calls. It is runExport; tests
// replace it to return a fixed report or to record the folder.
//
// @created-by T022
// @spec FR-013
var exportRun = runExport

// exportJSON is the JSON report of the export command (contracts/export-cli.md).
//
// @created-by T023
// @spec FR-013
type exportJSON struct {
	Dir        string `json:"dir"`
	Written    int    `json:"written"`
	Updated    int    `json:"updated"`
	Removed    int    `json:"removed"`
	Unchanged  int    `json:"unchanged"`
	Failed     int    `json:"failed"`
	BadAtoms   int    `json:"bad_atoms"`
	DurationMS int64  `json:"duration_ms"`
}

// exportCommand runs one export into the folder from --dir or from the config
// (contracts/export-cli.md). It waits up to exportLockWait for the export lock.
// It opens the store read only and never takes the daemon run lock.
//
// @created-by T022
// @modified-by T023
// @modified-by phase-6-review
// @spec FR-013
// @spec FR-016
func exportCommand(ctx context.Context, env cmdEnv, _ []string) int {
	dir, asJSON := "", false
	if env.Flags != nil {
		if f := env.Flags.Lookup("dir"); f != nil {
			dir = f.Value.String()
		}
		if f := env.Flags.Lookup("json"); f != nil {
			if g, ok := f.Value.(flag.Getter); ok {
				asJSON, _ = g.Get().(bool)
			}
		}
	}
	if dir != "" {
		if problem := config.CheckExportDir(dir, env.Config.DataDir); problem != "" {
			_, _ = fmt.Fprintf(env.Stderr, "memortex: --dir %s\n", problem)
			return ExitUsage
		}
	} else {
		dir = env.Config.ObsidianDir
	}
	if dir == "" {
		_, _ = fmt.Fprintf(env.Stderr, "memortex: export is off: set [export] obsidian_dir in %s or pass --dir\n", env.Config.ConfigPath)
		return ExitUsage
	}

	storePath := config.StorePath(env.Config.DataDir)
	if _, err := os.Stat(storePath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintf(env.Stderr, "store not found: %s\n", storePath)
		} else {
			fail(env.Stderr, fmt.Errorf("stat store %s: %w", storePath, err))
		}
		return ExitFailure
	}

	var openErr error
	open := func() (*store.Store, error) {
		st, err := store.Open(ctx, storePath, store.ReadOnly, readOnlyInstanceOpts(env.Config)...)
		openErr = err
		return st, err
	}
	rep, err := runExportWithWait(ctx, dir, guardExportOpen(ctx, env.Config, open))
	if err != nil {
		if errors.Is(err, errExportHidden) {
			// Team-only mode without a valid allowlist: export nothing (FR-025).
			_, _ = fmt.Fprintln(env.Stderr, mcpserver.ScopeWarningAllowlist)
			return ExitFailure
		}
		reportExportError(env.Stderr, dir, storePath, openErr, err)
		return ExitFailure
	}

	if asJSON {
		out := exportJSON{
			Dir: dir, Written: rep.Written, Updated: rep.Updated, Removed: rep.Removed,
			Unchanged: rep.Unchanged, Failed: rep.Failed, BadAtoms: rep.BadAtoms,
			DurationMS: rep.Duration.Milliseconds(),
		}
		if err := json.NewEncoder(env.Stdout).Encode(out); err != nil {
			fail(env.Stderr, err)
			return ExitFailure
		}
	} else {
		_, _ = fmt.Fprintf(env.Stdout, "written:   %d\nupdated:   %d\nremoved:   %d\nunchanged: %d\nfailed:    %d\nduration:  %s\n",
			rep.Written, rep.Updated, rep.Removed, rep.Unchanged, rep.Failed, rep.Duration.Round(100*time.Millisecond))
	}
	if rep.Failed > 0 {
		printNoteFailures(env.Stderr, rep.Failures)
		return ExitFailure
	}
	return ExitOK
}

// reportExportError prints one line for a failed run and names the step.
// Errors of the store open go through storeOpenError. Other steps print the
// step and the error class only. An error from obsidian.Export may hold a note
// path with a title, so only its class is printed.
//
// @created-by phase-6-review
// @spec FR-016
func reportExportError(w io.Writer, dir, storePath string, openErr, err error) {
	if errors.Is(err, platform.ErrLocked) {
		_, _ = fmt.Fprintf(w, "memortex: another export is running in %s; try again later\n", dir)
		return
	}
	var step *exportStepError
	if errors.As(err, &step) {
		if step.step == exportStepOpen && openErr != nil {
			fail(w, storeOpenError(storePath, openErr))
			return
		}
		_, _ = fmt.Fprintf(w, "memortex: export failed: %s (%s)\n", step.step, errorClass(err))
		return
	}
	_, _ = fmt.Fprintf(w, "memortex: export failed (%s)\n", errorClass(err))
}

// maxNoteFailureLines caps the failed note lines of the export command.
//
// @created-by phase-6-review
// @spec FR-016
const maxNoteFailureLines = 20

// printNoteFailures prints one stderr line per failed note: kind, id and
// class, never a path or a title. After maxNoteFailureLines it prints the
// count of the rest.
//
// @created-by phase-6-review
// @spec FR-016
func printNoteFailures(w io.Writer, failures []obsidian.NoteFailure) {
	for i, f := range failures {
		if i == maxNoteFailureLines {
			_, _ = fmt.Fprintf(w, "... and %d more\n", len(failures)-i)
			return
		}
		_, _ = fmt.Fprintf(w, "failed note: %s %d (%s)\n", f.Kind, f.ID, f.Class)
	}
}

// runExportWithWait calls exportRun and retries while the export lock is busy,
// until exportLockWait has passed or ctx ends. The last error is returned.
//
// @created-by T023
// @spec FR-013
func runExportWithWait(ctx context.Context, dir string, open func() (*store.Store, error)) (obsidian.Report, error) {
	deadline := time.Now().Add(exportLockWait)
	for {
		rep, err := exportRun(ctx, dir, open)
		if !errors.Is(err, platform.ErrLocked) || !time.Now().Add(exportLockRetry).Before(deadline) {
			return rep, err
		}
		select {
		case <-ctx.Done():
			return rep, err
		case <-time.After(exportLockRetry):
		}
	}
}
