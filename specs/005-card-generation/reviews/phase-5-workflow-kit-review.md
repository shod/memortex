# Code Review: Phase 5

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (T033–T038)
**Files reviewed**: 11
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible spec drift: the budget check runs before each batch, not before each call

- **Category**: Spec compliance
- **File**: `internal/carder/carder.go:103`
- **Problem**: FR-019 says "Before each call, the carder MUST compare the cards created and money spent ... with `budget.daily_cards` and `budget.daily_usd`". `RunOnce` checks the budget once, before `NextBatch`. An oversize segment goes out in several parts, and an invalid answer gets a repeat request. These calls inside one batch run without a new check, so one batch can pass the limit by more than one call. T037 and the dollar-limit test accept the check per batch, so the code matches the task, but the task is narrower than the spec text.
- **Recommendation**: Either update FR-019 (or research) to say "before each batch, overshoot of at most one batch", or check `BudgetUsage` before each part call in `processBatch` and release the batch (as for a provider limit) when the limit is reached.

### [INFO] Possible: a failed state write makes budget.exhausted repeat on every pass

- **Category**: Correctness
- **File**: `internal/carder/carder.go:176`
- **Problem**: `budgetExhausted` ignores the error of `SetCarderState`. The `exhausted_day` guard at `internal/carder/carder.go:185` reads the stored value. If the write fails (for example a busy database), `exhausted_day` stays old. Then every idle pass until midnight emits one more `budget.exhausted`. FR-019 says "once per budget day".
- **Recommendation**: Keep the last emitted day in memory as well (for example a `c.exhaustedDay` field set after `send`), and check both values. Or log the write error and skip the event when the write fails.

### [INFO] Possible: status shows a stale paused state after resume_at

- **Category**: Correctness
- **File**: `internal/app/status.go:355`
- **Problem**: `buildCarderReport` shows the stored state as is. When the daemon is stopped during a budget pause, or before the carder runs its first pass after midnight, `status` shows `paused (budget) until <a past time>`. The contract says `today` is for the current local budget day, so the same report can show a paused state next to a new day with 0 cards.
- **Recommendation**: When the state is `paused_budget` or `paused_limit` and `resume_at` is not after now, show `idle` (or keep the state and add a note) in the report. Add a status test with a `resume_at` in the past.

### [INFO] Two time.Now() calls in one carder report

- **Category**: Correctness
- **File**: `internal/app/status.go:338`
- **Problem**: `buildCarderReport` calls `time.Now()` for the `CarderStatus` query (line 338) and again for `today.day` (line 352). At local midnight the two calls can give different days, so `today.day` can name a day whose sums the report does not hold.
- **Recommendation**: Read `time.Now()` once, compute the budget day once, and use it in both places.

### [INFO] The budget check before each batch also counts the whole queue

- **Category**: Performance
- **File**: `internal/carder/carder.go:164`
- **Problem**: `budgetExhausted` calls `CarderStatus`, which runs a full scan of `segments` for the queue counts (`internal/store/carder.go:265`). The budget check needs only `BudgetUsage` and `exhausted_day`. With a large history, this adds one full table scan per batch and per idle pass.
- **Recommendation**: Use `BudgetUsage` plus a small read of the `carder_state` row (or a store function that returns only the state and the day usage) in the carder. Keep `CarderStatus` for the `status` command.

## Positives

- The phase-4 WARNING is fixed: `ReleaseBatch` takes all call rows in one transaction, and `TestLimitInSecondPartKeepsBothCallRows` proves that the cost of an answered part is kept.
- The phase-4 INFO about the pause in memory is fixed: `loadPause` reads `paused_limit` and `resume_at` once, and `TestLimitPauseSurvivesRestart` covers it.
- `SetCarderState` keeps `exhausted_day` with `COALESCE`, so `idle` and `working` writes no longer clear it; the restart test proves that no second `budget.exhausted` is emitted.
- The budget tests use `Europe/Warsaw` and check the exact next local midnight, the dollar limit crossing on the last call, the cost of skip and failed calls, and a settings change in both directions without a restart.
- Events carry ids and counts only; `card.created` is tested to hold the card id only and to be absent for a skip.
- The status output matches contracts/status-output.md for JSON and text, `resume_at` appears only for paused states, the block is absent without a store, and a test checks that no segment or card text leaks.

REVIEW_RESULT: critical=0 warning=0 info=5 report=specs/005-card-generation/reviews/phase-5-workflow-kit-review.md
