# Code Review: Phase 1

**Date**: 2026-12-12
**Feature**: specs/tiny/261212-exclude-internal-docs-export
**Scope**: git diff chore/exclude-internal-docs-export...HEAD
**Files reviewed**: 5
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Scan test has no case for an exact-match excluded file

- **Category**: Test quality
- **File**: `internal/publicexport/markers_test.go:339`
- **Problem**: Requirement 4 says that `check` does not scan the two files.
  `TestScanIgnoresExcludedAndSkipped` covers an excluded folder and the export tool folder, but
  not a file from the new `excludedFiles` list. `Scan` and `runCheck` call the same `Excluded`
  function, so the behavior is correct now. Possible gap: if a later change splits the folder and
  file checks, no scan-level test fails.
- **Recommendation**: Add one case such as `{"excluded file", "docs/PRD-outside-sources.md", bad}`
  to `TestScanIgnoresExcludedAndSkipped`.

## Checks without findings

- Spec compliance: requirements 1 to 6 have code and tests.
  `Excluded` matches the two files as whole paths (`markers.go:279`). `TestExcludedPaths` covers
  the near-miss paths `.bak`, no extension, `docs/prd.md` and a nested `x/docs/...` path.
  The export test puts both files in the sample tree and checks that the copy does not hold them.
  `docs/releasing.md` lists both files. The old tiny spec now writes the issue link as `#76`.
- Folder prefixes keep their behavior: the file loop runs first and returns only on an exact
  match, and the prefix loop is unchanged (requirement 3).
- Wiring: both real callers use `Excluded`: the export path (`export.go:123`) and the `check`
  command (`cmd/publicexport/main.go:148`). Both get slash-separated paths (`path.Clean` of the
  tar name, and `git ls-files` output), so the exact match works on Windows too.
- Privacy: the only other file that names one of the excluded documents is in `plans/`, which
  `.gitignore` ignores, so the public copy has no link to a missing file. The new tiny spec
  describes the documents without the company name.
- memortex-review rules: no migration, parser, redact, scope, port, time zone or LLM change in
  this diff.

## Positives

- The exact-match list is separate from the prefix list, so a file entry can never exclude
  a folder or a longer path by accident.
- The near-miss test cases (`.bak`, no extension, nested path) prove the exact-match rule, not
  only the happy path.
- The export test checks the real `Export` output, not only the `Excluded` helper.

REVIEW_RESULT: critical=0 warning=0 info=1 report=specs/tiny/261212-exclude-internal-docs-export/reviews/phase-1-workflow-kit-review.md
