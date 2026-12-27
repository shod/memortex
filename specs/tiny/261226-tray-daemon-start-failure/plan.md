# Plan: Tray reports a daemon that stops right after start

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go; tray logic in `internal/tray` (no database, no `pkg/redact`)
- **Tests**: Go `testing`, next to the code; fakes and the fake clock in `internal/tray/helpers_test.go`
- **Constraints**: no real programs and no real waits in tests; text from files does not go into
  messages; the tray does not import `internal/app` or `internal/store`

## Approach

The daemon holds the run lock from its start to its exit, so the lock tells a stopped daemon from
one that still starts. `launchDaemon` polls `Status` and `DaemonLockHeld` with the controller clock,
in the same way as `restartDaemon` waits for the stop. The action already runs off the render loop,
so the wait does not block the menu. The daemon menu item stays busy until the check ends.

## Files

| File | Change |
|------|--------|
| `internal/tray/restart.go` | check after the start, limit constant, message text |
| `internal/tray/restart_test.go` | regression tests |
| `docs/setup.md` | troubleshooting entry |
| `CHANGELOG.md` | Fixed entry |
