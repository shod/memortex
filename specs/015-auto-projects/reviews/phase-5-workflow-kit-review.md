# Code Review: Phase 5 (User Story 3 - Search by project works)

**Date**: 2026-11-10
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (base c0a3b5751050363f117a0112ba24fe579dedccf4)
**Files reviewed**: 1 (`internal/app/backfill_search_test.go`, new file, 187 lines)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none
**Constitution**: `.specify/memory/constitution.md` not read in this run

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Expected slugs come from the code under test

- **Category**: Test quality
- **File**: `internal/app/backfill_search_test.go:106`
- **Problem**: The test builds the expected project of each card with `store.ProjectFromCwd(cwd, home)`. This is the same function the backfill uses. If the slug rule has a bug, the expected value has the same bug, and the test still passes. Only the count check (`len(wantScribe) != 3`, line 139) guards the result.
- **Recommendation**: Write the expected slug for each cwd as a fixed value in the test, for example a small table of `cwd` and `slug` pairs.

### [WARNING] Project change uses the Go API, not SQL

- **Category**: Spec compliance
- **File**: `internal/app/backfill_search_test.go:171`
- **Problem**: The task T015 says to change the card project with a SQL update in the test. The test calls `rw.UpdateCard`. If `UpdateCard` also refreshes the search index, the test cannot prove that the search needs no FTS rebuild (research R5). A raw SQL update would show the real behavior.
- **Recommendation**: Change the project with a direct `UPDATE cards SET project_id = ? WHERE id = ?` statement, as T015 asks, and keep the search and recent checks after it.

### [INFO] Search-only check for cards without a project

- **Category**: Test quality
- **File**: `internal/app/backfill_search_test.go:149`
- **Problem**: The test checks the "empty" project with no cards. It does not check that the card with no cwd and the card of `/opt/alpha` are absent from the scribe results. This is covered by the exact-set check, so the risk is low. Possible gap only.
- **Recommendation**: No change needed for this phase.

## Positives

- Each search result is compared with an exact set of card IDs, not only with "not empty".
- `searchIDs` reports any card of another project, so project leaks are caught.
- Both the search path (`SearchCandidates`) and the recent path (`RecentCards`) are checked.
- The test sets `USERPROFILE` and `HOME` to a temp folder, so it does not touch the real home folder.
- The test has a fixture size guard, so an empty result cannot pass by accident.

REVIEW_RESULT: critical=0 warning=2 info=1 report=specs/015-auto-projects/reviews/phase-5-workflow-kit-review.md
