# Code Review: Phase 4

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (T022–T031, User Story 2 "Scan cards fast")
**Files reviewed**: 13
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Tests and `mise run check` were not run by this review (read-only skill). phase-runner runs the checks.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Feed row puts the time inside the meta line, not in a left column as in the mockup

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/feed.html:2`
- **Problem**: `docs/design/panel-visual.md` (Feed, item 3) and `docs/design/panel-visual/feed.html`
  show the time (`HH:MM`, mono, faint) as a separate column on the left of the row. The type,
  title and project line and the summary sit in a block to the right of it, so the summary is
  indented under the title. `feed-row` renders the time as the first item of `.card-meta`. The
  meta line wraps with the time, and `.card-summary` starts under the time at the left edge. Search
  uses the left-column structure for the rank (`.hit-rank` + `.hit-card`), so Feed is not
  consistent with it or with the mockup.
- **Recommendation**: Render the feed row as a flex row like `.hit`: a time cell (`mono faint`,
  fixed width) and a body cell that holds `card-meta` (type, title, project) and `card-summary`.
  Add the needed rule to `panel.css` with tokens only, then regenerate `feed.golden`.

### [WARNING] The nine-type fixture set is not used in any page golden

- **Category**: Test quality
- **File**: `internal/panel/helpers_test.go:525`
- **Problem**: The Phase 4 "Independent Test" in tasks.md says: render Summary, Search and Feed
  with fixture cards of all nine types and one unknown type, and check the type class, glyph, name
  and summary clamp class in the golden files. `useFixtureCards` is only called in
  `TestFixtureCards`. `fixtureCards()` is used only at the `card-row` sub-template level
  (`render_test.go:281`). The regenerated goldens show only `note` (summary, feed) and `decision`
  (search). The `feed-row` variant, the emoji/CJK title and the five-line summary are never
  rendered through a full page, and the feed row has no test with a non-empty summary.
- **Recommendation**: Add page-level tests (or extra goldens) that call `useFixtureCards` and
  render `/`, `/search?q=...` and `/feed`. Check all ten `type-*` classes, `card-summary` and the
  `hhmm` times there, or keep the existing goldens and add one fixture golden per page.

### [INFO] No render check of the meter for zero scores and for the "More results" part

- **Category**: Test quality
- **File**: `internal/panel/page_search_test.go:508`
- **Problem**: The zero-score and "More results" tests check `searchData` (`TopScore`,
  `MeterMax()`, `Rank`) but not the HTML. The template logic is correct: `MeterMax` returns 1 when
  `TopScore` is 0, so the markup is `min="0" max="1" value="0"` (an empty meter, valid). Inside
  `range`, `$` is the `searchPage` passed to `search-results`, both from `content`
  (`{{template "search-results" .}}` inside `{{with .Data}}`) and from `renderPart(...,
  "search-results", sp)`, so `$.Data.MeterMax` resolves to `searchData.MeterMax` in both paths.
  Only the full page is covered by `search.golden`.
- **Recommendation**: Optional: add one partial-request test (`HX-Request: true`,
  `limit=20`) that asserts `<meter min="0" max="..."` and one with all scores 0 that asserts
  `max="1"`.

### [INFO] Possible visual seam: a continued day renders as a second panel without a head

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/feed.html:7`
- **Problem**: Possible. When "Older cards" loads a page that continues the last day, `feed-days`
  renders a new `.panel` without `.panel-head` after the previous panel. The day then shows as two
  panels with a gap of 16 px. The template comment documents this choice, and the mockup does not
  show the paging case.
- **Recommendation**: Accept as designed, or note it in `docs/design/panel-visual.md` (Feed) so
  the manual check does not report it as a bug.

## Checks requested by the caller

1. **Goldens vs mockups** (inline styles ignored):
   - `search.golden` matches `search.html`: filter panel with Query, Project, Type, From, To and a
     primary "Search"; a "Results" panel with head text "score"; rows with rank, card row (type,
     title, project, date, summary), score number and meter; "More results" as a centered link
     button. The golden uses `ol/li` instead of `div`, which is fine.
   - `summary.golden` matches the "Newest cards" panel of `summary.html`: head "Newest cards" with
     "Open feed", card rows with type, title, project, date and summary. The two-column layout with
     the "Sources" panel and the tile row are Phase 5 (T034, T035), not this phase.
   - `feed.golden` matches the panel per day with mono date and weekday in the head, `HH:MM` time,
     project only, and "Older cards" as a centered button. The row structure differs (see the first
     WARNING).
2. **Meter**: correct. `TopScore` is the largest score after the page is cut to `Limit`;
   `MeterMax` is `TopScore` if > 0, else 1. Scores are positive (`internal/store/candidates.go:65`
   negates `bm25()`), so `value` is never below `min="0"`. `$` is the right object in both the full
   page and the partial (see the INFO finding).
3. **Contracts of `specs/009-panel/contracts/routes.md` and `live.md`**: kept. Search form
   `action="/search" method="get"`, field names `q`, `project`, `type`, `from`, `to`; `limit` in
   the "More results" URL; `#search-results` with `hx-target="#search-results"
   hx-swap="outerHTML" hx-push-url="true"`. `summary-cards` keeps its id, `hx-get` and its three
   triggers. `feed-top` keeps its id, `data-project`, `hx-get`, `hx-trigger="brain:feed-card,
   brain:reload from:body"` and `hx-swap`. `#feed-older` and the `.feed-more` cursor link keep
   `hx-target="closest .feed-more" hx-swap="outerHTML" hx-push-url="false"`. `live.js` selects only
   `[data-project]` and `select[name=project]`, both unchanged.
4. **panel.css (T029 rules)**: no literal colors; all colors are tokens (`--line`, `--faint`,
   `--raised`, `--text`, `--accent`). 360 px: `.main` padding is 16 px per side below 768 px, the
   panel body leaves about 294 px; `.hit` fixed parts are 20 + 12 + 12 + 72 = 116 px, so
   `.hit-card` (`flex: 1 1 0; min-width: 0`) keeps about 178 px, and titles and summaries wrap with
   `overflow-wrap: anywhere`. `.hit-score meter { width: 72px }` beats the global `meter` width by
   specificity. `.card-row:last-child` removes the inner rule, so a hit has one row rule only. No
   horizontal overflow found.

## Positives

- `TopScore` is computed after the cut to `Limit`, and the largest score wins even when it is not
  first; tests cover this, zero scores and the larger "More results" page.
- `card-row` is one shared sub-template; Summary and Search use it, and the `SearchHit` embedding
  lets the same template render hits.
- All htmx ids, triggers, targets and form names of the 009 contracts are unchanged.
- New CSS uses tokens only and keeps the narrow-window rules intact.
- `hhmm` and `weekday` use the local zone and handle the zero time; the tests include a case where
  the local day differs from UTC.
- Card-row tests check escaping of title and summary and the emoji/CJK title.

REVIEW_RESULT: critical=0 warning=2 info=2 report=specs/027-panel-visual-refresh/reviews/phase-4-workflow-kit-review.md
