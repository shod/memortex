# Plan: guard the slow transaction start time

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, `database/sql`, SQLite
- **Tests**: Go `testing`, in `internal/store`
- **Constraints**: no real wait, English comments, no production code change

## Approach

The write pool has one connection. `Stats().InUse` is 0 before `BeginTx` and 1 after it.
A clock function that records this value shows if the time starts too early.

## Files

| File | Change |
|------|--------|
| `internal/store/timedtx_test.go` | Add `TestBeginTimedStartsWithConnection` |
