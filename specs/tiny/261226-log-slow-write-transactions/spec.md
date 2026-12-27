# Tiny Fix: Log slow write transactions

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/log-slow-write-transactions
**Scope**: small

## What

The write store has one connection. One long transaction blocks every other write, and the log does
not show which operation held the connection. The store must log a write transaction that takes longer
than 2 seconds, with the operation name and the duration only. This is the first step of issue #119:
the helper and the paths that can hold the connection for a long time.

## Context

| File | Role |
|------|------|
| `internal/store/timedtx.go` | New: the helper `beginTimed` |
| `internal/store/cardresult.go` | Change: `ApplyCardResult` (card save with the automatic link upserts) |
| `internal/store/graph.go` | Change: `LinkCardEntity` |
| `internal/store/syncimport.go` | Change: `applyImportChunk` |
| `internal/store/timedtx_test.go` | New: tests of the helper and of the three paths |
| `internal/store/settings_test.go` | Context: a store with a logger that writes to a buffer |
| `internal/app/run.go` | Context: the daemon opens the write store with its logger |

## Requirements

1. A transaction that holds the connection for more than 2 s gives one warning line
   `store: slow transaction` with the attributes `op` and `duration_ms`. A shorter one gives no line.
2. The time starts when the transaction has the connection. The wait for the connection does not
   count, so the log names the operation that blocks and not the operations that wait.
3. A transaction that fails and rolls back is measured too.
4. The line holds no collected text, no error text and no id. The operation name is a constant.
5. The operations are `apply_card_result`, `link_card_entity` and `import_chunk`.
6. For each of the three operations, a test goes through the public store method and fails when the
   method does not use the helper.
7. The results, errors and commit behavior of the three methods do not change.

## Plan

1. Add red tests with a compile stub of the helper.
2. Implement the helper and use it in the three methods.
3. Add the changelog entry.

## Out of Scope

- The other places that call `BeginTx` in `internal/store`: later steps of #119.
- `UpsertCardLink`: only tests call it, and it uses no transaction.
- `ExportSnapshot`: the daemon runs it on a separate read-only store, so it does not block writes.
- A config key for the threshold.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
