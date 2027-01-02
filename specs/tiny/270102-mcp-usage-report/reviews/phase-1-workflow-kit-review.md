# Code Review: Phase 1

**Date**: 2027-01-02
**Feature**: specs/tiny/270102-mcp-usage-report
**Scope**: git diff feat/mcp-usage-report...HEAD
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A content list that does not decode is dropped and not counted

- **Category**: Correctness
- **File**: `scripts/mcp-usage-report/scan.go:259`
- **Problem**: `blocks` decodes the full content list at once and returns `nil` on any error.
  One block with an unexpected field type (for example `text` as an object) drops all blocks of
  the line. The calls or answers of that line disappear, and "Skipped lines" stays 0. The report
  then shows too few calls and gives no sign of it. Constitution principle IX says that a reader
  counts what it does not understand.
- **Recommendation**: Return an error for a list (`[`) that does not decode, and add 1 to
  `skippedLines` in `assistant` and `user`. Keep a string content as a normal case. As an
  option, decode `[]json.RawMessage` first, so that one bad block does not drop the others. Add
  a test.

### [WARNING] No test covers a skipped file

- **Category**: Test quality
- **File**: `scripts/mcp-usage-report/main_test.go:162`
- **Problem**: Requirement 7 says that an unreadable file is skipped, counted and shown. All tests
  expect 0 skipped files (also lines 129 and 355). The coverage profile shows that no test runs
  the skip branches in `scan.go` (lines 151, 173, 181, 186, 279 and 291). The tests stay green
  when the count is removed or when a failed file stops the report.
- **Recommendation**: Add a test with one file that cannot be read and one good file. Check that
  the good session counts and that the output holds `Skipped files: 1`. For a test that works on
  Windows and Linux, give the worker a path that does not exist, or a reader that returns an
  error, through a small seam.

### [INFO] A card without an ID counts as card 0

- **Category**: Correctness
- **File**: `scripts/mcp-usage-report/scan.go:440`
- **Problem**: Possible: when the answer format changes and `id` is missing, `parseCards` and
  `parseGroups` store the ID 0. From the second answer, each such card is a repeat of card 0. The
  repeated share becomes too high, and the answer is not counted as unreadable. The current
  format always has `id`.
- **Recommendation**: Treat an answer with a missing or zero card ID as unreadable.

### [INFO] The byte check can decode lines that are not needed

- **Category**: Performance
- **File**: `scripts/mcp-usage-report/scan.go:312`
- **Problem**: Possible: an `api-request-blob` entry that repeats assistant messages also holds
  `"assistant"`. Such a line can be large, and it gets a full JSON decode only to be ignored.
  Requirement 9 asks to decode only the needed lines. This review did not measure the time on
  real files.
- **Recommendation**: If the run is slow, skip lines with `"api-request-blob"` only after a check
  that this value is the top-level type. A plain byte check can drop a real entry that quotes the
  name.

### [INFO] The start of a period has no boundary test

- **Category**: Test quality
- **File**: `scripts/mcp-usage-report/main_test.go:125`
- **Problem**: The tests check that the end of the second period is outside. No test has an entry
  exactly at the start of the first period or at the date. A wrong comparison at `scan.go:351`
  that excludes the start stays green.
- **Recommendation**: Add entries at `testStart` and `testMiddle`. Check that the first one counts
  in the first period and the second one in the second period.

## Positives

- The output holds fixed labels, numbers and checked tool names. Errors hold no path or argument
  value, and the tests check this with a marker in the files and arguments.
- The reader limits the line length, reads line by line with 4 workers, opens files through
  `os.Root` and does not open links or special files.
- `TestReport` runs the whole path from arguments to output and checks each number of
  requirement 5, with main sessions and subagents apart.
- Time is a parameter and all dates are in UTC, so the tests do not depend on the clock.
- The package has no project or third-party dependencies, and its architecture component allows none.

## Checks

- `go test ./scripts/mcp-usage-report/`: passed, 93.2% of statements.
- The full test suite, the linters and the architecture check were not run in this review.

REVIEW_RESULT: critical=0 warning=2 info=3 report=specs/tiny/270102-mcp-usage-report/reviews/phase-1-workflow-kit-review.md
