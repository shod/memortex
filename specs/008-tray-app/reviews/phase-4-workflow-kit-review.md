# Code Review: Phase 4

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T021–T037, User Story 2: control the daemon from the tray menu)
**Files reviewed**: 34
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context noted by the caller and not reported as findings:

- `TestSchedulerIdleWithoutSources` in `cmd/memortex` fails on this host only because a real daemon holds port 47821.
- `-race` cannot run (cgo off). The race in finding 1 was found by reading the code, not by the race detector.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A fast second "Restart daemon" / "Start daemon" click can start a second sequence

- **Category**: Correctness
- **File**: `internal/tray/controller.go:286` (with `internal/tray/restart.go:58`, `internal/tray/restart.go:108`)
- **Problem**: `click` checks `viewMenu(s)` for the enabled flag, then starts `daemonAction` on a goroutine. `Busy` changes only when that goroutine sends `BusyChanged` through `c.in`, and the loop `select` picks between `in` and `sh.Clicks()` at random. So a second click that is already queued in `Clicks()` can pass the enabled check before `BusyRestarting` reaches the state. Then two `restartDaemon`/`startDaemon` sequences run at the same time: two `Shutdown` calls, two polls, and two `launchDaemon` calls that can both see the lock free and both call `StartDaemon`. FR-028 says only one restart or start runs at a time. The daemon's own lock probably stops the second process, but the tray still breaks the rule and can show a false error message.
- **Recommendation**: Mark the action as busy inside the loop before the goroutine starts. For example, apply `Reduce(state, BusyChanged{...})` synchronously in `click` (return the new state), or guard `daemonAction` with an `atomic.Bool` / `sync.Mutex` `TryLock`. Add a test that queues two clicks before the loop runs (`TestRestartSecondClickIgnored` at `internal/tray/restart_test.go:116` waits until the item is disabled, so it does not cover this window).

### [WARNING] `RequestStop` logs "stop requested" on every call; the contract says one line

- **Category**: Spec compliance
- **File**: `internal/app/api.go:112`
- **Problem**: `contracts/shutdown-api.md` says: "The daemon log has one line `stop requested` with `reason=api`" and a second `POST /shutdown` "never starts a second stop". The cancel is idempotent, but the log line is written again for each request that reaches the handler before the listener closes. The comment at `internal/app/api.go:106` even says "A repeated call logs again". `TestAPIDaemonShutdownRoute` sends two requests but accepts any number of lines.
- **Recommendation**: Log only on the first call (for example a `sync.Once` or an `atomic.Bool` in `stopRequester`, which then needs a pointer receiver). Make the test count exactly one `stop requested` line.

### [WARNING] `nearestExisting` duplicates `platform.NearestExistingDir` with different behavior

- **Category**: Maintainability
- **File**: `internal/tray/controller.go:354` (used at `internal/tray/controller.go:344`)
- **Problem**: T027/T034 define `platform.NearestExistingDir` for the "log folder does not exist yet" edge case, and T027 says "Open logs" → `OpenFolder(NearestExistingDir(State.LogDir))`. The tray adds its own copy instead. The two differ: the platform version returns `""` when no parent exists, the tray version returns the original path. This is a second way to do the same thing (checklist §6; constitution VIII "no abstraction without a second real use").
- **Recommendation**: Call `platform.NearestExistingDir` in `doOpenLogs` (the tray already imports `internal/platform` in `launcher.go`). When it returns `""`, show the message with the expected path (spec edge case). Delete `nearestExisting`.

### [INFO] Possible: Explorer window opens hidden because `StartDetached` sets `HideWindow`

- **Category**: Correctness
- **File**: `internal/platform/process_windows.go:40` (used by `internal/platform/open_windows.go:12`)
- **Problem**: `OpenFolder` on Windows reuses `StartDetached`, which sets `HideWindow: true` (`STARTF_USESHOWWINDOW` + `SW_HIDE`). This is right for the daemon. For `explorer.exe <dir>`, a new Explorer process can use the hidden show state for its folder window, so "Open logs" may open no visible window (US2 scenario 4). The automated tests only check the argument list, so this is not verified.
- **Recommendation**: Check "Open logs" by hand (quickstart §4). If the window is hidden, use a separate start for `OpenFolder` without `HideWindow` / `CREATE_NO_WINDOW`.

### [INFO] The restart wait accepts any `Status` error, not only a transport error

- **Category**: Spec compliance
- **File**: `internal/tray/restart.go:139`
- **Problem**: T028 says the poll waits "until `Status` fails with a transport error **and** `DaemonLockHeld()` is false". `daemonStopped` treats every error (for example a 401 or a 503 during the stop) as "no answer". The lock check still protects against a second daemon, so the impact is low.
- **Recommendation**: Check `errors.Is(err, apiclient.ErrNotRunning)` (or the client's transport error type), or update the task text to match the code.

### [INFO] A lock probe error counts as "lock free"

- **Category**: Correctness
- **File**: `internal/tray/launcher.go:93`
- **Problem**: `DaemonLockHeld` returns `false` when `ProbeLock` fails. During a restart this can end the wait early and start a new daemon while the old one still holds the lock. The new daemon's own lock retry then decides; the user sees no message. Probably acceptable, but it hides probe failures.
- **Recommendation**: Log the probe error at Debug/Warn level so a broken probe is visible.

### [INFO] "Open interface" clicks do nothing until Phase 5

- **Category**: Spec compliance
- **File**: `internal/tray/launcher.go:100`
- **Problem**: `OpenPanel` / `OpenTUI` return `errNotImplemented`, and `click` has no `MenuOpenUI` case, so the enabled "Open interface" item is silently ignored. This is planned (T041), so it is not a defect of this phase.
- **Recommendation**: Make sure Phase 5 (T041) removes `errNotImplemented` and adds the `MenuOpenUI` case.

## Positives

- `handleShutdown` writes and flushes the 202 answer before `RequestStop`, and the test proves the order with `rec.Flushed` at the moment of the stop call.
- The daemon stop reuses the existing cancel-cause path (`errStopRequest`), so `POST /shutdown` gets the same clean stop as the first signal, with exit code 0; the end-to-end test checks the lock, `run.json` and the log reason.
- `restartDaemon` looks for `memortex` before it stops the daemon, so a missing program never leaves the user without a daemon.
- The restart wait uses the fake clock and checks both "no answer" and "lock free" before the start (R8, FR-028).
- `ShowMessage` is non-blocking on both OS, with a test that replaces the blocking message box.
- Messages are built from error text and paths only; the action tests check that no message holds the token (FR-014, SC-005).
- The `log_dir` field is additive and `omitempty`, as `contracts/status-delta.md` requires.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/008-tray-app/reviews/phase-4-workflow-kit-review.md
