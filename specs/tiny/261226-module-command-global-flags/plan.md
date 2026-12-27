# Plan: Accept global flags after module command arguments

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, standard `flag` package, nested Enterprise module
- **Tests**: `go test`; unit tests next to the code, end-to-end tests in the `e2e` package of the Enterprise module
- **Constraints**: core code does not import the Enterprise module; no fixed ports; short temp folders

## Approach

A module command owns its flags, so the core cannot parse them with a flag set. The core scans
the arguments, takes out the three global flags with their values, and passes the rest to the
module in the same order. The scan stops at `--`. Help flags keep the present start-only rule,
because a module can have its own `-h` handling for sub-commands.

## Files

| File | Change |
|------|--------|
| `internal/app/modulecmd_args_test.go` | New tests for `parseCommandArgs` and for the path through `Main` |
| `internal/app/modulecmd.go` | `parseCommandArgs` scans all arguments of a module command |
| `e2e/router_test.go` (Enterprise module) | End-to-end test: `case wrong` with `--config` after its arguments |
