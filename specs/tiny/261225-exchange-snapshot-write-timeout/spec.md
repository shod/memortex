# Tiny Fix: Fast exchange snapshot and safe write timeouts

**Date**: 2026-12-25
**Type**: fix
**Branch**: fix/exchange-snapshot-write-timeout
**Scope**: small

## What

The exchange snapshot reads all card links and all card entities of the database, also when the
export filter keeps a few cards (issue #109). While it runs, write calls such as `record_note`
time out after 5 s, and the daemon log does not show the cause (issue #110). This fix reads the
links and entities only for the cards that the export writes, logs a safe error class, and gives
write calls a longer client timeout.

## Root Cause

- `exportCardLinks` and `exportCardEntities` in `internal/store/export.go` have no `WHERE`
  clause. They read every row of `card_links` (millions) and `card_entities`.
- `runExchange` in `internal/app/exchange.go` calls `ExportSnapshot` with `OwnOnly` only. The
  export filter (`deps.ExportFilter`) is applied in Go after the snapshot
  (`ExportFilter.apply` in `internal/brainsync/export_filter.go`).
- `logInternal` in `internal/api/handlers_control.go` logs only the Go type of the error
  (`*fmt.wrapError`), so a timeout, a canceled request and a busy database look the same.
- `RecordNote` and `RecordOutcome` in `pkg/apiclient/client.go` use `defaultTimeout` (5 s). The
  write store has one connection, so a short busy period loses the note.

## Context

| File | Role |
|------|------|
| `internal/store/export.go` | Change — filter fields in `ExportOptions`; links and entities only for the selected cards |
| `internal/app/exchange.go` | Change — pass the export filter to `ExportSnapshot` |
| `internal/api/handlers_control.go` | Change — `error_class` in `logInternal` |
| `internal/store/errors.go` | Change — `IsBusy(err)` helper (or the existing file that holds store error helpers) |
| `pkg/apiclient/client.go` | Change — write timeout for `RecordNote` and `RecordOutcome` |
| `internal/brainsync/export.go`, `internal/brainsync/export_filter.go` | Context — tombstones need all own cards; `apply` drops links to dropped cards |
| `internal/perfslack/perfslack.go` | Context — speed test limits scale with `MEMORTEX_PERF_SLACK` |
| `internal/store/export_test.go`, `internal/store/export_perf_test.go` | Change — tests |
| `internal/app/exchange_test.go`, `internal/api/control_test.go`, `pkg/apiclient/do_test.go` | Change — tests |

## Requirements

1. `store.ExportOptions` has two new fields: `Projects []string` (project slugs) and
   `ExcludeSources []string` (source names). The rules are the same as in
   `brainsync.ExportFilter`: a card is selected when its source name is not excluded and, when
   `Projects` is not empty, its project slug is listed. Both lists empty: all cards are selected.
2. `ExportSnapshot` still returns the row of every card (the exchange needs all own cards for
   tombstones). A card that is not selected has empty `EntityIDs` and empty `Links`. A selected
   card has the same `EntityIDs` and `Links` as before this change. `Entities` and `Projects`
   do not change.
3. When the selected cards are fewer than half of the rows of the `cards` table, the link query
   and the entity query read only the rows of the selected cards. Pass the card IDs as one JSON
   argument and read them with `json_each(?)`. Use constant SQL text (gosec G202). The link
   query must use the indexes on `src_card_id` and `dst_card_id` (for example two queries joined
   with `UNION ALL`, not one `OR` over a full scan). Each link appears one time for each of its
   selected cards. Otherwise the snapshot keeps the full-table queries: they are faster when
   most cards are selected (review finding of phase 1).
4. `runExchange` passes `deps.ExportFilter.Projects` and `deps.ExportFilter.ExcludeSources` to
   `ExportSnapshot`. The files that the exchange writes are the same as before for the same filter.
5. `logInternal` adds the attribute `error_class` with one of `timeout`
   (`context.DeadlineExceeded`), `canceled` (`context.Canceled`), `busy` (SQLite busy or locked)
   or `other`. It keeps `op` and `error_type`. It never logs the error text.
6. `RecordNote` and `RecordOutcome` use a write timeout of 20 s when the client timeout is
   smaller and is not 0. Other calls keep the client timeout.

## Plan

1. Add red tests for the snapshot filter in `internal/store/export_test.go`, with the two new
   `ExportOptions` fields as a stub so the package compiles.
2. Implement the selected-card queries in `internal/store/export.go`.
3. Pass the filter in `internal/app/exchange.go`. Add a test that fails when the caller does
   not pass it, and a test that the exchange output is the same with and without the store filter.
4. Add a speed test with a large link fixture in `internal/store/export_perf_test.go`.
5. Add `store.IsBusy` and the `error_class` attribute, with tests.
6. Add the write timeout to the client, with tests.

## Out of Scope

- A log line for slow write transactions (issue #110, proposal 2). The store has no common
  write transaction helper; this needs a separate change.
- A retry of write calls.
- A change of the Obsidian export command, of `ExportFilter.apply` or of the tombstone logic.
- A database migration.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
