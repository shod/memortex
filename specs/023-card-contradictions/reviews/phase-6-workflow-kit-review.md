# Review: Phase 6 — User Story 4 (I see conflicts in the panel and the TUI)

**Base:** `023-card-contradictions` · **Branch:** `phase/6-023-card-contradictions`
**Tasks:** T028, T029
**Files:** `internal/panel/web/templates/card.html`, `internal/panel/page_card_test.go`,
`internal/tui/card.go`, `internal/tui/card_test.go`

## Summary

| Severity | Count |
|----------|-------|
| CRITICAL | 0 |
| WARNING  | 0 |
| INFO     | 2 |

The panel card page shows "Superseded by #N" and "Conflicts with #N" lines with links to
`GET /cards/{id}` (the route exists in `internal/panel/handler.go:82`). The TUI card view
shows the same marks after the meta line, and the marked cards are selectable next to the
related cards, without duplicates. Tests cover both views. Checks (fmt, lint, arch, tests)
pass.

## Findings

### INFO-1 — The `marks` paragraph has no style

- **File:** `internal/panel/web/templates/card.html:8`
- **Problem:** the `marks` class has no CSS rule, so the lines use the default paragraph
  style. This is acceptable, but a conflict line does not stand out.
- **Recommendation:** optional: add a small style for `.marks` later.

### INFO-2 — Marked cards in the TUI list have no title

- **File:** `internal/tui/card.go`
- **Problem:** a marked card that is not in Related shows as "Card #N" because the card
  answer carries only the IDs of marked cards.
- **Recommendation:** optional: carry titles in the marks if users ask for it.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/023-card-contradictions/reviews/phase-6-workflow-kit-review.md
