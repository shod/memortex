# Code Review: Phase 8

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits 994cbae T032, dda6af3 T033)
**Files reviewed**: 2 (`internal/store/store.go`, `internal/store/concurrent_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 2 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Relative path becomes a drive-root path on Windows

- **Category**: Correctness
- **File**: `internal/store/store.go:190`
- **Problem**: `fileURI` adds a leading `/` to every Windows path that does not start with `/`. A relative path such as `data\brain.sqlite` becomes `file:///data/brain.sqlite`, which SQLite reads as the root of the current drive, not the working directory. The ReadWrite open (`path+"?"+query`, line 145) keeps the path relative, so a ReadWrite and a ReadOnly store opened with the same relative path can point to different files. Constitution X (Windows-First) makes Windows paths a primary case.
- **Recommendation**: Call `filepath.Abs(path)` in `fileURI` (or in `openReadOnly`) before the slash conversion. Add a test that opens a ReadOnly store with a relative path (for example after `t.Chdir(dir)`).

### [WARNING] The mode=rw fallback only reacts to errors from Ping

- **Category**: Correctness
- **File**: `internal/store/store.go:218`, `internal/store/store.go:237`, `internal/store/store.go:245`
- **Problem**: Possible gap in the research R7 fallback. `openReadOnlyDB` checks only `PingContext`. SQLite opens WAL state lazily: a `SQLITE_CANTOPEN` caused by missing or uncreatable `-wal`/`-shm` files usually comes from the first read transaction, which here is `s.Version(ctx)` at line 245. That error is not passed to `isCantOpen`, so the store returns an error instead of a retry with `mode=rw`.
- **Recommendation**: Run the first read (`PRAGMA user_version`) inside the retry decision: try `mode=ro` + version read, and on `SQLITE_CANTOPEN` from either step close the pool and retry with `mode=rw`.

### [INFO] Default concurrent run is 3 s, not 60 s

- **Category**: Spec compliance
- **File**: `internal/store/concurrent_test.go:18`
- **Problem**: T032 asks for a 60 s writer run, and 3 s only with `testing.Short()`. The test runs 3 s by default and 60 s only when `MEMORTEX_STORE_LONG_TEST` is set. The comment explains the reason (fast CI), but this differs from tasks.md and from the SC-006 check as written.
- **Recommendation**: Record the decision in tasks.md or plan.md (or keep 60 s as the default and pass `-short` in fast runs), so that the spec and the test agree.

### [INFO] The test does not prove that the mode=rw fallback runs

- **Category**: Test quality
- **File**: `internal/store/concurrent_test.go:251`
- **Problem**: `TestReadOnlyOpenWithoutWalFiles` checks the outcome, not the path. When `mode=ro` succeeds without `-wal`/`-shm` (the usual case when the directory is writable), the fallback branch at `store.go:237-239` never runs, and `isCantOpen` has no direct test. A regression in the fallback stays hidden.
- **Recommendation**: Add a unit test for `isCantOpen` with a `SQLITE_CANTOPEN` error, and force the fallback path (for example a small package-level open hook, or a read-only directory where SQLite cannot create `-shm`) and assert the Debug log or the mode used.

## Positives

- ReadOnly mode follows research R7 closely: `mode=ro`, `query_only(1)`, `busy_timeout`, a pool of 4, no migrations, strict version check with `ErrSchemaMismatch`.
- Two barriers against writes: the Go guards (`ErrReadOnly`) and SQLite `query_only`; the test checks both, including a raw `INSERT`.
- `assertEveryWriteIsReadOnly` covers every exported write method in the package (cards, items, segments, projects, sources, settings).
- The concurrent test stops cleanly: writes use `context.WithoutCancel`, so a deadline does not show as a false error; failures are capped and collected under a mutex.
- Every error path in `openReadOnly` closes the pool; errors are wrapped with the path and the sentinel.
- `@created-by` / `@spec` tags trace the code to T032/T033, FR-003 and NFR-05.

REVIEW_RESULT: critical=0 warning=2 info=2 report=specs/001-storage-search/reviews/phase-8-workflow-kit-review.md
