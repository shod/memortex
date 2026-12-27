# Code Review: Phase 6

**Date**: 2026-11-12
**Feature**: specs/010-obsidian-export
**Scope**: git diff 010-obsidian-export...HEAD (T022–T023, User Story 4: run a full export by hand)
**Files reviewed**: 5 (`internal/app/cli.go`, `internal/app/export_cli.go`, `internal/app/export_cli_test.go`,
`internal/config/config.go`, `internal/config/config_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 0 |
| Error messages / logging | 0 | 1 | 1 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## How I checked

- `go test ./internal/app/ -run ExportCommand -count=1 -v`: all 11 tests pass (lock tests 0.30 s and 0.23 s).
- `go test ./internal/config/ -count=1`: `ok`. The old `TestObsidianDirValid` and `TestObsidianDirInvalid`
  pass unchanged, so the refactor of `validate()` and `Resolve` keeps the old messages.
- I built `memortex` into the scratchpad (not the project) and ran the command against an empty config:
  - no folder: `memortex: export is off: set [export] obsidian_dir in <config path> or pass --dir`, exit 2;
  - `--dir` inside the data folder: `memortex: --dir must not be inside data_dir`, exit 2;
  - a valid `--dir` and no database yet: `memortex: export failed (not_exist)`, exit 1 (see the WARNING).
- `memortex export --help` shows the usage `export [--dir <path>] [--json]` and both flags.

## Findings

### [WARNING] A failed run prints only an error class, with no hint what failed

- **Category**: Error messages
- **File**: `internal/app/export_cli.go:93-95`
- **Problem**: Every error that is not a busy lock gives `memortex: export failed (<class>)`. The class
  cannot tell the user which step failed:
  - No database yet (the first setup, the main use case of US 4): `export failed (not_exist)`. I ran this.
    The `search` command prints `store not found: <path>` for the same case (`internal/app/search.go:125`).
  - A database with a newer or older schema: the class is a Go type name (for example
    `*store.SchemaMismatchError`), because `obsidian.ErrorClass` falls back to `%T`. `search` uses
    `storeOpenError` and prints a clear version message.
  - `permission` can mean the export folder or the database file.
  The daemon Runner must log only a class (R12), but this is a user-facing CLI, and the errors of the
  first three steps of `runExport` (create folder, open store, read snapshot) hold only the export folder
  path and the database path, never a title. Only the error of `obsidian.Export` itself can hold a note
  path.
- **Recommendation**: Check the store before the export, as `search` does: a missing file gives
  `store not found: <path>`, and an open error goes through `storeOpenError`. For the other errors, print
  the step and the class, for example `export failed: create folder <dir> (permission)`. Keep the class
  only for errors from `obsidian.Export`. Add a test for the missing-store case.

### [INFO] `failed > 0` gives no reason and no note id to the user

- **Category**: Logging
- **File**: `internal/app/export_cli.go:112-114`
- **Problem**: When notes fail, the command prints `failed: N` and exits 1. It prints nothing about which
  note failed or why, and it logs nothing. `rep.Failures` holds kind, id and class (safe values, no title),
  and the daemon logs them as `export.note_failed`. FR-016 asks for a warning with the reason.
- **Recommendation**: Optional: print up to 20 lines `note failed: <kind> <id> (<class>)` to stderr, as the
  Runner does in `logNoteFailures`.

### [INFO] The non-lock error path and the "no retry" rule have no test

- **Category**: Test quality
- **File**: `internal/app/export_cli.go:93-95`, `export_cli.go:127`; `internal/app/export_cli_test.go`
- **Problem**: No test makes `exportRun` return an error that is not `platform.ErrLocked`. So these
  mutations pass all tests: (1) `runExportWithWait` retries every error, not only a busy lock (the command
  then waits 60 s on a missing database); (2) the `err != nil` branch prints the error text (which can hold
  paths) instead of the class. The ctx-cancel branch (`export_cli.go:131-132`) has no test either.
- **Recommendation**: Add a test with a stub that returns a wrapped `fs.ErrNotExist` and a 5 s wait: exit 1,
  the call count is 1, the command returns at once, stdout is empty.

### [INFO] The tests do not go through `Main`, so the `commands()` entry is not checked

- **Category**: Test quality
- **File**: `internal/app/cli.go:133-143`, `internal/app/export_cli_test.go:24-31`
- **Problem**: `runExportCLI` builds its own `FlagSet` with `dir` and `json`. If the entry in `commands()`
  renames a flag, drops `needsConfig` or points `run` at another function, all tests still pass:
  `exportCommand` reads the flags by name and silently gets `""` / `false`.
- **Recommendation**: Add one test that calls `Main([]string{"--config", cfg, "--data-dir", d, "export",
  "--dir", vault, "--json"}, ...)` with a stubbed `exportRun`, and checks the folder and the JSON output.

### [INFO] Lock tests depend on real time

- **Category**: Test quality
- **File**: `internal/app/export_cli_test.go:198-210`, `export_cli_test.go:224`
- **Problem**: Possible flakiness, low. `TestExportCommandLockHeld` waits 400 ms of real time (it returns
  after about 300 ms, because the loop stops when the next retry would pass the deadline), and its check
  `elapsed < wait/2` is weak. `TestExportCommandLockReleasedDuringWait` releases the lock with a 200 ms
  `time.AfterFunc`. On a slow CI machine both still pass (5 s and 10 s margins), so the risk is small.
- **Recommendation**: Optional: inject a clock or count the tries (`exportRun` calls) instead of measuring
  elapsed time.

Known items, not counted again: a leading dot in a name can give a hidden file; the INFO items of the
phase 5 review.

## Checked and correct

- **Contract output**: the text report has the six lines with the exact labels and alignment of
  `contracts/export-cli.md`, and `duration` is a Go duration rounded to 100 ms (`1.4s`). The JSON has
  exactly the eight keys `dir`, `written`, `updated`, `removed`, `unchanged`, `failed`, `bad_atoms`,
  `duration_ms`; the test compares the sorted key list. `dir` is the folder that was used (`--dir` or the
  config value).
- **Exit codes and messages**: no folder → exit 2 with the contract message and the config path; busy
  lock after the wait → exit 1 with `another export is running in <dir>; try again later`; `failed > 0`
  → the report is printed and exit 1; else exit 0. The `memortex:` prefix matches the other commands.
  A bad `--dir` gives exit 2 (usage), which fits a flag error; a bad config value still gives exit 3 from
  `config.Resolve`.
- **Lock wait (R11)**: `runExportWithWait` retries only on `platform.ErrLocked`, every 100 ms (no busy
  loop: one `MkdirAll` and one non-blocking `LockFileEx` / `flock` per try), stops at the 60 s deadline and
  on ctx end. Any other error returns at once. A ctx end returns the last lock error, so the message would
  say "another export is running"; this cannot happen now, because `Main` passes `context.Background()`
  and an interrupt ends the process (the OS frees the lock, and note writes are atomic, FR-015).
- **Daemon at the same time**: the command never takes the daemon run lock, and it opens the store with
  `store.ReadOnly` (`query_only`, no migrations), so it works while the daemon runs
  (`TestExportCommandWorksWhileDaemonHoldsRunLock`). The command and the daemon Runner take the same
  `<dir>/.memortex-export.lock` inside the same `runExport`, so two writers never run in one folder
  (US 4 scenario 3). The same folder spelled in another case or with a trailing separator opens the same
  lock file. The Runner skips a busy run and runs again on the next `sync.finished`, so SC-004 still holds.
  Note: a first daemon export of a large database can take longer than 60 s (SC-006 allows 2 min), so the
  command can give up during it; the contract fixes 60 s, so this is accepted behavior.
- **`--dir` validation**: `config.CheckExportDir` applies the three rules of `contracts/export-config.md`
  (absolute, not a drive root, not inside `data_dir`), so `--dir` passes "the same checks as the config
  key". `Resolve` now calls `CheckExportDir` instead of `insideDir`; for an empty value it returns `""`, and
  the shape check runs twice for a config value, which is harmless. Messages and line/column stay the same.
- **`--dir` in a user folder or near the sources**: the spec allows a full vault or a sub-folder of one,
  and FR-012 limits writes and removals to files in the manifest, so a non-empty user folder is fine. No
  spec rule forbids a folder near the Claude projects folder; the export only adds files there and never
  touches files it did not make. No change needed.
- **No titles in output**: the command prints counts, the export folder path (only where the contract
  shows `<dir>`) and an error class. It never prints error text from `obsidian.Export`, so no note path or
  title reaches stdout or stderr. The command writes no log.
- **Project rules**: no schema change, no database write (`ReadOnly`), no sample token literals, no test
  removed or weakened. `config_test.go` only adds `TestCheckExportDir`, which covers relative, drive root,
  inside data_dir, data_dir itself with different case and a trailing separator, and two valid paths.

## Positives

- The lock wait is a small, separate function with a clear stop rule, and the tests use the real lock and
  the real `runExport` for both the busy case and the release-during-wait case.
- The shared `CheckExportDir` keeps the `--dir` rules and the config rules in one place.
- The JSON test checks the exact key set, not only the values, so a renamed or extra key fails.

## Fixes after the review

A follow-up commit (`fix(export): show clear store errors and failed notes in the export command`)
fixes the WARNING and 3 INFO items. No second review round ran; each fix has its own test.

- WARNING (store errors): a missing store prints `store not found: <path>` (same as `search`), a
  store open error goes through `storeOpenError`, and other steps print the failed step and the
  error class. Errors from `obsidian.Export` still print only the class.
- INFO (FR-016): with `failed > 0`, stderr lists each failed note as kind, id and class, at most
  20 lines plus one `... and N more` line. Stdout and the JSON keys are unchanged.
- INFO (non-lock error): a test checks one call, no retry, exit 1.
- INFO (`Main`): a test runs `export --dir <folder> --json` through `Main`.
- Open: the lock tests still use real time (INFO, low flake risk).
