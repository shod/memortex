# Code Review: Phase 4

**Date**: 2026-11-23
**Feature**: specs/029-doctor-command
**Scope**: git diff 029-doctor-command...HEAD (tasks T020-T023, User Story 2: `doctor --json`)
**Files reviewed**: 5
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
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No test for a report with no results

- **Category**: Test quality
- **File**: `internal/doctor/report.go:62`
- **Problem**: The old code in `internal/app/doctor_cli.go` set a nil `Results` slice to an empty slice, so the JSON had `"results": []` and not `null`. `WriteJSON` now keeps this behavior through `make([]Result, len(r.Results))`. No test locks it. A later refactor (for example a `nil` copy for an empty slice) can print `"results": null` and break a script reader without a failing test.
- **Recommendation**: Add a small case in `internal/doctor/report_json_test.go`: `WriteJSON` with `Report{}` prints `"results": []`.

### [INFO] Possible gap: the end-to-end test does not compare JSON checks with text checks

- **Category**: Test quality
- **File**: `cmd/memortex/doctor_test.go:202`
- **Problem**: FR-012 says `--json` prints "the same checks" as the text output. `TestDoctorJSON` checks that `results` is not empty and that `exit_code` matches, but it does not compare the JSON check set with the text output. Both outputs come from the same `doctor.Report`, so the risk is low (possible gap only).
- **Recommendation**: Optional: compare `len(report.Results)` with the number of status lines in the text output of the same run.

## Positives

- `WriteJSON` copies the report and the `Results` slice before it masks values, so the caller's data does not change.
- Every string value (version, id, name, status, message, hint) goes through `internal/redact` before encoding, as T022 and FR-013 require. `SetEscapeHTML(false)` keeps hints with backticks and `<`/`>` readable.
- The CLI wiring in `internal/app/doctor_cli.go` is now a thin switch; the JSON logic moved into the `doctor` package with no duplicated code. The unused imports were removed.
- Tests follow the test-first pattern (red commits T020/T021 before T022/T023), use a golden file in `testdata/`, and build seeded secrets at run time so secret scanners do not flag the test file (SC-004).
- The end-to-end test checks the real `api.token` content against both the JSON and the text outputs, and checks that `exit_code` equals the process exit code (Independent Test of User Story 2).

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/029-doctor-command/reviews/phase-4-workflow-kit-review.md
