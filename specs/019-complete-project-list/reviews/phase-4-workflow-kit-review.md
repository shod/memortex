# Code Review: Phase 4

**Date**: 2026-11-12
**Feature**: specs/019-complete-project-list
**Scope**: git diff 019-complete-project-list...HEAD (tasks T012–T014, User Story 2)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Accepted design points, not reported: `card.created` merging on every screen, the reload on a `dropped` event and `newPicker` adding the selected project are T018/T019 (phase 5); the FR-008 error fallback is phase 5.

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

### [INFO] Stale test comments after the switch from `Cards` to `Projects`

- **Category**: Test quality
- **File**: `internal/tui/model_test.go:301-303`; `internal/tui/model_test.go:116`
- **Problem**: The `projectSlugs` comment says "the first cards page of runningBackend shows only two of them". After T014, `runningBackend` no longer sets `OnCards`, so there is no cards page. The test that proves the list does not come from `Cards` is the `Cards calls = 0` check, not the fixture. The error text in `TestModelStatusAnswerConnectsLoadsProjectsAndOpensStream` still says "no duplicates", but the fixture `{"zeta", "alpha", ""}` has no duplicate, and the new code does not remove duplicates (the daemon answer is unique).
- **Recommendation**: Update the `projectSlugs` comment to say that `Cards` is not called. Remove "no duplicates" from the error text, or add a duplicate to the fixture if the model must remove duplicates.

### [INFO] List building is inline in `Update`, next to the similar `addProjects`

- **Category**: Maintainability
- **File**: `internal/tui/model.go:344-352`
- **Problem**: The `projectsMsg` branch builds a filtered, sorted copy inline in the big `Update` switch. `addProjects` (`model.go:292`) holds the other half of the list rules (non-empty, sorted, unique). Phase 5 (T019) adds more list rules (event project, selected project). With the rules in two places, they can drift apart, for example on duplicates.
- **Recommendation**: Possible improvement: move the branch into a method such as `setProjects(list []string)` next to `addProjects`, so all `m.projects` rules live in one place before T019.

## Positives

- `apiBackend.Projects` follows the `Cards`/`Card` pattern exactly (`b.current()`, then the client call); traceability tags are present (FR-004, FR-010).
- `cardsMsg`, `cardsCmd` and `projectsPage` are gone; no references remain.
- `projectsCmd` uses `callTimeout`, as T014 asks.
- The success branch makes a copy, so the answer slice is not aliased, and drops empty slugs.
- The error branch keeps `m.projects` and sends a connection error to `onConnLost`, as `cardsMsg` did; `TestStreamFailedCallClosesStreamAndKeepsAddress` now covers `projectsMsg`.
- The fake backend has the list, the error and a call counter, as T012 asks, and the counter is mutex-guarded.
- The T013 tests match the task: one `Projects` call and zero `Cards` calls after connect, 12 slugs sorted after "all projects" in the search picker before any search, the same options in the feed picker, and a second `projectsMsg` that removes a gone slug.
- `TestStatusScreenKeysCallNoControlMethod` allows `Projects` as a read call, so the FR-032 check stays correct.
- `go test ./internal/tui/` passes.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/019-complete-project-list/reviews/phase-4-workflow-kit-review.md
