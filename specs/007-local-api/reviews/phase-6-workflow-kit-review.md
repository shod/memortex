# Code Review: Phase 6 (US4 - A client sees sources, queue and costs)

**Date**: 2026-11-08
**Feature**: specs/007-local-api
**Scope**: git diff 007-local-api...HEAD (T037-T042: store `QueueSummary`/`CostSummary`, new `LastSyncRuns`, `/sources`, `/queue`, `/costs` handlers, client `Sources`/`Queue`/`Costs`)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Checks: `go-arch-lint check` OK, `golangci-lint run` on `internal/api`, `internal/store`, `internal/apiclient` 0 issues.
Tests: `go test ./internal/api/... ./internal/apiclient/... ./internal/store/...` pass.
`-race` was not run: it needs cgo, which is off on this machine.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `/costs` can report a daily cost limit that the carder does not enforce

- **Category**: Spec compliance
- **File**: `internal/api/handlers_read.go:445`
- **Problem**: `costLimits` parses `budget.daily_usd` with plain `strconv.ParseFloat`. The carder parses the same key with `parseFloat` (`internal/carder/settings.go:165`), which accepts only `^\d+(\.\d+)?$`. So values such as `1e2`, `+5`, `0x1p1` or `-0` give 100, 5, 2 or 0 in `/costs`, while the carder rejects them and enforces the default 1.00. FR-018 asks for "the daily limits for cost and cards"; the panel then shows a limit that is not the real one. The keys, defaults (1.00 USD, 300 cards) and ranges (0..1000, 0..100000) are also copied from `internal/carder/settings.go:23-33` (lines 280-286 here). A later change of a default or range in one place silently drifts from the other. The comment "research R13" points to the research of feature 005, not to R13 of this feature (lifecycle). The integer path (`strconv.Atoi`) matches the carder today.
- **Recommendation**: Move the budget keys, defaults, ranges and one parser into `internal/queue` (it already holds `Limits`, `BudgetDay` and `Exceeded`, and both `api` and `carder` may depend on it per `.go-arch-lint.yml`), for example `queue.ReadLimits(get func(key string) (string, bool, error)) (Limits, error)`, and call it from both `carder.ReadSettings` and `costLimits`. No arch rule change is needed. Phase 7 (`/settings` with `default`/`min`/`max`) needs the same definitions, so a shared table there pays off twice.

### [INFO] "20 most recent failed" are ordered by segment id, not by failure time

- **Category**: Spec compliance
- **File**: `internal/store/apiread.go:302`
- **Problem**: FR-017 asks for the 20 most recent failed segments. The query orders by `sg.id DESC` (newest segment), while `updated_at` is the time of the last failure. An old segment that fails again after a retry is listed below newer segments and can fall out of the 20, although its failure is the newest. The list order and the `updated_at` field disagree. Possible problem only: the doc comment states the id order on purpose.
- **Recommendation**: Order by the computed failure time (`ORDER BY updated DESC, sg.id DESC`), or note in `data-model.md` that "newest" means newest segment.

### [INFO] `LastSyncRuns` is not in the store contract and the task text names `LastSyncs`

- **Category**: Spec compliance
- **File**: `internal/store/runtime.go:120`
- **Problem**: T041 says "sources from `ListSources`, `LastSyncs`, `ListWarnings`". `LastSyncs` has no counters, so the code adds `LastSyncRuns`. This is the right call for FR-016, but `contracts/store-api.md` (line 4 list of used methods) and T041 do not mention the new method.
- **Recommendation**: Add `LastSyncRuns` to `contracts/store-api.md` and adjust the T041 text.

### [INFO] Sync run error text is not passed through `internal/redact` on the write side

- **Category**: Security
- **File**: `internal/app/scheduler/job.go:116`
- **Problem**: `/sources` returns `sync_runs.error` as stored, and `LastSyncRuns` documents that "the scheduler writes a redacted, bounded text (safeErrorText)" (`internal/store/runtime.go:115`). `safeErrorText` does not redact or cut: it returns `Kind + ": " + SafeMsg` or the Go type name. Today it is safe, because every `JobError.SafeMsg` in the code is a constant string and the panic text is fixed (`panicText`). A future `SafeMsg` built with `fmt.Sprintf` (for example with a path or a server message) would reach the API without redaction or a length bound. The queue side is fine: `FailBatch` gets `errorText(...)` from the carder (`internal/carder/batch.go:227`), which redacts before it cuts to 500 runes. Possible problem only.
- **Recommendation**: Redact and cut in `safeErrorText` (`redact.Default().Redact(...)`, 500 runes; `app` may import `redact`), or correct the comment in `runtime.go` to "fixed safe text".

### [INFO] `QueueSummary` counts and the failed list come from two separate reads

- **Category**: Correctness
- **File**: `internal/store/apiread.go:263`
- **Problem**: The counts and the failed list run as two queries without a read transaction. While the carder writes, `counts.failed` and `failed[]` can come from two different states (for example a count of 3 with 4 rows below the limit). `/sources` has the same pattern over three reads. Possible problem only; the panel refreshes often.
- **Recommendation**: Run both queries in one `BeginTx(ctx, &sql.TxOptions{ReadOnly: true})` so they share one WAL snapshot.

### [INFO] `LastSyncRuns` scans and sorts the whole `sync_runs` table on every `/sources` call

- **Category**: Performance
- **File**: `internal/store/runtime.go:124`
- **Problem**: The window `ROW_NUMBER() OVER (PARTITION BY source_id ORDER BY finished_at DESC, id DESC)` over `WHERE finished_at IS NOT NULL` cannot use `idx_sync_runs_source_time` (it is on `started_at`), so SQLite reads and sorts every finished run. `sync_runs` has no retention: one source with a 5-minute interval adds about 100 000 rows a year. `LastSyncs` has the same cost, and the `SELECT *` in the inner query copies all columns into the sort. The table is small today, so this is not urgent.
- **Recommendation**: Select only the needed columns in the inner query, and either add an index on `(source_id, finished_at DESC, id DESC)` or use a per-source `ORDER BY ... LIMIT 1` subquery that the index serves.

### [INFO] No test for invalid or out-of-range budget settings in `/costs`

- **Category**: Test quality
- **File**: `internal/api/overview_test.go:436`
- **Problem**: The tests cover stored valid limits (`2.5`, `120`) and missing ones (defaults). No test stores a bad value (`abc`, `5000`, `-1`, `1e2`) and checks that `/costs` returns the same value the carder enforces. Such a test would have caught the WARNING above.
- **Recommendation**: Add a table test with bad values that compares `/costs` limits with `carder.ReadSettings(...).Limits` (in `internal/app`, which may import both) or with the shared parser after the move.

### [INFO] `LastSyncs` and `LastSyncRuns` repeat the same query

- **Category**: Maintainability
- **File**: `internal/store/runtime.go:120`
- **Problem**: `LastSyncRuns` repeats the window query of `LastSyncs` (line 79) with more columns. Two copies of "which run is the last one" can drift (for example a change of the tie order in one of them).
- **Recommendation**: Build `LastSyncs` from `LastSyncRuns` (map `FinishedAt`/`Status`), or share the SQL text in one constant.

## Points checked with care

- **Budget day and DST**: `today` is `queue.BudgetDay(now, loc)`, the same function and the same zone (`time.Local` by default, `WithLocation` in tests) as the carder uses when it writes `llm_calls.budget_day` (`internal/carder/batch.go:331`). `monthStart` is `today[:7]+"-01"`; `BudgetDay` always returns `YYYY-MM-DD`, so the slice is safe. `CostSummary` parses `today` as a UTC date and steps with `AddDate`, so the 30 days are calendar days and a DST change cannot skip or repeat a day. Month and 30-day ranges are both read with one `budget_day BETWEEN low AND today` query; `low = min(firstDay, monthStart)` covers both cases (month longer or shorter than 30 days). Tests cover UTC+13 and UTC-5 day and month edges.
- **Stored error text**: `segments.last_error` comes only from `FailBatch`, called only from `carder.handleFailure` with `errorText` (redact first, then cut to 500 runes). Provider `CallError.SafeMsg` texts are also redacted and cut in `claudecli`/`anthropicapi`. `sync_runs.error` holds only fixed texts today (see INFO above).
- **SQL and indexes**: the status counts are a covering scan of `idx_segments_queue`; the failed list filters by `idx_segments_queue` and the correlated `MAX(ended_at)` uses `idx_llm_calls_batch`; `CostSummary` uses `idx_llm_calls_day`. Stored times use the fixed-width `timeLayout` (UTC, milliseconds), so `MAX` and `ORDER BY` on the text columns give time order, and `time.Parse(time.RFC3339Nano, ...)` reads both `formatTime` values and the SQLite defaults.
- **Read-only store**: the API opens the store as `ReadOnly` (`internal/app/api.go:120`). None of the new methods writes, and `TestLastSyncRuns` (rw and ro) and `TestQueueAndCostOnReadOnlyStore` run them on a read-only store (FR-019).

## Positives

- `QueueSummary` always returns all six statuses and a non-nil `failed` list; the API returns `[]`, never `null`, for empty lists and warnings.
- Negative `failedLimit`, `days < 1` and bad day strings give `ErrInvalidArgument` instead of a wrong answer.
- The handler injects the clock and the location (`WithClock`, `WithLocation`), so the day tests are deterministic.
- Client methods reuse `getJSON`, so `ErrUnauthorized`, `APIError` and `ErrNotRunning` work the same as for the earlier endpoints, and the tests check all three.

REVIEW_RESULT: critical=0 warning=1 info=7 report=specs/007-local-api/reviews/phase-6-workflow-kit-review.md

## Resolution

The warning was fixed in `95f978f` (`fix(phase-6)`): the budget keys, defaults, ranges and the decimal parser now live in `internal/queue/limits.go`, and both the carder and `/costs` use them. A handler test covers a stored `1e2` value. The `runtime.go` comment about `safeErrorText` was also corrected.
