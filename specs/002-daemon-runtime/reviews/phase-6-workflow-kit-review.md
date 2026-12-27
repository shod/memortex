# Code Review: Phase 6

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T031–T037, commits ec8f32f..67c7366)
**Files reviewed**: 14
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: `go test -race` cannot run on this machine (no cgo). The concurrency of
`internal/app/scheduler/scheduler.go` was checked by reading the code: data races, deadlocks,
goroutine leaks and lost `Wait` counts.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **9** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Wait can return true while Run still starts a job (lost Wait count)

- **Category**: Correctness
- **File**: `internal/app/scheduler/scheduler.go:179-196` (with `:147-153`, `:276-297`, `:418`); `internal/app/lifecycle.go:184-199`
- **Problem**: `Wait` counts only jobs that `jobStarted` already counted. It does not know about a
  planning pass that is in progress in the `Run` goroutine. Sequence:
  1. `Run` is in `plan` (`:148`) or `handleTrigger` (`:153`), and `ListSources` (`:277`/`:306`) has already returned.
  2. `Lifecycle.Stop` calls `cancel()` (`lifecycle.go:185`) and then `runner.Wait` (`lifecycle.go:186`).
  3. `Wait` sees `running == 0` (`:184`) and returns `true` at once.
  4. `Stop` runs the requeue and `st.Close()` (`lifecycle.go:191-199`).
  5. `Run` continues to `start` → `jobStarted` (`:418`) and starts a job goroutine after `Wait` said "all jobs ended".
  Also, after the cancel, Go `select` (`:142-154`) picks a ready case at random, so a pending tick or
  trigger can start one more planning pass with the cancelled context. Today the damage is small:
  `execute` calls `StartSyncRun` with the cancelled context (`:431`), it fails, and the error is not
  logged (`:433`). But the `Wait` guarantee from contracts/scheduler.md ("true if all jobs ended") is
  not true, and the `Run` goroutine (and later a job factory, `:403`) can use the store after
  `Stop` closed it. Feature 004 jobs and factories that do work before they touch the context will
  be exposed to this.
- **Recommendation**: Make `Wait` also wait for `Run` to return (for example, `Run` closes a
  `done` channel after `waitIdle`; `Wait` waits for `done` or for "Run never started", with the same
  timer). As a second guard, check `ctx.Err()` in `start` before `jobStarted`, and check
  `ctx.Err()` at the top of `plan`/`handleTrigger`. Add a test: cancel while a planning pass is
  blocked in a hook, then check that `Wait` does not return `true` before the pass ends.

### [INFO] Run goroutine stays blocked forever when a job ignores the cancel

- **Category**: Correctness
- **File**: `internal/app/scheduler/scheduler.go:145`, `:201-212`; `internal/app/lifecycle.go:148-159`
- **Problem**: `waitIdle` has no timeout. When a job ignores the cancel, `Stop` abandons it after
  `ShutdownTimeout`, but the `Run` goroutine and the `Lifecycle.Start` goroutine stay blocked.
  This matches the "abandoned" design and the process exits soon, so it is a possible leak only in
  tests or in an embedding that keeps the process alive.
- **Recommendation**: Document it on `Run`, or let `Run` return after a bounded wait.

### [INFO] Trigger right after Lifecycle.Start can be dropped

- **Category**: Correctness
- **File**: `internal/app/scheduler/scheduler.go:137-139`, `:257-267`; `internal/app/lifecycle.go:148-149`
- **Problem**: `active` becomes true only inside the `Run` goroutine. A caller (features 007/008)
  that calls `Lifecycle.Scheduler().Trigger(id)` right after `Start` returns can lose the request
  without any log. A full queue (`:263-266`) also drops a request without a log. The doc comments
  say "dropped", so this is documented, but it is easy to miss.
- **Recommendation**: Set `active` in `New` or before `go Run`, or log a debug record when a
  request is dropped.

### [INFO] A built job is never rebuilt when the source config changes

- **Category**: Spec compliance
- **File**: `internal/app/scheduler/scheduler.go:394-413`
- **Problem**: The factory runs once per source state. A change of `config_json` or `namespace`
  (not of `kind`) keeps the old `Job` until the source is disabled or removed. FR-032 asks only for
  added, removed, enabled, disabled and re-timed sources, and the contract says the factory runs
  "when the source first becomes due", so this is not a violation. Collectors in feature 004 may
  expect a fresh config.
- **Recommendation**: Record the decision in contracts/scheduler.md, or rebuild the job when the
  source row changes.

### [INFO] tasks.md T034 names Clock.Now(), the code and the contract use Mono()

- **Category**: Spec compliance
- **File**: `internal/app/scheduler/clock.go:11-19`; `specs/002-daemon-runtime/tasks.md:147`
- **Problem**: T034 says "`Now()` with monotonic reading". The code and contracts/scheduler.md use
  `Mono() time.Duration`. The contract wins; the task text is stale.
- **Recommendation**: Update the task text when the phase is closed.

### [INFO] MEMORTEX_TEST_TICK is read in production builds

- **Category**: Security
- **File**: `internal/app/run.go:97-99`
- **Problem**: The test-only tick is accepted from the environment of any `run`. A very small value
  makes the planning loop query the store in a tight loop (intervals stay at least 60 s, so no extra
  syncs). Same pattern as the accepted `MEMORTEX_TEST_SLOW_STOP`.
- **Recommendation**: Optional: set a lower bound (for example 10 ms) for the parsed value.

### [INFO] Subprocess tests depend on wall time and use unchecked type assertions

- **Category**: Test quality
- **File**: `cmd/memortex/scheduler_test.go:61`, `:109`, `:80`, `:116-117`
- **Problem**: The tests sleep 1.2 s and expect at least one tick of 200 ms; on a very slow CI
  machine `TestSchedulerUnknownKindWarnsOnce` can see 0 warnings (possible flake).
  `rec["level"].(string)` and `rec["msg"].(string)` panic on a record without these fields.
- **Recommendation**: Poll the log for the expected record with a deadline. Use the two-value type
  assertion.

### [INFO] Negative check relies on a 50 ms sleep and a loose bound

- **Category**: Test quality
- **File**: `internal/app/scheduler/scheduler_test.go:250`, `:258`
- **Problem**: `TestLongRunNotStartedTwice` waits 50 ms for "a wrong second start", and after the
  release it accepts "at most 2" runs. With `WithAfterTick`, jobs are counted before the hook
  returns, so the sleep is not needed, and the exact expected count (2) is known.
- **Recommendation**: Use `tickAndSettle` instead of the sleep and assert exactly 2 runs.

### [INFO] Job goroutine reads st.job from the shared state

- **Category**: Maintainability
- **File**: `internal/app/scheduler/scheduler.go:419-423`
- **Problem**: The goroutine reads `st.job` from the `sourceState` that the `Run` goroutine owns.
  This is not a data race today: the write (`:412`) happens before the `go` statement, it happens
  only when `st.job == nil`, and `start` is never called for a busy state. But one later change
  (for example, rebuilding the job) would create a race that `-race` cannot catch on this machine.
- **Recommendation**: Capture `job := st.job` before `go func()` and pass it to `execute`.

### [INFO] The runner-failure path cannot happen with the current scheduler

- **Category**: Maintainability
- **File**: `internal/app/scheduler/scheduler.go:143-146`; `internal/app/lifecycle.go:150-158`; `internal/app/run.go:324-328`
- **Problem**: `Scheduler.Run` always returns `nil`, so `WithRunnerFailure` and the
  `errRunnerFailed` exit code are reachable only with a test runner. T036 asks for this path
  (phase-5 review), so it is correct, but nothing in the scheduler can trigger it yet.
- **Recommendation**: None now. Keep it in mind when `Run` gets fatal errors (for example, a store
  that stays broken).

## Positives

- Concurrency design is small and clear: one planning goroutine owns `states` and `warned`; `busy`
  is an `atomic.Bool`; the trigger queue is non-blocking under `trigMu`; `jobsMu` is never held
  across a blocking operation. No deadlock path was found.
- `jobStarted` runs before the `go` statement, and the defers end `busy` before `jobEnded`, so the
  idle channel is never closed twice and a merged trigger cannot slip between them.
- `FinishSyncRun` uses `context.WithoutCancel` with a 5 s limit, so a run that ends during
  shutdown is still recorded.
- Panic values and non-`JobError` texts are never stored or logged (`safeErrorText`, `panicText`),
  which follows FR-026 and constitution II; tests plant session text and check rows and logs.
- The due rule uses both monotonic and wall time, and the fake clock moves them apart, so FR-030
  (sleep, clock jumps) has direct tests.
- Lifecycle wiring keeps the stop order (cancel → wait → requeue → close) and adds a clear
  `runner failed` stop reason with exit code 1.

REVIEW_RESULT: critical=0 warning=1 info=9 report=specs/002-daemon-runtime/reviews/phase-6-workflow-kit-review.md
