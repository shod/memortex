# Code Review: Phase 5

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits ce7ad53 T024, cf4dedd T025)
**Files reviewed**: 4 (`internal/store/backup.go`, `internal/store/migrate.go`, `internal/store/migrate_test.go`, `internal/store/store.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

`go test ./internal/store/` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 2 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Backup rotation by file name is not chronological across versions

- **Category**: Correctness
- **File**: `internal/store/backup.go:81`
- **Problem**: `rotateBackups` sorts `<base>.v<old>.<stamp>.bak` names with `sort.Strings` and deletes the first ones. The version number comes before the time stamp and has no zero padding. When versions reach two digits, `brain.sqlite.v10.<stamp>.bak` sorts before `brain.sqlite.v9.<stamp>.bak`. The rotation then deletes the newest backup (v10) and keeps an older one. This breaks FR-005b ("keep only the 3 newest copies"). Research R6 says "sort by name", but that only works while all names share the same version digit count.
- **Recommendation**: Sort by the parsed UTC time stamp (the segment before `.bak`), or by `(version, stamp)` parsed as numbers. Add a test with `v9` and `v10` backups.

### [WARNING] escapeGlob does not escape correctly, and on Windows breaks the pattern

- **Category**: Correctness
- **File**: `internal/store/backup.go:98`
- **Problem**: The first replacer pair is `` `\` `` → `` `\` ``, so it does nothing; a backslash in the name is not escaped on Unix. On Windows, `filepath.Match` disables escaping and treats `\` as a path separator. A store name with `[`, `*` or `?` (for example `brain[1].sqlite`) becomes `dir\brain\[1].sqlite.v*.bak`. `Glob` then finds no files, rotation silently deletes nothing, and backups grow without limit. The project targets Windows (research R6 uses `<dir>\<name>`).
- **Recommendation**: Do not use a glob. Use `os.ReadDir(dir)` and filter entries with `strings.HasPrefix(name, base+".v") && strings.HasSuffix(name, ".bak")`. This also removes `escapeGlob`.

### [WARNING] `@spec` tags point to the wrong requirement IDs

- **Category**: Spec compliance
- **File**: `internal/store/backup.go:53`, `internal/store/backup.go:76`, `internal/store/migrate.go:83`, `internal/store/migrate_test.go` (tests `TestUpgradeKeepsDataAndBacksUp`, `TestNewerSchemaLeavesFileUnchanged`, `TestFailedUpgradeKeepsVersionAndData`, `TestBackupRotationKeepsThreeNewest`, `TestBackupFailureAbortsUpgrade`)
- **Problem**: In `spec.md`, FR-003 = atomic step, FR-004 = refuse a newer version, FR-005 = default settings, FR-005a = version 1 numbering, FR-005b = backup and rotation. The code uses the old numbering: `backupBeforeUpgrade` is tagged FR-005/FR-005a, `rotateBackups` is tagged FR-005a, `migrate` is tagged FR-004/FR-005 for the refusal and backup. `TestNewerSchemaLeavesFileUnchanged` is tagged FR-003 (it should be FR-004); the backup tests are tagged FR-005/FR-005a (they should be FR-005b). Only `TestNewStoreMakesNoBackup` uses FR-005b. Traceability from spec to code is wrong.
- **Recommendation**: Retag: backup and rotation code and tests → FR-005b; refusal of a newer version → FR-004; atomic step → FR-003.

### [INFO] Rotation failure does not stop the upgrade

- **Category**: Spec compliance
- **File**: `internal/store/backup.go:68`
- **Problem**: FR-005b says the system "MUST keep only the 3 newest copies". A rotation error is only logged as a warning, so more than 3 copies can remain. This is a reasonable choice (the new backup exists), but the spec does not document it.
- **Recommendation**: Keep the behavior, and record the decision in research R6 or the spec edge cases.

### [INFO] Possible abort when two upgrades run in the same second

- **Category**: Correctness
- **File**: `internal/store/backup.go:62`
- **Problem**: Possible: the time stamp has one-second resolution. If an upgrade fails after the backup and the daemon restarts within the same second, `VACUUM INTO` fails because the target file exists, and the upgrade aborts. This is rare and safe (no data loss), but the error is confusing.
- **Recommendation**: Accept it, or add a suffix when the target exists.

### [INFO] Rotation test does not check that other stores' backups stay

- **Category**: Test quality
- **File**: `internal/store/migrate_test.go:391`
- **Problem**: `TestBackupRotationKeepsThreeNewest` checks only backups of one store. No test puts a backup of another store (for example `other.sqlite.v1.*.bak`) in the same folder and checks that rotation keeps it. There is also no test for mixed version numbers (see the first WARNING).
- **Recommendation**: Add a foreign `.bak` file and a `v9`/`v10` case to the rotation test.

### [INFO] `Open` doc comment does not list the T024/T025 changes

- **Category**: Maintainability
- **File**: `internal/store/store.go:105`
- **Problem**: `Open` now reads migrations from `o.migFS` and passes the clock and logger to `migrate`, but its comment has no `@modified-by T024`/`T025` tag and does not mention the backup step. The other changed functions carry these tags.
- **Recommendation**: Add `@modified-by T025` and one sentence about the backup before the upgrade.

## Positives

- `VACUUM INTO` with a bound parameter gives a consistent copy under WAL readers and avoids SQL string building.
- The backup runs once, before the first pending step, and only for stores with `user_version >= 1`; a backup error aborts the upgrade, as FR-005b asks.
- The UTC file name is tested with a non-UTC clock (`fixedNow`), which catches time zone mistakes.
- Tests cover all scenarios (a)–(h) of T024, including the failure paths: a bad step, a blocked backup target, and a newer schema with a byte-for-byte file check.
- The migration set is injected through an unexported option, so the public API does not change.

REVIEW_RESULT: critical=0 warning=3 info=4 report=specs/001-storage-search/reviews/phase-5-workflow-kit-review.md
