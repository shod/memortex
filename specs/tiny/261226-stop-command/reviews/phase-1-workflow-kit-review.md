# Code Review: Phase 1

**Date**: 2026-12-27
**Feature**: specs/tiny/261226-stop-command
**Scope**: git diff feat/stop-command...HEAD
**Files reviewed**: 12
**Rules loaded**: memortex-review
**Rules not loaded**: none

The review is a read of the code. It did not run the tests.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Two cancel branches have no test

- **Category**: Test quality
- **File**: `internal/app/stop_cli.go:93`
- **Problem**: `stopCommand` has a branch for a cancel during the request (line 93) and a branch
  for a cancel before the request (line 86). No test reaches them. In `TestStopCommandCancelled`
  and `TestStopCommandInterrupt` (`internal/app/stop_cli_test.go:265` and `:282`) the fake request
  cancels the context but returns `nil`, so both tests reach only the branch in `stopWait`.
  If a later change removes line 93, all tests still pass, and `Ctrl+C` during the request gives
  the raw text `context canceled` or, with a free lock, exit code 5.
- **Recommendation**: Add two cases. In one, the fake request cancels the context and returns
  `ctx.Err()`; expect exit code 1 and `may have been sent`. In the other, the context is cancelled
  before the call; expect exit code 1, `no stop request was sent` and 0 requests.

### [INFO] A request timeout shows a raw error text

- **Category**: Correctness
- **File**: `internal/app/stop_cli.go:147`
- **Problem**: When the API accepts the connection but does not answer in 5 s, the client returns
  an error that wraps `context.DeadlineExceeded`, not `ErrNotRunning`. The user sees the raw
  `context deadline exceeded` text. The request can have reached the daemon, but the message does
  not say this. The exit code 1 and the manual hint are correct, and requirement 5 allows the raw
  text for "other error".
- **Recommendation**: Map `context.DeadlineExceeded` to a text such as "the API did not answer in
  time; the daemon can still be stopping".

### [INFO] The message names the daemon when another command holds the run lock

- **Category**: Correctness
- **File**: `internal/app/stop_cli.go:149`
- **Problem**: `backfill-projects` (`internal/app/backfill.go:45`) and an in-process `exchange`
  (`internal/app/exchange_cli.go:126`) take the same run lock. If `stop` runs at that time, it
  prints that the daemon runs and that the user can end the process. No daemon runs then, and the
  hint can lead the user to end a command that writes to the store. `exchangeInProcess` checks
  `run.json` to tell the two cases apart. The time window is small, and the text follows
  requirement 5.
- **Recommendation**: When the lock is held and `run.json` does not exist, say that another
  memortex command can hold the lock and that the user can try again.

### [INFO] The exit code lists do not include code 3

- **Category**: Maintainability
- **File**: `docs/installation.md:240`
- **Problem**: `stop` has `needsConfig: true`, so a config error gives exit code 3 (`ExitConfig`)
  before the command starts. The table lists only 0, 5, 1 and 2. The lists in `docs/features.md`,
  `docs/release-policy.md`, `docs/prd.md` and `CHANGELOG.md` also do not name code 3. In addition,
  the causes of code 1 (line 247) do not include a failed lock check or another request error.
- **Recommendation**: Add a row for code 3 to the table in `docs/installation.md`, and complete the
  causes of code 1.

## Positives

- The run lock is the proof of the stop. The command does not trust `run.json` or the API answer.
- The wait uses `config.StopLimit`, the same formula as the daemon and the tray.
- A failed probe during the wait does not count as a free lock, and a test guards this.
- The end-to-end tests use the real program, a free loopback port and the missing LLM command.
  They cover the stop, the second stop and the daemon with the API off.
- The unit tests check that no output holds the API token, also with the real request path.
- The docs explain that `memortex stop` keeps the `memortex mcp` processes, and they keep the
  other ways to stop the daemon.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/tiny/261226-stop-command/reviews/phase-1-workflow-kit-review.md
