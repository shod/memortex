# Tiny Fix: Tray restart waits for the daemon stop limit

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/tray-restart-wait-stop-limit
**Scope**: small

## What

The tray "Restart daemon" action waits only 15 seconds for the daemon to stop. The daemon can
need its whole stop limit (`3 x shutdown_timeout + 15 s`, 45 s by default) and then exits on its
own (PR #121). The tray must wait for that limit and then start the daemon. This is the tray part
of issue #107.

## Root Cause

`internal/tray/restart.go`, `restartDaemon`: the constant `restartWait = 15 * time.Second` is
shorter than the daemon stop limit (`stopLimit` in `internal/app/stopguard.go`). When a stop step
is slow, the tray shows "The daemon did not stop within 15 seconds" and starts nothing. The daemon
exits some seconds later, and no daemon runs.

Reproduce in a test: the fake launcher holds the lock for 40 s of fake clock time after
`Shutdown`, then frees it. Today the tray shows the timeout message and does not call `StartDaemon`.

## Context

| File | Role |
|------|------|
| `internal/tray/restart.go` | Change — wait from the controller, new message texts |
| `internal/tray/controller.go` | Change — `restartWait` field of `Controller` |
| `internal/tray/main.go` | Change — set the wait from the resolved config |
| `internal/config/config.go` | Change — `StopLimit`, one formula for the daemon and the tray |
| `internal/app/stopguard.go` | Change — `stopLimit` calls `config.StopLimit` |
| `internal/tray/restart_test.go`, `internal/tray/main_test.go` | Change — regression and wiring tests |
| `internal/config/config_test.go` | Change — test of `StopLimit` |
| `internal/tray/helpers_test.go` | Context — fake shell, launcher and clock |

## Requirements

1. The restart waits for `config.StopLimit(shutdown_timeout) + 10 s` (exit grace of the daemon
   watchdog plus a margin). A zero or negative `shutdown_timeout` counts as the default.
2. When the daemon stops inside this wait, the tray starts it one time and shows no message.
3. When the wait ends, the tray shows one message that names the real wait in seconds and tells
   the user to choose "Start daemon" later. It starts nothing.
4. When "Start daemon" finds the lock held, the message says that a daemon process still runs,
   that a daemon which stops ends on its own, and that the user can try again.
5. The daemon and the tray use the same formula (`config.StopLimit`); the daemon limit does not change.
6. A test fails when `Main` does not pass the configured wait to the controller.
7. Messages hold no token and no text from files.

## Plan

1. Add red tests for the restart wait and the `Main` wiring, with the stubs they need to compile.
2. Add `config.StopLimit` with a test; make `stopLimit` in `internal/app` call it.
3. Use the controller wait in `restartDaemon`, set it in `Main`, change the two messages.

## Out of Scope

- The cause of the daemon hang (bug 1 of #107): it needs a goroutine dump from a real hang.
- A tray action that ends a stuck daemon process.
- Issue #50 (the daemon exits right after start).

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
