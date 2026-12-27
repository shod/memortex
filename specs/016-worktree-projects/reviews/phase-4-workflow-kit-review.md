# Code Review: Phase 4

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (commits cf3f156..a13251d, tasks T007-T011)
**Files reviewed**: 6
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The worktree_roots error message repeats the key

- **Category**: Spec compliance
- **File**: `internal/config/config.go:241`
- **Problem**: `fail(key, problem)` (line 218-220) already builds `Msg = key + ": " + problem`. The call `fail("worktree_roots", "projects.worktree_roots: "+problem)` adds a second prefix. The user sees `config error: <path>:2:1: worktree_roots: projects.worktree_roots: "orca" is not an absolute path`. The contract `contracts/worktree-roots-config.md` (Validation table) requires `config error: <path>:<line>:<col>: projects.worktree_roots: "orca" is not an absolute path`.
- **Recommendation**: Build the `*Error` directly with `Msg: "projects.worktree_roots: " + problem` and the position from `keyPosition(data, "worktree_roots")`, or give `fail` a separate display key. Add an exact-message assertion (see the test finding below).

### [INFO] The config tests do not catch a wrong message prefix

- **Category**: Test quality
- **File**: `internal/config/config_test.go:645`
- **Problem**: `wantError` checks `strings.Contains(ce.Msg, msgPart)`. Because of this, the duplicated `worktree_roots:` prefix above passes all `TestWorktreeRootsInvalid` cases. The column is also not checked (`wantCol` 0).
- **Recommendation**: For at least one case, compare the full `err.Error()` text with the contract form, including line and column.

### [INFO] Possible: classifyRoot accepts roots that resolve to a drive root

- **Category**: Correctness
- **File**: `internal/config/config.go:289`
- **Problem**: Possible. `classifyRoot` counts segments only. Entries such as `C:\..`, `/..` or `C:\.` pass as absolute, non-root folders. After that, `configuredWorktreeRepo` compares `..` or `.` as a literal segment, so the root never matches. The user gets no error and no effect. FR-010 asks to reject a drive root.
- **Recommendation**: Reject entries that contain a `.` or `..` segment, or clean the path before the root check.

### [INFO] Phase 4 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/016-worktree-projects/tasks.md:94`
- **Problem**: T007-T011 have commits on the branch, but they are still `- [ ]`. Phases 1-3 are `- [x]`.
- **Recommendation**: Mark T007-T011 as done when the phase merges (if phase-runner does not do it).

### [INFO] Missing @modified-by tags on changed functions

- **Category**: Maintainability
- **File**: `internal/store/projectslug.go:175`
- **Problem**: T010 changed the signature and body of `worktreeProject` (line 175) and the loop start of `claudeWorktreeRepo` (line 204-205, `i := 0` and the `-1` result). Both still carry only `@created-by T006`. Other changed functions in this diff have `@modified-by` tags (for example `projectRules`, `File.WorktreeRoots`).
- **Recommendation**: Add `@modified-by T010` to both doc comments.

### [INFO] The fixture has no root in slash or trailing-separator form

- **Category**: Test quality
- **File**: `internal/store/testdata/worktree_cwds.json:9`
- **Problem**: All fixture rows with roots use `C:\Work\orca`. FR-005 says the match ignores the separator kind for the configured roots too. The contract accepts `C:/Work/orca/` and `\\server\share\orca`. `configuredWorktreeRepo` normalizes these forms, but no store test covers this.
- **Recommendation**: Add rows with roots `C:/Work/orca/` and a UNC root, and one Unix row (`/home/alex/orca`).

## Positives

- The configured layout runs after the Claude Code and herdr layouts, and the longest root wins, as research R3 step 5 requires. The R4 usability checks apply to the repo for all three layouts.
- `classifyRoot` does not use `filepath.IsAbs`, so the validation gives the same result on every OS. The config tests use literal TOML text and pass on Linux.
- `projectRules` redacts each root once with `redact.Default()` (research R5, constitution II). A test builds a secret at run time and checks that it does not reach `ProjectRules`.
- The fixture covers every row with roots from `contracts/project-rule.md` (case, nested roots, `<root>\<repo>` alone, the root alone), plus the new `/.claude/worktrees/x` edge case.
- The `reflect.DeepEqual` changes keep the existing config tests correct after `File` and `Config` got a slice field.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/016-worktree-projects/reviews/phase-4-workflow-kit-review.md
