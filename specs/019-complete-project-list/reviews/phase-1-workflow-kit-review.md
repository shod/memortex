# Code Review: Phase 1

**Date**: 2026-11-12
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (commit 1611d9d, task T001)
**Files reviewed**: 2
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The test does not check the 25-cards-per-project split of the newest page

- **Category**: Test quality
- **File**: `internal/store/storetest/storetest_test.go:105`
- **Problem**: The doc comment of `SeedProjectSpread` says that p01..p04 have 25 cards each. The test checks only the older projects (`all[4:]`, 1..3 cards) and the set of projects on the newest page. It does not check the per-project count of p01..p04. A change in the fixture that gives an uneven split would still pass. This does not break the T001 acceptance (which asks only for counts and for "only p01..p04" on the page).
- **Recommendation**: Optional. Add a check that `perProject` is 25 for each slug in `newest`, or soften the doc comment.

### [INFO] The `all` slug list is built separately from the seeded slugs

- **Category**: Maintainability
- **File**: `internal/store/storetest/storetest.go:139`
- **Problem**: The returned `all` and `newest` lists come from a second loop and a literal, not from the slugs that `add` seeded. If someone changes the seed loops (for example, the project count), the return values can drift from the data. Possible, low risk; the test catches a count change.
- **Recommendation**: Optional. Derive `all` from the `slugs` slice (deduplicate and sort), or use one constant for the project count in both places.

## Positives

- The helper reuses the existing `SeedCards` and the exported store API, as T001 asks. It adds no new way to seed data.
- The fixture matches T001: 12 projects, the newest 100 cards (hours 100..199) belong only to p01..p04, p05..p12 have 2 older cards each, and the project `empty` has no card.
- Times are distinct and deterministic (UTC, fixed base), so the `CardPage` order (`occurred_at DESC, id DESC`) is stable.
- The test checks real values: project count (13), card distribution, sorted output, and that `CardPage(Limit: 100)` returns exactly p01..p04.
- `t.Helper()`, `t.Context()` and `@created-by T001` tags follow the sibling helpers in the file.
- No secrets or collected text: the constitution rule on `internal/redact` does not apply to this synthetic fixture.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/019-complete-project-list/reviews/phase-1-workflow-kit-review.md
