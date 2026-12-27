# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: `specs/tiny/261226-log-slow-write-transactions`
**Scope**: `git diff fix/log-slow-write-transactions...HEAD`
**Files reviewed**: 7
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] No test guards requirement 2 (the wait for the connection does not count)

- **Category**: Test quality
- **File**: `internal/store/timedtx_test.go:105`
- **Problem**: The code is correct: it reads the clock after `BeginTx` returns
  (`internal/store/timedtx.go:42`). But no test fails when this order changes. The reviewer moved
  the first clock read before `BeginTx` in a temporary build overlay, and all tests of this change
  still passed. With that bug, an operation that only waits gets a warning, so the log names the
  wrong operation. That is the main purpose of the change.
- **Recommendation**: Add a test in which the clock function records `s.db.Stats().InUse` on each
  read. Assert that the value is 1 on the first read of `beginTimed`. This test needs no real wait
  and no goroutine.

### [INFO] The rollback path is tested only through the helper

- **Category**: Test quality
- **File**: `internal/store/timedtx_test.go:152`
- **Problem**: `TestSlowTransactionOperations` runs only the success path of the three store methods.
  Requirement 3 (a failed transaction is measured too) is tested only on `beginTimed`. The current
  `defer done()` calls are correct, and requirement 6 does not ask for more.
- **Recommendation**: Optional. Add one case in which a store method fails after the transaction
  starts, for example `ApplyCardResult` with an unknown item.

### [INFO] Possible: a lock of another process counts as time of the operation

- **Category**: Correctness
- **File**: `internal/store/timedtx.go:42`
- **Problem**: Possible. The store opens deferred transactions, so SQLite takes the write lock at the
  first write, after the clock starts. If another process holds the lock, the wait (up to the
  `busy_timeout` of 5 s) is part of `duration_ms`. The warning is still true, because the operation
  holds the only connection, but the operation is not the root cause. The daemon is normally the
  only writer, so this case is rare.
- **Recommendation**: No code change is necessary. Optionally add one sentence to the comment of
  `beginTimed`.

## Positives

- All seven requirements have code. The three methods keep their error texts and commit behavior.
- The daemon passes its logger to the write store (`internal/app/run.go:452`), so the warning
  reaches the daemon log.
- The log line holds only a constant operation name and a duration. A test checks the exact set of
  attributes and looks for card text.
- The tests use an injected clock with an explicit UTC time and do not wait.
- The tests fail for a wrong operation name and for `>=` in place of `>` (checked with overlays).

## Checks run by the reviewer

- `go test ./internal/store/ -run 'TestBeginTimed|TestSlowTransaction'`: pass.
- `golangci-lint run ./internal/store/...`: 0 issues.
- Not run: the full test suite and `mise run check`. The phase CHECKS cover them.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/tiny/261226-log-slow-write-transactions/reviews/phase-1-workflow-kit-review.md
