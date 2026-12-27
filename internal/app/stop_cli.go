package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/platform"
	"github.com/shod/memortex/pkg/apiclient"
)

// stopProbeLock reports whether the run lock is held. Tests replace it.
//
// @created-by T001
var stopProbeLock = platform.ProbeLock

// stopRequest asks the running daemon to stop through the local API. Tests
// replace it.
//
// @created-by T001
var stopRequest = sendStopRequest

// stopPollInterval is the time between two lock probes while stop waits. Tests
// replace it.
//
// @created-by T001
var stopPollInterval = 100 * time.Millisecond

// stopExtraWait is the time that stop waits above the stop limit of the daemon.
// Tests replace it.
//
// @created-by T001
var stopExtraWait = 10 * time.Second

// stopNotifyContext cancels the context of stop on Ctrl+C or a termination
// signal. Tests replace it.
//
// @created-by T002
var stopNotifyContext = signal.NotifyContext

// stopManualHint tells the user how to stop a daemon that the command cannot stop.
//
// @created-by T002
const stopManualHint = "stop the daemon with Ctrl+C in its terminal, or end the process"

// sendStopRequest finds the API of the running daemon and calls POST /shutdown.
//
// @created-by T001
// @modified-by T002
func sendStopRequest(ctx context.Context, env cmdEnv) error {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: env.Config.ConfigPath, DataDir: env.Config.DataDir, Getenv: env.Getenv})
	if err != nil {
		return err
	}
	_, err = apiclient.New(ep).Shutdown(ctx)
	return err
}

// stopCommand asks the running daemon to stop and waits until it releases the
// run lock. The lock is the proof: the daemon holds it from its start to its exit.
//
// @created-by T001
// @modified-by T002
func stopCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(env.Stderr, "memortex stop: the command takes no arguments")
		return ExitUsage
	}
	ctx, stopSignals := stopNotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	lockPath := config.LockPath(env.Config.DataDir)
	held, err := stopProbeLock(lockPath)
	if err != nil {
		_, _ = fmt.Fprintf(env.Stderr, "memortex stop: check the run lock: %v\n", err)
		return ExitFailure
	}
	if !held {
		return stopNotRunning(env)
	}
	if ctx.Err() != nil {
		_, _ = fmt.Fprintln(env.Stderr, "memortex stop: cancelled; no stop request was sent")
		return ExitFailure
	}

	if err := stopRequest(ctx, env); err != nil {
		// A cancelled request can have reached the daemon.
		if ctx.Err() != nil {
			_, _ = fmt.Fprintln(env.Stderr, "memortex stop: cancelled; the stop request may have been sent and the daemon can be stopping")
			return ExitFailure
		}
		// The daemon can have stopped between the first probe and the request.
		if held, probeErr := stopProbeLock(lockPath); probeErr == nil && !held {
			return stopNotRunning(env)
		}
		return stopRequestFailed(env, err)
	}
	return stopWait(ctx, env, lockPath)
}

// stopWait polls the run lock until it is free, the limit ends or ctx is
// cancelled. A failed probe does not end the wait.
//
// @created-by T002
func stopWait(ctx context.Context, env cmdEnv, lockPath string) int {
	// The daemon can use its whole stop limit, so the wait is longer than that.
	limit := config.StopLimit(env.Config.ShutdownTimeout) + stopExtraWait
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	poll := time.NewTicker(stopPollInterval)
	defer poll.Stop()

	for {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintln(env.Stderr, "memortex stop: cancelled; the stop request was sent and the daemon can still be stopping")
			return ExitFailure
		case <-deadline.C:
			_, _ = fmt.Fprintf(env.Stderr, "memortex stop: the daemon did not stop within %s; %s\n", limit, stopManualHint)
			return ExitFailure
		case <-poll.C:
			if held, err := stopProbeLock(lockPath); err == nil && !held {
				_, _ = fmt.Fprintln(env.Stdout, "memortex stopped")
				return ExitOK
			}
		}
	}
}

// stopNotRunning reports that no daemon runs.
//
// @created-by T002
func stopNotRunning(env cmdEnv) int {
	_, _ = fmt.Fprintln(env.Stdout, apiclient.ErrNotRunning.Error())
	return ExitNotRunning
}

// stopRequestFailed reports a failed stop request of a daemon that still runs.
//
// @created-by T002
func stopRequestFailed(env cmdEnv, err error) int {
	reason := err.Error()
	// The daemon holds the lock, so "not running" would be wrong here.
	if errors.Is(err, apiclient.ErrNotRunning) {
		reason = "the daemon runs, but its API is off or does not answer"
	}
	_, _ = fmt.Fprintf(env.Stderr, "memortex stop: %s; %s\n", reason, stopManualHint)
	return ExitFailure
}
