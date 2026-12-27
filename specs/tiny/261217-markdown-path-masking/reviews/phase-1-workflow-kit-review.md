# Code Review: Phase 1

**Date**: 2026-12-17
**Feature**: specs/tiny/261217-markdown-path-masking
**Scope**: git diff fix/markdown-path-masking...HEAD (7 commits, T001-T006 and one spec update)
**Files reviewed**: 14
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] No test covers the dirty pass with masked paths (`MaskDir` and the plain `Missing` entry)

- **Category**: Test quality
- **File**: `internal/collector/markdown/changes.go:145`
- **Problem**: The change adds behavior that the tasks did not list: `Rules.MaskDir`
  (`internal/collector/markdown/walk.go:195`), `Collector.maskDirPath`
  (`internal/collector/markdown/collector.go:620`) and the second, unsuffixed entry in
  `scan.Missing` (`changes.go:146-148`). This code keeps a deleted or unreadable folder with a
  masked name a prefix of the suffixed paths of its files. No test fails when this code is removed:
  the only test that calls `maskDirPath` (`walk_test.go:332`) uses it to compute an expected value.
  Requirement 5 of `spec.md` also says that "the full walk and the incremental pass give the same
  path" (the reason for the design change), but all new tests use `SyncFull`. AGENTS.md: "When you
  add a config key, a limit or a callback, add a test that fails when the caller does not use it."
- **Recommendation**: Add a `SyncDirty` test with `PathRedactor: redact.Secrets()`: (1) change a
  token-named file (for example `AKIAIOSFODNN7EXAMPLE-notes.md`) and expect no new item and the same
  suffixed path as the full pass; (2) delete a token-named folder (for example `ghp_.../in.md`) and
  expect its file to become gone; (3) make a token-named folder unreadable and expect its files to
  stay active.

### [INFO] Possible wrong "gone" state for a second folder that masks to the same name

- **Category**: Correctness
- **File**: `internal/collector/markdown/changes.go:146`
- **Problem**: The plain masked folder path goes into `Missing`, and `underMissing` matches by the
  prefix `m + "/"` (`changes.go:308-312`). Before the fix, two token-named folders that mask to one
  text (for example `ghp_A/in.md` and `ghp_B/in.md`) gave one stored file. Now both files are
  stored, as `[REDACTED:github_token]/in.md#<h1>` and `#<h2>`. When the dirty pass sees `ghp_A`
  deleted, `goneFiles` also marks the file under `ghp_B` as gone, and `mergeBad` drops its bad
  record. The next full pass revives it, so the state is wrong only until then. The case is rare
  (two folders with fixed-rule tokens that mask to one text), and the prefix match on masked paths
  existed before this change.
- **Recommendation**: Accept as a known limit, or in `goneFiles` skip a stored file under a missing
  plain prefix when its raw path still exists. A test from the WARNING above can cover the case.

### [INFO] User guide does not describe the new path masking

- **Category**: Spec compliance
- **File**: `docs/markdown-source.md:13`
- **Problem**: The guide says "Memortex masks secrets in the text, the frontmatter and the paths".
  After the user decision of 2026-12-17, a random token without a known prefix in a file name stays
  in the stored path, and a masked path gets the suffix `#` + 8 hex characters. Line 108 still says
  that `skipped` counts "files whose path is the same as another path after masking"; now only a
  hash collision does that. Research R5 and the changelog describe the change; the user guide does
  not.
- **Recommendation**: Add one sentence to the guide: paths are masked only for known secret types
  (tokens, keys, database URLs, env secrets); a masked file path gets a short hash suffix. Update
  line 108 to "a hash collision after masking".

### [INFO] Task check boxes are not set

- **Category**: Spec compliance
- **File**: `specs/tiny/261217-markdown-path-masking/tasks.md:7`
- **Problem**: All six tasks are `[ ]`. `spec.md` "Done When" asks for all tasks `[x]`. The commits
  for T001-T006 exist on the branch.
- **Recommendation**: Mark T001-T006 as `[x]` when the phase closes (phase-runner step), if it does
  not do this already.

## Positives

- The fix is small and wired: `internal/app/markdown.go:395` sets `PathRedactor: redact.Secrets()`,
  and the app-level control set (`internal/app/markdown_secrets_test.go`) proves the real path from
  config to the store: both conflict files are indexed, no `path conflict after masking` warning,
  no raw token in the database, the log or the LLM requests.
- The hash suffix depends only on the raw path, so the full and the incremental pass agree, and the
  rejected first design (suffix only for a conflict group) is recorded in `spec.md` and research R5.
- Body text, titles, frontmatter and messages keep `redact.Default()`; only relative paths use the
  narrower rule set. A nil `PathRedactor` falls back to `Redactor`, and a test covers it.
- The migration path is tested: `TestIncrementalOldMaskedPathBecomesMove` proves that an item stored
  under `plans/[REDACTED:high_entropy]` keeps its id and moves to the real path.
- Tests use short temp dirs (`os.MkdirTemp("", "kb")`) for paths that go through `pkg/redact`, and
  check that no raw `AKIA...` token reaches the log, the warnings or the stored paths.
- `markConflicts` stays as the guard for a hash collision, with its own unit test.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/tiny/261217-markdown-path-masking/reviews/phase-1-workflow-kit-review.md
