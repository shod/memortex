# Tasks: Accept global flags after module command arguments

**Spec**: [spec.md](spec.md)

## Phase 1: Accept global flags after module command arguments

- [x] T001 Add a table test of `parseCommandArgs` and a test that runs a module command through `Main` with `--config` after its arguments in `internal/app/modulecmd_args_test.go` (requirements 1 to 6)
- [x] T002 Take the global flags from any position of the module command arguments in `internal/app/modulecmd.go` (requirements 1 to 6)
- [x] T003 Add an end-to-end test for `case wrong` with `--config` after its arguments in `e2e/router_test.go` of the Enterprise module (requirement 1)
