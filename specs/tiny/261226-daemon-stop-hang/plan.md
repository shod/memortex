# Plan: Daemon stop never hangs with the run lock held

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go; the daemon entry is `runDaemonWith` in `internal/app/run.go`
- **Tests**: Go `testing`; unit tests in `internal/app`, real-program tests in `cmd/memortex`
- **Constraints**: no collected text in logs; tests do not start external programs other than
  the built `memortex` test binary; no fixed ports; short temp dirs

## Approach

A small watchdog (`stopGuard`) starts when the stop sequence starts. It holds the current step
name. If the sequence does not end within the limit, it logs the step, writes a goroutine dump,
removes `run.json` and ends the process with exit code 1. The exit function, the limit and the
dump path are fields, so unit tests use a fake exit and a short limit. The real-program test uses
the two test-only environment variables. The blocked step itself is not changed: it is not proven.

## Files

| File | Change |
|------|--------|
| `internal/app/stopguard.go` | new watchdog |
| `internal/app/run.go` | step log lines, watchdog wiring, `MEMORTEX_TEST_STOP_LIMIT` |
| `cmd/memortex/stop_test.go` | end-to-end test |
| `docs/setup.md` | stop limit and dump file |
