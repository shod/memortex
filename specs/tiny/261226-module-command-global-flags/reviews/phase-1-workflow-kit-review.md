# Code Review: Phase 1

**Date**: 2026-12-26
**Feature**: specs/tiny/261226-module-command-global-flags
**Scope**: git diff fix/module-command-global-flags...HEAD
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

Review method: the diff and the code were read. No test was run in this review (a full test run
was in progress in the working tree). All statements about test results are from reading.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The scan takes words out of the free text of `example add`

- **Category**: Correctness
- **File**: `internal/app/modulecmd.go:121` (effect in `examples/module/example/commands.go:128`)
- **Problem**: `example add <card-id> <text...>` joins all words after the id into the note text.
  Requirement 7 of the spec checked only flag names; it did not check free-text positional
  arguments. With the new scan, an unquoted text that holds a global flag word loses two words.
  Example: `memortex example add 5 fix the --config path` gives the text `fix the` and the
  config path `path`. `config.Load` returns an empty file for a missing path
  (`internal/config/config.go:503`), so the core reports no config error. The command then
  runs with default settings, or fails with a message that does not name the real cause.
  Before the change the module got all words. Likelihood: low (the text must hold `--config`,
  `--data-dir` or `--log-level` as its own unquoted word; a quoted text is one argument and
  is safe). Effect: a note with missing words, or a misleading error. This command is in the
  example module, not in the Enterprise module. The other commands are not affected in this
  way: `case status`, `list`, `deviations`, `record`, `move` and `wrong` take no free-text
  positional argument (ids and numbers only).
- **Recommendation**: Add the `--` rule to the usage text of `example add`
  (`memortex example add 5 -- <text>`), or record the case in the spec under "Out of Scope"
  together with the flag-value case. Note that `runAdd` does not remove a leading `--` today;
  it becomes part of the text.

### [INFO] Possible: a missing-value error has no reason text for a module command

- **Category**: Correctness
- **File**: `internal/app/cli.go:341`
- **Problem**: `parseCommandArgs` returns `flag needs an argument: -config`, but `MainWith`
  prints only the command help to stderr for a module command. The `flag` package prints the
  reason for a core command; the module path has no such print. This existed before the change.
  It is easier to reach now: `memortex case wrong 51 --none --config` gives the usage text and
  exit code 2 with no reason.
- **Recommendation**: Print the error text before the help for a module command. A separate
  small fix is enough.

### [INFO] Possible: a flag value in a separate argument can now select the config

- **Category**: Security
- **File**: `internal/app/modulecmd.go:122`
- **Problem**: A module flag value that is passed as a separate argument and has the form of a
  global flag is now read by the core. Example: `case record ... --comment --config=/other.toml`
  or `--title --data-dir=/x`. Affected text flags: `--comment`, `--title`, `--key`, `--workflow`,
  `--node`, `--type`, `--scope`. Before the change the module got this value as text. The config
  file sets `instance_mode` (team-only), `mcp.default_scope` and the place of the client profile
  (`internal/app/mcp.go:126`), and a missing config path gives defaults without an error. So a
  wrapper script or an agent that puts untrusted text into a separate argument gives that text
  the power of `--config`. A person at the terminal had the same power before with the flag
  before the command; nothing is new for that person. Write commands still go to the daemon,
  and the daemon applies its own team-only mode. Likelihood: very low (the whole value must
  be a global flag token). The spec lists the case as out of scope.
- **Recommendation**: Document for script authors: pass text values as `--name=value`. No code
  change is needed for this phase.

### [INFO] The table test has no case for some rules of the scan

- **Category**: Test quality
- **File**: `internal/app/modulecmd_args_test.go:33`
- **Problem**: These behaviors have no test: a repeated global flag (the last value wins),
  `-h` after a leading global flag (`--config X -h` must still give help), a global flag
  that takes the next flag or `--` as its value (`--config --node`), and the flag-value case
  that the spec names as out of scope. A later change of the scan can break them without a red
  test.
- **Recommendation**: Add four rows to the table.

### [INFO] The comment says a module command works "as for a core command"

- **Category**: Maintainability
- **File**: `internal/app/modulecmd.go:105`
- **Problem**: A core command reads flags only up to the first positional word (the test row
  "core command stops at the first argument" shows this). A module command now reads global
  flags at any position. The last sentence of the comment and the help line "also accepted
  after the command" (`internal/app/cli.go:431`) do not show this difference.
- **Recommendation**: Remove the last sentence of the comment, or state the difference.

## Answers to the review points

1. **Swallowed arguments.** The scan matches only an argument whose name is exactly `config`,
   `data-dir` or `log-level` after one or two dashes, with or without `=value`. Three dashes
   and a lone `-` do not match. No command in the `wfcli` package of the Enterprise module or `examples/module` has a
   flag with these names. The only free-text positional argument is in `example add`
   (WARNING above). A flag value in a separate argument is the INFO finding above; mostly it
   ends with a loud usage error from the module, because the module flag loses its value.
   `--` works: the scan stops, and `--` and the rest go to the module. One edge: `--config --`
   takes `--` as the value, as the `flag` package does. Help: `-h` and `--help` give core help
   only while no argument went to the module, so `case --config X -h` gives help and
   `case wrong --help` goes to the module. The one-dash and `=` forms work
   (`--config=a=b` gives `a=b`). A repeated flag: the last value wins, also over a flag before
   the command; this matches the `flag` package.
2. **Safety.** No new path for a person at the terminal. The late flag writes the same
   `overrides` as the early flag, `MainWith` resolves the config after the scan, and
   `hostFor(overrides)` returns nil when the values differ, so the host is built again with
   the final config. A module that the final config switches off gives "unknown command"
   (fail closed). The only new item is the INFO finding on values from a wrapper script.
3. **Tests.** They prove the wiring. The table rows "in the middle", "at the end", "name=value",
   "one-dash" and "all global flags mixed" fail with the old code. The `MainWith` test fails
   without the fix: the command sees `--config` and prints `needed=first`. The end-to-end test
   fails without the fix: `case wrong` answers `unknown flag --config` with exit code 2, and the
   environment points to a missing config and an empty data folder. The end-to-end test is
   skipped with `-short`.

## Positives

- Each requirement 1 to 6 has code and a test row.
- The `MainWith` test checks two things at once: the arguments of the command and the loaded config.
- The end-to-end helper uses a decoy environment, so a dropped flag cannot pass by accident,
  and it sets `MEMORTEX_TEST_CLAUDE_COMMAND` and a short temp folder.
- `globalFlagTarget` removes the nested switch; the change is small and stays in one function.
- No fixed port, no real external program, no changed migration, no collected text in output.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/tiny/261226-module-command-global-flags/reviews/phase-1-workflow-kit-review.md
