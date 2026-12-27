# Code Review: Phase 5 (round 2)

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T017–T021 and fix commit b2b3ebe)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 0 |
| Logging (R12) | 0 | 0 | 2 |
| **Total** | **0** | **1** | **8** |

## Must fix (CRITICAL)

No critical findings.

## Status of round 1 findings

| Round 1 finding | Status | Evidence |
|---|---|---|
| WARNING: a case-only rename removes the just-written note | Fixed | `keepSameFile` (`internal/export/obsidian/sync.go:277-297`) keeps a stale path that is `os.SameFile` with a planned path, and drops only its manifest entry. `TestExportCaseOnlyRenameKeepsNote` covers a title change and a slug change, the disk casing and the next run. A new cost problem: see the WARNING below. |
| WARNING: a failed note logs no warning (R12, FR-016) | Fixed | `Report.Failures` (`sync.go:37`) gets one `NoteFailure` per failed write (`sync.go:182`) and removal (`sync.go:254`, `sync.go:258`). `logNoteFailures` (`internal/app/export.go:138-146`) logs `export.note_failed` with kind, id and class, capped at 20 records plus one `export.note_failures_dropped`. |
| WARNING: `error_class` is always `*fmt.wrapError` | Fixed | `errorClass` (`export.go:153-158`) and `obsidian.ErrorClass` (`sync.go:58-77`) give `locked`, `unsafe_path`, `permission`, `not_exist`, `canceled`, or the type name of the innermost error. The runner test now returns a wrapped error. |
| WARNING: the removal guards have no test | Fixed | `TestExportRemovalGuards`, `...Symlink` and `...Junction` (`sync_test.go:1410-1463`) cover `../`, an absolute path, `cards/../../`, a `\` path, a folder entry, a link and a junction. See the mutation table. |
| INFO: `Wait` can return before `Run` started | Fixed | `wg.Add(1)` is now in `newExportRunner` (`export.go:72`). |
| INFO: note writes follow a linked folder | Open | Carried over as INFO. |
| INFO: each Wake and each run leaves a timer goroutine | Open | Carried over as INFO. |
| INFO: runner tests order steps with real sleeps | Open | Carried over as INFO. |
| INFO: the "no folder" test checks the lock file in the wrong folder | Open | Carried over as INFO. |

### Regression check of the new tests (mutation run)

I ran the package tests against mutated copies of `sync.go` with `go test -overlay`.
The mutated files were in the scratchpad. No project file changed.

| Mutation of `sync.go` | Test result |
|---|---|
| `keepSameFile` always returns false (the round 1 bug) | Caught: `TestExportCaseOnlyRenameKeepsNote` |
| `fixCasing` does nothing | Caught: `TestExportCaseOnlyRenameKeepsNote` (disk casing) |
| No `Failures` entry for a failed write | Caught: `TestExportFailureReportHoldsKindAndIDOnly` |
| No `Failures` entry for an unsafe removal | Caught: `TestExportRemovalGuards`, `...Junction` |
| `safeFullPath` without checks | Caught: `TestExportRemovalGuards` |
| `plainParents` always true | Caught: `TestExportRemovalGuardsJunction` |
| No regular-file, `plainParents` and `insideDir` checks, and `os.RemoveAll` | Caught: the folder entry and the user file behind the junction are removed |
| `ErrorClass` returns `%T` of the wrapper | Caught: `TestErrorClass`, `TestExportFailureReportHoldsKindAndIDOnly` |
| `insideDir` always true | Not caught (`plainParents` catches the same cases; the symlink test skips on this machine) |

The unmutated packages pass: `go test ./internal/export/obsidian/ ./internal/app/` is `ok`.

## Findings

### [WARNING] `keepSameFile` stats every planned note for each stale note

- **Category**: Performance
- **File**: `internal/export/obsidian/sync.go:286-295` (called from `sync.go:246`)
- **Problem**: For every stale path whose file still exists, `keepSameFile` calls `os.Stat` on every
  planned path. The cost is stale x planned stat calls, while the run holds the export lock. A project
  slug change, a removed project or a large card deletion makes many stale paths. I measured it with
  `manySnapshot` and a slug change of one of 4 projects (scratchpad test only):

  | Cards | Stale | Run time | Run time without `keepSameFile` |
  |---|---|---|---|
  | 400 | 100 | 2.8 s | 0.44 s |
  | 1 000 | 250 | 21.7 s | 0.57 s |
  | 2 000 | 500 | 80 s | not measured |

  The growth is quadratic. At 10 000 cards (the spec size, SC-006) a slug change of a 2 500-card
  project gives about 25 million stat calls, so the run takes tens of minutes. In that time no other
  export runs, and a daemon stop cancels the run between notes.
- **Recommendation**: Only a path that differs in case (or in Unicode form) can be the same file. Build
  one map from `strings.ToLower(planned path)` to the planned path before the loop. For each stale path,
  stat only the planned paths with the same lower-case key. Add a test that counts stat calls, or a
  benchmark with a slug change.

### [INFO] A failed or interrupted `fixCasing` can hide a folder under a temp name

- **Category**: Correctness
- **File**: `internal/export/obsidian/sync.go:322-338`
- **Problem**: Possible, rare. `fixCasing` moves a whole folder (for example `cards/Demo`, with all its
  notes and any user files) to `.memortex-case-*/x`, then to the new name. When the second rename
  fails and the rollback also fails, or the daemon stops between the two renames, the folder stays in
  the temp folder. `os.Remove(tmp)` then fails because the folder is not empty. Nothing reports it: no
  `Failure`, no log. No later run looks for `.memortex-case-*`. The next run writes the notes again
  in a new folder, and the user files stay in a dot folder that Obsidian does not show (FR-012, SC-007).
  No data is deleted, and a normal failure (first rename fails, or the rollback works) leaves no temp
  name.
- **Recommendation**: Do not rename folders. Folder casing does not change Obsidian links, and the
  manifest already holds the planned casing. Fix only the file name casing. If folder renames stay:
  add a `Failure` when the rollback fails, and move a left `.memortex-case-*/x` back at the start of
  the next run.

### [INFO] Note failures are not logged when the run returns an error

- **Category**: Logging (R12)
- **File**: `internal/app/export.go:117-128`
- **Problem**: `logNoteFailures` runs only when `err == nil`. When the last `SaveManifest` fails
  (`sync.go:170-171`), `Export` returns the report with its `Failures` and an error. The Runner logs only
  `export.failed`, so the per-note warnings of that run are lost.
- **Recommendation**: Call `r.logNoteFailures(rep.Failures)` also in the `default` branch.

### [INFO] The note kind in a failure comes from the manifest file without a check

- **Category**: Logging (R12)
- **File**: `internal/export/obsidian/sync.go:254`, `sync.go:258`, `internal/app/export.go:144`
- **Problem**: Possible. For a stale path, `failureOf` uses `old.Notes[p].Kind` from the manifest file.
  `LoadManifest` does not check this field. A hand-edited or damaged manifest can put any text (for
  example a path or a title) into `kind`, and `export.note_failed` logs it as is. The id is safe
  (`ParseInt`).
- **Recommendation**: In `failureOf`, accept only `card`, `entity` and `project`, and use `unknown`
  for any other value.

### [INFO] CI does not run the case-only and junction code paths

- **Category**: Test quality
- **File**: `internal/export/obsidian/sync_test.go:1231`, `sync_test.go:1451`, `.github/workflows/*.yml:20`
- **Problem**: CI runs on `ubuntu-latest`. There the old and new path of a case-only rename are two
  files, so `TestExportCaseOnlyRenameKeepsNote` passes without `keepSameFile` and `fixCasing`. The
  junction test skips. These paths are tested only on the Windows machine of the developer.
- **Recommendation**: Optional. Add a `windows-latest` job for `./internal/export/...`, or write in the
  test comment that the test proves the fix only on a case-insensitive file system.

### [INFO] Note writes follow a linked folder (carried over)

- **Category**: Security
- **File**: `internal/export/obsidian/sync.go:201-207`
- **Problem**: Possible. Round 1 INFO, not changed. `writeNote` does not check that the note folder is
  a plain folder inside the export folder. `plainParents` now protects removal only. A user file with
  the exact name of a planned note is overwritten.
- **Recommendation**: Optional: call `plainParents` in `writeNote` and count a failure when it is false.

### [INFO] Each Wake and each run leaves a timer goroutine (carried over)

- **Category**: Correctness
- **File**: `internal/app/export.go:96-104`
- **Problem**: Round 1 INFO, not changed. Every Wake makes a new 30 s timer and every run a new 60 min
  timer; old timers are only dropped. The number is bounded.
- **Recommendation**: Optional: a stoppable timer, or one pending debounce timer.

### [INFO] Runner tests order steps with real sleeps (carried over)

- **Category**: Test quality
- **File**: `internal/app/export_test.go` (`TestExportRunnerWakeDebounce`,
  `TestDaemonExportWritesNoteAfterCardCreated`)
- **Problem**: Possible flakiness. Round 1 INFO, not changed. The new runner tests also wait with
  `time.Sleep(exportSettle)` before they read the log.
- **Recommendation**: Wait for a condition (timer count, log record) instead of a fixed sleep.

### [INFO] The "no folder" daemon test checks the lock file in the wrong folder (carried over)

- **Category**: Test quality
- **File**: `internal/app/export_test.go` (`TestDaemonWithoutObsidianDirWritesNothing`)
- **Problem**: Round 1 INFO, not changed. With `ObsidianDir` empty, the export never writes into
  `cfg.DataDir`, so this check cannot fail. The `clock.pending() == 0` check is the real one.
- **Recommendation**: Remove the check, or look for the files where an export could write them.

Known items, not counted again: a leading dot in a name can give a hidden file; the Runner opens the
read-only store per run (accepted).

## Checked and correct

- **`keepSameFile` safety**: it never removes a file. It uses `safeFullPath` for the stale path, so a
  hand-edited unsafe path goes on to `removeManifestFile` and counts as `unsafe_path`. When the planned
  write failed in the same run, the old file stays and the planned entry stays `pending`, so the next
  run writes it again.
- **`fixCasing` normal paths**: it renames only an entry whose name differs from the planned element in
  case. On a case-insensitive folder no two such entries exist, so it never renames a different item.
  When the first rename fails (for example a locked file in the folder), it removes the empty temp
  folder and stops; the note stays readable under the old casing. On success the temp folder is empty
  and removed.
- **`plainParents`**: it checks every folder below the export folder with `os.Lstat` and refuses any
  type other than a plain folder, so a symbolic link and a junction (Go reports a junction as irregular,
  not as a folder) are refused. Without it, the mutation run removed a user file behind a junction. I
  checked that files and folders in a OneDrive folder on this machine report a plain type, so a vault in
  OneDrive is not refused.
- **`ErrorClass` / `errorClass`**: they return a fixed word or a Go type name, never the error text.
  `unsafe_path` is checked before `permission`. The `locked` branch of `errorClass` is not reached from
  `runOnce` (a locked run is skipped first), which is harmless.
- **Logs and `Failures`**: a `NoteFailure` holds kind, numeric id and class only. The note keys are
  `card:<id>`, `entity:<id>`, `project:<id>`, so `ParseInt` gives the id. `TestExportFailureReportHoldsKindAndIDOnly`
  and `TestExportRunnerNoteFailureLogHoldsNoPathOrTitle` check that no title, path, `.md` or folder name
  is in the report or the log (with the INFO above about a hand-edited `kind`). The cap is 20 records
  plus one `dropped` record, and the test checks both.
- **`wg.Add` in `newExportRunner`**: `Run` is started once per Runner, and a Runner exists only when
  `ObsidianDir` is set, so `Wait` cannot block on a Runner that never runs.

## Positives

- The case-only fix is narrow: it changes only the manifest entry of the stale path and never removes a
  file that is the same as a planned note.
- The removal guards now have real tests, including a junction that needs no privilege, and every guard
  mutation is caught.
- The new tests check the log and the report for leaks with banned strings, not only the counts.
- The class mapping keeps the R12 rule: a stable class, never the error text.

REVIEW_RESULT: critical=0 warning=1 info=8 report=specs/010-obsidian-export/reviews/phase-5-workflow-kit-review.md

## Fix after round 2

- The WARNING on `keepSameFile` is fixed in a follow-up commit
  (`perf(export): stat only case-matching paths in keepSameFile`).
- `removeStale` builds one index from the lower-case planned path to the planned paths.
  `keepSameFile` runs `os.Stat` only on the planned paths with the same lower-case form.
- Measured on this machine: a slug change of one of 4 projects with 1000 cards takes 1.5 s
  (250 notes written, 250 removed). Before the fix it took 21.7 s.
