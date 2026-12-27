# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261226-tray-restart-wait-stop-limit
**Scope**: git diff fix/tray-restart-wait-stop-limit...HEAD
**Files reviewed**: 8
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] No test checks the new message texts of requirements 3 and 4

- **Category**: Test quality
- **File**: `internal/tray/restart_test.go:310`
- **Problem**: `TestStartDaemonLockHeld` checks only that one message is not empty. It passes with
  the old text "Another daemon is already running" too, so requirement 4 of the spec (the message
  says that a daemon process still runs, that a stopping daemon ends on its own, and that the user
  can try again) has no test that goes red. `TestRestartTimeoutNoStart`
  (`internal/tray/restart_test.go:233`) checks "85 seconds", but not the hint to choose
  "Start daemon" later (requirement 3).
- **Recommendation**: Assert a stable part of each text: for example `still runs` and `Try again`
  in `TestStartDaemonLockHeld`, and `Start daemon` in `TestRestartTimeoutNoStart`.

### [INFO] Possible mismatch between the tray wait and the limit of the running daemon

- **Category**: Correctness
- **File**: `internal/tray/main.go:136`
- **Problem**: The tray computes the wait one time at its start, from its own resolved config.
  The running daemon can use another `shutdown_timeout` (the file changed after the tray start,
  or the daemon started with other options). The tray wait is then possibly shorter than the
  daemon stop limit, and the old symptom returns. The new timeout message tells the user what to
  do, so the effect is small.
- **Recommendation**: Accept it for this fix, or note it in issue #107. A later change can read
  the limit from the daemon status.

### [INFO] `restartMargin` is not tied to the exit grace of the daemon watchdog

- **Category**: Maintainability
- **File**: `internal/tray/restart.go:27`
- **Problem**: `restartMargin` (10 s) must stay larger than `stopExitGrace` (5 s) in
  `internal/app/stopguard.go:21`. Only a comment links the two values. A later change of the
  grace time possibly makes the tray wait too short, and no test fails.
- **Recommendation**: Name `stopExitGrace` in the comment of `restartMargin`, or move the grace
  value to `internal/config` next to `StopLimit` and build the margin from it.

## Positives

- All 7 requirements have code. `restartWaitFor` gives `StopLimit + 10 s`, and a zero or negative
  timeout counts as the default, also in the fallback config path of `Main`.
- The wiring is real: `Main` sets `Controller.restartWait` (`internal/tray/main.go:136`), and
  `TestMainSetsRestartWait` fails when that line is missing (85 s from `shutdown_timeout = "20s"`).
- The daemon and the tray share one formula (`config.StopLimit`); the daemon limit did not change
  and `TestStopLimit` fixes the values. No new package dependency was needed.
- `TestRestartSlowStopStartsDaemon` reproduces the bug of the spec with the fake clock: no real
  wait, no real program, and it fails with the old 15 s constant.
- The messages hold only a number of seconds and fixed text; `noToken` still checks them.
- The comments of `restartDaemon` and of the `restartWait` field match the new behavior.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/tiny/261226-tray-restart-wait-stop-limit/reviews/phase-1-workflow-kit-review.md
