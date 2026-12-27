# Code Review: Phase 6

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T030, T031, T032, T033)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 2 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The cost part on the full queue page uses the freshness of the queue view

- **Category**: Correctness
- **File**: `internal/panel/page_queue.go:102`
- **Problem**: `queuePartOf` reads `ReadAt` and `Stale` only from the queue view `q` and gives them to both parts. The `cost` template (`queue.html:32`) shows the "possibly old" note from these fields. When `GET /costs` or `GET /status` fails and the cost data comes from the cache, but `GET /queue` succeeds, the full page shows old spend and an old "Carder paused until" text with no "possibly old" mark (FR-072). In the opposite case, the cost part shows a note with the read time of the queue. The parts `/parts/cost` and `/parts/queue-counts` are correct, because `costPart` and `queueCountsPart` use their own view.
- **Recommendation**: Give each part its own freshness. For example, use `queuePartData{Queue, QueueReadAt, QueueStale, Cost, CostReadAt, CostStale}`, or pass two small structs (`{Data, ReadAt, Stale}`) to the two `{{template}}` calls in `content`. Add a test: queue read OK, costs fail after one good read, and check that `#cost` on `/queue` has the "possibly old" note.

### [WARNING] An action while the daemon is down shows "See the daemon log"

- **Category**: Correctness
- **File**: `internal/panel/page_sources.go:134`
- **Problem**: `errKey` maps every error that is not `paused` to `msgKeyFailed` ("The daemon could not do this. See the daemon log for the reason."). For `apiclient.ErrNotRunning` or a transport error, there is no daemon and no log. With `HX-Request`, the answer is only the `sources-list` part, so the banner with the start command (FR-072) is not in the answer either. The user sees a wrong reason and no way forward until the next live `daemon` event. The PRG path is less bad, because the full page has the banner.
- **Recommendation**: Add a fixed key, for example `msgKeyDown` with the text "The daemon is not running. Start it with `memortex run` or from the tray.". Map `isDown(err)` to it in `errKey`. Keep the rule that the page prints only fixed texts. Add tests for `POST /sync` with `fb.OnSync.Err = apiclient.ErrNotRunning`, with and without `HX-Request`.

### [INFO] "Sync now" for all sources says "already running" when only some sources were busy

- **Category**: Correctness
- **File**: `internal/panel/page_sources.go:173`
- **Problem**: Possible issue. `len(ans.Busy) > 0` gives the busy notice even when `ans.Started` is not empty. For "all sources", the user reads "The sync is already running." although the other sources started. Scenario 3 of US4 covers only one source, so this is not a spec break.
- **Recommendation**: Add a key for the mixed case, for example "Some sources already sync. The others started.". Use it when `Started` and `Busy` are both not empty. Add a test with `Started: {"notes"}, Busy: {"claude-code"}`.

### [INFO] The PRG notice stays in the address after the action

- **Category**: Correctness
- **File**: `internal/panel/page_sources.go:156`
- **Problem**: Possible issue. The 303 goes to `/sources?msg=busy`. A browser reload or a bookmark of this address shows the old notice again. The value is never echoed (only a fixed text from `sourcesMessages`), so this is not a security problem.
- **Recommendation**: Optional. Accept it, or show the notice once with a short-lived flash cookie instead of the query value.

### [INFO] Spend and carder pause text do not refresh after cards are created or the budget resets

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/queue.html:30`
- **Problem**: The `cost` part reloads only on `brain:budget.exhausted` and `brain:reload`. This matches contracts/live.md. But today's spend and the card counts (FR-053) change with every `card.created`, and the "Carder paused until" text (`queue.html:33`) stays after the budget resets, because no event signals the resume. An open page drifts until the user reloads it. Also, tasks.md T031 asks for "a CSS bar width"; the code uses `<meter>` because the CSP blocks `style="width:..."`. That choice is correct, but tasks.md does not say it.
- **Recommendation**: Decide in the contract. Either add `cost` (and `queue-counts`) to the `card.created` row of contracts/live.md and add `brain:card.created from:body` to the triggers, or write in the contract that the cost part refreshes only on these events. Update the T031 text to "a `<meter>` bar relative to the largest day".

### [INFO] No test for the queue page with the daemon down, or for the action answers with the daemon down

- **Category**: Test quality
- **File**: `internal/panel/page_queue_test.go:298`
- **Problem**: The queue tests cover only a running daemon. There is no test for the banner on `/queue`, the "possibly old" note of each part, or a mixed result (one view stale). `page_sources_test.go` has no test for `POST /sync` or `POST /pause` when the daemon is not reachable. The two WARNING findings above pass the tests for this reason.
- **Recommendation**: Add `TestQueueDaemonDownShowsBanner` (both views fail with `apiclient.ErrNotRunning`, check the banner with `html.UnescapeString`), a mixed stale test, and an action test with `ErrNotRunning` for both the PRG and the htmx path.

## Notes on the review focus

- **CSRF and origin**: `POST /sync`, `/pause` and `/resume` go through `Guard`. It checks `Origin` (or `Sec-Fetch-Site: same-origin` when there is no `Origin`) before the handler runs. `TestSourcesForeignOriginChangesNothing` checks the 403 and an empty backend call log for all three routes. `TestSourcesActionsNeedPost` checks 405 for `GET`.
- **No raw daemon text**: The handlers never print `err` or `APIError.Message`. `?msg=` is a key that maps to a fixed text; an unknown key gives no notice. `TestSourcesSyncOtherErrorIsNotLost` and `TestSourcesMessageIsNeverEchoed` cover both. Source names, warnings, `LastSync.Error` and `LastError` are API data that FR-050/FR-053 ask to show; `html/template` escapes them (`TestQueueEscapesErrorText`).
- **PRG and htmx**: Without `HX-Request` (or with `HX-Boosted` / history restore) the actions answer 303 to `/sources`; with `HX-Request` they answer 200 with the `sources-list` part. `Vary: HX-Request, HX-Boosted, HX-History-Restore-Request` is set on both answers. Forms have `action` + `method="post"`, so the page works without JavaScript (FR-083).
- **CSP**: No `style=` attribute, `<style>` or inline script in the new templates. `TestQueueUsesNoInlineStyle` checks the page and both parts.
- **Changed test `TestSourcesDaemonDownShowsBanner`**: The change is correct. In `views.go:145`, `isDown` returns false for an `*apiproto.APIError`, because that error means the daemon answered. The old input (`APIError{Code: "unavailable"}`) therefore gives the "refused" banner, not the "not running" banner that the test asks for. `apiclient.ErrNotRunning` is the real error for a stopped daemon, and `page_feed_test.go:430` uses it too. `html.UnescapeString` is needed because `html/template` writes the backticks in the banner as `&#96;`; `page_summary_test.go:123` and `integration_test.go:219` do the same. The test still checks that no source is shown.

## Positives

- `sourcesMessages` keeps every notice a fixed text, and the comment in the code says why.
- The `<meter>` bar keeps the CSP strict, and `Max` is never 0, so all-zero days still render (test `TestQueueAllZeroDaysDoNotBreakBars`).
- Live triggers match contracts/live.md: `sources-list` on `sync.started`, `sync.finished`, `warning`, `reload`; `queue-counts` on `sync.finished`, `segment.queued`, `reload`; `cost` on `budget.exhausted`, `reload`.
- The pause and resume calls are wrapped, so a nil backend at route setup does not panic; the comment explains it.
- Golden files pin both pages. `go test ./internal/panel/ -run 'Sources|Queue'` passes.

REVIEW_RESULT: critical=0 warning=2 info=4 report=specs/009-panel/reviews/phase-6-workflow-kit-review.md
