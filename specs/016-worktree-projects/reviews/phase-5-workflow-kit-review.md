# Code Review: Phase 5

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (commits 47ed6a0 T012, 6be0f24 T013)
**Files reviewed**: 2
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules` key)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The phase checkpoint has no direct collector-vs-backfill test

- **Category**: Spec compliance
- **File**: `internal/store/backfill_projects_test.go:710`
- **Problem**: The Phase 5 checkpoint says "collector and backfill give the same project for the same folder". The new tests check the backfill against fixed expected slugs. No test runs the collector path and the backfill path on the same cwd and compares the result. Both paths use the same `ProjectRules`, so the risk is low (possible gap only).
- **Recommendation**: Optional. Add a table test that feeds the rows of `internal/store/testdata/worktree_cwds.json` to the backfill and compares each project with the collector result, or note in the checkpoint that the shared rule function covers it.

### [INFO] The end-to-end test checks counts and slugs, but not the item links

- **Category**: Test quality
- **File**: `internal/app/backfill_test.go:552`
- **Problem**: `TestBackfillProjectsWorktreeRootsFromConfig` checks `projects_created`, `items_linked` and the project slug list. It does not check which item links to which project. A swap of the two links would pass. The wiring of `worktree_roots` is still proven: without the roots, the Orca item gives the slug `workflow` and the slug check fails.
- **Recommendation**: Optional. Read `items.project_id` for the two seeded items and compare with the IDs of `personal-devkit` and `stargazer`. Also assert `items_skipped == 0`.

### [INFO] The empty-roots test ignores the backfill report

- **Category**: Test quality
- **File**: `internal/store/backfill_projects_test.go:820`
- **Problem**: `TestBackfillProjectsOrcaWithoutRoots` discards the result of `mustBackfill`. It checks the project and the item link, but not `ProjectsCreated == 1` and `ItemsSkipped == 0`. The sibling tests in the same file check the report.
- **Recommendation**: Optional. Assert the report counts, as `TestBackfillProjectsMaskedWorktreeName` does at line 794.

## Positives

- T012 follows tasks.md exactly: the 4 worktree folders of SC-001, the 3 plain folders, `WorktreeRoots: [C:\Work\orca]`, the exact project list, every item link, the cards of linked items, the masked worktree name, and the empty-roots case that gives `workflow`.
- The stargazer worktree item is the oldest item, so the test proves that a project created first from a worktree keeps the main folder path `C:\Projects\stargazer`.
- The test checks the exact project count, so an extra worktree project fails it (SC-002 intent).
- T013 runs the real command with `--config` and a TOML literal string, so it covers the config file → `projectRules` → `BackfillProjects` wiring end to end. No change to `internal/app/backfill.go` was necessary.
- The fake home through `USERPROFILE` and `HOME` keeps the test independent of the real user folder.
- The tests reuse the existing helpers (`openBackfillStore`, `backfillItem`, `cwdMeta`, `backfillCard`, `projectOf`, `runBackfill`) and carry `@created-by` and `@spec` tags like the sibling tests.
- The 4 new tests pass (`go test ./internal/store/ ./internal/app/ -run 'Worktree|MaskedWorktree|OrcaWithoutRoots'`).

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/016-worktree-projects/reviews/phase-5-workflow-kit-review.md
