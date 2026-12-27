# Code Review: Phase 1

**Date**: 2026-12-13
**Feature**: specs/tiny/261213-fix-flaky-tests
**Scope**: git diff test/fix-flaky-tests...HEAD (commits 0db7ff1, e49f0aa, 298d362)
**Files reviewed**: 3
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Measured write gap is an upper bound, not the quiet time that the watcher sees

- **Category**: Test quality
- **File**: `internal/collector/markdown/watcher_test.go:152`
- **Problem**: Possible residual flake. The test takes `time.Now()` after each
  `writeWatchFile` returns and counts a gap only when it is longer than the debounce. The
  watcher resets its timer when its goroutine handles the fsnotify event, not when the write
  returns. If the watcher goroutine is delayed by more than about 200 ms on one event (the
  nominal gap is 50 ms, the debounce is 250 ms), the debounce can fire with a measured gap
  below 250 ms, and the test fails. The 5x margin makes this rare, so it is not a blocker.
- **Recommendation**: No change needed now. If #99 comes back, compare each gap with a
  slightly smaller threshold (for example `gap > debounce*4/5`) so that scheduler jitter
  in the watcher goroutine also counts as a long pause.

### [INFO] Debounce test is now slower

- **Category**: Test quality
- **File**: `internal/collector/markdown/watcher_test.go:136`
- **Problem**: The test now uses a 250 ms debounce and a 750 ms quiet window
  (`internal/collector/markdown/watcher_test.go:179`). One run takes about 1.3 s instead of
  about 0.6 s. The T003 check (`-count=50`) takes about 65 s. This is acceptable for one test,
  but it adds to the package time.
- **Recommendation**: Keep it. Do not copy the 250 ms debounce into other watcher tests
  unless they also flake.

### [INFO] Tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/tiny/261213-fix-flaky-tests/tasks.md:7`
- **Problem**: Possible process gap. T001, T002 and T003 are still `[ ]`, but all three
  commits are on the phase branch. The spec "Done When" section needs all tasks to be `[x]`.
  The phase runner may mark them in a later step.
- **Recommendation**: Mark T001-T003 as `[x]` before the merge, if the phase runner does
  not do it.

## Spec check

- #78 (T001): `h.waitPending(t, 1)` now comes before the third `h.clock.advance` in
  `TestQualityRunnerBuildsEveryHour` (`internal/app/quality_test.go:187`). This matches the
  root cause: `qualityRunner.Run` arms the next timer only after `buildOnce` publishes the
  event (`internal/app/quality.go:100-101`). The other quality runner tests either call
  `waitPending` after start or use `Wake`, which does not depend on an armed timer. The
  advance at line 182 follows no event, so the timer is already armed there.
- #84 (T002): `closeServer` now calls `apiSrv.Shutdown` first
  (`internal/tray/integration_test.go:93`). `Server.Shutdown` calls `cancelBase`, and the SSE
  loop returns on `s.baseCtx.Done()` (`internal/api/sse.go:103`), so the handler returns even
  though the httptest server does not use the api server `BaseContext`. The inner
  `http.Server` never starts, so its `Shutdown` returns at once. This is the same order as the
  daemon.
- #99 (T003): the test keeps the same contract (one report for quick writes, only the written
  path in each call) and allows one extra call only for each measured pause longer than the
  debounce. It does not only raise the debounce: it also measures the gaps, as the spec asks.
- Production code does not change. All three changed files are `_test.go` files.

## memortex rules check

- No new config key, limit or callback. Wiring checks do not apply.
- No migration, store, parser or redact path changes.
- No fixed port: the tray test still uses `httptest.NewUnstartedServer` on `127.0.0.1:0`.
- No real external program or LLM in the tests.
- The new `t.Logf` lines print only durations and an error from the api server, not collected
  text.

## Positives

- Each fix targets the real race (an unarmed timer, an uncancelled base context, a pause
  longer than the debounce) instead of a larger timeout.
- The new comments explain why each wait or call is needed.
- `startWatcherWithDebounce` keeps `startWatcher` as a thin wrapper, so the other watcher
  tests do not change.
- The debounce test logs the measured gaps on a slow runner, which makes a future failure
  easy to diagnose.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/tiny/261213-fix-flaky-tests/reviews/phase-1-workflow-kit-review.md
