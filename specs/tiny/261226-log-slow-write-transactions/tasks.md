# Tasks: Log slow write transactions

**Spec**: [spec.md](spec.md)

## Phase 1: Log slow write transactions

- [x] T001 Add red tests in `internal/store/timedtx_test.go` with an injected clock and a log buffer: `beginTimed` logs one `store: slow transaction` warning with `op` and `duration_ms` above 2 s, logs nothing at 2 s or less, and also logs after a rollback without a commit; `ApplyCardResult`, `LinkCardEntity` and `ApplyImport` each give their own `op` when the clock moves more than 2 s per read, and the line holds no card text. Add only a compile stub `beginTimed(ctx context.Context, op string) (*sql.Tx, func(), error)` in `internal/store/timedtx.go` that begins the transaction and whose returned function only rolls back; do not change the three methods
- [x] T002 Implement the measurement and the warning in `internal/store/timedtx.go` (threshold constant 2 s, operation name constants, clock read after `BeginTx` returns), and update the comment of `WithClock` in `internal/store/store.go`
- [x] T003 Use `beginTimed` with `defer done()` in place of `BeginTx` and the deferred rollback in `ApplyCardResult` in `internal/store/cardresult.go`, `LinkCardEntity` in `internal/store/graph.go`, `applyImportChunk` in `internal/store/syncimport.go`; keep the error texts
- [x] T004 Add an entry for the slow write transaction log (#119) to the `Unreleased` section of `CHANGELOG.md`
