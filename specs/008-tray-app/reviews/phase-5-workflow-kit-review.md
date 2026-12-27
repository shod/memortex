# Code Review: Phase 5

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T038–T041, User Story 3: open the interface from the tray)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known and accepted on this host (not findings): `TestSchedulerIdleWithoutSources` in
`cmd/memortex` fails only because a real daemon holds port 47821; `-race` cannot run (cgo off).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `memortex-panel open` runs with a visible console window on Windows

- **Category**: Spec compliance
- **File**: `internal/tray/launcher.go:119`
- **Problem**: `contracts/panel-open.md` ("What the tray does") and research R9 say the tray starts
  `memortex-panel open` "detached, without a window". `runPanelCommand` uses a plain
  `exec.CommandContext` with no `SysProcAttr`. `memortex-tray` is a GUI-subsystem program
  (`-H=windowsgui`, R13), so Windows gives the console program `memortex-panel` a new console window.
  A console window flashes on each "Open interface" click. `StartDaemon` already avoids this through
  `platform.StartDetached` (`HideWindow` + `CREATE_NO_WINDOW`, `internal/platform/process_windows.go:40`).
- **Recommendation**: Give the panel command windowless process attributes from `internal/platform`
  (for example a `platform.HiddenAttr()` helper with `HideWindow: true` and `CREATE_NO_WINDOW` on
  Windows, nil on others). Keep the wait and the stderr capture.

### [WARNING] The 10 s panel timeout does not bound the wait when a child keeps stderr open

- **Category**: Correctness
- **File**: `internal/tray/launcher.go:119-121`
- **Problem**: `cmd.Stderr` is a `bytes.Buffer`, so Go copies stderr through a pipe. `cmd.Run`
  waits until that pipe closes. Per the contract, `memortex-panel open` starts the panel server in the
  background. If the server inherits the stderr handle, the pipe never closes. The context kill ends
  only `memortex-panel open`, and without `cmd.WaitDelay` `Wait` keeps waiting for the copy. The
  `doOpenUI` goroutine then never ends, no message shows, and `Controller.Stop` (which waits on
  `c.wg`) can hang on exit. This breaks the "at most 10 s" rule of R9 / FR-041.
- **Recommendation**: Set `cmd.WaitDelay` (for example 1–2 s) in `runPanelCommand`, so `Wait`
  returns after the deadline even when a grandchild holds the pipe. Add a test with a fake that
  blocks, or document the handle rule in `contracts/panel-open.md` for feature 009.

### [WARNING] The `OpenTUI` overrides (FR-042) have no test

- **Category**: Test quality
- **File**: `internal/tray/launcher.go:178`
- **Problem**: T039 asks for "`OpenTUI` with the same overrides", and FR-042 asks that the TUI gets
  the same address and token settings as the tray. The tests check only that the controller passes
  the TUI path to `fakeLauncher.OpenTUI` (`internal/tray/openui_test.go:250`). Nothing checks that
  `platformLauncher.OpenTUI` passes `--config` / `--data-dir`, or that empty overrides are skipped.
  The panel side has this test (`TestOpenPanelRunsWithOverrides`, `TestPanelOpenArgsSkipEmptyOverrides`).
- **Recommendation**: Move the TUI argument list into a pure function (see the maintainability
  INFO below) and add a table test for it, like `panelOpenArgs`.

### [INFO] Possible zombie process per TUI open on Linux

- **Category**: Correctness
- **File**: `internal/platform/terminal.go:84`
- **Problem**: Possible issue: `StartInNewConsole` calls `cmd.Process.Release()` and never waits.
  On Unix, `Release` does not reap the child. When the terminal emulator exits, it stays a zombie
  until `memortex-tray` exits. Each "Open interface" click can add one.
- **Recommendation**: Reap the child in a goroutine (`go cmd.Wait()`) on non-Windows systems, or
  start it through a double fork. Windows is not affected.

### [INFO] Possible failure with common Linux terminal settings

- **Category**: Correctness
- **File**: `internal/platform/terminal.go:55`
- **Problem**: Possible issue: `$TERMINAL` often holds a command with arguments (for example
  `kitty --single-instance`); `lookPath` of the full string then fails and the user gets
  `ErrNoTerminal`. Also `gnome-terminal -e` (line 62) takes one quoted string, not separate
  arguments, so `--config <path>` may be lost when `x-terminal-emulator` points to it. Linux is a
  CI/test platform (constitution X), so the impact is low.
- **Recommendation**: Document the limitation, or split `$TERMINAL` on spaces before `lookPath`.

### [INFO] The panel stderr line goes to the log without redaction

- **Category**: Security
- **File**: `internal/tray/controller.go:307`
- **Problem**: Possible issue: the first stderr line of `memortex-panel open` goes into `c.log.Warn` and
  into the user message. The contract makes feature 009 responsible for keeping the token out of that
  line, and the tray tests use a fake error only. A buggy panel build could put the login URL into
  the tray log (FR-053, constitution II).
- **Recommendation**: Optional defense in depth: drop the line when it contains `login?t=` or pass it
  through `internal/redact` before the log and the message.

### [INFO] The panel timeout test is weak

- **Category**: Test quality
- **File**: `internal/tray/openui_test.go:109`
- **Problem**: `TestOpenPanelTimeoutIsError` checks only `err != nil`. The fake returns
  `context.DeadlineExceeded` while the context is still live, so the `ctx.Err() != nil` branch
  (`internal/tray/launcher.go:168`) and the text "the panel did not answer in time" have no test.
- **Recommendation**: Let the fake wait for `ctx.Done()` with a short test timeout (inject the
  timeout), and assert the message text.

### [INFO] Override arguments are built in two places

- **Category**: Maintainability
- **File**: `internal/tray/launcher.go:178-186`
- **Problem**: `OpenTUI` repeats the `--config` / `--data-dir` logic of `panelOpenArgs`
  (`internal/tray/launcher.go:101`). A later flag must be added in both places.
- **Recommendation**: Extract one `overrideArgs(platform.Overrides) []string` and use it in both.

## Positives

- The interface choice (panel, else TUI, else message) matches `data-model.md` §Interface choice and
  FR-040/FR-043; the "nothing found" message merges both search lists without duplicates.
- A panel failure does not fall back to the TUI, as US3 scenario 2 asks; tests cover it.
- `NewConsoleCommand` is a pure function with injected `getenv` / `lookPath` and a clear table test
  for Windows and Linux; the OS-specific part sits in small build-tagged files (constitution X).
- The panel open runs in its own goroutine with a context deadline, so the render loop never blocks.
- Token checks exist on the command line, in the error text, in messages and in the log.
- Test-first order is kept: T038/T039 red commits before T040/T041.

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/008-tray-app/reviews/phase-5-workflow-kit-review.md
