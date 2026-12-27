package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
)

// backfillJSON is the JSON form of the backfill report (contracts/backfill-projects-cli.md).
// It holds counts and the backup path only.
//
// @created-by T013
// @spec FR-006
type backfillJSON struct {
	ProjectsCreated int    `json:"projects_created"`
	ItemsLinked     int    `json:"items_linked"`
	CardsLinked     int    `json:"cards_linked"`
	ItemsSkipped    int    `json:"items_skipped"`
	Backup          string `json:"backup"`
	DryRun          bool   `json:"dry_run"`
}

// backfillProjectsCommand runs `memortex backfill-projects`. It takes the
// single-instance lock, opens the store read-write, links the existing items
// and cards to projects and prints the report. Output has no folder paths,
// only counts and the backup path.
//
// @created-by T011
// @modified-by T013
// @modified-by T003
// @spec FR-006
// @spec FR-009
func backfillProjectsCommand(ctx context.Context, env cmdEnv, _ []string) int {
	dryRun := boolFlag(env.Flags, "dry-run")
	asJSON := boolFlag(env.Flags, "json")

	lock, err := platform.AcquireLock(config.LockPath(env.Config.DataDir))
	if err != nil {
		if errors.Is(err, platform.ErrLocked) {
			_, _ = fmt.Fprintln(env.Stderr, "the daemon is running; stop it first")
			return ExitAlreadyRunning
		}
		fail(env.Stderr, fmt.Errorf("take the run lock: %w", err))
		return ExitFailure
	}
	defer func() { _ = lock.Release() }()

	_, instOpt, err := loadInstance(env.Config)
	if err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	s, err := store.Open(ctx, config.StorePath(env.Config.DataDir), store.ReadWrite, instOpt)
	if err != nil {
		fail(env.Stderr, storeOpenError(config.StorePath(env.Config.DataDir), err))
		return ExitFailure
	}
	defer func() { _ = s.Close() }()

	// An unknown home gives "": no session folder is then treated as the home.
	home, _ := os.UserHomeDir()
	rep, err := s.BackfillProjects(ctx, store.BackfillOptions{Rules: projectRules(env.Config, home), DryRun: dryRun})
	if err != nil {
		fail(env.Stderr, fmt.Errorf("backfill projects: %w", err))
		return ExitFailure
	}

	if err := writeBackfillReport(env.Stdout, rep, dryRun, asJSON); err != nil {
		fail(env.Stderr, err)
		return ExitFailure
	}
	return ExitOK
}

// writeBackfillReport prints the report as text or as one JSON line.
//
// @created-by T013
// @spec FR-006
func writeBackfillReport(w io.Writer, rep store.BackfillReport, dryRun, asJSON bool) error {
	backup := rep.BackupPath
	if backup == "" {
		backup = "none"
	}
	if asJSON {
		return json.NewEncoder(w).Encode(backfillJSON{
			ProjectsCreated: rep.ProjectsCreated,
			ItemsLinked:     rep.ItemsLinked,
			CardsLinked:     rep.CardsLinked,
			ItemsSkipped:    rep.ItemsSkipped,
			Backup:          backup,
			DryRun:          dryRun,
		})
	}
	_, err := fmt.Fprintf(w, "projects created: %d\nitems linked:     %d\ncards linked:     %d\nitems skipped:    %d\nbackup:           %s\n",
		rep.ProjectsCreated, rep.ItemsLinked, rep.CardsLinked, rep.ItemsSkipped, backup)
	return err
}

// boolFlag returns the value of a bool flag, or false when it is not defined.
//
// @created-by T013
// @spec FR-006
func boolFlag(fs *flag.FlagSet, name string) bool {
	if fs == nil {
		return false
	}
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	if g, ok := f.Value.(flag.Getter); ok {
		v, _ := g.Get().(bool)
		return v
	}
	return false
}
