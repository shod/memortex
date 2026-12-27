# Code Review: Phase 5

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T027–T030, User Story 3 "Clean stop without lost or stuck work")
**Files reviewed**: 6
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `cmd/memortex/stop_test.go`, `internal/app/lifecycle.go`, `internal/app/lifecycle_test.go`,
`internal/app/run.go`, `internal/app/run_lock_test.go`, `specs/002-daemon-runtime/contracts/config.md`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A stop signal during the store open or the start recovery gives exit 1, not a clean exit

- **Category**: Correctness
- **File**: `internal/app/run.go:216` (also `internal/app/run.go:225`, `internal/app/lifecycle.go:96`)
- **Problem**: The start-up checks `ctx.Err()` only at two points (after the lock, after the log open). `store.Open(ctx, ...)` runs `PingContext` and `migrate` with the same ctx, and `Lifecycle.Start` runs `RequeueProcessing(ctx)`. If the first signal arrives while these run (a migration on a large store can take time), they fail with `context.Canceled`. The daemon then logs "store open failed" / "start failed", prints an error to stderr and returns `ExitFailure`. The spec edge case ("A stop signal comes during start-up (before the store is open): the daemon exits cleanly") and FR-017 (exit code 0 on a stop signal) expect `ExitOK` without an error message. The store itself stays consistent (the migration and the requeue roll back), so this is not data loss.
- **Recommendation**: After a failed `store.Open` or `lc.Start`, check `errors.Is(context.Cause(ctx), errStopSignal)` (or `ctx.Err() != nil`). In that case, close what is open and return `ExitOK` with no stderr message. Add a unit test that cancels ctx from a store-open hook or from the recovery step.

### [INFO] Implementation differs from the literal text of T029 and T030

- **Category**: Spec compliance
- **File**: `internal/app/lifecycle.go:95`, `internal/app/run.go:76`
- **Problem**: T029 says "move the `run` body from `run.go` into `Lifecycle.Run(ctx)`". The code adds `Lifecycle.Start`/`Lifecycle.Stop` and keeps the body in `runDaemonWith`. T030 says `signal.NotifyContext`; the code uses `signal.Notify` with a channel. The second choice is needed to detect the second signal (FR-018) and is reasonable. The first one is a design change that T036 (scheduler wiring) depends on.
- **Recommendation**: Possible doc drift only. Update the T029/T030 text in `tasks.md` (or `plan.md`) so that later phases do not look for `Lifecycle.Run`.

### [INFO] A runner failure is only logged; the daemon stays "ready" with no work

- **Category**: Correctness
- **File**: `internal/app/lifecycle.go:114`
- **Problem**: Possible problem. If `runner.Run` returns an error other than `context.Canceled`, the goroutine logs "runner failed" and ends. The daemon keeps running and reports a healthy state, but no job runs. With `idleRunner` this cannot happen; with the scheduler from T036 it can.
- **Recommendation**: Decide in Phase 6 if a runner failure must stop the daemon (cancel the run context with a cause and exit non-zero) or must be visible in `status`.

### [INFO] The second-signal subprocess test does not check the "forced stop" log record

- **Category**: Test quality
- **File**: `cmd/memortex/stop_test.go:226`
- **Problem**: T030 asks for "a second signal → log `forced stop` and `os.Exit(130)`". `TestStopSecondSignalExits130` checks only exit code 130 and the time. The log record and the stderr line are not checked, and `TestWatchSignals` uses a fake `forced` function.
- **Recommendation**: After the exit, assert that the last log record has `msg="forced stop"` (or that stderr contains `forced stop`).

### [INFO] Only the first early-stop checkpoint has a test

- **Category**: Test quality
- **File**: `internal/app/run_lock_test.go:253`
- **Problem**: `TestRunDaemonSignalBeforeStore` cancels ctx before the call, so `runDaemonWith` returns at the check after the lock (`internal/app/run.go:178`). The second check after the log open (`internal/app/run.go:210`) and the store-open window (see the WARNING) have no test.
- **Recommendation**: Optional. Add a case that cancels ctx between the steps, for example through a test hook.

### [INFO] Comment of `runHooks.logger` does not match the code

- **Category**: Maintainability
- **File**: `internal/app/run.go:49`
- **Problem**: The comment says the forced-stop path "prints to stderr only while it is still nil". The forced function at `internal/app/run.go:80-85` always prints `memortex: forced stop` to stderr, also when the logger is set.
- **Recommendation**: Change the comment (for example "logs to it when it is set and always prints to stderr"), or print to stderr only when the logger is nil.

## Positives

- `Lifecycle.Stop` follows research R7 exactly: cancel, wait up to `ShutdownTimeout`, requeue with a 2 s timeout, close the store; a second call does nothing; a requeue failure is logged, not returned.
- The stop requeue uses `context.WithoutCancel(ctx)`, so it still runs after the signal context is cancelled.
- `Start` requeues `processing` segments before the runner starts and logs the count (FR-016); `attempts` stays unchanged.
- The lifecycle tests are strong: they check call order, the jobs-context state at `Wait`, the segment state at `Wait`, abandonment of a stuck job, the closed store, and the rollback of an uncommitted transaction (FR-017).
- The subprocess tests cover SC-003 (20 kill/restart rounds) and SC-004 (stop time and the last `stopped` record with `reason=signal`) on the real binary.
- `watchSignals` is a small pure function with a unit test; the signal channel has a buffer of 2, so a fast second signal is not lost.
- The test-only `MEMORTEX_TEST_SLOW_STOP` variable is documented in `contracts/config.md`, like `MEMORTEX_TEST_TICK`.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/002-daemon-runtime/reviews/phase-5-workflow-kit-review.md
