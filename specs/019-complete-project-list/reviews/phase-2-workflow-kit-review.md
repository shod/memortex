# Code Review: Phase 2

**Date**: 2026-11-12
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (tasks T002–T008)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No test for the 500 `internal` answer of GET /projects

- **Category**: Test quality
- **File**: `internal/api/handlers_read.go:371` (error branch); tests in `internal/api/projects_test.go`
- **Problem**: The contract (`contracts/http-api.md`, Errors table) lists `500 internal` when the store read fails. The tests cover 200, empty list, 401, 405 and 503, but not the store-error path. T005 does not ask for this case, so this is a possible gap only.
- **Recommendation**: If the `Deps.Store` seam allows a failing store (for example a closed store), add one test that expects `500` with code `internal` and no error text in the body.

### [INFO] Store tests do not use the T001 fixture that T002 names

- **Category**: Test quality
- **File**: `internal/store/projects_test.go:326`
- **Problem**: T002 says the tests run "on the T001 fixture" (`storetest.SeedProjectSpread`). The tests use a local helper `seedProjectCards` because package `store` cannot import `storetest` (import cycle, as the comment says). The behavior checks (12 slugs in byte order, project `empty` skipped, namespace rules, read-only store) are all present, and `internal/api/projects_test.go:31` covers the T001 fixture end to end. This is a documented deviation, not a defect.
- **Recommendation**: No change needed. Optionally note the deviation in `tasks.md` or `research.md` so the next reader does not search for the fixture use.

### [INFO] Traceability tags in the client test file are not attached to a declaration

- **Category**: Maintainability
- **File**: `internal/apiclient/projects_test.go:12`
- **Problem**: The `@created-by T007` / `@spec FR-001, FR-010` comment is a free-floating block between the imports and the first test, separated by an empty line. Other new code in this phase puts the tags in the doc comment of each function. A tag scanner that reads doc comments may miss these tags (possible).
- **Recommendation**: Move the tags into the doc comments of `TestProjectsDecodes` and `TestProjectsUnavailableIsAPIError`.

## Positives

- `ProjectsWithCards` matches research R2 and the contract exactly: `EXISTS` subquery, `ORDER BY p.slug`, empty namespace means `personal`, non-nil empty slice, errors wrapped as `store: projects with cards: %w`.
- The handler follows the sibling read handlers: `storeOrUnavailable`, fixed `internal` error without the error text, explicit non-nil slice so the answer is never `null`.
- The route uses the shared middleware, and tests check 401, 405 and 503 through the full handler (FR-009, FR-010).
- Store tests cover sorting, a project with no card, the empty store, namespace isolation and a `ReadOnly` store.
- `apiproto` tests lock both the snake_case key and the `{"projects":[]}` encoding.
- The client method reuses `getJSON` in the same way as `Sources`; tests check the request line, tolerance of unknown fields and the typed `APIError`.
- Docs change (T008) is minimal: one entry in PRD FR-60 and in the architecture endpoint list, no other text changed.
- SQL uses a bound parameter; no injection risk. The query can use `idx_cards_project` for the `EXISTS` lookup.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/019-complete-project-list/reviews/phase-2-workflow-kit-review.md
