# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261226-daemon-stop-hang
**Scope**: git diff fix/daemon-stop-hang...HEAD
**Files reviewed**: 8
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 4 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

Focused test run: `mise exec -- go test -p 1 -count=1 ./internal/app/ -run 'StopGuard|StopLimit|RunStop'`
passed (3.3 s). The full test suite and the real-program test in `cmd/memortex` were not run in
this review.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The exit of the watchdog waits for the logger and for the dump write

- **Category**: Correctness
- **File**: `internal/app/stopguard.go:121`
- **Problem**: `expire` calls `g.logger.Error`, then `writeDump`, then `g.logger.Info`, then
  `removeRunInfo`, and only then `g.exit` (line 131). Each of these calls can block without a time
  limit. The logger is the shared daemon logger: `RotatingWriter.Write` holds a mutex
  (`internal/logging/rotate.go:104`), and a terminal run adds a text handler on stderr
  (`internal/app/run.go:993`). When the stop sequence hangs inside a log write (a stuck console
  write on Windows, a stuck rename in the rotation, a stuck disk), the first `g.logger.Error` of
  the watchdog blocks on the same sink and the process never ends. The cause of the hang in issue
  #107 is not proven, and the log of that day ends with a log line (`stop requested`), so this
  class of hang is not excluded. The watchdog then does not give the guarantee of the spec
  ("the process always ends").
- **Recommendation**: Make the exit independent of the log and the file work. For example, run
  the log lines, the dump and the `run.json` removal in a helper goroutine and call `g.exit`
  when the helper ends or after a short fixed time (for example 5 s), whichever comes first. Add
  a unit test with a logger handler that blocks: `exit` must still be called.

### [INFO] `done` after the check in `expire` does not stop the exit

- **Category**: Correctness
- **File**: `internal/app/stopguard.go:117`
- **Problem**: `expire` reads `ended` under the mutex, releases the mutex and then acts. When
  `done` comes after this check (the stop ends at the same moment as the limit), the watchdog
  still logs the error line, writes the dump, removes `run.json` and calls `exit(1)`, while the
  main goroutine returns from `runDaemonWith` and closes the log. The exit code is then 0 or 1,
  depending on which goroutine is faster. No data is lost (the store is already closed at this
  point), and the window is a few milliseconds at the end of a 45 s limit. The comment of `done`
  documents this behavior.
- **Recommendation**: Optional. Keep the mutex in `expire` until `exit`, so `done` blocks and the
  result is always exit code 1 with a full dump; or accept the behavior as documented.

### [INFO] The watchdog does not cover a block before the run context is cancelled

- **Category**: Correctness
- **File**: `internal/app/run.go:745`
- **Problem**: Possible gap. The watchdog starts after `<-ctx.Done()`. `stopRequester.RequestStop`
  (`internal/app/api.go:140`) logs `stop requested` first and cancels the run second. When this
  log call blocks, the context is never cancelled and the watchdog never starts. The log of
  2026-12-16 (`stop requested`, no later line) fits this case as well as a block in the `api` or
  `watchers` step. The spec puts the search for the blocked step out of scope, so this is not a
  spec violation.
- **Recommendation**: In a follow-up, cancel the run before the log line in `RequestStop`
  (`s.cancel(errStopRequest)` first), so the watchdog starts in every case. Note this case in
  issue #107.

### [INFO] The real-program test accepts an empty `step`

- **Category**: Test quality
- **File**: `cmd/memortex/stop_test.go:264`
- **Problem**: The test only checks that `step` is a string. The test-only delay runs before
  `step("api")`, so the value in this test is always the empty string. The assertion also holds
  when `runDaemonWith` never calls `guard.step`. The unit test `TestStopGuardLimitEnds` checks the
  step value, but only on the watchdog alone, not on the wiring in `run.go`.
- **Recommendation**: Assert the exact value `""` here with a comment, and add one in-process
  test where the limit ends inside a real step (for example a blocking `stopWatchers` or API
  handler) and the error line has that step name.

### [INFO] Possible flaky step assertion in the unit test

- **Category**: Test quality
- **File**: `internal/app/stopguard_test.go:125`
- **Problem**: Possible. `TestStopGuardLimitEnds` calls `start()` with a 50 ms limit and then
  `step("api")` and `step("watchers")`. When the test goroutine is paused for more than 50 ms
  between `start()` and the second `step` (a loaded CI runner, low memory), the watchdog reads
  `""` or `api`, and the assertion at line 144 fails.
- **Recommendation**: Call both `step` calls before `start()`. The check of the last step stays
  the same and does not depend on the timing.

### [INFO] Possible short wait for the next daemon after the hard exit

- **Category**: Test quality
- **File**: `cmd/memortex/stop_test.go:282`
- **Problem**: Possible. The first process ends with `os.Exit(1)` and does not close the SQLite
  store, so the next daemon recovers the WAL file on start. The test waits for its `ready` line
  with `readyTimeout` (3 s). On a slow Windows or Linux CI runner the start with recovery can
  take longer than after a clean stop. Other tests use the same timeout, but only after a clean
  stop or with a fresh data folder. The first wait (`p.Stop(t, 10*time.Second)`, line 257) has
  enough margin: the limit is 500 ms.
- **Recommendation**: Use `runTimeout` (30 s) for `waitReadyPID` of the next daemon. A longer
  timeout costs nothing when the test passes.

### [INFO] No test checks that the daemon passes `shutdown_timeout` to the limit

- **Category**: Test quality
- **File**: `internal/app/run.go:793`
- **Problem**: `TestStopLimit` checks the formula, and `TestRunStopLogsSteps` fails when the
  default limit is zero. No test fails when `startStopGuard` passes a wrong value to `stopLimit`
  (for example a constant in place of `cfg.ShutdownTimeout`). The project rule asks for a test
  that fails when the caller does not use a new limit.
- **Recommendation**: Move the choice of the limit to a small pure function
  (`hooks`, `cfg` → `time.Duration`) and test it with two `ShutdownTimeout` values and with the
  test-only override.

## Checked points without a finding

- **Healthy slow stop against the limit**: the bounded worst case of the stop steps is
  `shutdown_timeout` (API `Shutdown`, `internal/app/run.go:758`) + `shutdown_timeout` (runner
  wait, `internal/app/lifecycle.go:186`) + 2 s (requeue, `internal/app/lifecycle.go:20`) + 1 s
  (`run.json` retry window, `internal/app/run.go:1005`) = `2 x shutdown_timeout + 3 s`. The limit
  is `3 x shutdown_timeout + 15 s`. The margin is `shutdown_timeout + 12 s` (22 s with the
  default). `<-h.done`, the two store closes and `stopWatchers()` have no own limit; they are fast
  in a healthy stop and are the cases the watchdog exists for.
- **Database and queued work**: `os.Exit(1)` at the limit skips the stop requeue and the store
  close. SQLite in WAL mode stays consistent after a process end, and `Lifecycle.Start` requeues
  the `processing` segments at the next start (`internal/app/lifecycle.go:130`). The exit is equal
  to a process kill, which the daemon already handles. The operating system frees `run.lock`.
- **Secrets and collected text**: the dump holds only `runtime.Stack` output: function names,
  file and line, and raw argument words in hex. It holds no string contents. Release builds use
  `-trimpath`, so the dump has no build machine paths. The file mode is `0o600`. The new log
  lines hold fixed messages, the step name, the limit and the base name of the dump file. The two
  error attributes can hold a local path of the data folder from an `os` error; they go through
  the same `ReplaceAttr` guard as every other log line and hold no collected text.
- **Second signal**: `watchSignals` and `exitForcedStop` are unchanged; the existing test
  `TestStopSecondSignalExits130` uses no stop limit override and a 30 s delay, below the 45 s
  default limit.
- **Test rules**: the new tests use a short temp folder, a free loopback port, a missing
  `claude` command and no real external program.

## Positives

- The watchdog is a small type with an injected exit function, so every reaction has a unit test
  without ending the test process.
- The wiring has its own in-process tests (`TestRunStopLogsSteps`, `TestRunStopLimitEndsProcess`)
  and a real-program test that also proves that the next daemon gets the run lock.
- `TestStopCleanSignal` now checks that a clean stop writes no dump.
- The stacks go only to the dump file; a test (`TestStopGuardLogHoldsNoStacks`) guards this.
- The docs (`docs/setup.md`, `contracts/config.md`, `CHANGELOG.md`) match the code: step names,
  limit formula, dump file name and exit code.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/tiny/261226-daemon-stop-hang/reviews/phase-1-workflow-kit-review.md
