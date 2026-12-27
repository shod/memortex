# Plan: Tray restart waits for the daemon stop limit

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go; tray logic in `internal/tray` (no database), config in `internal/config`
- **Tests**: Go `testing`, next to the code; fakes and the fake clock in `internal/tray/helpers_test.go`
- **Constraints**: package rules of `.go-arch-lint.yml` (the tray does not import `internal/app`);
  no real programs and no real waits in tests; a new limit needs a test that fails when the
  caller does not use it

## Approach

The stop limit formula moves to `internal/config` as `StopLimit`, so the daemon and the tray share
it without a new package dependency. `Controller` gets a `restartWait` field; `Main` sets it from
the resolved config, and a zero value falls back to the wait for the default `shutdown_timeout`.
The tray stays busy ("restarting") for the longer wait, so a second click does nothing. Red tests
come first and are committed with compile stubs.

## Files

| File | Change |
|------|--------|
| `internal/config/config.go` | `StopLimit(shutdownTimeout)` |
| `internal/app/stopguard.go` | `stopLimit` calls `config.StopLimit` |
| `internal/tray/controller.go` | `restartWait` field |
| `internal/tray/restart.go` | `restartWaitFor`, wait from the field, message texts |
| `internal/tray/main.go` | set `restartWait` from the config |
