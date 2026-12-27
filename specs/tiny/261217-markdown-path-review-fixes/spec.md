# Tiny Fix: Cover masked paths in the dirty pass

**Date**: 2026-12-17
**Type**: test
**Branch**: fix/markdown-path-masking
**Scope**: small

## What

The phase review of `specs/tiny/261217-markdown-path-masking/` found that no test covers masked
paths in the incremental (dirty) pass, and that the user guide still describes the old path
masking. This fix adds the tests and updates the guide. It changes no production code unless a
new test finds a bug.

## Context

| File | Role |
|------|------|
| `internal/collector/markdown/incremental_test.go` | Change — dirty-pass tests with masked file and folder names |
| `internal/collector/markdown/review7_walk_test.go` | Change — unreadable folder with a masked name |
| `internal/collector/markdown/collector.go` | Context — `maskPath` (hash suffix), `maskDirPath` (no suffix) |
| `internal/collector/markdown/changes.go` | Context — `scanDirty`: suffixed and plain path in `Missing` |
| `internal/collector/markdown/walk.go` | Context — `Rules.MaskDir` for unreadable folders |
| `docs/markdown-source.md` | Change — lines 13 and 108 |
| `specs/tiny/261217-markdown-path-masking/reviews/phase-1-workflow-kit-review.md` | Context — the findings |

## Requirements

1. A dirty pass over a changed file with a fixed-rule token in its name (for example
   `AKIAIOSFODNN7EXAMPLE-notes.md`) keeps the same item and the same suffixed path that the full
   pass stored. No new item appears.
2. A dirty pass over a deleted folder with a fixed-rule token in its name (for example
   `ghp_` + 36 letters and digits) marks the files under it as gone.
3. A full pass and a dirty pass over an unreadable folder with a fixed-rule token in its name keep
   the files under it active.
4. Each new test fails when its piece of code is removed: test 1 without the suffix in
   `maskPath` on the dirty path, test 2 without the plain path in `Missing`, test 3 without
   `Rules.MaskDir`. The coder checks this by hand once and reports it.
5. No raw token reaches the log, the warnings or the stored paths in these tests.
6. The user guide says that paths are masked only for known secret types, that a masked file path
   gets a short hash suffix, and that `skipped` counts a hash collision after masking.

## Plan

1. Add the dirty-pass tests for requirements 1 and 2 in `incremental_test.go`.
2. Add the unreadable-folder test for requirement 3 in `review7_walk_test.go`.
3. Update `docs/markdown-source.md`.

## Out of Scope

- Two folders with fixed-rule tokens that mask to the same text: a dirty pass can mark the files of
  the second folder as gone until the next full pass (review INFO finding). This is rare and the
  next full pass repairs it.
- Any change of the masking design.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
