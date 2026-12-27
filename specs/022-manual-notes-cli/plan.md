# Implementation Plan: Manual Notes and Memory CLI

**Branch**: `022-manual-notes-cli` | **Date**: 2026-11-14 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/022-manual-notes-cli/spec.md`

## Summary

Two parts, one shared design: the write path and the read code of feature 018 get a second user.

1. **Manual record** (#20): a new MCP tool `record_note` and a CLI command `note` hand a short record
   to the running daemon over the local API (`POST /notes`), the same channel as `record_outcome`.
   The daemon validates, masks with `redact`, hashes and stores one card (`note` or `decision`),
   source kind `manual`, importance 4, no LLM. Equal content is stored once (unique item key).
2. **Memory CLI** (#24): `decisions`, `recent` and `card <id>` call the same exported query methods of
   `mcpserver.Server` as the MCP tools. The methods return the answer struct (JSON for `--json`) and
   the text block (plain output), so CLI and MCP give the same cards, order and fields. Reads open the
   store read-only and do not need the daemon.
3. **Docs**: a `SessionStart` hook page, `record_note` in the MCP setup page, PRD FR-10/FR-50 and §5.

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: existing `github.com/modelcontextprotocol/go-sdk`, `modernc.org/sqlite`;
existing packages `store`, `outcome`, `redact`, `mcpserver`, `api`, `apiproto`, `apiclient`, `app`.
No new Go module.

**Storage**: SQLite. No migration: source kind `manual`, item kind `note` and card types `note` and
`decision` already exist in the schema ([data-model.md](data-model.md)).

**Testing**: `go test`; table tests for note validation, masking, hashing and build in
`internal/outcome` (test-first, fixtures in `testdata/`); store tests for `RecordNote`; API route tests
with `apitest`; MCP in-memory client tests for `record_note`; CLI tests in `internal/app` that compare
the CLI answer with the MCP answer on one fixture (SC-002); an e2e test CLI `note` → API → store.

**Target Platform**: Windows 11 (main), macOS arm64, Linux for CI.

**Project Type**: background daemon + MCP STDIO server + CLI in one binary (`cmd/memortex`).

**Performance Goals**: read commands < 1 s from start to exit on 10 000 cards (SC-003); a recorded
card is searchable < 2 s after the command ends (SC-001; in practice in the same request).

**Constraints**: MCP and CLI never write the database (constitution IV); all record text is masked
before hash, store, log and answer (constitution II); 0 LLM calls (constitution III, SC-005).

**Scale/Scope**: a few manual records per day; ≈ 10 000 cards; 3 read commands, 1 write command,
1 MCP tool, 1 API route.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | Local API on 127.0.0.1 only; reads are local store reads; no new network call |
| II. Secrets never cross the boundary | Pass | The daemon masks text, reason and tags with `redact` before hash, store, log and answer (R4); secret fixture set (SC-004); the CLI masks the working folder before it computes the project (existing `currentProjectSlug`) |
| III. Cheap by design | Pass | No LLM call for records or reads (SC-005) |
| IV. Single writer | Pass | `note` and `record_note` hand the record to the daemon (`POST /notes`, R3); read commands open the store `ReadOnly`; no migration |
| V. Quality gates | Pass | `mise run check` before done. No new arch component; `outcome` stays `[store, redact]`, `mcpserver` stays `[search, store]`, `app` already may import all (R2, R6) |
| VI. Test-first | Pass | Note validation, masking, hashing and build are core logic: tests first with fixtures |
| VII. Spec-driven | Pass | Spec has Traceability (G-1, G-3, G-5; US-1, US-5; FR-10, FR-20, FR-50…). PRD FR-10 and FR-50 lists and §5 row 022 change in this feature (docs task) |
| VIII. Simplicity | Pass | No new module, no new package; the note code reuses the `outcome` helpers; the CLI reuses the MCP query code instead of a second copy (R6) |
| IX. Tolerant to input drift | Pass | Reads reuse the tolerant atom decoding of 018; tags accept any short word |
| X. Windows-first | Pass | Project from the working folder uses `ProjectFromCwd` with Windows paths; hook example for Windows and macOS (R10) |

**Post-design re-check (after Phase 1)**: Pass. No migration, no new component, no new dependency,
no rule exception. No item for Complexity Tracking.

## Project Structure

### Documentation (this feature)

```text
specs/022-manual-notes-cli/
├── plan.md              # This file
├── research.md          # Phase 0: R1-R12
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   ├── mcp-tools.md     # record_note
│   ├── http-api.md      # POST /notes
│   └── cli.md           # note, decisions, recent, card; search help
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/
├── outcome/
│   ├── note.go                 # new: NoteInput, ValidateNote, MaskNote, NoteHash, BuildNote
│   ├── noterecorder.go         # new: NoteRecorder (validate → mask → hash → build → store)
│   └── testdata/               # note fixtures, secret set
├── store/
│   └── note.go                 # new: NoteRecord, NoteIDs, RecordNote (one tx; source kind manual)
├── apiproto/types.go           # NoteRequest, NoteAnswer
├── api/
│   ├── deps.go                 # NoteRecorder interface
│   └── handlers_agent.go       # POST /notes
├── apiclient/client.go         # RecordNote
├── mcpserver/
│   ├── daemon.go               # Daemon.RecordNote, NoteInput, NoteResult
│   ├── note.go                 # new: record_note tool
│   ├── memory.go               # new: exported Decisions, Recent, Card query methods (R6)
│   ├── tools.go, agenttools.go # tool bodies call the exported methods
│   └── server.go               # register record_note (ten tools)
└── app/
    ├── cli.go                  # commands note, decisions, recent, card; search summary
    ├── memory_cli.go           # new: read commands (R6, R7)
    ├── note_cli.go             # new: note command (R3, R9)
    ├── outcomeapi.go           # noteRecorder adapter + card.created event
    ├── mcpdaemon.go            # RecordNote over apiclient
    └── api.go                  # wire NoteRecorder into api.Deps
docs/
├── session-start-hook.md       # new: example SessionStart hook (FR-030)
├── mcp-setup.md                # record_note; when to use it vs record_outcome (FR-031)
└── prd.md                      # FR-10, FR-50 lists; §5 row 022
```

**Structure Decision**: Single Go module, existing layers. The write logic sits in `internal/outcome`
next to the outcome code it shares; the read logic stays in `internal/mcpserver` and gets an exported
surface that `internal/app` calls. No arch rule changes.

## Delivery order (input for tasks)

1. Foundation: `store.RecordNote`; `outcome` note validation, mask, hash, build; `apiproto` types.
2. US1 (P1): `POST /notes`, `apiclient.RecordNote`, daemon wiring and event, `record_note` tool, CLI
   `note`, e2e.
3. US2 (P2): exported query methods in `mcpserver`; tool bodies use them; CLI `decisions`, `recent`,
   `card`; equality test CLI vs MCP; `search` help text.
4. US3 (P3): `docs/session-start-hook.md`.
5. Polish: `docs/mcp-setup.md`, PRD FR-10/FR-50 and §5 row 022, benchmark of read commands, quickstart
   run.

## Complexity Tracking

No constitution violations. Nothing to justify.
