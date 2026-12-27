# Tasks: Daemon stop never hangs with the run lock held

**Spec**: [spec.md](spec.md)

## Phase 1: Daemon stop never hangs with the run lock held

- [x] T001 Add red unit tests of the stop watchdog (requirements 2 to 4 and 6: limit ends → error line with the step, dump file, `run.json` removed, exit code 1; done in time → no exit) in `internal/app/stopguard_test.go`, and add the `stopGuard` type as a stub without logic in `internal/app/stopguard.go`
- [x] T002 Implement the stop watchdog (requirements 2 to 4 and 6) in `internal/app/stopguard.go`
- [x] T003 Wire the watchdog and the `stop step` log lines into the stop sequence and add the test-only variable `MEMORTEX_TEST_STOP_LIMIT` (requirements 1, 2, 5 and 7) in `internal/app/run.go`, with a test of the step lines in `internal/app/run_stop_test.go`
- [x] T004 Add an end-to-end test with the real program (a slow stop longer than the limit gives exit code 1, the dump file exists, the lock is free; a normal stop keeps exit code 0) in `cmd/memortex/stop_test.go`
- [x] T005 Describe the stop limit, the `stop step` lines and the dump file in `docs/setup.md`
