# Plan: Fast exchange snapshot and safe write timeouts

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (pure-Go driver, FTS5), `database/sql`
- **Tests**: Go `testing`, next to the code (`*_test.go`); speed tests use `internal/perfslack`
- **Constraints**: constant SQL with `json_each(?)` (gosec G202); pass `ctx` down; no collected
  text or error text in logs; no fixed ports; a short temp dir for store tests

## Approach

The snapshot keeps the row of every card, because the tombstone step needs all own cards. Only
the expensive part changes: links and entities are read for the selected cards only. The store
computes the selected card IDs in Go from the card rows and the project list, then passes them
as one JSON argument. `ExportFilter.apply` still runs after the snapshot, so the exchange output
does not change. For issue #110, the API log gets a safe error class, and the two write calls of
the client wait up to 20 s.

## Files

| File | Change |
|------|--------|
| `internal/store/export.go` | `ExportOptions.Projects`, `ExportOptions.ExcludeSources`; selected-card queries |
| `internal/app/exchange.go` | pass the export filter to `ExportSnapshot` |
| `internal/store/errors.go` | `IsBusy(err)` |
| `internal/api/handlers_control.go` | `error_class` attribute in `logInternal` |
| `pkg/apiclient/client.go` | write timeout for `RecordNote` and `RecordOutcome` |
