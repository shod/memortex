# Code Review: Phase 2

**Date**: 2026-11-09
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (tasks T002, T003, T004, T005)
**Files reviewed**: 4 (`internal/store/projectslug.go`, `internal/store/projectslug_test.go`, `internal/store/projects.go`, `internal/store/projects_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `@spec FR-007` tags on `EnsureProject` point to the wrong requirement of this feature

- **Category**: Spec compliance
- **File**: `internal/store/projects.go:74` (also `internal/store/projects_test.go:169`, `:194`, `:222`, `:290`)
- **Problem**: In `specs/015-auto-projects/spec.md`, FR-007 is "the backfill MUST make a copy of the database before its first change". `EnsureProject` has nothing to do with the backup. The tag was copied from the older `UpsertProject` code (feature 002, where FR-007 meant project storage). A reader who follows the tag in the active feature lands on the wrong requirement, and traceability checks will count FR-007 as covered when the backup is not built yet.
- **Recommendation**: Tag `EnsureProject` and its tests with this feature's requirements: FR-002 (create the project when missing) and FR-003 (one project per slug, any case or place). If the code tags must name the feature, use a feature-qualified form that the project already accepts.

### [INFO] Phase-runner decision: UNC root with only server and share gives `ok=false` (not in research R1 / T003)

- **Category**: Spec compliance
- **File**: `internal/store/projectslug.go:30`
- **Problem**: Research R1 and T003 do not list a UNC root as an unusable folder; the literal algorithm would return `share` as the slug. The code adds a rule that a UNC path needs at least three parts. The decision agrees with FR-004 in spirit (a share root is like a drive root) and with the fixture row `\\server\share` → `ok=false`, and it closes the phase-1 review finding. It is correct, but the design docs still describe the old rule.
- **Recommendation**: Add one line to research R1 (and the T003 text, if tasks.md is still edited) that a UNC root `\\server\share` is treated like a drive root.

### [INFO] Phase-runner decision: `EnsureProject` lower-cases the slug, but `UpsertProject` does not

- **Category**: Correctness
- **File**: `internal/store/projects.go:79`
- **Problem**: The decision follows spec Key Entities ("slug: unique, lower case") and T004 ("a case variant is not a new project"), so it is accepted. But `UpsertProject` (`internal/store/projects.go:37`) still stores the slug as given. Possible problem: a row written by `UpsertProject` with slug `Scribe` and a later `EnsureProject` call for `scribe` give two projects, because the `slug` column is `UNIQUE` with the default binary collation (`internal/store/migrations/0001_init.sql:48`). Today only test helpers (`internal/store/storetest/`) call `UpsertProject`, and they pass lower-case slugs, so there is no live bug.
- **Recommendation**: Later, apply the same normalization in `UpsertProject` (or validate that the slug is lower case), so both write paths keep the invariant. Not needed in this phase.

### [INFO] Possible: a drive-relative path such as `C:foo` gives the slug `c:foo`

- **Category**: Correctness
- **File**: `internal/store/projectslug.go:38`
- **Problem**: Possible edge case. `isWindowsPath` accepts `C:foo`, but it has no separator, so the whole text becomes the name and the slug keeps the drive prefix. Claude Code always writes absolute paths, so the case is unlikely in real data.
- **Recommendation**: Optional: strip a leading drive prefix before the name is taken, or treat a path with a drive prefix and no separator as unusable. Add a fixture row if the behavior changes.

### [INFO] The concurrency test runs on a store with one writer connection

- **Category**: Test quality
- **File**: `internal/store/projects_test.go:227`
- **Problem**: The writer pool has `SetMaxOpenConns(1)` (`internal/store/store.go:207`), so the two goroutines in `TestEnsureProjectConcurrent` run one after the other through the pool. The test proves the "second caller gets the same ID" path, but not a real race between two connections or two processes. The SQL itself (`ON CONFLICT(slug) DO NOTHING` then `SELECT`) is safe for that race, so this is a test-strength note only.
- **Recommendation**: Optional: add a test with two `Store` instances that open the same database file, if a second writer process becomes possible.

## Positives

- `ProjectFromCwd` is a pure function in `internal/store`, as research R1 asks, with no new package and no new arch-lint component.
- The fixture-driven test (`testdata/project_cwds.json`) covers both path styles, case, trailing and mixed separators, drive roots, home in two spellings, `.`/`..`, non-Latin and space names, and the redaction marker.
- `ProjectFromCwd` refuses a name that contains `[REDACTED:`, so a masked secret never becomes a slug (FR-011, constitution principle II).
- `EnsureProject` uses `INSERT ... ON CONFLICT(slug) DO NOTHING` and then `SELECT id`, so it never overwrites name or `local_path` (research R9, spec Assumptions), and `UpsertProject` stays unchanged as T005 requires.
- Validation and read-only behavior match `UpsertProject`, and errors wrap the sentinel errors so `errors.Is` works.
- Tests and stubs follow the red/green order of the task pairs T002→T003 and T004→T005.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/015-auto-projects/reviews/phase-2-workflow-kit-review.md
