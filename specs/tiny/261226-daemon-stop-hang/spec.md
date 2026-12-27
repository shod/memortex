# Tiny Fix: Daemon stop never hangs with the run lock held

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/daemon-stop-hang
**Scope**: small

## What

The daemon can hang during a stop requested over the API (issue #107). The process stays alive
and keeps `run.lock`, so a new start is skipped. This fix puts a hard time limit on the whole stop
sequence and logs each stop step, so the process always ends and the next hang shows its step.

## Root Cause

- `runDaemonWith` in `internal/app/run.go` runs the stop sequence after `<-ctx.Done()`:
  `apiSrv.stop(apiCtx)` → `stopWatchers()` → `lc.Stop(...)` → remove `run.json`.
- `apiHandle.stop` in `internal/app/api.go` waits on `<-h.done` and on the store close without a
  time limit. `stopWatchers()` has no time limit.
- The log of 2026-12-16 shows `stop requested` and no `stopping`, so one of the first two steps
  blocked. The exact step is not known: no step writes a log line, and no dump exists.
- Nothing ends the process when the stop sequence blocks. Only a second signal does
  (`exitForcedStop`), and a daemon without a terminal gets no signal.

The blocked step is not proven. The fix does not guess it: the limit works for every step, and
the new step log and goroutine dump give the proof for a later fix.

## Context

| File | Role |
|------|------|
| `internal/app/run.go` | Change — step log lines; start the stop watchdog after `<-ctx.Done()` |
| `internal/app/stopguard.go` | Change (new) — the stop watchdog: limit, goroutine dump, exit |
| `internal/app/stopguard_test.go` | Change (new) — unit tests of the watchdog |
| `cmd/memortex/stop_test.go` | Change — end-to-end test with the real program |
| `docs/setup.md` | Change — describe the stop limit and the dump file |
| `internal/app/api.go`, `internal/app/lifecycle.go` | Context — the stop steps |
| `internal/tray/restart.go` | Context — the tray already shows a message when the lock is held |

## Requirements

1. The daemon logs one `stop step` line (level info) with the attribute `step` before each stop
   step: `api`, `watchers`, `lifecycle`, `run_info`. The lifecycle keeps its own `stopping` line.
2. When the stop sequence starts, a watchdog starts with the limit
   `3 × shutdown_timeout + 15 s` (45 s with the default). The limit covers the test-only slow
   stop delay too.
3. When the limit ends before the stop sequence ends, the watchdog:
   - logs one error line `stop did not end in time, exiting` with the current step and the limit;
   - writes the stacks of all goroutines to `logs/memortex-stop-dump.txt` in the data folder
     (the file is replaced each time, at most 1 MiB) and logs the file name; a write error is
     logged and does not stop the exit;
   - removes `run.json` (best effort);
   - ends the process with exit code 1 (`ExitFailure`). The operating system then frees `run.lock`.
4. A stop sequence that ends in time stops the watchdog. Nothing more is logged, and the exit
   code does not change.
5. A second signal during the stop still gives the forced stop, as before.
6. The dump holds only goroutine stacks (function names, source lines). The log lines hold no
   collected text and no error text of a collected file.
7. A test-only environment variable `MEMORTEX_TEST_STOP_LIMIT` (a Go duration) replaces the
   limit, as `MEMORTEX_TEST_SLOW_STOP` does for the delay. It is not a user setting.

## Plan

1. Add the watchdog type with red unit tests (fake exit function, short limit).
2. Wire the watchdog and the step log lines into `runDaemonWith`; add the test-only variable.
3. Add an end-to-end test with the real program: a slow stop longer than the limit ends with
   exit code 1, the dump file exists, and a second daemon can take the lock.
4. Describe the behavior in `docs/setup.md`.

## Out of Scope

- A fix of the blocked step itself. It is not known yet; the dump of the next hang shows it.
- Time limits inside `apiHandle.stop` and `stopWatchers()`.
- Changes of the tray. The tray already shows "Another daemon is already running (the lock is
  held)" when the lock is held. An action that ends a stuck process stays in issue #107 / #50.
- A `memortex stop` command (issue #47).

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
