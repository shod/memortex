# Code Review: Phase 4

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (T028–T032)
**Files reviewed**: 12
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A provider limit on a later part drops the llm_calls rows of the parts already answered

- **Category**: Spec compliance
- **File**: `internal/carder/batch.go:195`
- **Problem**: `pauseForLimit` passes only the last call row (the `limit` row) to `ReleaseBatch`. For an oversize segment that goes out in parts, the calls of the parts already answered (and, for any unit, a first `invalid` call before a limit on the repeat request) are not stored. These calls happened and cost money. data-model.md § llm_calls says "One row per provider call, also for skip, invalid, error and limit outcomes", and FR-018 says the cost of skip and failed calls counts for the budget day. With the phase-5 budget check (`BudgetUsage` sums `llm_calls`), this spending is invisible, so the daily dollar limit can be passed. `FailBatch` stores all rows, so the two failure paths also behave differently.
- **Recommendation**: Let `ReleaseBatch` take all call rows (for example `[]LLMCall`, like `BatchFailure.Calls`) and insert them in the same transaction. Add a carder test: a two-part batch where part 1 answers and part 2 returns `LimitError`; expect two `llm_calls` rows (`cards` or `skip`, then `limit`) and attempts unchanged.

### [INFO] The provider limit pause lives only in memory

- **Category**: Correctness
- **File**: `internal/carder/batch.go:209`
- **Problem**: `pausedUntil` is a field of `Carder`. The `carder_state` row keeps `paused_limit` and `resume_at`, but `RunOnce` does not read it. After a daemon restart during the pause, the carder calls the provider at once and gets one more `limit` answer (one more `limit` row) before it pauses again. No attempt is lost, so the effect is small, but FR-013a says "pause all batches until the retry time".
- **Recommendation**: Possible fix: on the first `RunOnce` (or in `New`), read `carder_state`; when the state is `paused_limit` and `resume_at` is in the future, set `pausedUntil` from it.

### [INFO] Possible: every state write clears exhausted_day

- **Category**: Correctness
- **File**: `internal/store/carder.go:223` (callers `internal/carder/carder.go:107`, `internal/carder/batch.go:209`)
- **Problem**: `SetCarderState` overwrites all columns, and `setState` and `pauseForLimit` pass an empty `ExhaustedDay`, which becomes NULL. Each `idle`/`working` write in every loop therefore clears `exhausted_day`. Phase 5 (T034) needs `exhausted_day` to survive a restart, so that no second `budget.exhausted` is emitted on the same day. This is not a bug in phase 4, but the current upsert shape makes that test hard to pass.
- **Recommendation**: In phase 5, keep `exhausted_day` when the caller does not set it (for example `exhausted_day = COALESCE(excluded.exhausted_day, carder_state.exhausted_day)`), or read and carry the value in the carder.

### [INFO] No test for a provider limit in the middle of a multi-part batch or on the repeat request

- **Category**: Test quality
- **File**: `internal/carder/retry_test.go:1`
- **Problem**: The limit tests cover a limit on a single-unit batch. No test covers a limit after an earlier part answered or after a first invalid answer. This is the path of the WARNING above, and the gap let it pass.
- **Recommendation**: Add the test that the WARNING describes.

### [INFO] Wrong FR references in @spec tags

- **Category**: Maintainability
- **File**: `internal/store/queue.go:65`, `internal/carder/batch.go:162`, `internal/carder/batch.go:229`
- **Problem**: `requeuedBatchTx` refers to FR-016 (the `anthropic-api` key rule); the requeue rule is FR-004. `handleFailure` and `errorText` refer to FR-021 (entity upsert); the redaction of error texts and log lines is FR-009. `processBatch` also lists FR-021 for the same reason. Wrong tags mislead traceability searches.
- **Recommendation**: Change the tags to FR-004 and FR-009.

## Positives

- The phase-3 CRITICAL finding is fixed: `requeuedBatchTx` takes a `pending` batch with a `batch_id` first, keeps its id and segments, and `TestRequeueProcessingKeepsBatch` plus the lifecycle test `internal/app/carder_stop_test.go` cover it.
- `errorText` redacts before it cuts, and a test places a secret near char 500 to prove it. Error texts in `last_error`, `llm_calls.error` and the log are all bounded.
- The repeat request follows contracts/llm-io.md exactly: the invalid answer is not sent back, and the `llm_calls.attempt` values 1 and 2 match data-model.md.
- `FailBatch` and `ReleaseBatch` write segments and call rows in one transaction, with rollback tests and read-only tests.
- `retryBatchTx` filters `attempts < 4` in SQL, so an exhausted batch is never taken, also when `next_attempt_at` is set by hand.
- `roundCost` makes the call cost equal the sum of card shares; the skip reason is now redacted too.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/005-card-generation/reviews/phase-4-workflow-kit-review.md
