# Code Review: Phase 1

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (commit e9070d9, task T001)
**Files reviewed**: 1 (`internal/store/testdata/worktree_cwds.json`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **0** |

## Must fix (CRITICAL)

No critical findings.

## Findings

No findings.

Checks done:

- Spec compliance (T001): the contract table in `contracts/project-rule.md` has 20 rows. 5 rows have
  roots (the Orca rows). The fixture holds exactly the other 15 rows: Claude Code, herdr, edge and
  non-worktree rows. No row with roots is present, so T008 can add them as planned.
- Every fixture row matches the contract table: `cwd`, `slug`, `name`, `path` and `ok`. This includes
  the mixed-case row (`c:\projects\STARGAZER`), the herdr path
  (`C:\Users\alex\.herdr\worktrees\acme-b2c`) and the 4 `ok = false` rows with empty fields.
- Fields are `cwd`, `home`, `roots` (empty list), `slug`, `name`, `path`, `ok`, as T001 asks.
  Home is `C:\Users\alex` on all rows except the Linux row, which uses `/home/alex` as the
  contract table says.
- Security: the fixture holds no real secret. `[REDACTED:high_entropy]` and `[REDACTED:token]` are
  fixed marker texts, which tasks.md allows as literals.
- No test reads the fixture yet. This is expected: T004 (Phase 3) adds
  `TestProjectFromCwdWorktreeFixture`.

## Positives

- The fixture follows the format of the sibling 015 fixture `internal/store/testdata/project_cwds.json`
  (one JSON object per line, same field names plus `roots` and `path`).
- The scope is exact: one file, one task, one Conventional Commit with a lower-case scope
  (`feat(t001): ...`).
- The edge rows (home `.claude\worktrees`, drive-only repo, masked repo, bare `worktrees` folder)
  are present, so T006 will be tested against the negative cases from the start.

REVIEW_RESULT: critical=0 warning=0 info=0 report=specs/016-worktree-projects/reviews/phase-1-workflow-kit-review.md
