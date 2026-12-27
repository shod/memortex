# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261226-tray-daemon-start-failure
**Scope**: git diff fix/tray-daemon-start-failure...HEAD
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The check does not find the endpoint of the new daemon

- **Category**: Correctness
- **File**: `internal/tray/restart.go:235`
- **Problem**: `checkStarted` calls `c.api.Status` but never `c.api.Rediscover`. When the tray
  starts before the daemon, `apiDaemon` has no client, and `Status` returns `ErrNotRunning` until
  `Rediscover` runs. Only the connection loop (`internal/tray/conn.go`) calls it, and its retry
  delay grows to 15 s. So a daemon that starts well can stay invisible for the whole 10 s check.
  Requirement 2 then has no effect: the daemon menu item stays busy for 10 s and the tray logs
  the wrong line `daemon does not answer yet, the lock is held`. The user gets no false message,
  because the daemon holds the lock. The tests do not show this: `fakeDaemon.Status` answers
  without `Rediscover`.
- **Recommendation**: Call `c.api.Rediscover()` before the `Status` read in `checkStarted` and
  ignore its error, as the connection loop does. Add a test with a fake that answers only after
  `Rediscover`.

### [WARNING] The test for requirement 2 passes without the Status check

- **Category**: Test quality
- **File**: `internal/tray/restart_test.go:587`
- **Problem**: `TestStartCheckStatusAnswersNoMessage` keeps the lock held for the whole test. A held
  lock gives no message at the limit (requirement 5), so the test does not depend on the `Status`
  answer. Verified with a build overlay that removes the `daemonAnswers` branch from
  `checkStarted`: this test stays green. Only the older `TestRestartSequence` goes red.
- **Recommendation**: Keep the lock free in this test, or assert that the daemon item is enabled
  again well before the 10 s end.

### [INFO] One failed lock probe can give a false message

- **Category**: Correctness
- **File**: `internal/tray/restart.go:244`
- **Problem**: Possible problem. `platformLauncher.DaemonLockHeld` returns false on a probe error.
  After the lock was held once, one probe error during a slow start looks like a free lock. The
  tray then says that the daemon stopped, although it runs.
- **Recommendation**: Show the message only after two free probes in sequence, or pass the probe
  error to the check.

### [INFO] No test for the log line of requirement 5

- **Category**: Test quality
- **File**: `internal/tray/restart_test.go:570`
- **Problem**: `TestStartCheckLockHeldNoMessage` checks the message and the menu item. It does not
  check the one log line that requirement 5 asks for, because the test controller drops its log.
- **Recommendation**: Give this test a logger with a buffer and check for exactly one line.

### [INFO] The guide says that the reason is always in the log

- **Category**: Maintainability
- **File**: `docs/setup.md:470`
- **Problem**: The text says "The daemon writes the reason to `logs/memortex.log`". Some start
  failures go only to stderr, for example a lock or `run.json` error before the log opens, and the
  team-only start check in `internal/app/run.go`. Step 4 covers this case, but the sentence is too
  strong.
- **Recommendation**: Write "In most cases, the daemon writes the reason to ...".

## Positives

- The lock tells a stopped daemon from a slow start, so a long migration gives no false message.
- The message is a fixed text. It holds no token, no log text and no error text.
- Both "Start daemon" and "Restart daemon" use the check through `launchDaemon`.
- The wait uses the controller clock, runs off the render loop and ends on a tray exit.
- The tests cover each scenario of T001 with fakes and fake time. The start and restart tests
  passed three times in sequence in this review.

REVIEW_RESULT: critical=0 warning=2 info=3 report=specs/tiny/261226-tray-daemon-start-failure/reviews/phase-1-workflow-kit-review.md
