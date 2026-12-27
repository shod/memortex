# Tasks: Tray restart waits for the daemon stop limit

**Spec**: [spec.md](spec.md)

## Phase 1: Tray restart waits for the daemon stop limit

- [x] T001 Add red regression tests in `internal/tray/restart_test.go` and `internal/tray/main_test.go`: a restart where the lock is free 40 s after `Shutdown` starts the daemon one time with no message; the timeout message names the real wait in seconds; `Main` with `shutdown_timeout = "20s"` gives the controller a wait of 85 s. Add only the compile stubs the tests need (a `restartWait` field in `internal/tray/controller.go`, a `restartWaitFor(config.Config) time.Duration` stub in `internal/tray/restart.go` that returns 15 s); do not fix the behavior
- [x] T002 Add `StopLimit(shutdownTimeout time.Duration) time.Duration` (`3 x shutdownTimeout + 15 s`) to `internal/config/config.go` with a table test in `internal/config/config_test.go`, and make `stopLimit` in `internal/app/stopguard.go` return `config.StopLimit`
- [x] T003 Implement the wait in `internal/tray/restart.go` and `internal/tray/main.go`: `restartWaitFor` returns `config.StopLimit` of the configured `shutdown_timeout` (default when it is zero or negative) plus 10 s; `Main` sets `Controller.restartWait`; `restartDaemon` uses the field (zero means the wait for the default timeout); the timeout message names the wait in seconds and tells the user to choose "Start daemon" later; the lock-held message of `launchDaemon` follows requirement 4 of the spec; update the comments in `internal/tray/controller.go`
