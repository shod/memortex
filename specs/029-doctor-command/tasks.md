---

description: "Task list for feature 029: the doctor command with end-to-end checks"
---

# Tasks: Doctor command with end-to-end checks

**Input**: Design documents from `/specs/029-doctor-command/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (statuses, report, exit code,
time limits). Red tests come with an API stub (see the project memory "test-first stub pattern").

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US3)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
All printed text passes `internal/redact` (constitution II).

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: the two new components, the package stubs and the fixtures.

- [x] T001 Add the components `agents` (`internal/agents/**`, `mayDependOn: [platform]`) and `doctor` (`internal/doctor/**`, `mayDependOn: [redact]`) to `.go-arch-lint.yml`, and let `app` use them (plan.md, Complexity Tracking). Add `internal/agents/doc.go` and `internal/doctor/doc.go` with the package comments, so `go-arch-lint check` passes. These two components need a human decision: stop and ask if the check refuses.
- [x] T002 [P] Create the fixtures in `internal/agents/testdata/`: `claude.json` (user-scope `mcpServers.memortex` with `command` and `args: ["mcp"]`, plus a project-scope entry), `claude_no_entry.json`, `settings_hook.json` (a `hooks.SessionStart` entry with a `memortex decisions --limit 10` command), `settings_no_hook.json`, `settings_retention_ok.json` (`cleanupPeriodDays` 365) and `settings_retention_short.json` (30).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: the check engine, the text report and the agent reader. Blocks all stories.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T003 Write red tests in `internal/doctor/doctor_test.go` with an API stub in `internal/doctor/doctor.go` (types `Status` = `OK|WARN|FAIL|SKIP`, `Result`, `Report`, `Check`, `Deps`, func `Run`). Cases: a check that returns FAIL gives `exit_code` 1; WARN and SKIP give 0; a check that exceeds its time limit gives FAIL for that check only and the next check still runs (FR-014); a check that panics gives FAIL and the run goes on (FR-015); results keep the fixed order; each WARN and FAIL has a non-empty hint (data-model.md).
- [x] T004 Implement `Run` in `internal/doctor/doctor.go` until T003 passes: one `context.WithTimeout` per check (5 s; the MCP handshake and the hook check 8 s), a `recover` for each check, `duration_ms`, the summary counts, and `exit_code` 1 only when `fail` > 0. Define `Deps` with exactly the functions of data-model.md ("Deps"). No import of `apiclient`, `store` or the MCP SDK.
- [x] T005 [P] Write red tests in `internal/doctor/report_test.go` with a stub in `internal/doctor/report.go` for `WriteText(w io.Writer, r Report)`: the layout of contracts/cli.md (status word padded to 4, the hint on an indented `Fix:` line for WARN and FAIL, one `Result:` summary line), no colors when `w` is not a terminal, and a seeded secret (an Anthropic-style key and a token string) in `message` and `hint` is masked in the output (SC-004, FR-013).
- [x] T006 Implement `WriteText` in `internal/doctor/report.go` until T005 passes. All printed strings go through `internal/redact` in this one place (research R11).
- [x] T007 [P] Write red tests in `internal/agents/claudecode_test.go` with a stub in `internal/agents/agents.go` (`Agent` interface: `Name`, `Installed`, `MCPEntry`, `Hook`, `SettingsPath`; `Registry`; `Detect(home string) []Agent`). Use the fixtures of T002: finds the user-scope entry and the project-scope entry, reports the source file, returns `Found=false` for a file with no entry and for a missing file, finds the `SessionStart` command that contains `memortex`, handles a UTF-8 BOM and invalid JSON without a panic (the error text never holds file content).
- [x] T008 Implement `internal/agents/agents.go` and `internal/agents/claudecode.go` until T007 passes: read `~/.claude.json` (`mcpServers` and `projects.<path>.mcpServers`), `.mcp.json` of the working folder, and `~/.claude/settings.json` (`hooks.SessionStart`). Read-only. The interface is the one that `init` (#33) will extend (research R12).
- [x] T009 [P] Export `retentionProblem` as `RetentionProblem` in `internal/collector/claudecode/retention.go` and update its callers and `retention_test.go`. The behavior and the reason strings do not change (research R6).
- [x] T010 Register the command in `internal/app/cli.go`: name `doctor`, usage `doctor [--json] [--llm]`, `needsConfig: true`, flags `--json` and `--llm`, run function `doctorCommand` in a new `internal/app/doctor_cli.go`. Write red tests in `internal/app/doctor_cli_test.go` for the usage error on an unknown flag (exit 2) and for the exit code mapping (contracts/cli.md). `doctorCommand` builds the real `Deps` in a function `newDoctorDeps(env cmdEnv)` that tests replace with a fake.

**Checkpoint**: the engine, the text report and the agent reader work with fakes.

---

## Phase 3: User Story 1 - Find out why the agent does not see my memory (Priority: P1) 🎯 MVP

**Goal**: one command checks the whole path and reports FAIL with a hint for each seeded fault.

**Independent Test**: break one part (daemon stopped, wrong binary path, write refused) and run
`memortex doctor`: the matching line is FAIL with a hint and the exit code is 1. A healthy setup gives exit 0.

### Tests for User Story 1 ⚠️

> Write these tests FIRST, ensure they FAIL before implementation.

- [x] T011 [P] [US1] Write red tests in `internal/doctor/checks_test.go` (fake `Deps`, table test, one row for each rule of the table in data-model.md "Order of checks and the rules") for checks 1 to 8: `daemon`, `database`, `agent.<name>.mcp_entry`, `agent.<name>.mcp_handshake`, `write_probe`, `agent.<name>.hook`, `agent.<name>.retention`, `collector`. Include: daemon FAIL makes `write_probe` and `collector` FAIL with the hint "start the daemon" and no call of the API function (research R10); no agent gives SKIP for the three agent checks and does not fail the run; a missing binary path in the entry gives FAIL and the message names the path and the handshake is SKIP; a newer schema than the binary gives FAIL; `cleanupPeriodDays` below 365 gives WARN; no session for 7 days gives WARN; hook exit 1 with `unknown project` is OK with a note, `store not found` is FAIL.
- [x] T012 [P] [US1] Write red tests in `internal/store/probe_test.go` with a stub `func (s *Store) WriteProbe(ctx context.Context) (steps []string, err error)` in `internal/store/probe.go`: after a successful probe the row counts of all tables are unchanged; a read-only database gives a failed `insert` step with a safe error text.
- [x] T013 [P] [US1] Write red tests in `internal/api/doctor_test.go` and add the stubs: `apiproto.ProbeAnswer` in `internal/apiproto/types.go`, `Client.DoctorProbe` in `internal/apiclient/client.go`, the route `POST /doctor/probe` in `internal/api`. Cases from contracts/api.md: 200 with `ok` true and the steps `insert`, `read`, `rollback`; 200 with `ok` false and `failed_step` for each failing step (fake store); 401 without the token (FR-062); the card count and the SSE stream are unchanged.
- [x] T014 [P] [US1] Write a red integration test in `cmd/memortex/doctor_test.go` (the pattern of `main_test.go`: built binary, temporary data folder, `startBin`). Cases: daemon stopped gives exit 1 and a `FAIL` line for `daemon`; daemon running with a fake Claude home (`HOME` and `USERPROFILE` set to a temp folder with the fixtures) gives exit 0; a wrong binary path in `.claude.json` gives exit 1 and names the path.

### Implementation for User Story 1

- [x] T015 [US1] Implement `WriteProbe` in `internal/store/probe.go` until T012 passes: one writer transaction that inserts a probe row, reads it back and always rolls back. It writes no card and no event. Return the passed steps and a redacted error text.
- [x] T016 [US1] Implement the route `POST /doctor/probe` in `internal/api/doctor.go` (and register it in the router), the type `apiproto.ProbeAnswer` (`ok`, `steps`, `failed_step`, `error`) and `Client.DoctorProbe` until T013 passes. The route needs the token like the other routes and sends no SSE event.
- [x] T017 [US1] Implement the eight checks in `internal/doctor/checks.go` until T011 passes, with the ids, the messages and the hints of data-model.md and contracts/cli.md. Put the fixed check order in one list used by `Run`.
- [x] T018 [US1] Implement the real `Deps` in `internal/app/doctor_cli.go` (`newDoctorDeps`): `Status` through `apiclient.Discover` and `Client.Status` (the token stays inside the function); `SchemaVersion` through a read-only open of the database and `store.SchemaVersion`; `Agents` through `agents.Detect`; `Handshake` with the MCP Go SDK client and `CommandTransport` for the command of the entry, `initialize` and `tools/list`, and the child process always stopped (research R4); `Probe` through `Client.DoctorProbe`; `RunHook` with `os/exec`, the working folder set to a temp folder, and a time limit; `Retention` through `claudecode.RetentionProblem`; `LastSession` through `GET /sources` (or a read-only query of the newest segment, research R7). Keep the code of each function short and make the real functions testable with an injected clock and command runner.
- [x] T019 [US1] Run the integration test of T014 and the quickstart scenarios 1 to 4 by hand. Fix the differences. Record in `specs/029-doctor-command/quickstart.md` anything that changed (do not change the meaning of a scenario).

**Checkpoint**: User Story 1 works alone. `memortex doctor` finds each seeded fault.

---

## Phase 4: User Story 2 - Read the result in a script (Priority: P2)

**Goal**: `--json` prints the same checks as one JSON document, with no secret in it.

**Independent Test**: run `memortex doctor --json`, parse it, compare `exit_code` with the process exit code.

### Tests for User Story 2 ⚠️

- [x] T020 [P] [US2] Write red tests in `internal/doctor/report_json_test.go` with a stub `WriteJSON(w io.Writer, r Report) error` in `internal/doctor/report.go`: the shape of contracts/cli.md, stable `id` values, one entry for each check, `summary` counts, `exit_code`, and a seeded secret in `message` is masked in the JSON (SC-004). Add a golden file in `internal/doctor/testdata/report.golden.json`.
- [x] T021 [P] [US2] Add a case to `cmd/memortex/doctor_test.go`: `doctor --json` prints valid JSON and `exit_code` equals the process exit code; the content of the file `api.token` does not appear anywhere in the output (text and JSON).

### Implementation for User Story 2

- [x] T022 [US2] Implement `WriteJSON` in `internal/doctor/report.go` until T020 passes. Redact every string value before encoding.
- [x] T023 [US2] Wire the `--json` flag in `internal/app/doctor_cli.go` to choose `WriteJSON` or `WriteText`. Make T021 pass.

**Checkpoint**: User Stories 1 and 2 work.

---

## Phase 5: User Story 3 - Check the LLM provider on request (Priority: P3)

**Goal**: the provider is called only with `--llm`.

**Independent Test**: run without the flag and check that no provider call happens; run with the flag and check that one call happens.

### Tests for User Story 3 ⚠️

- [x] T024 [P] [US3] Add red tests to `internal/doctor/checks_test.go` for the check `llm`: without `--llm` the result is SKIP with the message "not checked; use --llm" and the `LLM` function of `Deps` is never called (SC-005); with `--llm` a failing `LLM` function gives FAIL with a hint; a passing one gives OK.
- [x] T025 [P] [US3] Add red tests to `internal/app/doctor_cli_test.go`: a fake provider counts the calls; without `--llm` it has 0 calls, with `--llm` it has `Ready` once and `Call` once with a small token limit.

### Implementation for User Story 3

- [x] T026 [US3] Implement the `llm` check in `internal/doctor/checks.go` (it is the last in the order) and the `LLM` function in `internal/app/doctor_cli.go`: build the configured provider like the carder does (`internal/app/carder.go`), call `Provider.Ready`, then one `Provider.Call` with a tiny prompt (research R8). Show the provider name, never a key. Make T024 and T025 pass.

**Checkpoint**: all three stories work.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [x] T027 [P] Update `docs/prd.md`: add `doctor [--json] [--llm]` to the FR-10 subcommand list, add `/doctor/probe` to FR-60, add the row `029 | 029-doctor-command | M2 | FR-10, FR-60, FR-62, NFR-05 | 007, 018` to the §5 table, bump the version and add a changelog line (agents rule: reference IDs, keep the PRD in English).
- [x] T028 [P] Add a "Troubleshooting with `memortex doctor`" section to `docs/setup.md` (one example of the output, the meaning of OK, WARN, FAIL, SKIP, the exit codes, and the `--llm` cost note). Write it in simple English, short sentences, one action per step.
- [x] T029 [P] Add the `doctor` command to the CLI table in `README.md`.
- [x] T030 Run `graphify update .`, then `mise run check`. It must pass (AGENTS.md). Fix every finding without disabling a rule.
- [x] T031 Run the quickstart scenarios 1 to 6 by hand on this machine. Note the result in `specs/029-doctor-command/quickstart.md` under a "Validation result" heading.

---

## Dependencies & Execution Order

- Phase 1 first. Phase 2 needs Phase 1. Phases 3 to 5 need Phase 2.
- US2 needs the engine from Phase 2 and the wiring of T010. It does not need the checks of US1, but run it after US1 for a useful demo.
- US3 adds one check and one `Deps` function. It can run after US1.
- Polish (Phase 6) runs last.
- Inside a phase: a red-test task comes before its implementation task.

## Parallel Examples

- Phase 2: T005, T007 and T009 touch different packages and can run together after T003 and T004.
- Phase 3: T011, T012, T013 and T014 are different files and can be written together.
- Phase 6: T027, T028 and T029 are different files.

## Implementation Strategy

1. MVP = Phases 1 to 3 (US1). It already answers "why does the agent not see my memory".
2. Add US2 (`--json`) because `init` (#33) needs it.
3. Add US3 (`--llm`).
4. Polish: PRD, docs, graph, `mise run check`.
