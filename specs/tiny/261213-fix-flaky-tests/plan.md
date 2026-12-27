# Plan: Fix three flaky tests

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go
- **Tests**: Go `testing`, tests next to the code (`*_test.go`)
- **Constraints**: no fixed ports; do not only raise a time limit; production code does not change

## Approach

Each test had a race with the real clock or with a goroutine. The fixes wait for a known state
(an armed timer), stop the server the same way as the daemon (cancel the base context first),
or make the assertion match the real guarantee (one call per quiet period).

## Files

| File | Change |
|------|--------|
| `internal/app/quality_test.go` | `waitPending` before each advance after an event |
| `internal/tray/integration_test.go` | `apiSrv.Shutdown` before the test server closes |
| `internal/collector/markdown/watcher_test.go` | debounce test counts the long pauses |
