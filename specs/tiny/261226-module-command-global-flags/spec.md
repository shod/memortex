# Tiny Fix: Accept global flags after module command arguments

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/module-command-global-flags
**Scope**: small

## What

A module command, for example `memortex case wrong`, rejects a global flag that comes after its
own arguments. The help text says that global flags are also accepted after the command. This
fix makes module commands follow that rule (issue #72).

## Root Cause

`parseCommandArgs` in `internal/app/modulecmd.go` reads the global flags of a module command only
at the start of the arguments. It stops at the first argument that is not a global flag, for
example the sub-command `wrong`. The rest goes to the module, and the module answers
`unknown flag --config` with exit code 2.

To reproduce: run `memortex case wrong 51 --node tasks --config <path>`. All module commands have
the same problem.

## Context

| File | Role |
|------|------|
| `internal/app/modulecmd.go` | Change — `parseCommandArgs` takes global flags from any position |
| `internal/app/modulecmd_args_test.go` | New — unit table test and a test through `Main` |
| `internal/app/modulecmd_table_test.go` | Context — `configModule` and `mainWithConfig` helpers |
| `internal/app/cli.go` | Context — the caller and the help text |
| `e2e/router_test.go` (Enterprise module) | Change — `case wrong` with `--config` after its arguments |

## Requirements

1. For a module command, the core takes `--config`, `--data-dir` and `--log-level` from any
   position of the arguments. Both forms work: `--name value` and `--name=value`, with one or
   two dashes.
2. The module gets all other arguments in the same order.
3. The argument `--` ends the search. The core passes `--` and all arguments after it to the
   module without a change.
4. A global flag without a value gives the present error `flag needs an argument: -<name>`.
5. `-h` and `--help` keep the present rule: the core reads them only before the first argument
   of the module.
6. Core commands do not change.
7. No module command has its own flag with the name `config`, `data-dir` or `log-level`
   (checked: the `wfcli` package of the Enterprise module and `examples/module` have none).

## Plan

1. Write the tests: a table test of `parseCommandArgs`, and a test that runs a module command
   through `Main` with `--config` after the arguments of the command.
2. Change `parseCommandArgs`: keep the start loop for help, then scan all arguments.
3. Add an end-to-end test for `case wrong <id> --none --config <path>` in the Enterprise module.

## Out of Scope

- A global flag name as the value of a module flag (for example `--node --config`). The core
  reads it as a global flag. Use `--name=value` or `--` in that case.
- A global flag word in the free text of a module command (for example `example add 5 fix the
  --config path`). The core reads it as a global flag. Put `--` before such a text.
- New global flags.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
