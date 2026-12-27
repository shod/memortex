# Tasks: Fast exchange snapshot and safe write timeouts

**Spec**: [spec.md](spec.md)

## Phase 1: Fast exchange snapshot and safe write timeouts

- [x] T001 Add red tests for the snapshot filter (requirements 1 and 2: selected cards keep the same `EntityIDs` and `Links`, other cards have none, all card rows stay) in `internal/store/export_test.go`, and add the fields `Projects` and `ExcludeSources` to `ExportOptions` as a stub without logic in `internal/store/export.go`
- [x] T002 Implement the selected-card link and entity queries with `json_each(?)` (requirements 1 to 3) in `internal/store/export.go`
- [x] T003 Pass the export filter to `ExportSnapshot` in `internal/app/exchange.go`; add a test that fails when `runExchange` does not pass it and a test that the exchange files are the same with and without the store filter in `internal/app/exchange_test.go`
- [x] T004 Add a speed test with a large link fixture and a small filter, with a limit from `internal/perfslack`, in `internal/store/export_perf_test.go`
- [x] T005 Add `IsBusy(err)` in `internal/store/errors.go` and the `error_class` attribute (requirement 5) in `internal/api/handlers_control.go`, with tests in `internal/api/control_test.go` and `internal/store/errors_test.go`
- [x] T006 Add the 20 s write timeout for `RecordNote` and `RecordOutcome` (requirement 6) in `pkg/apiclient/client.go`, with tests in `pkg/apiclient/do_test.go`
