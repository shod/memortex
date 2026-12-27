# Code Review: Phase 5

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (T032–T039, User Story 3 "Status pages at a glance")
**Files reviewed**: 16 (5 Go, 3 templates, 1 CSS, 7 golden files)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: the review ran read-only (git commands only). Tests and `mise run check` were not run by the reviewer.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 1 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **4** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `costData.Tiles` is dead code outside its test

- **Category**: Maintainability
- **File**: `internal/panel/page_queue.go:43-47`, `internal/panel/page_queue.go:103-108`
- **Problem**: `Tiles` (T033) is filled in `costView`, but no template reads it. `queue.html:37-39` builds the spend tiles from `.Cost.Cost` directly and computes the faint class inline (`eq .Today.USD 0.0`). The two copies also disagree: `Tiles` has four tiles with labels "Today spend", "Today cards", "Month spend", "Month cards"; the page shows three tiles "Spend today", "Cards today", "Spend this month" (design: "the three spend tiles of Summary"). `TestCostZeroTilesAreFaint` (`internal/panel/page_queue_test.go:412`) tests only the dead data, so it gives false confidence: the faint class on the rendered tiles has no direct test, only the golden. Constitution VIII: "No abstraction without a second real use."
- **Recommendation**: Pick one way. Either remove `Tiles`, `costTile` and `TestCostZeroTilesAreFaint` and add a render test for the faint class of the three spend tiles, or render the spend tiles from `Tiles` (three tiles, the design labels) and drop the inline `eq` checks. Do the same choice for `DayRows` (see INFO below) so the queue view has one pattern.

### [WARNING] Summary page order does not match FR-030 and the design; no task owns it

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/summary.html:40-42`
- **Problem**: FR-030 and `docs/design/panel-visual.md` "Summary" require: 1) the paused notice, 2) the tile row, 3) two columns "Newest cards" (`flex: 3 1 520px`) and "Sources" (`flex: 1 1 300px`). The `content` block still renders `summary-sources`, `summary-cards`, `summary-cost` in that order, with no `.cols` wrapper. So in `summary.golden` and `summary-paused.golden` the tiles and the paused notice are at the bottom of the page (line 104), and "Sources" is above "Newest cards". The paused notice at the bottom is easy to miss, which works against SC-005. No task of Phase 4 or 5 owns the `content` order: T028, T034 and T035 each rewrite one part only. `.cols`/`.col-main`/`.col-side` arrive in Phase 6 (T042, for the Card page).
- **Recommendation**: Change `content` to `summary-cost`, then a `.cols` row with `summary-cards` (`.col-main`) and `summary-sources` (`.col-side`). The ids and triggers stay, so FR-030/FR-040 hold. Add a task for it (for example via `/speckit-converge`), after T042 or with the `.cols` CSS moved earlier, and regenerate the Summary goldens.

### [WARNING] The Exchange row state badge has no test

- **Category**: Test quality
- **File**: `internal/panel/page_summary.go:64-79`, `internal/panel/web/templates/summary.html:12-13`
- **Problem**: T035 adds `exchangeBlock.State`. The mapping is correct for the documented statuses (`apiproto.ExchangeLastRun.Status`: ok, partial, failed, skipped): disabled → `stateOf("off")` = none/"off"; enabled → ok/"on"; a last run `partial` → warn, `failed` → fail; `ok` and `skipped` keep ok. But no test checks `State`: `exchange_more_test.go` checks only `Details`, `page_summary_test.go:368-399` checks only the head text, and no golden has the Exchange row (the fake backend has no exchange). A regression in the badge or in the `source-exchange` markup would pass all tests. FR-031 says "The last row MUST be `Exchange`" — this is not checked either.
- **Recommendation**: Add a table test for `newExchangeBlock(...).State` (nil, disabled, enabled without run, run ok, partial, failed, skipped). Add one render assertion that the Exchange row is the last `source-row` in `summary-sources` with the expected `state-<kind>` class, or a golden with an exchange fixture.

### [WARNING] The queue budget-pause line does not use the notice style

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/queue.html:34`
- **Problem**: The carder budget pause renders as `<p class="paused">`. `panel.css` has no `.paused` rule (not on this branch and not on the base), so the line shows as plain body text. `contracts/ui.md` defines `.notice` as the class for "notice (paused, daemon banner)", and Summary (`summary.html:32`) and Sources (`sources.html`) use `.notice` for their paused states. FR-036 does not list this line, so the text must stay (FR-040), but the style is the contract's notice.
- **Recommendation**: Render it as `<div class="notice" role="status"><span>Carder paused until …</span></div>` and keep the text. Regenerate `queue.golden`. Remove the `paused` class if nothing else uses it.

### [INFO] The `mcp-failures` line in the Sources panel is required, but its place is a leftover

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/summary.html:6`
- **Problem**: The line is not a pure duplicate of the tile: it carries the last failure text (`· last: search at … — <error>`), which `TestSummaryShowsMCPFailures` (`page_summary_test.go:309`, FR-052 of feature 009) requires, and FR-040 keeps existing user texts. But the mockup has no such line in the Sources panel; it sits above the source rows and repeats the count of the new "MCP failures, 24 h" tile.
- **Recommendation**: Keep the text, but move it into the MCP tile as a `.tile-sub` line (only the `last: …` part when present), so `summary-cost` holds it. Note that `summary-cost` does not reload on SSE events of MCP failures today; check that the old line had no such trigger either before you move it.

### [INFO] The day row sizes differ from the mockup

- **Category**: Spec compliance
- **File**: `internal/panel/web/static/panel.css:222-231`, `internal/panel/web/templates/queue.html:41-44`
- **Problem**: `docs/design/panel-visual/queue.html` uses: mono 12 px (the design "Meta" role), `column-gap: 32px`, row `padding: 5px 0`, `gap: 12px`, spend right-aligned in a 44 px column, cards as a bare number right-aligned in a 40 px column, a meter that fills the rest (`flex: 1 1 0; min-width: 40px`), and a header line `Day · Spend · Cards`. The implementation uses 13 px, `column-gap: 24px`, `padding: 6px 0`, `margin-left: auto` on the spend, the text `N cards`, a fixed 96 px meter and no header line. The panel title shows `Largest day $X` (`queue.html:41`) in a span with no class; the mockup shows `max $X per day` in mono 12 px `--faint`. SC-004 asks for structural match only, so this is not a blocker.
- **Recommendation**: Align with the mockup: 12 px, `column-gap: 32px`, fixed spend and cards columns, a flexible meter, and the header line. Give the title span `mono faint` classes. Decide the title text (`max $X per day` is a new label; FR-040 allows panel title texts of the design).

### [INFO] Summary paused notice now reloads on different events

- **Category**: Correctness
- **File**: `internal/panel/web/templates/summary.html:30-32`
- **Problem**: Possible staleness. The paused text moved from `summary-sources` (reloads on `brain:sync.started`, `brain:sync.finished`) to `summary-cost` (reloads on `brain:card.created`, `brain:budget.exhausted`). No SSE event exists for pause/resume, so both versions can be stale, but after a resume the old part refreshed on the next sync start; the new one waits for a new card or a reload. The side status block still shows the sync state.
- **Recommendation**: Accept and note it, or (if the order fix above happens) consider an extra `brain:sync.started from:body` trigger on `summary-cost`. Adding a trigger changes the live contract, so it needs a contract update.

### [INFO] Test tags reference FR-053 of another feature

- **Category**: Test quality
- **File**: `internal/panel/page_queue_test.go:372`, `:383`, `:397`, `:414`
- **Problem**: The T032 tests carry `@spec FR-053`. Spec 027 has no FR-053; the requirement is FR-036 of 027 (FR-053 is the queue page of `specs/009-panel/spec.md`). Traceability tools that read the active feature will not match.
- **Recommendation**: Use `@spec FR-036` (and keep FR-053 only if the 009 reference is intended, written with the feature number).

### [INFO] `DayRows` and the inline `eq` checks are two ways to do the same thing

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/queue.html:44`, `internal/panel/web/templates/queue.html:5-10`
- **Problem**: Day rows read the zero flag from `DayRows` with `index $rows $i`; the queue tiles and spend tiles compute it inline with `eq`. Both work, but sibling markup uses two patterns.
- **Recommendation**: Resolve together with the `Tiles` finding.

### [INFO] `.sr-only` is incomplete

- **Category**: Maintainability
- **File**: `internal/panel/web/static/panel.css:291`
- **Problem**: The rule lacks `clip`/`clip-path`, `white-space: nowrap`, `margin: -1px` and `border: 0`. One pixel of the "Action" header text can show, and a long word can wrap into the 1 px box.
- **Recommendation**: Use the common pattern: `position: absolute; width: 1px; height: 1px; padding: 0; margin: -1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; border: 0;`.

### [INFO] The Exchange row repeats the word and keeps "on" with a fail color

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/summary.html:13-14`, `internal/panel/page_summary.go:77-79`
- **Problem**: The row shows the name "Exchange", the badge, and then the head text "Exchange: off (sync.dir is not set)" again. The mockup shows only `off · sync.dir is not set`. After a failed last run the badge shows the word "on" in the fail color, while other badges show the result word (`failed`, `partial`).
- **Recommendation**: Show the head without the `Exchange:` prefix, or only the reason. Consider the last run status as the badge word when it is warn or fail.

## Checked and OK (point 7 of the request)

- Every form of `specs/009-panel/contracts/routes.md` stays: `POST /sync` with the `source` field (empty for all, the name per row), `POST /pause`, `POST /resume`, all with `action`/`method` for no-JS and `hx-post`, `hx-target="#sources-list"`, `hx-swap="outerHTML"`.
- Every live part id and trigger of `live.md` stays: `summary-sources`, `summary-cards`, `summary-cost`, `sources-list`, `queue-counts`, `cost`, with the same `hx-get` and `hx-trigger` values.
- All new CSS colors use tokens (`var(--line)`, `--text`, `--muted`, `--faint`); no hex, `rgb` or `hsl` value in the added lines. No `style` attribute in the templates.
- 360 px: `.days` falls to one column below 680 px, `.day-row` and `.sync-bar` wrap, long values use `overflow-wrap: anywhere`, and the Sources table sits in `.table-wrap`. The removed duplicate `.table-wrap` rule is still defined once (`panel.css:317`).
- Text changes on Sources ("Sync all sources", the paused notice) and Queue (tile labels, panel titles) are the labels of the design that FR-035, FR-036 and FR-040 allow.

## Positives

- Test-first order kept: T032 red tests, then T033 code; tests check real values ("$0.60", "$0.00", per-row flags).
- New paused and running goldens for Summary, Sources and Queue cover both states of each page.
- The `stateOf` mapping is reused for source rows, results and Exchange, so the colors stay consistent with the side status block.
- Template comments carry `@created-by` and `@spec` tags.

REVIEW_RESULT: critical=0 warning=4 info=7 report=specs/027-panel-visual-refresh/reviews/phase-5-workflow-kit-review.md
