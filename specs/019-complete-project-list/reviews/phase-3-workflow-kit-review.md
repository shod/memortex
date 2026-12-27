# Code Review: Phase 3

**Date**: 2026-11-12
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (tasks T009–T011, User Story 1)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Accepted design points, not reported: a failed `Backend.Projects` call still fails the panel view (fallback is T016, phase 5); `searchView` builds the list from `Projects` and the selected project only; `live.js` changes are T017 (phase 5).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `itBackend` in the integration test has no `Projects` override

- **Category**: Spec compliance
- **File**: `internal/panel/integration_test.go:47-80`
- **Problem**: T009 says to add `Projects` to the fakes in `integration_test.go`. `itBackend` embeds the real `*apiBackend`, so it compiles, but `Projects` goes to the real daemon. The doc comment says this daemon "has no card store", so `GET /projects` answers 503. Today no integration test opens `/feed` or `/search`, so the suite passes. A future integration test of a full feed or search page will fail with an error page, and the reason is not obvious. The doc comment ("Sources, Cards and Costs answer fixed data") is also incomplete now.
- **Recommendation**: Add `func (b itBackend) Projects(ctx)` with the same `up(ctx)` gate and `b.canned.Projects(ctx)`, and name `Projects` in the doc comment.

### [INFO] No unit test for the new `projectsFrom(list, cards, extra...)` signature

- **Category**: Test quality
- **File**: `internal/panel/feed.go:17`; `internal/panel/feed_test.go`
- **Problem**: T011 says to update `feed_test.go` for the new signature. `feed_test.go` had no direct test of `projectsFrom`, so no change was needed, but the new `list` input has no unit test. The page tests (`TestFeedProjectSelectListsCompleteList`, `TestSearchProjectSelectListsCompleteList`) cover order and the 12-slug list. They do not cover duplicates between `list`, `cards` and `extra`, or empty slugs inside `list`.
- **Recommendation**: Add one table test for `projectsFrom`: overlap of the three inputs, an empty string in `list`, unsorted input, and nil inputs.

### [INFO] Search test fixture `OnCards` is now unused by the search page

- **Category**: Maintainability
- **File**: `internal/panel/page_search_test.go:44`
- **Problem**: `searchView` no longer calls `Cards`, but `searchBackend()` still sets `fb.OnCards.V` with cards of `zeta` and `beta`. The search tests do not read these cards any more. A reader can think the search page still takes projects from a card page.
- **Recommendation**: Remove the `OnCards` fixture from `searchBackend()`, or add a comment that it is not used by the search page.

## Positives

- `apiBackend.Projects` follows the `Sources` pattern exactly (`b.current()`, then the client call); traceability tags are present.
- `projectsPageLimit` and the extra `Cards(Limit: 100)` call are gone from both views; no references remain.
- `feedView` calls `Projects` only for a full page (`withProjects`), and `TestFeedPartRequestDoesNotCallProjects` locks this (FR-005, T010).
- Cache keys did not change, as T011 asks.
- The new tests match T010: 12 slugs in `ProjectsList`, cards of only 4 projects, "all projects" first, both search variants (with and without a query), and the `p09` selection that shows only `p09` cards through `filteringBackend`.
- `TestSearchSelects` now checks one `Projects` call in place of the old `Cards` limit, which matches the new design.
- `go test ./internal/panel/` passes.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/019-complete-project-list/reviews/phase-3-workflow-kit-review.md
