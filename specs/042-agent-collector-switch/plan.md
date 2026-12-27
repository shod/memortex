# Implementation Plan: Config Switch for Agent Session Collectors

**Branch**: `042-agent-collector-switch` | **Date**: 2026-12-02 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/042-agent-collector-switch/spec.md`

## Summary

The config file gets the table `[collectors]` with one boolean per agent (`claude_code`, `codex`,
`cursor`), default on. For an off kind, the daemon creates no default source, starts no watcher and
starts no scheduler run. The card queue skips the segments of an off kind in all three batch
selections, so no LLM call is made and no row changes. The status command, the local API, the TUI,
the panel, the tray and the doctor show the state `disabled (config)` with the stored counts and
raise no warning. There is no database migration. Decisions: [research.md](research.md).

## Technical Context

**Language/Version**: Go, the version pinned in `mise.toml`

**Primary Dependencies**: standard library and the modules that the project has (go-toml, SQLite,
Bubble Tea, htmx). No new module.

**Storage**: SQLite (`modernc.org/sqlite`). No schema change; two read paths change.

**Testing**: `go test` through `mise run test`; fixtures in `testdata/`; fake LLM provider

**Target Platform**: Windows 11; Linux for CI

**Project Type**: local daemon with CLI, TUI, panel and tray clients

**Performance Goals**: the queue selection stays index-ordered; the status read adds counts only for
off kinds

**Constraints**: with no switch keys, behavior and output do not change (SC-005); the switch applies
after a restart; constant SQL with `json_each(?)`

**Scale/Scope**: one user; three switches; about eight packages change

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result | Note |
|---|---|---|
| I. Local-First, Data Ownership | Pass | The switch deletes and hides no data (FR-005). No new network call. |
| II. Secrets Never Cross the Boundary | Pass | No new collected text. Unknown config key names are masked in the log. Wrong values are not shown. |
| III. Cheap by Design | Pass | Fewer LLM calls. No LLM call at search time. |
| IV. Single Writer, Many Readers | Pass | Only the daemon writes. New reads use the read-only store. No migration. |
| V. Quality Gates Are Law | Pass | `mise run check` per task. No lint or architecture exception. |
| VI. Test-First for Core Logic | Pass | Config and queue selection are test-first. |
| VII. Spec-Driven, Traceable | Pass | The spec has `## Traceability`. |
| VIII. Simplicity and Few Dependencies | Pass | No new module, package or abstraction. |
| IX. Tolerant to Input Drift | Pass | Readers do not change. Read positions stay. |
| X. Windows-First | Pass | No OS-specific code. |

**Re-check after Phase 1 design**: Pass. The design adds no package, no dependency and no migration.

## Project Structure

### Documentation (this feature)

```text
specs/042-agent-collector-switch/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── config.md
│   └── outputs.md
├── checklists/
└── tasks.md             # made by /speckit-tasks
```

### Source Code (repository root)

```text
internal/config/
├── collectors.go        # new: raw table, resolved switches, Off, OffKinds, problems
├── config.go            # raw field, validate, Resolve
└── template.toml        # new [collectors] block

internal/store/
├── queue.go             # NextBatch option SkipSourceKinds
└── collectorsoff.go     # new: stored counts per source kind

internal/carder/
└── carder.go            # option WithSkipSourceKinds

internal/app/
├── run.go               # no default source, scheduler option, start log
├── collectors.go        # watchers skip off kinds
├── carder.go            # wire the carder option
├── scheduler/scheduler.go  # WithOffKinds, TriggerReport.Off
├── pause.go             # schedulerSyncer returns the off names
├── status.go            # disabled_by_config, collectors_off, filters, text form
├── api.go               # API status, API dependencies
└── doctor_deps.go       # pass the switches to the doctor

internal/apiproto/types.go   # new fields: disabled_by_config, collectors_off, off
internal/api/                # GET /sources, POST /sync
internal/tui/status.go       # off collector rows
internal/panel/              # sources page, summary page, sync notice
internal/tray/controller.go  # message for the off list
internal/doctor/             # SKIP results
docs/setup.md                # config file section: the switches
```

**Structure Decision**: The single Go project stays. Each change goes into the package that owns the
behavior. `config` is a common component of `.go-arch-lint.yml`, so no dependency rule changes.

## Design

### Daemon path

1. `config.Resolve` fills `Config.Collectors` and `Config.CollectorProblems`.
2. `runDaemonWith` logs the problems and the off kinds.
3. `runDaemonWith` creates a default source only for a kind that is on.
4. The scheduler gets `WithOffKinds(cfg.Collectors.OffKinds())`.
5. The watcher start skips sources of off kinds.
6. `buildCarderRunner` gives the off kinds to the carder.

### Read path

1. One function in `app` builds the off collector summary and filters the data of off sources.
2. `memortex status` and `GET /status` use it through the status report.
3. `GET /sources` applies the same rule with the switches that the API gets as a dependency.
4. The clients render the new fields. They do not read the config for this.

### Signature note

`NextBatch`, `carder.New` and `scheduler.New` get optional parameters. Existing callers and tests do
not change.

## Test strategy

- Table tests for the config: defaults, each switch, wrong types, unknown keys, template lines.
- Store tests for `SkipSourceKinds` in all three batch selections. A row check proves that status,
  attempts and order do not change.
- Wiring tests that fail when a caller ignores the switch: scheduler, watcher start, default source,
  carder, API sources and sync, doctor.
- One end-to-end test per User Story: config file, daemon, store, API or status. The tests set
  `MEMORTEX_TEST_CLAUDE_COMMAND` to a missing command or use the fake provider, and listen on
  `127.0.0.1:0`.
- A test with no `[collectors]` table that compares status and sources output with the old form.

## Risks

| Risk | Mitigation |
|---|---|
| A later collector (Cursor) ignores its switch | The kind list lives in `config`; the Cursor feature adds a test (spec Assumptions). |
| The CLI and the running daemon show different switches before a restart | Documented in research R10 and in the user guide. |
| `queue.pending` still counts waiting segments | `collectors_off[].waiting` explains the number. |

## Complexity Tracking

No violations.
