# Code Review: Phase 2

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (tasks T004–T014, Phase 2 "Foundational")
**Files reviewed**: 22 (go.mod, go.sum, 14 Go files in `internal/tui/`, 6 fixtures in `internal/tui/testdata/api/`)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 1 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **4** |

## Must fix (CRITICAL)

1. A late close message of a replaced stream closes the current stream and starts an endless reopen loop — `internal/tui/events.go:236`

## Findings

### [CRITICAL] A late close message of a replaced stream closes the current stream (endless reopen loop)

- **Category**: Correctness
- **File**: `internal/tui/events.go:236` (with `internal/tui/events.go:223` and `internal/tui/events.go:78`)
- **Problem**: `onStreamOpened` closes the old stream (line 223) when a new stream arrives. `apiStream.Close` cancels the old stream's context, so the `waitEvent` command that still waits on the old channel returns `streamClosedMsg{err: context.Canceled}` (line 78). `streamClosedMsg` does not say which stream it belongs to. `onStreamClosed` (line 236) then closes the **current** stream (line 237) and, because `context.Canceled` is not `ErrNotRunning`, starts `reopenCmd`. The wait on the stream it just closed then returns the next stale close message, which closes the next new stream, and so on: an endless cycle of `GET /status` + `GET /events`. This breaks FR-040 ("keep one open event stream"). Phase 2 can reach it already: a failed status reload (`onStatusRefresh`, line 262–264) sets a non-connected phase but keeps the stream open; the `r` key (`internal/tui/model.go:339`) then runs `connectCmd` → `onStatus` → a second `eventsCmd` (`internal/tui/model.go:280`). The US2 retry and reconnect logic (T021–T024) will reach this path much more often.
- **Recommendation**: Tie the close message to its stream, for example `streamClosedMsg{stream EventStream, err error}` filled in `waitEvent`, and in `onStreamClosed` ignore a message whose stream is not `m.stream`. Also skip `eventsCmd` in `onStatus` when a stream is already open (or close it on purpose before), and add a test for this sequence (see the next finding).

### [WARNING] The "at most one stream" test does not deliver the old stream's close message

- **Category**: Test quality
- **File**: `internal/tui/events_test.go:228`
- **Problem**: `TestStreamAtMostOneOpenStream` checks that the old stream is closed and the new one is kept, but it never runs the old stream's pending wait command and feeds its `streamClosedMsg` back into `Update`. That is the exact message that triggers the CRITICAL finding above, so the test passes while the bug exists.
- **Recommendation**: After `streamOpenedMsg{stream: second}`, run the wait command of the first stream, send its message to `Update`, and assert that `second` is still open, `m.stream == second`, and no new `Status`/`Events` call was made.

### [WARNING] A failed call changes the phase but leaves the event stream open

- **Category**: Correctness
- **File**: `internal/tui/events.go:262`
- **Problem**: `onStatusRefresh` (and the `cardsMsg` error path in `internal/tui/model.go`) call `setConnError`, which sets `not_running`, `refused` or `error`, but the stream stays open and keeps delivering events. The header then shows a failure while the model still holds a live stream, and `onStreamOpened` later sets `phaseConnected` without an address (`conn.addr` stays empty, so the header shows `● connected` with no address). This mixed state is also the entry point of the CRITICAL finding.
- **Recommendation**: Decide one rule for the state machine (data-model.md §ConnState): either close the stream whenever the phase leaves `connected`, or keep `connected` while the stream is alive. Keep `addr` when the phase goes back to `connected` from a stream open.

### [INFO] Reopen after a stream end has no delay

- **Category**: Correctness
- **File**: `internal/tui/events.go:110`
- **Problem**: Possible problem: when a stream ends with an error other than `ErrNotRunning` and `/status` still answers, `reopenCmd` opens a new stream at once. If the daemon closes each new stream at once (for example on overload or after an idle timeout), the TUI loops without a pause.
- **Recommendation**: Reuse the retry interval of R5 (planned in T023) for repeated reopen failures.

### [INFO] Unterminated OSC string hides the rest of a one-line field

- **Category**: Correctness
- **File**: `internal/tui/sanitize.go:58`
- **Problem**: Possible problem: an `ESC ]` without `BEL` or `ESC \` drops all text up to the next newline. For a title or a one-line field this hides the rest of the text. It is safe (no control sequence passes), but the user loses visible text.
- **Recommendation**: Optional: also end the OSC state on C1 `ST` (`U+009C`) and add a test for an unterminated OSC so the behavior is documented.

### [INFO] Calls in flight are not canceled on quit

- **Category**: Spec compliance
- **File**: `internal/tui/model.go:156`
- **Problem**: `contracts/backend.md` §Rules says the model cancels "all contexts on quit". `connectCmd`, `cardsCmd` and `refreshStatusCmd` use `context.Background()` with a 10 s timeout and no model-owned cancel. Only the stream is closed on quit. The process exits anyway, so the effect is small.
- **Recommendation**: Keep a root context in the model (canceled in `quit`) and derive the call contexts from it; the search and feed cancel logic of R7 (T018, T028) can use the same root.

### [INFO] The concurrency test does not run with `-race` in the gates

- **Category**: Test quality
- **File**: `internal/tui/backend_test.go:363`
- **Problem**: T006 asks for calls from 8 goroutines during `Rediscover` "with `-race`". `mise.toml` and CI run `go test ./...` without `-race`, so the test only checks that no call fails; a data race in `apiBackend` would not be detected.
- **Recommendation**: Run this package (or all tests) with `-race` in a gate, or note in the test comment that `-race` is a manual step.

## Positives

- `sanitize` is a small, clear state machine with table tests for C0, C1, CSI, OSC, CRLF, tabs, Cyrillic, CJK, emoji and invalid UTF-8; every event string and JSON key goes through it before any handler.
- Error classification uses only `errors.Is`/`errors.As` and never the error text, and several tests (backend, model, Main) assert that the token never appears in error texts, paths or `View` output (FR-007, SC-005).
- `apiBackend` swaps the client under an `RWMutex`, keeps the `apiclient` sentinels and matches `contracts/backend.md` exactly.
- `Main` follows `contracts/cli.md`: `--config`, `--data-dir`, `--version`, `--help`, exit codes 0/1/2, no `--log-level`, and the program start is behind `runProgram` so tests never open a terminal.
- The view always fills exactly `width × height` cells, shows the "Window too small" message below 80×24 and keeps the state when the window grows again.
- The fake backend and the `runCmd`/`send` helpers give deterministic tests with a fixed clock and location.

REVIEW_RESULT: critical=1 warning=2 info=4 report=specs/014-tui/reviews/phase-2-workflow-kit-review.md

## Resolution

- The Critical finding and both Warning findings are fixed in commit `b1e9002` (`fix(phase-2): ignore close messages from replaced tui streams`).
- New tests cover the fixes: `TestStreamLateCloseOfReplacedStreamIsIgnored`, `TestStreamLateEventOfReplacedStreamIsIgnored`, `TestStreamFailedCallClosesStreamAndKeepsAddress` and `TestStreamReopenTakesAddressFromLatestStatus`.
- The Info findings stay open. Later phases can address them (retry delays come in US2).
