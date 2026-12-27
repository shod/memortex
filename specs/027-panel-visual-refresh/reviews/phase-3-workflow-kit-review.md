# Code Review: Phase 3

**Date**: 2026-11-17
**Feature**: specs/027-panel-visual-refresh
**Scope**: git diff 027-panel-visual-refresh...HEAD (tasks T018–T021, User Story 1 "One shell on every page")
**Files reviewed**: 16 (11 source/template/CSS files, 5 golden files)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Narrow-window rule removes the 1240 px content cap on wide windows

- **Category**: Spec compliance
- **File**: `internal/panel/web/static/panel.css:318`
- **Problem**: `.main, .main > main, .page-head, ... { max-width: 100%; }` has the same specificity as
  `.main > main { max-width: 1240px; }` (line 307) and `.page-head { ... max-width: 1240px; }`
  (line 310), and it comes later. So the later rule wins and the content column and the page header
  are no longer capped at 1240 px. The design "Shell" (docs/design/panel-visual.md) says "The content
  column is at most 1240 px wide" (FR-010: "the shell of the design"). On a wide monitor the content
  and the header rule now stretch to the full window width. The rule also adds nothing at narrow
  widths: a block with `max-width: 1240px` is already never wider than its container.
- **Recommendation**: Drop `.main > main` and `.page-head` from the line 318 selector (or use
  `max-width: min(1240px, 100%)` on lines 307 and 310). `.main` and the `.page-head-form` rules can
  stay, but they are also redundant because both are flex items with `min-width: 0`.

### [INFO] Header forms differ from the mockups in label style and landmark

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/layout.html:16`
- **Problem**: The mockups (docs/design/panel-visual/summary.html, card.html, sources.html,
  queue.html) show the quick search as `<form role="search">` with `placeholder="Search the cards"`
  and `aria-label`, and no visible label text. The implementation keeps the visible label
  "Search the cards" and has no `role="search"`. T019 says "keep the form fields and actions", so
  this is acceptable, but it is a visual difference from the mockup in the header row (the visible
  label makes the header form wider). The Feed filter matches the mockup (label "Project", select,
  "Show"). Search and Settings correctly have no header form. The Card mockup also shows `#<id>`
  next to `h1`; that is planned in T041, not this phase.
- **Recommendation**: Decide in a later task (CSS or T041-era header work) whether to match the
  mockup: add `role="search"`, and either hide the label text visually or accept the difference.

### [INFO] Possible horizontal page scroll at 360 px from tables that are not yet in `.table-wrap`

- **Category**: Correctness
- **File**: `internal/panel/web/templates/sources.html:11`
- **Problem**: Possible. SC-006 allows horizontal scroll only inside table wrappers, but no template
  uses `.table-wrap` yet (summary, sources, queue tables are bare). The Sources table has 8 columns:
  8 x 24 px cell padding = 192 px plus the "Sync now" button and the minimal text. Text can break
  anywhere (body `overflow-wrap: anywhere`), so the table probably fits the 328 px content box
  (360 − 2 x 16 px), but it is tight. Other fixed widths in panel.css are safe at 360 px:
  `.type` 84 px, `meter` 12rem with `max-width: 100%`, `.tiles` `minmax(min(200px, 100%), 1fr)`,
  `.side` basis 208 px and `.main` basis 560 px (both shrink, `min-width: 0`, and wrap; the media
  query sets basis 100%). No `min-width` with a fixed value exists. Long mono text (address, paths,
  code) wraps through the inherited `overflow-wrap: anywhere`; `pre` uses `pre-wrap`. Inputs and
  selects have `max-width: 100%`; `select` is a compressible form control, so a long project name
  in the Feed filter does not force the header wider. The header row, `.page-head-form` and its form
  wrap (`flex-wrap`) and the `h1` can break anywhere.
- **Recommendation**: No change in this phase. T036 and the other page tasks wrap the tables in
  `.table-wrap`; T054 checks 360 px by hand. Verify the Sources table at 360 px in T054.

### [INFO] Duplicate and redundant CSS rules

- **Category**: Maintainability
- **File**: `internal/panel/web/static/panel.css:317`
- **Problem**: Line 320 repeats line 267 (`.table-wrap { overflow-x: auto; max-width: 100%; }`).
  Line 317 sets `overflow-wrap: anywhere` on elements that already inherit it from `body`
  (line 160), and `.card-meta a`, `.card-summary` already set it (lines 222, 224).
  Line 319 `input, select` partly repeats the input block at line 259.
- **Recommendation**: Remove the duplicate `.table-wrap` line; keep line 317 only if it is meant as
  explicit documentation, otherwise remove it.

### [INFO] Stale comment on the shell block

- **Category**: Maintainability
- **File**: `internal/panel/web/static/panel.css:283`
- **Problem**: The comment says "Narrow-window rules are in a later task." T020 has now added them
  at the end of the file.
- **Recommendation**: Change the comment to point to the "Narrow window" block below.

### [INFO] Header selector values are duplicated as literals in the layout

- **Category**: Maintainability
- **File**: `internal/panel/web/templates/layout.html:49`
- **Problem**: The Go constants `headerQuickSearch` and `headerProjectFilter` (render.go:20-23) and
  the template literals `"quick-search"` and `"project-filter"` must stay equal. A typo on one side
  renders no form without an error. `TestShellHeaderForm` covers all seven pages, so the risk is low.
- **Recommendation**: Keep as is, or add a short comment in layout.html that names the Go constants.

## Requested checks

1. **Goldens vs mockups (header part)**: Summary, Card, Sources and Queue goldens carry the quick
   search form in `.page-head` inside `.page-head-form`; Feed carries the project filter with
   "all projects" plus the projects and the `selected` mark; Search and Settings carry only `h1`
   (no golden changed for them). The Card golden no longer marks the Search link. This matches
   the mockups and the design "Shell", except the label style and `role="search"` (INFO above)
   and the Card `#<id>` (planned in T041).
2. **Narrow window at 360 px**: see the INFO finding on tables. Except for bare tables, nothing in
   panel.css can force a horizontal page scroll. The one real CSS problem is the lost 1240 px cap on
   wide windows (WARNING).
3. **`hidden` with a display rule**: `.notice[hidden] { display: none; }` (line 240, specificity
   0,2,0) beats `.notice { display: flex; }` (0,1,0), so the status banner with `hidden` stays
   hidden. It is the only element with the `hidden` attribute in the templates. `input[type=hidden]`
   elements get `min-height` and padding from the `input` rule, but the browser default stylesheet
   hides them with `display: none !important`, so they stay hidden.

## Positives

- The header form is chosen by a small string selector and rendered by template sub-templates, so
  no HTML is built in Go and auto-escaping stays intact.
- The form fields, actions and the Feed `selected` logic did not change; the moved Feed form still
  reads `feedPage.Data` (a struct, so no nil risk).
- `TestShellMarksOneCurrentLink` and `TestShellHeaderForm` cover all seven pages and check real
  values (link href, form action, field name, form count), including the negative cases
  (Card marks no link; Search and Settings have no form).
- The narrow-window media query is small and keeps the design breakpoint (208 + 560 px).

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/027-panel-visual-refresh/reviews/phase-3-workflow-kit-review.md
