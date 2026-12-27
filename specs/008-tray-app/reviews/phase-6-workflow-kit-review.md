# Code Review: Phase 6

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (T042–T047, User Story 4: quit the tray app; tray autostart commands)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known and accepted, not reported: `TestSchedulerIdleWithoutSources` in `cmd/memortex` fails only
because a real daemon holds port 47821 on the review host; `-race` cannot run (cgo off).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 1 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **5** |

## Must fix (CRITICAL)

1. Exit click self-deadlocks the controller loop on Windows — `internal/tray/controller.go:266`

## Findings

### [CRITICAL] Exit click self-deadlocks the controller loop on Windows

- **Category**: Correctness
- **File**: `internal/tray/controller.go:266` (with `internal/tray/shell_systray.go:174`, `:197-200`)
- **Problem**: `click` runs on the controller loop goroutine (`controller.go:244`) and calls
  `sh.Quit()` directly. In `fyne.io/systray` v1.12.2 on Windows, `Quit()` → `quit()` posts
  `WM_CLOSE` and then calls `runSystrayExit()` **synchronously** (`systray_windows.go:951-966`).
  So `onExit` runs on the same loop goroutine: `s.stopped(); c.Stop()`. `Stop` cancels the context
  and then calls `c.wg.Wait()`, which waits for the loop goroutine itself. This wait never ends.
  T047 asks for a "clean stop"; the real path never returns from `Stop`. The process usually still
  ends, because the main thread leaves `nativeLoop` after `WM_QUIT` and `Main` returns. But
  `systrayExitCalled` is a plain `bool` that the main thread (`WM_DESTROY` handler) and the loop
  goroutine both read. `quit()` posts `WM_CLOSE` before it sets the flag. If both see `false`, both
  run `onExit`, the main thread also blocks in `wg.Wait()`, and the process hangs with no icon. That
  breaks US4 scenario 1 ("the tray app ends within 2 seconds"). The Ctrl+C path
  (`shell_systray.go:192`) is safe because it calls `Quit` from another goroutine.
- **Recommendation**: Do not call `Shell.Quit` on the loop goroutine. For example, run it in a new
  goroutine (`go sh.Quit()`) after the `CompareAndSwap`, or make `systrayShell.Quit` call
  `systray.Quit` asynchronously. Then update the fake shell so that `onQuit` can run synchronously
  (see the WARNING below), and add a test that fails with the synchronous model.

### [WARNING] The fake shell models Quit as asynchronous, which hides the deadlock

- **Category**: Test quality
- **File**: `internal/tray/exit_test.go:31`
- **Problem**: The rig says "systray.Quit is asynchronous: onExit runs once, on another goroutine"
  and runs `Stop` in a new goroutine. The real Windows `systray.Quit` calls `onExit` synchronously
  in the caller. The exit tests therefore pass while the production path deadlocks (finding above).
- **Recommendation**: Make the exit rig call `r.c.Stop()` synchronously inside `onQuit`, as the real
  shell does on Windows. Keep the test with a timeout so a deadlock fails the test instead of
  hanging it.

### [WARNING] `--help` does not list the autostart commands

- **Category**: Spec compliance
- **File**: `internal/tray/main.go:35`
- **Problem**: `contracts/cli.md` lists `memortex-tray install-autostart [...]` and
  `memortex-tray uninstall-autostart [...]` in the command synopsis. `usageText` still shows only
  `memortex-tray [--config <path>] [--data-dir <path>]`. A user who runs `memortex-tray --help` cannot
  find the new commands (FR-054, spec US4 scenarios 3–4).
- **Recommendation**: Add the two commands to `usageText`, matching the contract synopsis.

### [INFO] Comment states a false reason for the Quit guard

- **Category**: Correctness
- **File**: `internal/tray/controller.go:79`
- **Problem**: The comment says "the real systray panics on a double Quit". In v1.12.2,
  `systray.Quit()` is guarded by `quitOnce.Do(quit)`, so a second call does nothing. The guard is
  still useful (it stops new actions), but the stated reason is wrong and can mislead a later fix.
- **Recommendation**: Change the comment: the guard makes Exit idempotent and stops new actions
  while the tray closes.

### [INFO] Possible: config error shown instead of "not supported" on non-Windows

- **Category**: Spec compliance
- **File**: `internal/tray/autostart.go:67`
- **Problem**: Possible. `runAutostart` resolves the config (`autostartValueName`) before it calls
  the backend. On a non-Windows system with a broken config or no default paths, the command prints
  the config error, not "autostart: not supported on this platform" as FR-054 asks. The exit code
  is still 1. The daemon command has the same order, so this is consistent with feature 002.
- **Recommendation**: Optional. Check `ErrUnsupported` first (for example with `Status`) or accept
  the current order and note it in the contract.

### [INFO] No test for relative `--config` / `--data-dir` paths

- **Category**: Test quality
- **File**: `internal/tray/autostart_test.go:507`
- **Problem**: All autostart tests pass absolute paths (`t.TempDir()`). Nothing checks that
  `absPath` turns a relative path into an absolute one in the registry command and in the value
  name hash, which the contract requires ("abs path") because the logon start has another working
  folder.
- **Recommendation**: Add a case with a relative `--data-dir` and compare with
  `filepath.Abs` of that path.

### [INFO] Sleep-based negative checks in the exit tests

- **Category**: Test quality
- **File**: `internal/tray/exit_test.go:81`, `internal/tray/exit_test.go:100`
- **Problem**: The tests wait a fixed 20 ms and then assert that nothing else happened (no more
  daemon calls, no second Quit). On a slow CI machine such a check can pass without real proof.
- **Recommendation**: Optional. Accept as is, or wait on an explicit signal (for example, the loops
  have stopped) before the negative assertion. The second case already waits on `x.stopped`.

### [INFO] Duplicated data-folder and config-fallback logic

- **Category**: Maintainability
- **File**: `internal/tray/autostart.go:122`, `internal/tray/autostart.go:142`, `internal/tray/autostart.go:159`
- **Problem**: `isDefaultDataDir` and `absPath` copy the same functions from
  `internal/app/autostart.go`, and the "default paths" fallback in `autostartValueName` copies
  `internal/tray/main.go:91-98`. The tray cannot import `internal/app` (FR-002), so a copy is
  understandable, but three copies can drift.
- **Recommendation**: Optional. Move `isDefaultDataDir` / `absPath` into `internal/config` or
  `internal/platform` and share the config fallback inside `internal/tray` with one helper.

## Positives

- Test-first order is kept: red commits T042–T044, then green commits T045–T047.
- `TrayValueName` and `TrayCommand` reuse the hash and quoting rules through small helpers
  (`valueNameWithBase`, `overrideArgs`), so the daemon and tray records cannot diverge.
- `TestTrayValueNameNeverEqualsDaemon` guards the collision rule from research R12.
- The autostart commands skip the tray lock and the shell, and accept flags before and after the
  subcommand; both paths have tests.
- Exit makes no `Shutdown` call, and the tests check this, so the daemon keeps running (US4 scenario 2).
- Error paths (`ErrNotInstalled`, `ErrUnsupported`, executable lookup failure) have tests with exact
  output checks.

REVIEW_RESULT: critical=1 warning=2 info=5 report=specs/008-tray-app/reviews/phase-6-workflow-kit-review.md

## Follow-up

- CRITICAL (exit deadlock): fixed in `4da0cf6`. `systrayShell.Quit` now calls `systray.Quit` in a new goroutine.
- WARNING (usage text): fixed in `4da0cf6`. The usage text lists `install-autostart` and `uninstall-autostart`.
- INFO (comment about a panic on a double Quit): fixed in `4da0cf6`.
- WARNING (the fake shell runs `onExit` in a new goroutine): open.
