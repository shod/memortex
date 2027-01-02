# Code Review: Phase 1

**Date**: 2027-01-02
**Feature**: specs/tiny/270102-usage-report-skips
**Scope**: git diff feat/mcp-usage-report...HEAD
**Files reviewed**: 2
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] A bad user line is counted only when the reader decodes it

- **Category**: Spec compliance
- **File**: `scripts/mcp-usage-report/scan.go:329`
- **Problem**: Requirement 1 says that each `assistant` or `user` line with a bad content list adds
  1 to the skipped lines. The byte check drops a `user` line before the decode when the line cannot
  hold the answer of a waiting call and does not hold `"assistant"`. A probe with such a line gave
  0 skipped lines. No call or answer is lost, and requirement 9 of the first spec asks to decode
  only the needed lines. The code is reasonable, but the text of requirement 1 is wider than it.
- **Recommendation**: Keep the code. Limit requirement 1 to the lines that the reader decodes.

### [INFO] A content of another JSON type is still not counted

- **Category**: Correctness
- **File**: `scripts/mcp-usage-report/scan.go:273`
- **Problem**: Possible: `blocks` returns `ok` for each content that does not start with `[`. This
  includes an object, a number and a boolean, but the comment and requirement 2 name only a
  string, `null` and a missing content as normal. A probe with an object as the content gave 0
  skipped lines. If the format changes to a single block object, the calls disappear without a
  sign. The spec does not define this case; constitution principle IX asks to count it.
- **Recommendation**: Return `ok` only for a missing content, `null` and a string. Let all other
  values go to the decode, which fails for them. Add a case to `TestScanBadContentList`.

### [INFO] No test covers the files that the walk skips

- **Category**: Test quality
- **File**: `scripts/mcp-usage-report/scan.go:128`
- **Problem**: The split adds a line that merges the skip count of the walk into the result. The
  tests stay green when this line does not add the count. `TestScanSkippedFile` calls `readFiles`
  directly, so it covers only the files that a worker cannot open. Requirement 4 asks only for
  that case, so this is not a gap against the spec.
- **Recommendation**: Optional: add a test with a link to a file in the session folder, and expect 1
  skipped file from `scan`. Skip the test when the system does not permit links.

## Positives

- Both warnings of the earlier review are fixed: a bad content list is counted, and a test covers a
  file that does not open.
- `assistant` decodes the list before it changes a record, so a bad line adds no call and no active
  period. The test checks this with a bad line in a period that is empty without it.
- `blocks` keeps a bad content inside a `tool_result` apart from a bad line, as requirement 3 asks.
- The new tests fail when the code is broken. This review removed the count in `assistant`, in
  `user` and for a failed file, and made a string, `null` or missing content an error. Each change
  made at least one of the new tests fail.
- The split of `scan` needs no mock and no file permission. The order of the sessions stays the same.

## Checks

- `go test ./scripts/mcp-usage-report/`: passed, 94.3% of statements.
- The probes and the broken versions ran in a copy outside the repository.
- The full test suite, the linters and the architecture check were not run in this review.
- T001 and T002 have no `[x]` in `tasks.md` yet. The "Done When" list of the spec asks for it.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/tiny/270102-usage-report-skips/reviews/phase-1-workflow-kit-review.md
