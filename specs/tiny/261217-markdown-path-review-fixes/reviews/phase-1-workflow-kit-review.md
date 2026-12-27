# Code Review: Phase 1

**Date**: 2026-12-17
**Feature**: specs/tiny/261217-markdown-path-review-fixes
**Scope**: git diff fix/markdown-path-masking...HEAD (commits f8d1367, e9c83e1, edcf7f2)
**Files reviewed**: 3 (`docs/markdown-source.md`, `internal/collector/markdown/incremental_test.go`,
`internal/collector/markdown/review7_walk_test.go`)
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Dirty-pass `md_read_failed` check can pass on the full-pass warning

- **Category**: Test quality
- **File**: `internal/collector/markdown/review7_walk_test.go:268`
- **Problem**: The full pass raises `md_read_failed` at line 256. `setWarning`
  (`internal/collector/markdown/collector.go:384`) does not clear a warning when the message is
  the same, so the warning stays in the store. The `wantWarning` call after the dirty pass
  therefore passes even if the dirty pass does not raise the warning itself. The main check of
  requirement 3 (the file stays `active` after the dirty pass) is not affected.
- **Recommendation**: Optional. To prove that the dirty pass raises the warning, clear the
  warning in the store before the dirty pass, or check the `ParseErrors` count of the dirty
  `SyncResult`.

### [INFO] Incremental tests do not check the warnings for the raw token

- **Category**: Spec compliance
- **File**: `internal/collector/markdown/incremental_test.go:1106`
- **Problem**: Requirement 5 says that no raw token reaches the log, the warnings or the stored
  paths. `assertNoRawToken` (line 1141) checks the log, the stored paths and the item keys, but
  not `ListWarnings`. The same applies at line 1135. These two scenarios do not raise a warning
  in the normal case, so the gap is small. T001 itself names only the log and the stored paths.
- **Recommendation**: Optional. Add the warning messages from `e.store.ListWarnings` to the
  lists that `assertNoRawToken` checks.

### [INFO] Masked-folder walk test uses a long temp root (possible)

- **Category**: Test quality
- **File**: `internal/collector/markdown/review7_walk_test.go:206`
- **Problem**: Possible issue. `newBadEnv` uses `t.TempDir()` as the root
  (`internal/collector/markdown/badinput_test.go:39`), while this test turns on
  `PathRedactor: redact.Secrets()`. AGENTS.md asks for a short temp dir when a path goes through
  `pkg/redact`. `maskDirPath` and `maskPath` redact only the relative path and `Secrets()` has no
  `high_entropy` rule, so the test is correct today. The incremental helper `maskedIncEnv` uses
  `os.MkdirTemp("", "kb")` for the same reason, so the two new tests differ.
- **Recommendation**: Optional. Use a short root for consistency if the helper changes later.

### [INFO] Tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/tiny/261217-markdown-path-review-fixes/tasks.md:7`
- **Problem**: T001, T002 and T003 (lines 7-9) are still `[ ]` at HEAD. The "Done When" section
  of `spec.md` requires all tasks to be `[x]`. The code for all three tasks is in the diff.
- **Recommendation**: Mark the tasks `[x]` before the merge (phase-runner may do this step).

## Positives

- All three requirements of the spec have a test through the real collector path
  (`New` → `Sync(SyncFull)` / `MarkDirty` + `Sync(SyncDirty)` → store), not only unit tests of
  `maskPath`.
- The tests guard against a false pass: they first check that `redact.Secrets()` masks the
  token, and they assert the hash suffix (`#`) in the stored path.
- Tokens are built at run time (`"ghp_" + strings.Repeat("a1", 18)`), so the secrets scanner
  sees no literal token.
- The new helpers (`maskedIncEnv`, `storedPaths`, `assertNoRawToken`) follow the shared-helper
  rule from AGENTS.md, and `maskedIncEnv` uses a short temp root.
- No production code changed. No fixed port, no external program and no time zone issue.
- The user guide text matches the code: `redact.Secrets()` masks tokens, keys, database URLs and
  env secrets, and `maskPath` adds `#` and 8 hex characters only when the path changed.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/tiny/261217-markdown-path-review-fixes/reviews/phase-1-workflow-kit-review.md
