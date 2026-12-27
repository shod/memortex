# Code Review: Phase 7

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (commits 4d71e15, 73305a3, 38a76e7; tasks T042, T043, T044)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `internal/carder/batch.go`, `internal/carder/reuse_test.go`, `internal/store/carder.go`,
`internal/store/queue.go`, `internal/store/queue_test.go`.
`go test ./internal/store/ ./internal/carder/` passes.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] A mixed batch (carded and LLM-skipped twins) becomes carded as a whole

- **Category**: Correctness
- **File**: `internal/store/queue.go:398`
- **Problem**: Possible inaccuracy. `FindReuse` returns one status for the whole batch. When one
  segment has a carded twin and another has an `llm:` skipped twin, every segment of the batch gets
  `carded`, also the segment whose earlier result was a skip. Research R10 says the carder "copies
  the status (and the skip reason)", which can mean a per-segment copy. The impact is small: no
  card is created and no call is made, but the queue status counts (FR-025) can differ from the
  earlier result.
- **Recommendation**: Decide if a per-batch status is the intended rule. If yes, write it in R10 /
  `contracts/store-api.md`. If no, return a status per segment and apply it per segment in
  `ApplyReuse`.

### [INFO] Reused segments keep a batch_id that has no llm_calls row

- **Category**: Correctness
- **File**: `internal/store/queue.go:449`
- **Problem**: Possible future issue. `NextBatch` gave the segments a new `batch_id`; `ApplyReuse`
  sets the status but adds no `llm_calls` row (as T044 requires). So a reused segment can never be a
  "done twin" itself, because `findTwin` needs an `llm_calls` row for the twin's batch. Today this
  is fine, because the original carded/skipped twin is never deleted (rebuild deletes only `open`
  and `pending`). If a later feature deletes or re-cards the original segment, the next copy of the
  same text will cost a call again.
- **Recommendation**: Add a short comment in `FindReuse`/`ApplyReuse` that reuse depends on the
  original twin staying in place, or let the twin query follow reused segments.

### [INFO] Reuse leaves no trace in logs or events

- **Category**: Spec compliance
- **File**: `internal/carder/batch.go:56`
- **Problem**: A reused batch returns with no log record and no event. FR-024 does not require an
  event for reuse, so this is not a violation. But SC-005 ("0 provider calls on restart") is hard to
  check in a running daemon when a reuse is silent.
- **Recommendation**: Optional: add one debug log record with the batch ID, the segment count and
  the reused status (no text), so the user can see that reuse happened.

### [INFO] No direct store test for ApplyReuse and the mixed-status case

- **Category**: Test quality
- **File**: `internal/store/queue_test.go:612`
- **Problem**: `ApplyReuse` is tested only through the carder tests. There is no store test for
  the skip-reason copy into `segments.skip_reason`, for the cleared `next_attempt_at`/`last_error`,
  for the `ReadOnly` mode error, or for a batch with one carded and one LLM-skipped twin.
- **Recommendation**: Add a small table test in `internal/store/queue_test.go` that calls
  `ApplyReuse` and reads back the segment rows, and one `FindReuse` case with mixed twins.

## Positives

- Tests came first (T042, T043 red commits) and match the task text closely, including the
  collector-filter skip (`too_short`), the other `prompt_version`, and the failed call (`error`)
  that must not count.
- The twin query follows R10 exactly: same item, same `content_hash`, `carded` or `llm:` skip, and
  a success `llm_calls` row of the same `prompt_version`.
- `ApplyReuse` writes all segments in one transaction, adds no `llm_calls` row and no card, and
  respects `ReadOnly` mode.
- The reuse check runs before `BatchContext` and before any provider call, so a reused batch costs
  no money and no budget (FR-023, SC-005).
- Errors carry only IDs, never segment text (constitution II).
- The stub in `internal/store/carder.go` is removed together with the real implementation.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/005-card-generation/reviews/phase-7-workflow-kit-review.md
