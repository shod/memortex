# Code Review: Phase 3

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T015–T023, 9 commits)
**Files reviewed**: 24
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 2 | 1 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **2** |

Checks run by the reviewer (read-only):

- `go test ./internal/panel/ ./internal/platform/ -count=5`: pass.
- `go test ./internal/panel/ -run 'TestHub_FullBuffer|TestLive_KeepAlive' -count=200 -cpu=1,4`: pass (400 runs).
- `go-arch-lint check`: no warnings.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] hubSettle adds a real-time 1 ms batch in production only to fit one test

- **Category**: Test quality
- **File**: `internal/panel/hub.go:446-483` (also `deliver` at `internal/panel/hub.go:222-250`)
- **Problem**: `relay` waits up to `hubSettle` (1 ms, real `time.NewTimer`, not `hubClock`) and gathers a batch.
  The comment says the batch exists because "the browser reloads a part once per message".
  This is not true: `deliver` still sends one message per event, so the browser gets the same number of reloads.
  The only effect is that the room of a subscriber is counted once per batch.
  This is what `TestHub_FullBufferDropsEventAndQueuesOneReload` (`internal/panel/hub_test.go:367`) needs.
  The fake upstream has a buffer of 16 (`internal/panel/helpers_test.go:268`), so `emit` returns before the hub delivers.
  The test then starts to read while the hub can still deliver events 17–20.
  Without the batch, event 17 can find room and no `reload` comes.
  With the batch, the race is only smaller: on a slow machine the 1 ms window can close between two events, and the test fails.
  Production code now has a timing rule that the spec (`contracts/live.md`, data-model.md Hub) does not ask for.
  It also bypasses the `hubClock` seam.
- **Recommendation**: Change the test, not production.
  Remove `hubSettle` and the batch in `relay`, and deliver each event at once (`broadcast`).
  In the test, wait until the hub has handled all 20 events before the first read.
  For example, use `eventually(t, "buffer full", func() bool { return len(ch) == hubBufferSize+1 })`.
  Another option is an unbuffered upstream channel for this test.
  Keep the comment on `deliver` consistent with the result.

### [WARNING] The 1 ms wait after a keep-alive hides a wrong assertion in the test

- **Category**: Test quality
- **File**: `internal/panel/hub.go:433-441`
- **Problem**: After each keep-alive comment, `liveHandler` waits 1 ms of real time (`time.After(time.Millisecond)`) before it arms the next timer.
  The reason is in `TestLive_KeepAliveCommentEvery25Seconds` (`internal/panel/hub_test.go:685`).
  The test checks `len(clock.Created()) == 2` after two comments.
  Correct production code arms a third 25 s timer right after the second comment.
  So the assertion is wrong, and the 1 ms wait makes it pass only because the test usually reads `Created()` first.
  Under load the order can change, and the test becomes flaky.
  The wait also blocks event delivery to this browser for 1 ms after each keep-alive.
  The same `fakeHubClock.Advance` cannot fire a timer created after it, so the "same instant" reason in the comment does not apply.
- **Recommendation**: Remove the `time.After` wait and arm the next timer at once.
  In the test, check only the first two entries: `len(got) >= 2 && got[0] == hubKeepAlive && got[1] == hubKeepAlive`.
  Another option: check that every created timer is `hubKeepAlive`.

### [WARNING] Arch rule lets production panel code import `api`; it still needs a human decision

- **Category**: Maintainability
- **File**: `.go-arch-lint.yml:71`
- **Problem**: The `panel` component now has `api` in `mayDependOn`.
  Only `internal/panel/integration_test.go:18` uses it, but the rule covers every file of the package.
  A later production import of `internal/api` in `panel` passes `go-arch-lint` without a warning.
  AGENTS.md says that an exception needs a human decision, and the comment itself says "needs human approval".
  The `tray` precedent (`.go-arch-lint.yml:69`) has an approval date; this one does not.
- **Recommendation**: Get the human decision before the merge into `009-panel`.
  If it is approved, change the comment to "approved <date>", as for `tray`.
  If not, move the integration test to its own package with a separate component (for example `internal/panel/integration`), and export the needed seams.
  Optionally, add a grep check in `mise run check` that rejects `internal/api` imports in non-test files of `internal/panel`.

### [INFO] Each live part reload makes four API calls

- **Category**: Performance
- **File**: `internal/panel/page_summary.go:74-84`
- **Problem**: Every `/parts/{name}` request calls `summaryView`, which calls `Sources`, `Cards`, `Costs` and `Status`.
  The `status-banner` part also loads the full summary only to get the banner text.
  One `reload` event triggers four parts, so it makes 16 local API calls.
  A `card.created` burst multiplies this per event.
  The calls are local and cheap, so this is not a problem now.
- **Recommendation**: Possible later improvement: load only the data that the part shows.
  Another option: cache the summary view for a short time (for example 1 s) so the parts of one event share one load.

### [INFO] A hub that Handler creates is never closed

- **Category**: Test quality
- **File**: `internal/panel/handler.go:69-71`
- **Problem**: When `Deps.Hub` is nil, `Handler` makes a new hub, and nothing calls `Close` on it.
  `serve` passes its own hub, so production is safe.
  Tests that build `Handler` without a hub and open `/live` can leave the hub goroutine and the upstream open after the test ends.
  This is a possible goroutine leak in tests only.
- **Recommendation**: In tests that use `/live` through `Handler`, pass a hub and close it with `t.Cleanup`.
  Another option: document on `Deps.Hub` that the caller owns the hub and must close it.

## Positives

- `render.go` Clone fix is correct.
  `r.base` is never executed now, and every page set, also the bare layout `""`, is a clone made under `r.mu`.
  This removes the "cannot Clone after Execute" failure and the Execute/Clone race.
  `render_test.go:32` covers the old failure.
- Hub concurrency is sound apart from the timing items above.
  All subscriber state is under `h.mu`.
  `Subscribe` and the linger exit agree on `running` under the lock.
  `Close` sets `closed` before `cancel` and `wg.Wait`, so no new goroutine starts after `Close`.
  The overflow logic is correct: the spare slot holds the `reload` last, so an empty channel means the browser read it.
- `mapEvent` passes only ids, project and source names, never card text (FR-071).
  Unknown events are dropped.
- `OpenURL` accepts only absolute `http`/`https` URLs, and `open` never prints the code, the secret or the raw error.
- `views.go` keeps the last good view in a bounded LRU and limits `Rediscover` to one call per 3 s for "daemon down" errors.
- The integration test runs the real `api.New` server and checks SC-003 (event within 2 s) and the stale banner.

REVIEW_RESULT: critical=0 warning=3 info=2 report=specs/009-panel/reviews/phase-3-workflow-kit-review.md
