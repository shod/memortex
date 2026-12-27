# Implementation Plan: Due Items

**Branch**: `033-due-items` | **Date**: 2026-11-28 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/033-due-items/spec.md`

## Summary

Agents and the user get a list of due markdown notes: notes whose frontmatter date has passed, is
today or comes within N days, and tracked notes with no text change for a long time. There is a new
MCP tool `list_due`, a new CLI command `memortex due` and one `due: N overdue` line in `status`.

Approach (see [research.md](research.md)):

- No schema change. A new read method `Store.DueNotes` returns the active markdown file items with
  their masked frontmatter, scope, last text change (`items.occurred_at`) and first card id (R1, R2,
  R6). The scope filter is in SQL.
- A pure function `mcpserver.SelectDue` applies the rules (tracked, closed status, date window,
  stalled, owner), the order and the counts (R3, R4, R7, R8). It is table-tested first.
- `Server.Due` is the one shared call for the tool and the CLI, like `Recent` (R5, R13).
- A new optional config table `[due]` with field names, closed statuses, the default window and the
  stall limit; errors with the position (R9).
- `status` gets `Due.Overdue` only when a markdown source is enabled (R10).

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`)

**Primary Dependencies**: standard library; existing `github.com/modelcontextprotocol/go-sdk`,
`modernc.org/sqlite`, `go-toml/v2`. No new module.

**Storage**: SQLite, read only. No migration; the schema version does not change.

**Testing**: `go test`, table tests. Test-first (constitution VI) for `SelectDue` (date parse, window,
marks, stalled, closed, owner, order, limit, counts, bad dates, time zones) and for the `[due]` config
parse. A store test for `DueNotes` (stale, disabled source, non-markdown items, scope filter, first
card). An MCP tool test with a fixed clock, a CLI test, a status text and JSON test, and a scope
control-set test (SC-002). A speed test with 10,000 notes (SC-003).

**Target Platform**: Windows 11 (main), macOS arm64, Linux; `CGO_ENABLED=0`.

**Project Type**: Background daemon with CLI (`memortex`).

**Performance Goals**: the due list for 10,000 markdown notes in 1 s or less (SC-003); the `status`
call stays within its current time on the same data plus the same bound.

**Constraints**: no LLM call (constitution III, SC-007); no file read; only masked stored text
(constitution II); readers never write (IV); no output change without a markdown source (intent SC-9).

**Scale/Scope**: about 6 changed packages (`store`, `mcpserver`, `config`, `apiproto`, `app`, docs),
3 new source files (`store/due.go`, `mcpserver/due.go`, `config/due.go`), 1 new CLI file
(`app/due_cli.go`), no new component.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result |
| --- | --- |
| I. Local-first | Pass. Reads the local database only; no network call. |
| II. Secrets never cross the boundary | Pass. Every value comes from rows that feature 031 masked; the feature reads no file and writes no text. The owner filter input is only compared, never stored or logged (R12). |
| III. Cheap by design | Pass. No LLM call; one SQL query per request. |
| IV. Single writer | Pass. The tool, the CLI and `status` only read; no migration. |
| V. Quality gates | Pass. No new architecture component: the code sits in `store`, `mcpserver`, `config` and `app` (R5). |
| VI. Test-first | Pass. `SelectDue` and the config parse are written test-first with table tests. |
| VII. Spec-driven | Pass. Traceability in spec.md; PRD §5 row 033 exists. |
| VIII. Simplicity, few dependencies | Pass. No new module; no new package (R5). |
| IX. Tolerant to input drift | Pass. A bad date, a list or a map value, or broken meta JSON is counted or skipped; the list never fails because of one note. |
| X. Windows-first | Pass. Local time zone for "today"; paths are the stored slash paths; tests with fixed zones run on Windows and Linux. |

**Post-design re-check (after Phase 1)**: pass. The design adds no principle violation and needs no
human approval for a new component or module.

## Project Structure

### Documentation (this feature)

```text
specs/033-due-items/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── mcp-list-due.md     # tool input, output, text, errors
│   ├── cli-due.md          # memortex due flags, exit codes; status line and /status field
│   └── config-due.md       # [due] keys, defaults, validation
├── checklists/requirements.md
└── tasks.md                # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── store/
│   ├── due.go                  # NEW: DueNote, Store.DueNotes(ctx, scope)
│   └── due_test.go             # NEW
├── mcpserver/
│   ├── due.go                  # NEW: DueSettings, DueQuery, DueItem, DueAnswer, SelectDue,
│   │                           #      parseDueDate, Server.Due, formatDueText, WithDueSettings
│   ├── due_test.go             # NEW: table tests of SelectDue and the text
│   ├── tools.go, server.go     # CHANGED: list_due input and tool registration
│   └── server_test.go etc.     # CHANGED: the tool name list has list_due
├── config/
│   ├── due.go                  # NEW: [due] raw table, defaults, validation with positions
│   ├── due_test.go             # NEW
│   ├── config.go               # CHANGED: Config.Due, raw table hook
│   └── template.toml           # CHANGED: commented [due] table
├── apiproto/types.go           # CHANGED: Status.Due *DueStatus
└── app/
    ├── due_cli.go              # NEW: memortex due (flags, openMemoryServer, printMemoryAnswer)
    ├── due_cli_test.go         # NEW
    ├── cli.go                  # CHANGED: register the due command
    ├── mcp.go                  # CHANGED: newMCPServer passes WithDueSettings
    ├── status.go, api.go       # CHANGED: Due.Overdue and the "due:" text line
    └── *_test.go               # CHANGED/NEW: status, scope control set, speed

docs/due-items.md               # NEW: user guide
docs/features.md                # CHANGED: link
docs/markdown-source.md         # CHANGED: link from the frontmatter section
docs/prd.md                     # CHANGED: FR-10 (due, status line), FR-50 (twelve tools), changelog
```

**Structure Decision**: The rules are one pure function in `mcpserver`, next to the other shared
memory reads (`Recent`, `Decisions`), so the tool, the CLI and `status` cannot drift apart (FR-024).
The store only returns rows; the config package only validates settings.

## Complexity Tracking

No violation. Nothing needs a human approval.
