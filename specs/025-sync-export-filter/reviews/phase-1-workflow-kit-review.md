# Code Review: Phase 1

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (T001, T002, T003)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `internal/brainsync/exchange.go`, `internal/brainsync/export.go`,
`internal/brainsync/export_filter.go`, `internal/brainsync/export_filter_test.go`,
`internal/brainsync/export_test.go`.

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

### [INFO] New `Tombstones` count has no assertion yet

- **Category**: Test quality
- **File**: `internal/brainsync/export_test.go:369`
- **Problem**: T002 sets `rep.Tombstones = len(rep.Notes.RemovedCardKeys)` (`internal/brainsync/export.go:118`), but no test checks the new field. `TestExportWritesTombstoneForDeletedCard` checks only `rep.Notes.Removed`. This is acceptable for a Phase 1 stub; T013/T014 plan to cover the counts.
- **Recommendation**: Optional now. Make sure T013 (d)/(e) assert `rep.Tombstones` for a deleted card, so the T015 split (`len(RemovedCardKeys) - FilteredOut`) has a regression test.

### [INFO] Temporary placeholder for the unused filter parameter

- **Category**: Maintainability
- **File**: `internal/brainsync/export.go:93`
- **Problem**: `_ = filter // not used yet` is a planned placeholder (T002 says "not used yet"). It is correct for Phase 1, but it must not survive Phase 3. In the same way, `ExportFilter.apply` (`internal/brainsync/export_filter.go:22`) is a stub that returns the snapshot unchanged, and the `Export` doc comment does not mention the filter yet.
- **Recommendation**: In T012, remove the placeholder, call `filter.apply(snap)` and update the `Export` doc comment, as tasks.md says.

## Spec compliance notes

- T001: `ExportFilter{Projects []string}` and the stub `apply` match tasks.md and data-model.md, with the required doc comment and `@created-by T001` / `@spec FR-001, FR-002` tags.
- T002: the fifth parameter `filter ExportFilter`, the fields `FilteredOut` and `Tombstones` with the data-model.md doc text, and `Tombstones = len(rep.Notes.RemovedCardKeys)` at the end of `Export` are present. All calls in `export_test.go` and `exchange.go` pass `ExportFilter{}` / `d.ExportFilter`. No other caller of `brainsync.Export` exists (`internal/app` calls `obsidian.Export`, which did not change).
- T003: `Deps.ExportFilter` exists with the required doc text, and `Run` passes `d.ExportFilter` to `Export`.
- No behavior change: with the stub, every export writes the same files as before. This matches the Phase 1 checkpoint.

## Positives

- The stub follows the project test-first pattern: `apply` compiles and has a test, so the Phase 3 red tests can build on it.
- `apply` returns an empty non-nil set, and the test checks that (`export_filter_test.go:28`). Callers can index the set without a nil check.
- The change is small and stays inside `internal/brainsync`; no new package and no architecture rule change.
- Doc comments and `@created-by` / `@modified-by` / `@spec` tags follow the sibling files.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/025-sync-export-filter/reviews/phase-1-workflow-kit-review.md
