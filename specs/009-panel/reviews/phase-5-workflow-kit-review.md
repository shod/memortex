# Code Review: Phase 5

**Date**: 2026-11-09
**Feature**: specs/009-panel
**Scope**: git diff 009-panel...HEAD (T028, T029)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Live reload of feed-top drops the older pages that the user loaded

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/feed.html:9`
- **Problem**: The `#feed-top` section holds the first page and also every older page that "Older cards" appended (the `feed-more` link sits inside the section and swaps itself with `outerHTML`). On `brain:card.created` or `brain:reload` the whole section is replaced by `/parts/feed-top`, which renders only the newest page (`feedTopPart` in `internal/panel/page_feed.go:121` calls `feedView` without cursor). A user who scrolled through three older pages loses them and the scroll position jumps when any card arrives. FR-042 and US3 scenario 4 ask that the new card "appears at the top of an open feed page"; contracts/live.md names the part "feed-top", which suggests only the top changes. Replacing the loaded history is not what US3 scenario 3 plus scenario 4 describe together.
- **Recommendation**: Keep the live part separate from the loaded pages. For example, put only the newest page (or only new cards) in `#feed-top` and render the `feed-more` link and appended pages after the section, or make the part insert new cards with `hx-swap="afterbegin"` and skip cards already shown. Add a test: load page 1, load page 2 as partial, trigger the part, and check that the page-2 markup is not inside the replaced element.

### [WARNING] feed-top reloads for cards of every project, not only the matching one

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/feed.html:9`
- **Problem**: contracts/live.md says `card.created` reloads `feed-top` "when the project matches", and FR-042 says "the card matches the feed filter". The trigger is `brain:card.created from:body` with no filter, and `live.js` does not filter either. With `?project=x`, a card of project `y` reloads the part. Together with the finding above, this resets the loaded pages for cards that are not even shown.
- **Recommendation**: Add an htmx event filter on the trigger, for example `brain:card.created[detail.project=='x'] from:body` built from the selected project (empty project: no filter), with the value escaped for a JS string in an attribute. Note `allowEval` is `false` in the htmx config, so event filters need a different approach (for example a small check in `live.js` that triggers a project-specific event such as `brain:card.created:<project>`). Add a test for a card of another project.

### [WARNING] Without JavaScript the "Older cards" page loses its first day heading

- **Category**: Correctness
- **File**: `internal/panel/page_feed.go:97`
- **Problem**: The `day` query parameter is read for every request, not only for the htmx partial. The link `href` is `/feed?cursor=...&day=YYYY-MM-DD`. Without JavaScript (FR-083) the browser loads this as a full page; `Continue` is set, so `feed-days` skips the heading of the first group (`feed.html:1`). The full page then starts with cards under no day heading. The same happens for a boosted or history-restore request of that address.
- **Recommendation**: Apply `day` only when `partial` is true (for example `if partial && validDay(...)`), or drop `Continue` in the full-page branch. Extend `TestFeedOlderCardsFullPageForBoostAndHistory` with `day=` and check that the first heading is present.

### [WARNING] No test covers the project match and the kept older pages of the live part

- **Category**: Test quality
- **File**: `internal/panel/page_feed_test.go:271`
- **Problem**: `TestFeedLivePartReloadsOnCardCreated` checks only the part answer for the matching project. It does not check that a card of another project does not reload the part (contract "when the project matches") and does not check what happens to appended older pages. The two spec gaps above pass the tests for this reason.
- **Recommendation**: Add tests for both cases after the fix.

### [INFO] Partial and full page share one cache key, so a stale full page can lose the project list

- **Category**: Correctness
- **File**: `internal/panel/page_feed.go:53`
- **Problem**: Possible issue. The cache key has `project`, `cursor` and `day`, but not `withProjects`. The `feed-top` part (no projects) and the full page (`/feed`, with projects) use the same key. If the last good read came from the part and then the daemon stops, the stale full page shows the select with only "all projects" (and the selected project).
- **Recommendation**: Add `withProjects` to the key, or always fill `Projects` from the cache entry of the full page.

### [INFO] Older-page partial does not show the "possibly old" note

- **Category**: Correctness
- **File**: `internal/panel/web/templates/feed.html:8`
- **Problem**: Possible issue. `feed-page` renders days and the link, but not the `.Stale` note that `feed-top` renders. When the daemon is down, an older page from the cache appears with no sign that it is old (FR-072 asks for a "possibly old" mark).
- **Recommendation**: Render the stale note in `feed-page` too, or return the banner part with the partial.

## Positives

- `isPartialRequest` excludes boosted and history-restore requests, and the handler sets `Vary` on the three htmx headers; tests cover all three cases.
- `day` is validated with `validDay` before use, and all query values go through `url.Values.Encode` and `html/template`, so links and attributes are escaped (golden shows `&amp;`).
- `groupByDay` is short, uses the given zone and has a test for a UTC card that falls on the next local day.
- The golden file pins the full page markup.

REVIEW_RESULT: critical=0 warning=4 info=2 report=specs/009-panel/reviews/phase-5-workflow-kit-review.md
