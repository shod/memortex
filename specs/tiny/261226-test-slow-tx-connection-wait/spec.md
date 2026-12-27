# Tiny Fix: guard the slow transaction start time

**Date**: 2026-12-26
**Type**: test
**Branch**: fix/log-slow-write-transactions
**Scope**: small

## What

The review of `specs/tiny/261226-log-slow-write-transactions` found that no test guards its
requirement 2: the wait for the connection does not count as time of the transaction. The code
is correct. This change adds the missing test.

## Context

| File | Role |
|------|------|
| `internal/store/timedtx_test.go` | Change: new test |
| `internal/store/timedtx.go` | Context: `beginTimed` reads the clock after `BeginTx` returns |

## Requirements

1. The new test fails when `beginTimed` reads the clock before `BeginTx`.
2. The test does not wait and does not start a goroutine.

## Plan

1. Open a store with `openTimedStore`. Replace `s.now` with a function that appends
   `s.db.Stats().InUse` to a slice and returns a constant time.
2. Call `beginTimed` and then `done`. Assert that `beginTimed` reads the clock and that the
   first recorded value is 1: the transaction already holds the connection.

## Out of Scope

- Changes to production code.
- The two INFO findings of the review.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
