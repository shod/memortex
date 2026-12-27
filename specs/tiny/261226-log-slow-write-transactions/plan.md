# Plan: Log slow write transactions

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go; SQLite through `database/sql` in `internal/store`
- **Tests**: Go `testing`, next to the code; a log buffer and an injected clock (`WithClock`)
- **Constraints**: no collected text in logs; no real waits in tests; a new limit needs a test that
  fails when the caller does not use it

## Approach

`beginTimed(ctx, op)` begins a transaction, reads the store clock after `BeginTx` returns, and gives
back the `*sql.Tx` and a `done` function. The caller defers `done` in place of the deferred
rollback. `done` rolls back (no effect after a commit), reads the clock again and logs a slow
transaction. The transaction stays a `*sql.Tx`, so the internal `...Tx` helpers do not change.
Tests use a clock that moves forward on each read, so they do not wait.

## Files

| File | Change |
|------|--------|
| `internal/store/timedtx.go` | `beginTimed`, the 2 s threshold, the operation names |
| `internal/store/cardresult.go`, `graph.go`, `syncimport.go` | use `beginTimed` |
| `internal/store/timedtx_test.go` | tests |
| `CHANGELOG.md` | entry in `Unreleased` |
