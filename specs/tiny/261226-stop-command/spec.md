# Tiny Fix: Add the memortex stop command

**Date**: 2026-12-26
**Type**: feat
**Branch**: feat/stop-command
**Scope**: small
**Issue**: #47

## What

Add `memortex stop`. The command asks the running daemon to stop through the local API and waits
until the daemon releases the run lock. Today a daemon without a terminal needs a hard kill.

## Context

| File | Role |
|------|------|
| `internal/app/stop_cli.go` | New: the command |
| `internal/app/stop_cli_test.go` | New: unit tests with seams |
| `internal/app/cli.go` | Change: add `stop` to the command table |
| `internal/app/cli_test.go` | Change: the help test names `stop` |
| `cmd/memortex/stop_cmd_test.go` | New: end-to-end test with the real program |
| `docs/installation.md`, `docs/release-policy.md` | Change: upgrade, rollback and uninstall steps |
| `docs/features.md`, `docs/prd.md`, `CHANGELOG.md` | Change: command lists, changelog |
| `internal/app/exchange_cli.go` | Context: the pattern for discovery and the lock probe |
| `internal/platform/lock.go` | Context: `ProbeLock` never creates the lock file |
| `internal/config/config.go` | Context: `StopLimit`, the stop limit of the daemon |
| `pkg/apiclient/client.go` | Context: `Discover`, `Shutdown`, `ErrNotRunning`, `ErrUnauthorized` |

## Requirements

1. `stop` first probes the run lock of the data folder. A free lock means that the daemon does not
   run: print `memortex is not running` to stdout and exit with code 5. Send no API request.
   A probe error gives a message on stderr and exit code 1.
2. With a held lock, `stop` finds the API with `apiclient.Discover` and calls `Client.Shutdown`.
3. After an accepted request, `stop` polls the lock until it is free. Then it prints
   `memortex stopped` to stdout and exits with code 0. A probe error during the wait does not end
   the wait and does not count as a free lock.
4. The wait limit is `config.StopLimit(shutdown_timeout)` + 10 s. The daemon can use its full stop
   limit, so the shorter limit from the issue (`shutdown_timeout` + 5 s) gives false timeouts. At
   the limit: a message on stderr that names the limit, exit code 1.
5. When discovery or the request fails, `stop` probes the lock again. A free lock means that the
   daemon stopped in the meantime: the same result as requirement 1. Otherwise the exit code is 1
   and stderr shows one message for each case:
   - `ErrNotRunning`: the daemon runs, but its API is off or does not answer.
   - `ErrUnauthorized`: the API rejected the token.
   - other error: the error text.
   Each message tells the user to stop the daemon with `Ctrl+C` in its terminal, or to end the
   process.
6. A cancelled context ends the wait with exit code 1. The message says that the stop request was
   sent and the daemon can still be stopping.
7. An extra argument gives a message on stderr and exit code 2, with no API request.
8. No output contains the API token.
9. The help lists `stop`.
10. The docs name `memortex stop` as the first way to stop the daemon, and keep the other ways for
    the case that the API is off. No doc says that the command does not exist.

## Out of Scope

- `--force` (optional in the issue). The process ID in `run.json` can be old, and the system can
  give the same ID to another process. A safe kill needs its own design.
- A start or restart command.
- Changes of the daemon stop sequence.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
