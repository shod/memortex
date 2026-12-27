# Code Review: Phase 4

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T023–T026, User Story 2 "Only one daemon writes to the store")
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 1 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **3** |

## Must fix (CRITICAL)

1. `status` fails with exit 1 when the data folder does not exist — `internal/app/status.go:122`

## Findings

### [CRITICAL] `status` fails with exit 1 when the data folder does not exist

- **Category**: Spec compliance
- **File**: `internal/app/status.go:122` (with `internal/platform/lock_windows.go:24`, `internal/platform/lock_unix.go:24`)
- **Problem**: `osLockProbe.Held` calls `platform.ProbeLock`, which calls `acquire`. On Windows `CreateFile(..., OPEN_ALWAYS)` fails when the data folder is missing; on Linux `os.Open(filepath.Dir(path))` fails the same way. `BuildStatus` (`status.go:153-156`) turns this error into `check run lock: ...` and the command exits 1. Before T026, `runInfoProbe` returned `(false, nil)` here, so `status` reported "not running" with exit 5. This is a regression: on a fresh machine (no data folder) the daemon is not running, and `contracts/cli.md` says `status` exits 5 if not running and 1 only on error. Reproduced: `MEMORTEX_DATA_DIR=<missing folder> go run ./cmd/memortex status` prints `memortex: check run lock: open lock file: The system cannot find the path specified.` and exits 1. No test covers `status` on a missing data folder.
- **Recommendation**: In `osLockProbe.Held` (or in `ProbeLock`), return `(false, nil)` when the data folder (the parent of the lock path) does not exist (`errors.Is(err, fs.ErrNotExist)` / `ERROR_PATH_NOT_FOUND`). Add a test: `status` with a missing `MEMORTEX_DATA_DIR` exits 5 and reports `running: false`.

### [WARNING] `status` creates `run.lock` in the data folder

- **Category**: Spec compliance
- **File**: `internal/platform/lock.go:56` (via `lock_windows.go:24` `OPEN_ALWAYS` and `lock_unix.go:35` `O_CREATE`)
- **Problem**: `ProbeLock` uses `AcquireLock`, which creates the `run.lock` file when it is missing. So a read-only command writes a file into the data folder. Reproduced: `status` on an empty data folder leaves `run.lock` behind. `contracts/cli.md:15` describes `status` as "read-only (if the store exists)" and "no (probe only)" for the lock.
- **Recommendation**: Make the probe not create the file: on Windows open with `OPEN_EXISTING` and treat "file not found" as "not held"; on Linux the probe can flock the folder without creating the marker. If creating the marker is acceptable, document it in `contracts/cli.md` and research R4.

### [INFO] Possible wrong or "unknown" pid in the "already running" message during start-up

- **Category**: Correctness
- **File**: `internal/app/run.go:171`
- **Problem**: Possible. `run.json` is written only after the lock, the log and the store open (`run.go:118`). A second `run` in this window reads either no `run.json` (prints `pid unknown`) or a stale `run.json` of a killed daemon (prints the old pid). FR-014 asks for the process identifier of the active daemon. The window grows with store migrations.
- **Recommendation**: Accept and document it, or write `run.json` right after the lock is taken (and remove a stale one before that).

### [INFO] A stop signal during the lock retry reports "already running"

- **Category**: Correctness
- **File**: `internal/app/run.go:157`
- **Problem**: When `ctx` is cancelled during the retry, `acquireLockWithRetry` returns `ErrLocked`, so `runDaemon` prints "already running" and exits 4. The spec edge case "a stop signal comes during start-up" expects a clean exit. Phase 5 (T030) owns signal handling, so this may be fixed there.
- **Recommendation**: Return `ctx.Err()` on cancel and map it to a clean exit in T030.

### [INFO] `TestLockIgnoredByOtherCommands` does not check exit codes or output

- **Category**: Test quality
- **File**: `cmd/memortex/lock_test.go:136`
- **Problem**: The test only checks that stderr does not contain "already running". It ignores the exit code and does not check that `status` reports `running: true`. A command that fails for another reason still passes.
- **Recommendation**: Assert `status` exit 0 and `running: true`, and the expected exit codes of `search` and `mcp` (stubs for now).

## Positives

- The OS lock is tied to the process life on both platforms, so a killed daemon never blocks the next start (FR-013); tests prove it with a real child process and a kill.
- The Linux lock on the data folder inode handles the "user deletes the lock file" edge case; the reason is written in code and in research R4.
- `status` now uses the OS lock, not `run.json`, so a stale `run.json` after a kill reads as "not running" (`TestStatusAfterKillIgnoresStaleRunInfo`).
- The lock is taken before the log, the store and `run.json`, and released last; `TestRunDaemonLocked` checks that a refused `run` touches none of these files.
- The 1 s retry makes the race with a `status` probe harmless, and the SC-002 loop (20 tries under 2 s) is tested.
- `Release` is idempotent; the `x/sys` placeholder files were removed as T025 asks.

REVIEW_RESULT: critical=1 warning=1 info=3 report=specs/002-daemon-runtime/reviews/phase-4-workflow-kit-review.md
