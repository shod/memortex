# Code Review: Phase 9

**Date**: 2026-11-04
**Feature**: specs/001-storage-search
**Scope**: git diff 001-storage-search...HEAD (commits 091a3ee T034, 36933fc T035)
**Files reviewed**: 5 (`internal/store/sources.go`, `internal/store/sources_test.go`, `internal/store/graph.go`, `internal/store/graph_test.go`, `internal/store/concurrent_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] No delete operations for entities, card links and card-entity links

- **Category**: Spec compliance
- **File**: `internal/store/graph.go:182`
- **Problem**: FR-006 (spec.md:229-231) says the access layer MUST "create, read, update and delete ... entities, card links", and other parts MUST NOT build raw store queries. `graph.go` has `UpsertEntity`, `LinkCardEntity`, `UpsertCardLink` and two list methods, but no `DeleteEntity`, `UnlinkCardEntity` or `DeleteCardLink`. Links go away only through the card cascade. A future caller (for example the panel that removes a `manual` link) has no store method and must write raw SQL, which FR-006 forbids. The T035 task text does not list delete methods, so the task is done as written; the gap is between tasks.md and FR-006.
- **Recommendation**: Add `DeleteCardLink(src, dst, relation)` and `UnlinkCardEntity(card, entity)` (and `DeleteEntity` if needed) with tests, or record in spec/tasks that delete of graph rows is out of scope for this feature.

### [INFO] FinishSyncRun can finish a run twice

- **Category**: Correctness
- **File**: `internal/store/sources.go:223`
- **Problem**: The `UPDATE sync_runs ... WHERE id = ?` has no `AND status = 'running'` guard. A second call (for example a retry after a timeout) silently overwrites the final status, counters, cost and `finished_at` of an already finished run. Possible issue; the spec does not define this case.
- **Recommendation**: Add `AND status = 'running'` and return a clear error (or `ErrNotFound`) when no running row matches, or document that re-finishing is allowed.

### [INFO] Check-then-insert in graph writes is not atomic

- **Category**: Correctness
- **File**: `internal/store/graph.go:131`
- **Problem**: `LinkCardEntity` and `UpsertCardLink` (`graph.go:205`) first call `rowExists` and then insert in a separate statement, without a transaction. If a card is deleted between the check and the insert, the caller gets a raw SQLite foreign key error, not the documented `ErrNotFound`. It also costs two to three extra round trips per write. Possible issue; with one writer the window is small.
- **Recommendation**: Run the insert first and map the foreign key constraint error to `ErrNotFound`, or wrap check and insert in one transaction.

### [INFO] Missing source gives a raw foreign key error, unlike graph.go

- **Category**: Correctness
- **File**: `internal/store/sources.go:185`
- **Problem**: `StartSyncRun` and `UpsertSourceFile` (`sources.go:279`) return a wrapped SQLite foreign key error for an unknown `source_id`. `graph.go` returns `ErrNotFound` for the same situation. Callers cannot use `errors.Is` to detect a missing source.
- **Recommendation**: Map the foreign key failure to `ErrNotFound` (or check the source first), to keep one error contract in the package.

### [INFO] UpsertCardLink cannot store weight 0 and accepts negative or NaN weight

- **Category**: Correctness
- **File**: `internal/store/graph.go:192`
- **Problem**: Weight 0 means "use default 1.0", so a caller cannot store an explicit zero weight. Negative and NaN values pass with no check and go into ranking data. Possible issue; the spec does not define the weight range.
- **Recommendation**: Validate `Weight` (for example `> 0 && !math.IsNaN`) and document that 0 means default.

### [INFO] Foreign key tests only check "err != nil"

- **Category**: Test quality
- **File**: `internal/store/sources_test.go:190`
- **Problem**: The unknown-source tests at `sources_test.go:190` and `sources_test.go:285` pass for any error. They do not prove that the error is the foreign key failure, so a different bug (for example a closed database) also passes.
- **Recommendation**: Assert a specific error (`ErrNotFound` after the fix above, or the SQLite constraint code).

### [INFO] Sync-run and source-file validation reuse ErrInvalidSource

- **Category**: Maintainability
- **File**: `internal/store/sources.go:216`
- **Problem**: A bad sync trigger (`sources.go:193`), a bad final status (`sources.go:216`) and a bad file state (`sources.go:290`) all return `ErrInvalidSource`. Other entities in the package have their own sentinel (`ErrInvalidItem`, `ErrInvalidSegment`, `ErrInvalidEntity`, `ErrInvalidCardLink`). A caller cannot tell a bad source from a bad sync run.
- **Recommendation**: Add `ErrInvalidSyncRun` and `ErrInvalidSourceFile`, or document why the shared sentinel is enough.

## Positives

- Every write method checks `ReadOnly` first, and `concurrent_test.go` adds all six new writes to the read-only guard test.
- Input is bound with `?` everywhere. `rowExists` builds the table name only from package constants, and the comment says so.
- Upserts use `ON CONFLICT ... RETURNING id`, so IDs stay stable on update; tests check this.
- Entity name normalization (trim, lower case, collapse spaces) matches the T035 key "(kind, normalized name)", and the first display name is kept.
- Times go through `formatTime` (UTC) and `parseOptTime`, the same as sibling files.
- Tests cover the happy path, validation errors, `ErrNotFound`, idempotent linking, links from both ends, and the delete-card cascade from T035.
- Sources keep only file metadata (path, size, offset, last line marker), with no collected text, in line with the redaction rule.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/001-storage-search/reviews/phase-9-workflow-kit-review.md
