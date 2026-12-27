# Code Review: Phase 5

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (T017–T021, User Story 3 "I see the filter in the status")
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `internal/app/api.go`, `internal/app/status.go`, `internal/app/status_test.go`,
`internal/tui/status.go`, `internal/tui/status_test.go`, `internal/panel/page_summary.go`,
`internal/panel/exchange_more_test.go`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Traceability tags of the new tests point to FR-017, the code points to FR-011

- **Category**: Spec compliance
- **File**: `internal/app/status_test.go:1419`, `internal/app/status_test.go:1436`, `internal/tui/status_test.go:514`, `internal/panel/exchange_more_test.go:32`
- **Problem**: Possible traceability gap. The new tests of T017/T018 carry `@spec FR-017`. In this feature spec, the status requirement is FR-011 (there is no FR-017 in `specs/025-sync-export-filter/spec.md`). The production code of T020/T021 uses `@spec FR-011`. A search for FR-011 does not find the tests that prove it.
- **Recommendation**: Add `@spec FR-011` to the new tests (keep FR-017 if it refers to the older exchange-status feature).

### [INFO] No wire-level JSON check for `export_projects`

- **Category**: Test quality
- **File**: `internal/app/status_test.go:1420`, `internal/app/status_test.go:1437`
- **Problem**: Possible gap. `TestBuildStatusExportFilterJSON` and `TestAPIStatusExportProjects` check the Go struct field `ExportProjects`, not the encoded JSON. No test proves that `GET /status` and `status --json` emit `"export_projects": ["a","b"]` and omit the key for an empty list (the `omitempty` contract in `internal/apiproto/types.go:658`). The phase 2 review noted the same gap. The test name `...JSON` also suggests a JSON check that it does not do.
- **Recommendation**: Marshal the status in one test and assert the presence and absence of the `export_projects` key, or rename the test.

### [INFO] Doc comments of `exchangeLines` do not mention the new filter line

- **Category**: Maintainability
- **File**: `internal/app/status.go:347`, `internal/tui/status.go:157`
- **Problem**: Both comments still list only "the last run, the counts and one line per warning". The function now always returns the export filter line first when the exchange is on.
- **Recommendation**: Add "the export filter line" to both comments.

### [INFO] Export filter formatting exists three times

- **Category**: Maintainability
- **File**: `internal/tui/status.go:202`, `internal/panel/page_summary.go:92`, `internal/app/status.go:368`
- **Problem**: `exportFilterText` in `tui` and `panel` are identical except for the helper name, and `internal/app/status.go` inlines the same logic. This follows the existing pattern (each package has its own `oneLine`/`oneLineText` and its own exchange block), so it is acceptable. The case of the label also differs on purpose (`export filter:` in the CLI, `Export filter:` in the TUI and the panel, as `contracts/exchange-output.md` says), while the sibling TUI/panel detail lines (`last run:`, `export:`) are lower case.
- **Recommendation**: No change is needed now. If a fourth client appears, consider a shared helper in `internal/apiproto` (for example a method on `ExchangeStatus`).

## Positives

- `buildExchangeStatus` copies the slice (`append([]string(nil), ...)`), so the status object does not alias the config slice.
- The field is set only when the exchange is on and the list is not empty, which matches T019 and the `omitempty` contract.
- Every slug goes through `oneLineText`/`oneLine` in all three clients, so a slug with a line break cannot break the block layout; the panel template escapes the text.
- The filter line is the first detail line in the CLI, TUI and panel, exactly as T020/T021 and the contract ask, and no line appears when the exchange is off.
- Tests are table-driven and cover the list, the empty list, the exchange-off case and the line-break case, on both the daemon path (`GET /status`) and the offline path; the old TUI test was updated, not weakened.
- Acceptance scenarios 1 and 2 of User Story 3 each have a test.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/025-sync-export-filter/reviews/phase-5-workflow-kit-review.md
