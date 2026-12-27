# Code Review: Phase 7

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (tasks T045–T050, US5 "review and act on the report in the panel and the TUI")
**Files reviewed**: 45 (18 code and template files, 27 test and golden files)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`); project rules from AGENTS.md and CLAUDE.md
**Rules not loaded**: none

Checked against: spec.md (US5, FR-008, FR-016, FR-017), plan.md, contracts/ui.md, contracts/http-api.md
(`GET /quality`, `POST /quality/rebuild`, `POST /feedback`, `GET /status` delta), data-model.md,
docs/design/panel-visual.md, AGENTS.md (UI clients read only through the local API, no card text in
browser events, the panel works without JS, redact, the same CSRF/origin protection for panel POST forms).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Quality page shows "Not built yet" and "No cards yet." when the daemon is down

- **Category**: Spec compliance
- **File**: `internal/panel/page_quality.go:139`, `internal/panel/web/templates/quality.html:11`
- **Problem**: When the daemon is down and the view cache is empty, `qualityDataOf` builds a zero
  `qualityData` with `Built: "Not built yet"`. The template then takes the `eq .Report.Total 0` branch
  and shows "No cards yet." and an active "Rebuild now" button. contracts/ui.md says "Daemon down: the
  usual unavailable state". The banner shows, but the page body states false facts (no cards, never
  built). No test covers the daemon-down case of `/quality` (`page_quality_test.go` has none).
- **Recommendation**: Mark the "no data" case in `qualityDataOf` (for example a `Missing` flag when
  `pv.Data` is not a `qualityData`) and render an unavailable line instead of the header, the empty
  text and the counts, like the card page does (`card.html` "The card is not available now"). Add a
  test with a backend that returns an error.

### [WARNING] Thin percent on the panel differs from the CLI/TUI value

- **Category**: Correctness
- **File**: `internal/panel/page_quality.go:118`
- **Problem**: The panel computes `ThinPct = rep.Thin * 100 / rep.Total` (integer truncation). The
  daemon computes `thin_pct` for `GET /status` with `math.Round` (`internal/store/quality.go:552`).
  For 2 thin cards of 3 the panel shows 66% while the CLI and the TUI status row show 67%. The same
  metric shows two numbers in two clients.
- **Recommendation**: Round the same way as the store (`int(math.Round(float64(thin)*100/float64(total)))`)
  or let the report carry `thin_pct`, and add a test case with a non-integer share.

### [INFO] Reason field has no max length in the form

- **Category**: Spec compliance
- **File**: `internal/panel/web/templates/card.html:11`
- **Problem**: contracts/ui.md says the reason field is "optional, max length from settings"
  (`feedback.reason_max`). The input has no `maxlength`. The daemon still checks the length and the
  panel shows the field problem inline, so the impact is small.
- **Recommendation**: Optional: pass the setting into `feedbackBlock` and set `maxlength`, or note in
  the contract that the daemon check is the only limit.

### [INFO] Reason chip "unused" has no style of its own

- **Category**: Correctness
- **File**: `internal/panel/web/templates/quality.html:41`, `internal/panel/web/static/panel.css:556`
- **Problem**: The worst-card chips get class `chip-{{.}}`; `chip-wrong` and `chip-thin` have colors,
  `chip-unused` has none and falls back to the neutral `.chip`. This is possibly intended (unused is
  not a fault), but it is not documented in panel-visual.md.
- **Recommendation**: Optional: add a one-line note in the CSS comment or panel-visual.md.

### [INFO] TUI quality text duplicates the CLI code

- **Category**: Maintainability
- **File**: `internal/tui/status.go:302`, `internal/tui/status.go:322`
- **Problem**: `qualityAgo` and `qualityText` are copies of `internal/app/status.go:424` and `:444`.
  The contract requires "the same text as the CLI status line"; two copies can drift (they already
  differ slightly: the TUI wraps `ErrorClass` in `oneLine`).
- **Recommendation**: Optional: move the formatter to a package both may import (for example
  `apiproto` or a small shared helper allowed by `.go-arch-lint.yml`), or add a test that compares
  both outputs for the same inputs.

## Positives

- All new POST routes (`POST /cards/{id}/feedback`, `POST /quality/rebuild`) are registered on the
  mux behind `Guard` (`handler.go:90`), so they get the same session and Origin/Sec-Fetch-Site check
  as the other panel POST forms.
- Both forms work without JavaScript: plain `method="post"` forms with 303 PRG redirects; htmx only
  swaps the feedback block, and a partial request gets status 200 with inline problems.
- The panel reads only through the `Backend` interface (local API client); the mark goes with
  `source=user`, `client=panel`, and the verdict is checked before the call.
- `mapEvent` forwards only the card id for `feedback.recorded` and only the name for `quality.built`;
  no verdict, reason or card text reaches the browser.
- The reason text is redacted in the daemon (`internal/quality/feedback.go:65`) before it is saved
  or shown; the panel does not log it.
- The quality filter stays in the URL, the live part URL carries it, and the rebuild redirect keeps it.
- Good test coverage: goldens for full, empty, never-built and filtered reports, feedback success,
  duplicate, validation, unknown card and daemon error paths, the wrong chip on rows, hub events, and
  TUI status and card goldens.

## Resolution (phase-runner)

- WARNING daemon down on `/quality`: fixed. With no data the page shows only the unavailable
  note; no "Not built yet", no "No cards yet." and no rebuild form. The live part stays, so the
  page recovers. `TestQualityDaemonDownShowsUnavailableState` covers `/quality` and `/parts/quality`.
- WARNING thin percent: fixed. The panel rounds like the store (2 of 3 gives 67%).
  `TestQualityThinPercentIsRounded` checks it.
- INFO tasks.md checkboxes: marked after this review.
- Other INFO findings: left as they are (reason `maxlength`, `chip-unused` style, TUI copy of the
  CLI quality text); the daemon validates the reason length.

REVIEW_RESULT: WARN
