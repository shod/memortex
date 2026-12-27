# Plan: Add the memortex stop command

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, standard library `flag`, `pkg/apiclient`, `internal/platform`
- **Tests**: `go test`; unit tests in `internal/app`, real-program tests in `cmd/memortex`
- **Constraints**: test-first; no fixed ports; no real sleeps of many seconds in unit tests;
  pass `ctx` down the call chain; no token in any output

## Approach

`stopCommand` probes the lock, sends `POST /shutdown`, then polls the lock every 100 ms. The lock is
the proof of the stop, because the daemon holds it from its start to its exit. Package variables
are the seams for the lock probe, the request and the wait times, like `noteDaemonFor` in
`note_cli.go`. The limit comes from `config.StopLimit`, the one formula that the daemon and the tray
also use.

## Files

| File | Change |
|------|--------|
| `internal/app/stop_cli.go` | `stopCommand` and its helpers |
| `internal/app/cli.go` | the `stop` entry after `status`, with `needsConfig: true` |
| `internal/app/stop_cli_test.go`, `internal/app/cli_test.go` | unit tests, help test |
| `cmd/memortex/stop_cmd_test.go` | end-to-end test |
| `docs/*.md`, `CHANGELOG.md` | user docs |
