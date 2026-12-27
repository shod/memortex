# Code Review: Phase 2

**Date**: 2026-11-16
**Feature**: specs/024-config-first-run
**Scope**: git diff 024-config-first-run...HEAD (commit b0f4fa2, task T003)
**Files reviewed**: 2 (`internal/apiproto/types.go`, `internal/apiproto/types_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] New Status field has no `@spec` tag

- **Category**: Maintainability
- **File**: `internal/apiproto/types.go:58-62` (also `DaemonInfo` doc at `internal/apiproto/types.go:65-68`)
- **Problem**: The other `Status` fields carry both `@created-by` and `@spec` tags (for example `Exchange` has `@spec FR-017`). `Info` and `DaemonInfo` have only `@created-by T003`, so the link to the requirement (FR-011 of spec 024) is missing from the code.
- **Recommendation**: Add `// @spec FR-011` under `@created-by T003` on `Info` and on `DaemonInfo`, if the project uses these tags for traceability.

## Spec compliance notes

- `DaemonInfo` has all eight fields of `data-model.md` with the correct JSON names and types. Only `sync_dir` has `omitempty`, as contract `status-info.md` rule 2 requires.
- `Status.Info` is `*DaemonInfo` with `json:"info,omitempty"`, as task T003 says. Old clients ignore the new key (contract rule 1).
- No field holds the token value or file contents (FR-015, contract rule 4). The comments say this clearly.
- There is no golden JSON test of `Status` in `internal/apiproto`. The golden file `internal/api/testdata/status.golden.json` uses `goldenStatus()` with `Info == nil`, so it stays valid. Later tasks that fill `Info` in `statusSource` must update that golden file.

## Positives

- The change is small and does only what T003 asks.
- The key test covers three cases: `Status` with `info`, `DaemonInfo` with `sync_dir`, and `DaemonInfo` without `sync_dir` (checks `omitempty`).
- Field comments explain the rules from the contract (computed at each request, 0 when API is off, path only for the token).

REVIEW_RESULT: critical=0 warning=0 info=1 report=specs/024-config-first-run/reviews/phase-2-workflow-kit-review.md
