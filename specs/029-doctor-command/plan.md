# Implementation Plan: Doctor command with end-to-end checks

**Branch**: `029-doctor-command` | **Date**: 2026-11-20 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/029-doctor-command/spec.md`

## Summary

Add `memortex doctor [--json] [--llm]`. The command runs a fixed list of checks one by one. Each check
returns OK, WARN, FAIL or SKIP with a message and a fix hint. The report prints as text or as JSON.
The exit code is 1 when at least one check is FAIL.

Approach (see [research.md](research.md)):

- A new package `internal/doctor` owns the check list, the time limits, the report and the output.
  It depends on `redact` only. Every real action (read the config, call the API, start the MCP
  process, run the hook) comes in as a function through a `Deps` struct. `internal/app` builds the
  real `Deps`. Tests build fakes.
- A new package `internal/agents` finds installed agents and reads their MCP entry, their hook and
  their settings. It has an adapter for Claude Code. It is a leaf package, so `init` (#33) reuses it.
- The write check uses a new daemon route `POST /doctor/probe`. The daemon writes, reads back and
  removes one probe row in one writer transaction. The probe is not a card. It leaves no trace.
- The MCP check starts `memortex mcp` as a child process with the official MCP Go SDK client over
  STDIO. It does the `initialize` handshake and `tools/list`.

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`)

**Primary Dependencies**: standard library; the official MCP Go SDK (already used by `internal/mcpserver`)
for the client side of the handshake. No new third-party dependency.

**Storage**: SQLite (existing). No schema change. The probe row lives in one transaction that rolls
back after the read.

**Testing**: `go test` with table tests and fakes for `Deps`; one integration test that starts the
built binary with a temporary data folder (same pattern as `cmd/memortex/main_test.go`). Test-first for
the status logic, the report and the exit code (constitution VI).

**Target Platform**: Windows, Linux, macOS (`CGO_ENABLED=0`).

**Project Type**: CLI command of the daemon binary (`memortex`).

**Performance Goals**: a healthy run takes 10 s or less without `--llm` (SC-002). Each check has a
time limit of 5 s; the MCP and hook checks have 8 s.

**Constraints**: no token in any output (FR-013); the doctor never changes the agent configuration or
cards (FR-017); a check never stops the run (FR-015).

**Scale/Scope**: 10 checks, 1 agent adapter, 1 new API route, 2 new packages, 1 new command.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result |
| --- | --- |
| I. Local-first | Pass. The doctor makes no network call. The LLM check runs only with `--llm` and uses the configured provider. |
| II. Secrets never cross the boundary | Pass. Every printed string passes `internal/redact` in one place, the report writer. The token is never read into a message. Test with a seeded secret (SC-004). |
| III. Cheap by design | Pass. No LLM call without `--llm`; the call with `--llm` is one minimal request and is metered like other calls. |
| IV. Single writer | Pass. The probe is written by the daemon. The doctor reads the schema version through a read-only open or through the API and never writes to the database itself. |
| V. Quality gates | Pass. New components are added to `.go-arch-lint.yml` first (needs human approval, see Complexity Tracking). |
| VI. Test-first | Pass. Report, statuses and exit code are developed test-first. |

**Post-design re-check (after Phase 1)**: pass. The design adds no principle violation. The new
architecture components and the new API route need a human decision; both are listed below.

## Project Structure

### Documentation (this feature)

```text
specs/029-doctor-command/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md           # command, flags, text and JSON output, exit codes
│   └── api.md           # POST /doctor/probe
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── agents/                 # NEW: agent detection (leaf, reused by `init` #33)
│   ├── agents.go           # Agent interface, Registry, Detect
│   ├── claudecode.go       # Claude Code adapter: MCP entry, hook, settings paths
│   └── *_test.go           # fixtures in testdata/
├── doctor/                 # NEW: check engine and report
│   ├── doctor.go           # Check, Status, Result, Run (time limits, panic guard)
│   ├── checks.go           # the 10 checks, each takes Deps
│   ├── report.go           # text and JSON writers; redaction in one place; exit code
│   └── *_test.go
├── api/                    # CHANGED: POST /doctor/probe (handler + route)
├── apiproto/               # CHANGED: ProbeAnswer type
├── apiclient/              # CHANGED: Client.DoctorProbe
├── store/                  # CHANGED: WriteProbe (insert, read back, rollback in one writer tx)
├── collector/claudecode/   # CHANGED: export RetentionProblem (was retentionProblem)
└── app/
    ├── doctor_cli.go       # NEW: `doctor` command, builds the real Deps
    └── cli.go              # CHANGED: register the command

docs/prd.md                 # CHANGED: FR-10, FR-60, §5 row 029, changelog
.go-arch-lint.yml           # CHANGED: components `agents`, `doctor`
```

**Structure Decision**: one engine package (`doctor`) with injected dependencies, plus one leaf
package (`agents`) for the part that `init` shares. The wiring stays in `internal/app`, where the
other commands are wired. This keeps `doctor` testable without a daemon and keeps the layer rules
simple.

## Complexity Tracking

| Item | Why needed | Needs human approval |
| --- | --- | --- |
| New component `agents` in `.go-arch-lint.yml` (leaf: `mayDependOn: [platform]`) | `init` (#33) must reuse the detection | Yes (AGENTS.md: a new package gets a component first) |
| New component `doctor` (`mayDependOn: [redact]`) | the engine must stay free of the database and the API | Yes |
| New route `POST /doctor/probe` | the only way to test the real write path without a trace and without a new delete route | Yes (API contract change, PRD FR-60) |
