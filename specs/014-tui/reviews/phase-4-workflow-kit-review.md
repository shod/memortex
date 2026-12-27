# Code Review: Phase 4

**Date**: 2026-11-08
**Feature**: specs/014-tui
**Scope**: git diff 014-tui...HEAD (tasks T021–T024, Phase 4 "User Story 2 - Clear state when the daemon is not available")
**Files reviewed**: 8 (`internal/tui/conn.go`, `conn_test.go`, `stale_test.go`, `card.go`, `events.go`, `model.go`, `search.go`, `view.go`; plus `internal/tui/helpers_test.go` for context)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` list)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 1 |
| Correctness | 0 | 0 | 4 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The next retry time is hidden while data is stale, refused or in the error phase

- **Category**: Spec compliance
- **File**: `internal/tui/view.go:94` (with `internal/tui/view.go:109` and `internal/tui/view.go:112`)
- **Problem**: FR-005 says the TUI MUST show the time of the next retry while the daemon is not available. `connLine` shows the countdown only in the `phaseNotRunning` branch without stale data. When `m.stale` is true, the header is the fixed text `✕ connection lost, reconnecting (r)`, and `bodyText` (`internal/tui/view.go:193`) shows the old data with no message. So after a daemon stop with data on screen (spec US2 scenario 3), the next retry time appears nowhere, for up to 15 s per try. The `phaseRefused` and `phaseError` headers also have no countdown, although `onConnLost` schedules a retry for them too and spec US2 scenario 5 says the TUI "keeps retrying".
- **Recommendation**: Add the same countdown suffix to every "not connected" header, for example `✕ connection lost, reconnecting — retry in 4 s (r)` and `✕ access refused — check <path> — retry in 15 s (r)`. Put the countdown text in one helper that `connLine` uses for all three phases. Extend `TestStaleSearchDataKeptAfterDaemonStops` and `TestConnRefusedKeepsRetrying` with a check of the `retry in <n> s` text from the fake clock. Check that the longest line still fits in 80 columns; if not, shorten the token path with `truncate`.

### [WARNING] The not-running body does not show the next retry time that the contract asks for

- **Category**: Spec compliance
- **File**: `internal/tui/view.go:199`
- **Problem**: `contracts/cli.md` §Messages shown to the user defines the body text for `ErrNotRunning` as `The daemon is not running. Start it with: memortex run` + next retry time. Spec US2 scenario 1 also lists the command and the next retry time together. The body returns only the first sentence; the retry time is in the header only. The user still sees the time, so the impact is small, but the code and the contract do not agree, and `TestConnBodyMessages` locks the shorter text.
- **Recommendation**: Append a second body line such as `Next retry in 4 s. Press r to retry now.` (same rounding as the header). Use it for the "not set up" body too. If the header alone is the wanted design, change `contracts/cli.md` first, so that spec, contract and code agree (AGENTS.md).

### [WARNING] A stream that the daemon closes at once is reopened in a tight loop

- **Category**: Performance
- **File**: `internal/tui/events.go:278`
- **Problem**: `onStreamClosed` reopens the stream with no delay when the stream ends with any reason other than `ErrNotRunning` (`errStreamClosed`, `errStreamIdle`, a broken stream). `reopenCmd` calls `Status` and `Events`; when both succeed, `onStreamOpened` keeps the phase `connected` and never touches `conn.attempt`. So the retry machinery of T023 does not cover this path: there is no attempt count, no `retryInterval`, no tick. If the daemon accepts the stream and closes it at once again (for example a shutdown race where `baseCtx` is done but the listener still accepts, or a future server-side close), the TUI sends one `/status` and one `/events` request per round trip, hundreds per second on loopback, until the condition ends. A failed open is safe: `Events` errors such as `too_many_streams` go through `onConnLost` and get the backoff. The data-model transition "stream ends, Status still ok → reopen stream" does not ask for a delay, but research R5 rejects busy loops explicitly. This is the Phase 2 Info item; Phase 4 did not close it.
- **Recommendation**: Count reopens that follow a stream which lived shorter than a threshold (for example 2 s, measured with `m.now`). After the first fast reopen, schedule the reopen with `m.tick(retryInterval(n), reopenTickMsg{n})` instead of at once, and reset the count when a stream lives longer than the threshold or delivers an event. Add a test with a fake stream that closes at once: three closes in a row must give delays of 1, 2 and 4 s of fake time.

### [WARNING] The 100 ms wall-clock limit of `runCmd` can drop real messages on a slow CI runner

- **Category**: Test quality
- **File**: `internal/tui/helpers_test.go:271` (used by `internal/tui/conn_test.go:80` and `internal/tui/stale_test.go:134`, 28 calls in the phase tests)
- **Problem**: `runCmdWait` treats a command that does not return within `blockedAfter` (100 ms) as blocking and silently returns no message. This is by design for `tea.Tick` and `waitEvent`, but the same limit applies to fake backend calls. On a loaded runner, with `-race`, or with `GOMAXPROCS=1`, a goroutine that runs a fake `Status` or `Search` can start late; its message is then lost, and the test fails on a later assertion that does not name the cause. One such flake was already seen during T023. Each lost command also leaks a goroutine. Every batch that holds `redrawCmd()` (a real 1 s `tea.Tick`, `internal/tui/conn.go:60`) also costs 100 ms of wall time per call, so the limit cannot simply be raised without slowing the suite.
- **Recommendation**: Make every timer of the model injectable: route `redrawCmd` and `statusTick` through `m.tick`, as the retry tick already does. Then the fake `tick` can return a recognizable marker message at once, and the only real blocking command left is `waitEvent`, which the fake stream can also mark. After that, raise `blockedAfter` to about 2 s, or remove the timeout and fail the test with a clear message when a command blocks. As a short-term guard, set `blockedAfter` from an environment variable in CI.

### [INFO] `stale` lives on `Model`, while `data-model.md` puts it in `ConnState`

- **Category**: Spec compliance
- **File**: `internal/tui/model.go:159`
- **Problem**: `data-model.md` §ConnState lists `stale` as a field of the connection state. T022/T024 put it on `Model`. The choice is sound: `onConnLost` and `onStatus` rebuild `m.conn` from scratch, so a `stale` field inside `connState` would be wiped on each transition. But the design document now describes a different structure.
- **Recommendation**: Move `stale` in `data-model.md` from §ConnState to the Model table, with a note that it survives connection transitions. No code change is needed.

### [INFO] A stream that opens after the connection was lost sets `connected` without a reset of the retry fields

- **Category**: Correctness
- **File**: `internal/tui/events.go:253`
- **Problem**: When a `streamOpenedMsg` arrives while the phase is not `connected` (for example a `reopenCmd` in flight while a search fails with a timeout), `onStreamOpened` sets only `phase` and `errCode`. `attempt`, `nextRetry` and `authTried` keep their old values. The pending retry tick is ignored correctly, but the next failure starts with a longer interval (2 s instead of 1 s), and a stale `authTried = true` skips the immediate Rediscover after the next 401. This is possible, not observed.
- **Recommendation**: Build a fresh `connState{phase: phaseConnected, addr: …}` here, as `onStatus` does, or reset `attempt`, `nextRetry` and `authTried` explicitly.

### [INFO] Key `r` during a running try starts a second try

- **Category**: Correctness
- **File**: `internal/tui/model.go:427`
- **Problem**: The retry key works for every phase except `connected`, so it also works during `phaseConnecting`. Two `connectCmd` calls then run at the same time. When both fail, `onConnLost` runs twice and `attempt` rises by 2, so the interval skips one step (for example 1 s → 4 s). When both succeed, two event streams open and one is closed again. The effect is small.
- **Recommendation**: Ignore `r` while `m.conn.phase == phaseConnecting`, or add a test that documents the wanted behavior.

### [INFO] After a reconnect only the open screen reloads, but the stale mark is cleared for all screens

- **Category**: Correctness
- **File**: `internal/tui/conn.go:178`
- **Problem**: `reconnected` clears `m.stale` and reloads only the open screen. If the user had search hits and a card was open when the connection came back, the card reloads, but the search hits from the old connection stay as they were. After `esc`, the list shows them without the `(stale)` mark. T024 asks only for the open screen, so this matches the task, but FR-008 ("mark it as possibly old") is not fully true for the hidden screen.
- **Recommendation**: Keep a stale flag per screen (or a "needs reload" flag) and reload the search list when the user returns to it. Otherwise document the limit in `research.md`.

### [INFO] A search reload resets the selection to the first hit

- **Category**: Correctness
- **File**: `internal/tui/search.go:135`
- **Problem**: `reloadSearch` runs the same search again, and `onSearchMsg` sets `selected` and `offset` to 0 for every answer. After a reconnect the user loses the position in the list, while `reloadCard` keeps the scroll and the related selection. The two screens behave differently after the same event.
- **Recommendation**: In a reload, keep the selection when the hit with the same card id is still in the new answer (or clamp the old index to the new length).

### [INFO] `reloadSearch` copies the request code of `runSearch`

- **Category**: Maintainability
- **File**: `internal/tui/search.go:105`
- **Problem**: `reloadSearch` repeats the cancel, `context.WithTimeout`, `seq++`, `searching = true` and `searchCmd` steps of `runSearch` (`internal/tui/search.go:88`). A later change to one path (for example the timeout or the spinner state) can miss the other.
- **Recommendation**: Extract one helper, for example `startSearch(p apiproto.SearchParams) tea.Cmd`, and call it from both functions.

## Positives

- One entry point, `onConnLost`, now handles every failed call of the screens and the stream; the old `setConnError` is gone, so there is no second way to change the connection state.
- Retry ticks carry the attempt number and use the injectable `m.tick`, so old ticks are ignored and the tests run on fake time (SC-003 is tested as 1+2+4+8 s).
- The 401 path does one immediate Rediscover and try, then falls back to `refused` with backoff, which matches FR-006 and US2 scenarios 4 and 5.
- Every message passes paths through `sanitize`, and the tests assert that no view contains the token (FR-007, SC-005).
- `reloadCard` keeps the scroll position and the related selection after a reconnect.

REVIEW_RESULT: critical=0 warning=4 info=6 report=specs/014-tui/reviews/phase-4-workflow-kit-review.md

## Resolution

- The four Warning findings are fixed in commit `61bc149` (`fix(phase-4): show retry time, back off stream reopens and use one tick seam`).
- `data-model.md` now puts `stale` on `Model` (Info 1).
- New tests in `internal/tui/review_phase4_test.go` cover the fixes. All model timers now go through one tick seam, so the package tests take about 1.3 s instead of 20 s.
- The other Info findings stay open for later phases.
