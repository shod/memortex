package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/shod/memortex/internal/brainsync"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// exchangeLockWait is how long `memortex exchange` waits for the daemon
// lock when no daemon runs (contracts/exchange-cli.md). Tests set a short value.
//
// @created-by T055
// @spec FR-020
var exchangeLockWait = 60 * time.Second

// exchangeLockRetry is the pause between two tries to take the daemon lock.
//
// @created-by T056
// @spec FR-020
const exchangeLockRetry = 100 * time.Millisecond

// exchangeAPITimeout is the time that the command gives the daemon to finish
// one run. It is longer than the 5 s default: a run reads every foreign folder.
//
// @created-by T056
// @spec FR-020
const exchangeAPITimeout = 10 * time.Minute

// exchangeLocal runs one exchange in this process while the daemon lock is
// held. Tests replace it with a fixed result.
//
// @created-by T055
// @modified-by T056
// @spec FR-020
var exchangeLocal = exchangeLocalRun

// errDaemonNoAPI means the daemon holds its lock but offers no API (api_port is 0
// or the port could not be bound), so the command cannot reach it.
//
// @created-by T056
// @spec FR-020
var errDaemonNoAPI = errors.New("memortex runs without the API")

// exchangeCommand runs `memortex exchange [--json]`. A running daemon does
// the work through POST /exchange. Without a daemon, the command takes the
// daemon lock and runs the exchange in this process.
//
// @created-by T055
// @modified-by T056
// @spec FR-020
func exchangeCommand(ctx context.Context, env cmdEnv, _ []string) int {
	asJSON := boolFlag(env.Flags, "json")
	cfg := env.Config
	if cfg.SyncDir == "" {
		return exchangeOff(env)
	}
	if isTeamOnly(cfg) {
		// Refuse before any daemon call or in-process run: team-only mode imports no card (FR-021).
		_, _ = fmt.Fprintln(env.Stderr, exchangeTeamOnlyText)
		return ExitFailure
	}

	res, err := exchangeViaDaemon(ctx, env)
	if errors.Is(err, apiclient.ErrNotRunning) {
		res, err = exchangeInProcess(ctx, env)
	}
	if err != nil {
		return reportExchangeError(env, err)
	}
	return printExchangeResult(env.Stdout, res, asJSON)
}

// exchangeTeamOnlyText is the fixed refusal of the exchange command in team-only mode.
// It starts with the text of the API error code team_only.
const exchangeTeamOnlyText = "this instance holds team knowledge only; the card exchange is off"

// exchangeOff prints the "exchange is off" message and returns the usage code.
//
// @created-by T056
// @spec FR-020
func exchangeOff(env cmdEnv) int {
	_, _ = fmt.Fprintf(env.Stderr, "exchange is off: set [sync] dir in %s\n", env.Config.ConfigPath)
	return ExitUsage
}

// exchangeViaDaemon calls POST /exchange on the running daemon. It returns
// apiclient.ErrNotRunning when no daemon answers.
//
// @created-by T056
// @spec FR-020
func exchangeViaDaemon(ctx context.Context, env cmdEnv) (apiproto.ExchangeResult, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: env.Config.ConfigPath, DataDir: env.Config.DataDir, Getenv: env.Getenv})
	if err != nil {
		return apiproto.ExchangeResult{}, err
	}
	return apiclient.New(ep, apiclient.WithTimeout(exchangeAPITimeout)).Exchange(ctx)
}

// exchangeInProcess takes the daemon lock, waits for it up to exchangeLockWait,
// and runs the exchange in this process while it holds the lock.
//
// @created-by T056
// @spec FR-020
func exchangeInProcess(ctx context.Context, env cmdEnv) (apiproto.ExchangeResult, error) {
	lockPath := config.LockPath(env.Config.DataDir)
	// A running daemon holds the lock for its whole life: waiting cannot succeed.
	// run.json tells a daemon from another exchange command, which holds it briefly.
	if held, err := platform.ProbeLock(lockPath); err == nil && held {
		if _, statErr := os.Stat(config.RunInfoPath(env.Config.DataDir)); statErr == nil {
			return apiproto.ExchangeResult{}, errDaemonNoAPI
		}
	}
	deadline := time.Now().Add(exchangeLockWait)
	for {
		lock, err := platform.AcquireLock(lockPath)
		if err == nil {
			defer func() { _ = lock.Release() }()
			return exchangeLocal(ctx, env)
		}
		if !errors.Is(err, platform.ErrLocked) {
			return apiproto.ExchangeResult{}, fmt.Errorf("take the run lock: %w", err)
		}
		if !time.Now().Before(deadline) {
			return apiproto.ExchangeResult{}, err
		}
		select {
		case <-ctx.Done():
			return apiproto.ExchangeResult{}, ctx.Err()
		case <-time.After(exchangeLockRetry):
		}
	}
}

// exchangeLocalRun is the real exchangeLocal. The caller holds the daemon lock.
// It runs the same code path as the daemon runner, records the state with the
// trigger "manual" and maps the report like POST /exchange.
//
// @created-by T056
// @modified-by phase-1-review
// @spec FR-020
func exchangeLocalRun(ctx context.Context, env cmdEnv) (apiproto.ExchangeResult, error) {
	cfg := env.Config
	inst, instOpt, err := loadInstance(cfg)
	if err != nil {
		return apiproto.ExchangeResult{}, err
	}
	storePath := config.StorePath(cfg.DataDir)
	writer, err := store.Open(ctx, storePath, store.ReadWrite, instOpt)
	if err != nil {
		return apiproto.ExchangeResult{}, storeOpenError(storePath, err)
	}
	defer func() { _ = writer.Close() }()

	rows, err := writer.ListSources(ctx)
	if err != nil {
		return apiproto.ExchangeResult{}, fmt.Errorf("exchange: list sources: %w", err)
	}
	deps := brainsync.Deps{
		Self:         inst,
		SyncDir:      cfg.SyncDir,
		Filter:       brainsync.Filter{Projects: cfg.SyncImportProjects, Namespaces: cfg.SyncImportNamespaces},
		ExportFilter: exportFilterFor(cfg, rows),
		Writer:       writer,
	}
	started := time.Now()
	rep, runErr := runExchange(ctx, deps, func() (*store.Store, error) {
		return store.Open(ctx, storePath, store.ReadOnly, instOpt)
	})
	if ctx.Err() == nil {
		// A record error must not hide the result of the run.
		_ = recordExchange(ctx, writer, "manual", started, time.Now(), rep, runErr)
	}
	if runErr != nil {
		return apiproto.ExchangeResult{}, runErr
	}
	return exchangeResult(rep), nil
}

// reportExchangeError prints one stderr line for a failed run and returns the
// exit code. The error text may hold a path, so only the class is printed for an
// unknown error.
//
// @created-by T056
// @spec FR-020
func reportExchangeError(env cmdEnv, err error) int {
	var apiErr *apiproto.APIError
	switch {
	case errors.As(err, &apiErr) && apiErr.Code == apiproto.CodeExchangeOff:
		return exchangeOff(env)
	case errors.As(err, &apiErr) && apiErr.Code == apiproto.CodeBusy:
		_, _ = fmt.Fprintln(env.Stderr, "memortex: an exchange run is in progress; try again later")
	case errors.Is(err, errDaemonNoAPI):
		_, _ = fmt.Fprintf(env.Stderr, "memortex: the daemon runs without the API; set api_port to a port from 1024 to 65535 in %s and restart it, or stop the daemon\n", env.Config.ConfigPath)
	case errors.Is(err, platform.ErrLocked):
		_, _ = fmt.Fprintln(env.Stderr, "memortex: another exchange run holds the lock; try again later")
	default:
		_, _ = fmt.Fprintf(env.Stderr, "memortex: exchange failed (%s)\n", errorClass(err))
	}
	return ExitFailure
}

// printExchangeResult prints the result as JSON or as the text lines of the
// contract. It returns ExitFailure when a card failed; warnings alone give
// ExitOK. A skipped run (the sync folder is not available) gives ExitFailure.
//
// @created-by T056
// @modified-by T016
// @spec FR-020
func printExchangeResult(w io.Writer, res apiproto.ExchangeResult, asJSON bool) int {
	if asJSON {
		if res.Warnings == nil {
			res.Warnings = []apiproto.ExchangeWarning{}
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(res)
	} else {
		ex, im := res.Export, res.Import
		dur := (time.Duration(res.DurationMS) * time.Millisecond).Round(100 * time.Millisecond)
		_, _ = fmt.Fprintf(w, "exchange: export written %d, updated %d, removed %d, tombstones %d, filtered %d\n",
			ex.Written, ex.Updated, ex.Removed, ex.Tombstones, ex.Filtered)
		_, _ = fmt.Fprintf(w, "exchange: import imported %d, updated %d, deleted %d, unchanged %d, skipped %d, failed %d\n",
			im.Imported, im.Updated, im.Deleted, im.Unchanged, im.Skipped, im.Failed)
		_, _ = fmt.Fprintf(w, "exchange: duration %s\n", dur)
		for _, wn := range res.Warnings {
			_, _ = fmt.Fprintf(w, "warning: %s: %s\n", wn.Location(), wn.Message)
		}
	}
	if res.Skipped || res.Import.Failed > 0 {
		return ExitFailure
	}
	return ExitOK
}
