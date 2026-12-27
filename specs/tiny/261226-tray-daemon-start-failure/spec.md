# Tiny Fix: Tray reports a daemon that stops right after start

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/tray-daemon-start-failure
**Scope**: small

## What

"Start daemon" and "Restart daemon" in the tray send the start command and check nothing after it.
When the daemon exits at once (for example `store: schema version is newer than this build`), the
user sees no reason. The tray must check the daemon after the start and show a message (issue #50).

## Root Cause

`internal/tray/restart.go`, `launchDaemon`: it returns right after `StartDaemon` succeeds.
`platformLauncher.StartDaemon` starts a detached process and releases it, so an early exit gives
no error. The daemon writes the reason only to `logs/memortex.log`.

Reproduce in a test: the fake launcher starts the program, the lock stays free and `Status` keeps
failing. Today the tray shows no message.

## Context

| File | Role |
|------|------|
| `internal/tray/restart.go` | Change — check after the start command |
| `internal/tray/restart_test.go` | Change — regression tests |
| `docs/setup.md` | Change — what the message means |
| `CHANGELOG.md` | Change — entry under `[Unreleased]`, Fixed |
| `internal/tray/helpers_test.go` | Context — fake launcher, daemon and clock |
| `internal/app/run.go` | Context — the daemon holds the run lock for its whole life |

## Requirements

1. After a successful start command, the tray checks the daemon every `restartPoll` for at most 10 s.
2. When `Status` answers, the check ends with no message.
3. When the lock was held after the start and is free again, the daemon has stopped: the tray shows
   one message at once.
4. When the 10 s end, the lock is free and `Status` does not answer, the tray shows the same message.
5. When the 10 s end and the lock is held, the daemon still starts (a long migration) or its API is
   off: the tray shows no message and writes one log line.
6. The message is a fixed text. It says that the daemon stopped after the start, names
   `memortex.log` and the menu item "Open logs", and tells the user to run `memortex run` in a
   terminal when the log shows no error. It holds no token and no text from the log.
7. The check applies to "Start daemon" and "Restart daemon". A tray exit ends the check at once
   and shows no message.

## Plan

1. Add red regression tests with the fakes.
2. Add the check to `launchDaemon`.
3. Update the user documentation and the changelog.

## Out of Scope

- The last ERROR line of `memortex.log` in the message (optional in #50): the tray must not link
  `pkg/redact`, so it cannot show log text safely.
- A special message for a newer schema (optional in #50): the log names this reason.
- A daemon that stops later than 10 s after the start.
- Issue #47 (`memortex stop`): a separate change.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
