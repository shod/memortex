# Tasks: Add the memortex stop command

**Spec**: [spec.md](spec.md)

## Phase 1: Add the memortex stop command

- [x] T001 Write red unit tests for `stopCommand` (requirements 1 to 8: free lock, probe error, accepted request then free lock, probe error during the wait, time limit, API off, rejected token, other error, daemon that stops in the meantime, cancelled context, extra argument, no token in the output, wait limit from `config.StopLimit`) and add `stop` to the help test, with an API stub that compiles, in `internal/app/stop_cli_test.go`, `internal/app/cli_test.go`, `internal/app/stop_cli.go`
- [x] T002 Implement `stopCommand` and add the `stop` entry after `status` to the command table, so that all tests of T001 pass, in `internal/app/stop_cli.go`, `internal/app/cli.go`
- [x] T003 Write an end-to-end test with the real program (start the daemon, run `stop` with exit code 0, check that the daemon exits with code 0, run `stop` again with exit code 5; a daemon with the API off gives exit code 1 and keeps running) in `cmd/memortex/stop_cmd_test.go`
- [x] T004 Document `memortex stop` with its exit codes: the upgrade and uninstall steps, the rollback steps, the CLI table, the subcommand list of FR-10 and a changelog entry for #47 in `docs/installation.md`, `docs/release-policy.md`, `docs/features.md`, `docs/prd.md`, `CHANGELOG.md`
