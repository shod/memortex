# Code Review: Phase 4

**Date**: 2026-11-10
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (T010-T014)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## items_skipped on a second run (requested by the caller)

A second run reports `items_skipped > 0` when some items have no usable cwd. This is a **contract
wording issue**, not a code bug:

- SC-002 says "a second backfill run changes 0 rows". The second run changes 0 rows: no project, no
  item, no card, and no backup (`internal/store/backfill_projects.go:60`).
- `items_skipped` is a state count (items that cannot get a project), not a change count. It must stay
  the same on every run, so the user sees how many sessions stay without a project. A zero there would
  hide real data.
- The store test already reads the rule this way: "The item without a cwd stays skipped: it is not
  work, so nothing is written" (`internal/store/backfill_projects_test.go:449-451`), and the end-to-end
  test expects the same skipped count on run 2 (`internal/app/backfill_test.go:473`).
- The text that is wrong is `contracts/backfill-projects-cli.md` (Guarantees: "a second run reports
  zeros"), and also tasks T010 (e) "returns all zeros" and T014 "expect zeros". See finding 2.

## Findings

### [WARNING] The rollback test fails in the count pass, so the commit pass rollback is not tested

- **Category**: Test quality
- **File**: `internal/store/backfill_projects_test.go:651-660`
- **Problem**: `BackfillProjects` runs `backfillPass` twice: a count pass that always rolls back
  (`internal/store/backfill_projects.go:56`) and the real pass (`internal/store/backfill_projects.go:73`).
  The seam `backfillFailAfter` fires in both passes. The test fails at `n == 2`, which happens in the
  first (count) pass. The call returns before the backup and before the real pass. So test (j) proves
  only that a rolled-back pass leaves no change. It does not prove that a failure in the committing
  transaction leaves no half state (R8, FR-007). A future change that commits part of the real pass
  (for example a commit per item) would still pass this test.
- **Recommendation**: Make the seam fail only in the commit pass (pass the `commit` flag to the seam,
  or count the calls and fail on the second pass). Assert the error, that the backup file exists, and
  that the tables equal the state before the run.

### [INFO] The contract says "a second run reports zeros", but items_skipped repeats

- **Category**: Spec compliance
- **File**: `internal/store/backfill_projects.go:118-125`
- **Problem**: The code counts skipped items on every run (correct, see the section above). The
  contract `contracts/backfill-projects-cli.md` (Guarantees) and the task text of T010 (e) and T014
  say "zeros". The text and the code disagree.
- **Recommendation**: Change the contract wording, for example: "Idempotent: a second run creates and
  links nothing, makes no backup, and writes nothing; `items_skipped` shows the same count again."
  Do not change the code.

### [INFO] An item with a NULL started_at sorts first and can give the project name and path

- **Category**: Correctness
- **File**: `internal/store/backfill_projects.go:181-182`
- **Problem**: Possible problem. `items.started_at` is nullable (`internal/store/migrations/0001_init.sql:90`).
  SQLite sorts NULL first in `ORDER BY started_at`. R8 says the oldest `started_at` item of a slug gives
  the name and `local_path`. An item without a start time wins over the real oldest one. The effect is
  small (only the letter case or the place of the folder name).
- **Recommendation**: Use `ORDER BY started_at IS NULL, started_at, id`, and add a test row with a
  NULL `started_at`.

### [INFO] --dry-run opens the store read-write, so pending migrations still run

- **Category**: Spec compliance
- **File**: `internal/app/backfill.go:54`
- **Problem**: Possible problem. The contract says `--dry-run` writes nothing and makes no backup. The
  command always opens the store `ReadWrite`, which applies pending migrations and their own `.v<N>.`
  backup. Contract step 2 allows this, so it is not a violation, but a user who runs `--dry-run` on a
  copy of an old database gets a changed file.
- **Recommendation**: Write one line in the contract that a dry run can still apply migrations, or
  open the store read-only for a dry run (then `BackfillProjects` must accept `ReadOnly` when `DryRun`
  is true).

### [INFO] Wrong or missing @spec tags in the backfill code

- **Category**: Maintainability
- **File**: `internal/store/backfill_projects.go:205`
- **Problem**: `ensureProjectTx` has `@spec FR-007` (the backup rule), but it creates projects
  (FR-002, FR-003, FR-006). FR-008 (the report counts) and FR-009 (do not change rows with a project)
  have no tag on `BackfillReport` or `backfillPass`, although the code implements them. This is the
  same kind of issue as the known `EnsureProject` tag item for T018.
- **Recommendation**: Add these tags to the T018 tag fix: FR-006 on `ensureProjectTx`, FR-008 on
  `BackfillReport`, FR-009 on `backfillPass`.

### [INFO] ensureProjectTx copies the SQL of EnsureProject without its checks

- **Category**: Maintainability
- **File**: `internal/store/backfill_projects.go:206-221`
- **Problem**: `ensureProjectTx` repeats the insert of `EnsureProject` (`internal/store/projects.go:89-101`)
  but does not lower-case or trim the slug and does not reject an empty name. Today `ProjectFromCwd`
  gives clean values, so there is no bug. If one function changes later, the collector and the
  backfill can create projects by different rules.
- **Recommendation**: Move the insert and lookup into one helper that takes an `execer`/`queryer`
  (`*sql.DB` or `*sql.Tx`) and use it in both places.

## Positives

- The command takes the single-instance lock first and prints the exact contract message with
  `ExitAlreadyRunning`; output has counts and the backup path only, with `none` when there is no copy.
- The count pass decides if there is work, so a run without work makes no backup and writes nothing
  (R7, SC-002); a failed `VACUUM INTO` stops the run before any change (FR-007).
- All writes of the real pass are in one transaction, and every `UPDATE` has `project_id IS NULL`,
  so rows with a project (also a card whose project differs from its item) do not change (FR-009).
- Items with `cwd_excluded = "true"` are skipped. This also answers the Phase 3 question about
  excluded folders for the backfill side.
- The `.pre-projects.` glob is separate from the migration backup rotation, and the test proves that
  `.v<N>.` copies stay.
- The project rows use the stored, already redacted cwd (FR-011); no raw path is read.
- The store tests are precise: the backup content is opened and checked, the dry run counts are
  compared with a real run, and the end-to-end test uses a fake home and 23 cwd values (SC-001).

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/015-auto-projects/reviews/phase-4-workflow-kit-review.md
