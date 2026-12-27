# Review: Phase 7 — Polish and cross-cutting concerns

**Base:** `023-card-contradictions` · **Branch:** `phase/7-023-card-contradictions`
**Tasks:** T030, T031, T032 (T033 is manual and stays open)
**Files:** `docs/prd.md`, `docs/mcp-setup.md`, `docs/setup.md`

## Summary

| Severity | Count |
|----------|-------|
| CRITICAL | 0 |
| WARNING  | 0 |
| INFO     | 2 |

The PRD has the new FR-10, FR-45 and FR-60 text, the §5 row 023 and the 0.1.7 changelog
entry. The setup docs describe the detection, its settings, the marks in the MCP answers
and `reject-link`. The facts match the code: the debounce and timer in
`internal/app/contradict.go`, the setting defaults in `internal/api/settings.go`, the mark
text in `internal/mcpserver/format.go` and the exit codes in `internal/app/reject_cli.go`.
`mise run check` passes.

## Findings

### INFO-1 — `docs/setup.md` mixes languages

- **File:** `docs/setup.md`
- **Problem:** the new section 9 is in English, and the older sections are still in Russian.
- **Recommendation:** translate the older sections in a separate change.

### INFO-2 — `docs/mcp-setup.md` has an old tool count

- **File:** `docs/mcp-setup.md`
- **Problem:** the text still says "ten tools", and the unknown-tool error list is not
  complete. This was already the case before this feature.
- **Recommendation:** fix it in a separate change.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/023-card-contradictions/reviews/phase-7-workflow-kit-review.md
