# Tiny Fix: Warn in doctor about the global Codex instruction file

**Date**: 2026-12-29
**Type**: feat
**Branch**: feat/doctor-codex-agents-warning
**Scope**: small

## What

With the provider `codex-cli`, Codex loads the global instruction file of the user in each card
call (issue #10). The text of the file goes to OpenAI without masking, and its instructions can
change the cards. The owner accepted this gap on 2026-12-29. `memortex doctor` now warns about it,
so that the user learns it without reading the docs.

## Context

| File | Role |
|------|------|
| `internal/doctor/doctor.go` | Change — new function in `Deps` |
| `internal/doctor/checks.go` | Change — new check id and the check |
| `internal/doctor/checks_test.go` | Change — tests of the check |
| `internal/app/doctor_deps.go` | Change — the real function |
| `internal/app/doctor_cli.go` | Context — `doctorLLMSettings` gives the provider of the next start |
| `internal/app/doctor_codex_file_test.go` | Change — end-to-end tests |
| `internal/carder/codexcli/codexcli.go` | Context — `commandEnv` keeps `CODEX_HOME` for the `codex` command |
| `docs/setup.md`, `README.md`, `docs/agent-install.md`, `CHANGELOG.md` | Change — describe the check |

## Requirements

1. `memortex doctor` has a new check with the fixed id `codex_instructions` and the name
   `codex instructions`. It is the last check, after `llm`. It runs without the `--llm` flag and
   makes no provider call.
2. The check uses the provider that the next daemon start will use (the same rule as
   `doctor --llm`: `doctorLLMSettings`).
3. The Codex home folder is the value of `CODEX_HOME` when it is not empty, else `.codex` in the
   home folder of the user. The global instruction files are `AGENTS.override.md` and `AGENTS.md`
   in that folder. A file counts when it is a regular file with a size above 0. A file that
   memortex cannot check (a stat error that is not "not exist") also counts. The Codex home folder
   is unknown when there is no home folder, or when `CODEX_HOME` is a relative path.
4. Results:
   - The provider is not `codex-cli` → `SKIP`, message `the provider is not codex-cli`.
   - The provider is `codex-cli` and no file counts → `OK`, message
     `no global instruction file of Codex`.
   - The provider is `codex-cli` and a file counts → `WARN`. The message says that Codex loads the
     global instruction file in each card call and that its text goes to OpenAI without masking.
     The hint says: remove from the file the text that must not go to OpenAI or change the cards,
     or select another provider; see the README, section `codex-cli`.
   - The provider cannot be read (the database exists but cannot be read, or it has another
     schema version) → `SKIP`, message `the provider is unknown; the check did not run`.
   - The provider is `codex-cli` and the Codex home folder is unknown (no home folder, or a
     relative `CODEX_HOME`) → `SKIP`, message `the provider is unknown; the check did not run`.
   - The function in `Deps` is nil → `SKIP`.
5. The messages and the hint are fixed texts. They do not contain the path or the text of the
   file. The check does not read the content of the file.
6. The check never writes to the database and never starts a program.
7. The docs describe the check: `docs/setup.md` (sample output and the list of checks),
   `README.md` (section `codex-cli`), `docs/agent-install.md` (the warning near the instruction
   file step), `CHANGELOG.md`.

## Plan

1. Add `CodexInstructions` to `doctor.Deps` and the check to `doctor.Checks`, with unit tests.
2. Implement the real function in the app layer and wire it in `buildDoctorDeps`, with end-to-end
   tests through the `doctor` command.
3. Update the docs and the changelog.

## Out of Scope

- A way to stop Codex from loading the file. Codex has no option for it now.
- A check of `AGENTS.md` files in parent folders of the data folder.
- A change of the guard text in the prompt.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
