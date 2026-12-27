# Code Review: Phase 3

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T010–T020, User Story 1)
**Files reviewed**: 16
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context given to the reviewer:

- The user approved a narrow go-arch-lint exception: `tray` may depend on `api`, only for `internal/tray/integration_test.go`.
- The known failure of `TestSchedulerIdleWithoutSources` (port 47821 in use by a running daemon) existed before this phase. It is not part of this review.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 1 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Message box title is "Brain", the contract says "memortex"

- **Category**: Spec compliance
- **File**: `internal/tray/shell_systray.go:17`
- **Problem**: `messageTitle = "Brain"`. `contracts/tray-ui.md` §Messages says: "Title `memortex`". Every `ShowMessage` call (and the Windows message box in T037) will show the wrong title.
- **Recommendation**: Set `messageTitle = "memortex"`. Add a small test or a constant check, so T037 keeps the same title.

### [WARNING] `segment.queued` starts an unthrottled, blocking `/status` read for every event

- **Category**: Performance
- **File**: `internal/tray/state.go:252` (executed in `internal/tray/controller.go:193`)
- **Problem**: `segment.queued` returns `Cmd{ReadStatus}` without `Throttled`. The render loop runs the read synchronously (timeout 5 s). A burst of `segment.queued` events (for example a large backfill) makes one HTTP request per event. The render loop stalls, the 64-item input queue fills, the connection loop blocks on `send`, and the daemon hub can drop events, which causes more re-reads (`dropped` → `ReadStatus` + `ReadSources`). The spec text (R5) only requires the throttle for `sync.finished` and `card.created`, but plan T018 says "a 1 s throttle for `ReadStatus` (R5)".
- **Recommendation**: Mark the `segment.queued` read as `Throttled: true` (the queue count needs no sub-second accuracy), or run reads outside the render loop. Update the `state_test.go` row "segment.queued asks for a read" and `TestControllerSetsShellOnlyOnChange` accordingly.

### [INFO] The arch-lint exception allows `api` for the whole `tray` package, not only the test file

- **Category**: Spec compliance
- **File**: `.go-arch-lint.yml:67`
- **Problem**: The approved exception is meant only for `internal/tray/integration_test.go`. The rule `tray: mayDependOn: [..., api]` also allows a production file in `internal/tray` to import `internal/api` without a lint error. FR-002 (no server/database code in `memortex-tray`) then depends on T049 (`arch_test.go`, Phase 7) alone.
- **Recommendation**: Keep the exception (it is approved). Make sure T049 also checks that `go list -deps ./cmd/memortex-tray` has no `internal/api`, so the guard covers production code.

### [INFO] Possible duplicate `/status` read after each connect

- **Category**: Performance
- **File**: `internal/tray/state.go:178`
- **Problem**: `connLoop.session` sends `StatusRead` and then `ConnChanged{connected}` (`internal/tray/conn.go:148-151`). `Reduce` answers `ConnChanged{connected}` with a non-throttled `ReadStatus`, so the controller reads `/status` a second time right away. The same happens after every stream end.
- **Recommendation**: Optional. Ask only for `ReadSources` on `connected`, or mark that read as throttled. The data model says "on `connected` → request re-read", so this is a design choice.

### [INFO] Possible tight reconnect loop when the stream ends at once

- **Category**: Correctness
- **File**: `internal/tray/conn.go:120`
- **Problem**: A stream end (`err == nil`) resets `attempt` and reconnects with no delay. If the daemon accepts `/events` and closes it at once again and again (for example a subscriber limit), the loop reads `/status` and opens streams without a pause.
- **Recommendation**: Optional. Add a short minimum delay (for example 1 s) when the previous stream lived less than a few seconds.

### [INFO] `ShowMessage` stub writes to stderr, which is lost in the Windows GUI build

- **Category**: Correctness
- **File**: `internal/platform/console.go:21`
- **Problem**: `memortex-tray` builds with `-H=windowsgui`. Until T037, `AttachParentConsole` does nothing, so stderr has no target when the tray starts from Explorer or autostart. Messages are not visible and not in the tray log. No Phase 3 flow calls `ShowMessage`, so the effect is small now.
- **Recommendation**: No change for this phase. Make sure T037 also writes the message to the tray log (contract §Messages: "on Linux stderr and the tray log").

### [INFO] One state test is skipped until T023

- **Category**: Test quality
- **File**: `internal/tray/state_test.go:87`
- **Problem**: The `LogDir` case uses `t.Skip("needs apiproto.Status.LogDir, T023")`. `StatusRead.LogDir` (`internal/tray/state.go:91`) is a temporary field that production code never fills.
- **Recommendation**: In T023/T031, remove the skip and the temporary `StatusRead.LogDir` field, and read `Status.LogDir`.

### [INFO] Negative assertions depend on short sleeps

- **Category**: Test quality
- **File**: `internal/tray/controller_test.go:237`
- **Problem**: "No extra read" checks wait `time.Sleep(20 * time.Millisecond)` (also lines 244, 257, 264; `conn_test.go:257`, `conn_test.go:304`). On a slow CI runner a wrong extra read can arrive later, so the tests can pass when the code is wrong. They do not fail falsely.
- **Recommendation**: Optional. Wait for the render loop to become idle (for example a sync point in the fake shell or a probe input) instead of a fixed sleep.

## Positives

- `Reduce` and `View` are pure and well covered by table tests; `Reduce` copies maps and slices before changes.
- The tooltip never uses `Conn.LastError`, so the token cannot reach it (FR-014); the UTF-16 cut with "…" follows R15 and handles surrogate pairs.
- Icon priority, tooltip lines and menu enabled rules match `data-model.md` exactly.
- The connection loop has one open stream at a time, the 1/2/4/8/15 s backoff, `Rediscover` on 401, and a `Stop` that waits for `Run`.
- The controller sends icon, tooltip and menu to the shell only when they change; the throttle timer merges reads.
- The systray adapter makes all `systray` calls from one goroutine, and `onExit` closes `done` before `Controller.Stop`, so the controller cannot block on a dead shell.
- The integration test runs the real `internal/api` server and the real `apiclient` (SC-001, SC-002).

REVIEW_RESULT: critical=0 warning=2 info=6 report=specs/008-tray-app/reviews/phase-3-workflow-kit-review.md
