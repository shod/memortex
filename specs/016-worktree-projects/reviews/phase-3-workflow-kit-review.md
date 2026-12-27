# Code Review: Phase 3

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (T004, T005, T006)
**Files reviewed**: 3
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible: a Claude Code worktree directly under a UNC share gives the share root as the project

- **Category**: Correctness
- **File**: `internal/store/projectslug.go:174`
- **Problem**: Possible gap. For `\\server\share\.claude\worktrees\x`, the repo segment is `share` and `Path` is `\\server\share`. The 015 rule (line 49) rejects a UNC root as a project folder, but `worktreeProject` only checks `.`, `..`, a drive, `[REDACTED:` and the home folder. So a UNC share root becomes project `share`. FR-007 and R4 do not list the UNC root, so this is a spec gap more than a code bug.
- **Recommendation**: Decide if a UNC share root is an unusable repo (same meaning as a drive). If yes, reject a repo path with fewer than 3 UNC segments and add a fixture row in `internal/store/testdata/worktree_cwds.json`.

### [INFO] No fixture row for nested worktree markers (outermost marker wins)

- **Category**: Test quality
- **File**: `internal/store/testdata/worktree_cwds.json:1`
- **Problem**: R3 steps 3 and 4 and the T006 text say the first (outermost) `.claude\worktrees` marker wins, and Claude Code wins over herdr. No row covers a nested path such as `C:\Projects\a\.claude\worktrees\x\b\.claude\worktrees\y` or a herdr path that also holds a `.claude\worktrees` marker. The code does this correctly (`projectslug.go:186-193`), but no test locks it.
- **Recommendation**: Add two rows: a nested Claude Code path (expect `a`) and a path with both layouts (expect the Claude Code repo).

### [INFO] No fixture row for a UNC or POSIX root edge of the worktree layouts

- **Category**: Test quality
- **File**: `internal/store/testdata/worktree_cwds.json:15`
- **Problem**: The fixture has one POSIX row and no UNC row. A POSIX path `/.claude/worktrees/x` has no repo segment before the marker; the code falls back to the 015 rule and gives project `x`. This behavior is not tested and is not stated in the spec.
- **Recommendation**: Add rows for `/.claude/worktrees/x` and `\\server\share\repo\.claude\worktrees\x` with the expected results.

### [INFO] Doc comments of ProjectRef.Path and ProjectFromCwd do not describe the worktree result

- **Category**: Maintainability
- **File**: `internal/store/projectslug.go:19`
- **Problem**: `ProjectRef.Path` says "the session folder, trimmed and with trailing separators removed". For a worktree match, `Path` is now the folder up to and including the repo (FR-008, R6). The `ProjectFromCwd` comment (lines 23-26) also does not mention the worktree layouts or the new ok=false cases (repo at home, drive, redacted repo).
- **Recommendation**: Update both comments to describe the worktree layouts and the repo path.

## Positives

- The segment approach follows research R3 exactly: original spelling kept, `strings.EqualFold` for the compare, outermost marker, Claude Code before herdr, no regex.
- A matched layout with an unusable repo returns ok=false and does not fall back to the 015 rule, as R3 step 6 asks.
- `splitSegments` keeps end offsets, so `Path` keeps the original spelling of the cwd prefix (fixture row with `c:\projects\STARGAZER`).
- The fixture covers the 4 real worktree folders, a subfolder, a redacted name, a redacted repo, the drive, the home folder, mixed case and separators, and a POSIX path.
- The collector tests build the secret at run time and check every stored project field and the logs for the token (SC-005).
- The tests check real values (slug, name, path, project count, project ID), not only "no error".
- 015 behavior for folders without a worktree marker stays unchanged; non-worktree rows are in the fixture.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/016-worktree-projects/reviews/phase-3-workflow-kit-review.md
