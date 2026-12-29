# Plan: Warn in doctor about the global Codex instruction file

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, packages `internal/doctor` (check engine, no store or SDK imports) and
  `internal/app` (the real outside calls)
- **Tests**: `go test`; unit tests in `internal/doctor/checks_test.go`, end-to-end tests of the
  `doctor` command in `internal/app`
- **Constraints**: text from a user file must not appear in a report or a log; tests start no real
  program and no LLM; a short temp folder (`os.MkdirTemp("", "kb")`) for paths; check ids never
  change, a new id goes to the end of the list

## Approach

The check engine gets one new function in `Deps`: it returns the state of the global Codex
instruction file as an enum (not codex, no file, file found, provider unknown). The engine maps the
state to a result with fixed texts. The app layer computes the state: it reads the provider with
`doctorLLMSettings` and looks at the two file names with `os.Stat` only. The environment comes from
the command environment (`env.Getenv`), like `doctorHome`, so tests set `CODEX_HOME` without a
change of the process environment.

## Files

| File | Change |
|------|--------|
| `internal/doctor/doctor.go` | `Deps.CodexInstructions` and its state type |
| `internal/doctor/checks.go` | id `codex_instructions`, the check, the last place in `Checks` |
| `internal/doctor/checks_test.go` | one test per state, the order test |
| `internal/app/doctor_deps.go` | the real function and the wiring |
| `internal/app/doctor_codex_file_test.go` | end-to-end tests through the `doctor` command |
| `docs/setup.md`, `README.md`, `docs/agent-install.md`, `CHANGELOG.md` | the description |
