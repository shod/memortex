# Code Review: Phase 6

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits 4ed0548 T026, e056d3f T027, be7d80a T028)
**Files reviewed**: 4 (`internal/search/filter_test.go`, `internal/search/search.go`, `internal/store/candidates.go`, `internal/store/candidates_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

`go test ./internal/store/ ./internal/search/` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Filter code and tests trace to the wrong requirement IDs

- **Category**: Spec compliance
- **File**: `internal/store/candidates.go:17`, `internal/search/filter_test.go:13`, `internal/store/candidates_test.go:69`, `internal/store/candidates_test.go:112`, `internal/search/search.go:105`
- **Problem**: The phase implements FR-015 (optional filters: namespace, project, type, period, combined with AND), as the Phase 6 goal in `tasks.md:123` says. The new and modified `@spec` tags list only FR-009 / FR-010 / FR-011 (ranking and the candidate cap). No code or test in the change references FR-015. Constitution principle VII (Spec-Driven, Traceable) expects code to trace to the requirement it implements, so a search for FR-015 finds nothing.
- **Recommendation**: Add `FR-015` to the `@spec` tags of `CandidateQuery`, `SearchCandidates`, `Searcher.Search`, `filter_test.go` and the two new store tests. Keep FR-011 where the "filters before the cap" behavior is tested.

### [INFO] Phase tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/001-storage-search/tasks.md:127`
- **Problem**: T026, T027 and T028 have commits on the branch, but lines 127-129 still show `- [ ]`. Possible: phase-runner marks them after the review.
- **Recommendation**: Mark T026-T028 as `[X]` when the phase merges.

### [INFO] `To` is an inclusive instant, not an inclusive day

- **Category**: Correctness
- **File**: `internal/store/candidates.go:56`
- **Problem**: Possible problem. `c.occurred_at <= to` compares full timestamps. A caller that passes a date-only `To` (for example `2026-03-31T00:00:00Z` for "until March 31") excludes every card from March 31 after midnight. The spec example "last month" (US3) makes this caller pattern likely. The comparison itself is correct, because `formatTime` always writes UTC with the fixed layout `2006-01-02T15:04:05.000Z07:00`, so string order equals time order.
- **Recommendation**: Document on `Query.From/To` that the bounds are instants. Let the MCP/CLI layer turn a date-only `to` into the end of that day (or use an exclusive upper bound). Add a test when that layer exists.

### [INFO] Namespace default is applied in two places

- **Category**: Maintainability
- **File**: `internal/search/search.go:128`, `internal/store/candidates.go:84`
- **Problem**: T028 added `defaultNamespace = "personal"` and the empty-namespace fallback to `search`, but `store.SearchCandidates` already does the same fallback with its own `defaultNamespace`. Two constants with the same value can drift apart.
- **Recommendation**: Keep the fallback in one layer. `tasks.md` T028 asks for it in `search`, so the store fallback can stay as a defensive guard, but read the value from one exported constant (for example `store.DefaultNamespace`).

### [INFO] Leftover alias after the post-filter loop was removed

- **Category**: Maintainability
- **File**: `internal/search/search.go:143`
- **Problem**: `kept := cands` only renames the slice. It was needed for the old in-memory filter loop and now adds nothing.
- **Recommendation**: Use `cands` directly in `sortCandidates` and the top-K cut.

## Positives

- Filters now apply inside the `hits` CTE before `LIMIT` (`internal/store/candidates.go:53-57`), so a weak but matching card is no longer pushed out by the BM25 candidate cap. This fixes the old behavior where filters ran after the cap.
- Every value goes through bound parameters; there is no SQL string building, so no injection risk.
- The project filter uses a subquery on `projects.slug`, which is `UNIQUE`, so an unknown slug simply gives an empty list without an error.
- `From > To` returns an empty, non-nil list before any store call (`internal/search/search.go:111`), as T028 requires.
- Tests cover each filter alone, combined filters, inclusive bounds, unknown values, `From > To`, and the filter-before-cap case at both the store and the search layer.
- The test-first order is visible in the history: T026 (tests) comes before T027/T028 (implementation).

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/001-storage-search/reviews/phase-6-workflow-kit-review.md
