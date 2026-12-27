# Tasks: guard the slow transaction start time

**Spec**: [spec.md](spec.md)

## Phase 1: Guard the slow transaction start time

- [x] T001 Add `TestBeginTimedStartsWithConnection` in `internal/store/timedtx_test.go`: set the store clock to a function that records `s.db.Stats().InUse` on each read, call `beginTimed` and check that it read the clock and that the first recorded value is 1, then call the returned function; use no wait and no goroutine, and do not change production code
