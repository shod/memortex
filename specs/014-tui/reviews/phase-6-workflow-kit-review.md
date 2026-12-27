# Code Review: Phase 6

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (tasks T029–T031, Phase 6 "User Story 4 - Check the daemon status")
**Files reviewed**: 9 (`internal/tui/status.go`, `status_test.go`, `status_extra_test.go`, `view_status_test.go`, `testdata/status.golden`, `conn.go`, `events.go`, `model.go`, `view.go`)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The reopen drops its Status answer, so the status screen can show old counts after a delayed reopen

- **Category**: Correctness
- **File**: `internal/tui/events.go:150`
- **Problem**: `reopenCmd` calls `Status` before it opens the new stream, but `streamOpenedMsg` carries only `addr`. `onStreamOpened` (`internal/tui/events.go:270`) never calls `applyStatus`. The T031 fix (`statusDirty = true` at `internal/tui/events.go:313`) reads the status at the next 500 ms tick. On a quick close, the reopen runs only after `retryInterval(n)` (1 to 15 s). Changes in the daemon between that tick and the new stream are not shown until the next status event. FR-040 asks to read the status again and refresh the open screen when the stream breaks, and SC-002 asks for at most 2 s. On a healthy close the same work runs twice (the reopen `Status` call and the tick `Status` call).
- **Recommendation**: Add the `apiproto.Status` to `streamOpenedMsg` and call `m.applyStatus` in `onStreamOpened` when the open succeeds. Keep `statusDirty = true` in `onStreamClosed` for the delay window, or set `statusDirty = true` in `onStreamOpened` instead.

### [INFO] Syncing source names are not joined into one line

- **Category**: Correctness
- **File**: `internal/tui/status.go:144`
- **Problem**: `syncingNames` uses `sanitize`, which keeps `\n` (`internal/tui/sanitize.go:87`). All other API text on the screen uses `oneLine`. A possible source name with a newline adds extra body lines. `warningLines` computes its room from `len(lines)`, so the layout can then exceed the window height.
- **Recommendation**: Use `oneLine(s)` in `syncingNames`, like the other fields.

### [INFO] The quick-close path of the T031 status refresh has no test

- **Category**: Test quality
- **File**: `internal/tui/status_test.go:270`
- **Problem**: The T031 change to `TestStatusLostStreamReadsStatusAgain` moves the fake clock to `testNow + streamHealthyAfter`, so the test covers only the healthy-close path. The change is correct: the test is about a stream reset with a live daemon, and the quick-close backoff (review-phase-4) needs a timer that the test seam does not fire. The `cards: 200` assertion still depends on the new `statusDirty = true` in `onStreamClosed`, because the reopen `Status` answer is dropped. But no test checks that a quick close (less than `streamHealthyAfter`) reads the status at the next tick before the delayed reopen.
- **Recommendation**: Add a test: keep the clock at `testNow`, end the stream, send one `statusTickMsg`, and expect one more `Status` call, `cards: 200` in the view, and no new `Events` call.

## Assessment of the T031 changes to T029 work

- **Test change** (`internal/tui/status_test.go:270`): correct. The original T029 test assumed an immediate reopen. Since review-phase-4, only a stream that lived `streamHealthyAfter` or more reopens at once. The new clock keeps the test intent (scenario 5: a stream reset with a live daemon). The assertions are not weaker. The quick-close path needs its own test (see INFO above).
- **`statusDirty = true` in `onStreamClosed`** (`internal/tui/events.go:313`): correct and needed. Events may be lost while no stream is open, and `reopenCmd` drops its own `Status` answer. It runs after the `ErrNotRunning` branch, so a lost daemon does not schedule a refresh. The flag is set once per close, and the backoff bounds the quick-close loop. The remaining gap is the dropped reopen answer (see WARNING above).

## Positives

- The status screen is read-only. `TestStatusScreenKeysCallNoControlMethod` presses every printable key and checks the call log (FR-032).
- The syncing set is bounded (`maxSyncing`) and cleared on `dropped` and on every closed stream, so a lost `sync.finished` cannot leave a source "syncing".
- All API text goes through `sanitize` and `oneLine`, and a test checks that no escape character reaches the view.
- A long warning list is cut with "… and N more", and a test checks that every line fits 80×24.
- `hasData` counts the status only on the status screen, so other screens keep the connection message (FR-008), with a test.
- The golden file matches the T030 scenario (one warning, `paused_budget` with a local resume time).

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/014-tui/reviews/phase-6-workflow-kit-review.md

## Resolution

- The Warning and both Info findings are fixed in commit `9a9ce81` (`fix(phase-6): apply the status read by a stream reopen`).
- A stream reopen now applies its own status answer, so a reopen makes one status call, not two.
- New tests in `internal/tui/status_test.go` cover the reopen paths and the one-line syncing names.
