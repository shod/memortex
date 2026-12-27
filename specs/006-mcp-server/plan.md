# Implementation Plan: MCP Server

**Branch**: `006-mcp-server` | **Date**: 2026-11-06 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/006-mcp-server/spec.md`

## Summary

Replace the `mcp` stub with a real MCP server. The new package `internal/mcpserver` registers four
typed tools (`search`, `get_card`, `recent`, `about_me`) on the official MCP Go SDK
(`github.com/modelcontextprotocol/go-sdk` v1.8.0) and serves them over STDIO. The server opens the
store `ReadOnly` on the first tool call (and again after a failed open), so it starts even when the
database is missing. `search` reuses `internal/search`; the other tools use new read-only store
queries (short cards, full card with source reference, recent cards, active projects). Every answer
has a compact text block and a structured JSON block with the same data.

The new package `internal/collector/profile` turns `profile.md` into pinned `person` cards without
an LLM. The `run` daemon syncs it as one more scheduler source (kind `manual`, name `profile`). It
splits the file by `##` headings, redacts each section, and writes the cards in one transaction,
keyed by section position, so unchanged sections keep their ids. A file hash in the source cursor
skips unchanged files. A missing or invalid file raises a source warning that `status` already
shows. No schema migration is needed. Details: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library (`crypto/sha256`, `unicode/utf8`, `bufio`, `os/signal`);
`github.com/modelcontextprotocol/go-sdk` v1.8.0 (new, pinned by the constitution, research R1);
internal `store`, `search`, `redact`, `config`, `app/scheduler`

**Storage**: SQLite through `internal/store`, schema version 3 unchanged. New read queries for the
MCP server; one new write method for profile cards (daemon only). Profile source and item rows use
existing tables ([data-model.md](data-model.md))

**Testing**: `go test`; MCP tools tested end to end through `mcp.NewInMemoryTransports` with a real
SDK client (no subprocess); one subprocess test for STDIO and exit on stdin close; table tests for
input validation and the text formatter; golden files for the text answers; test-first for the
profile parser (fixtures in `internal/collector/profile/testdata/`); store tests for the new
queries and for id stability of profile cards; a concurrency test with the daemon writer and the
MCP reader (SC-005); a token-size test on the 8-card answer (SC-004)

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: packages inside the single Go binary `memortex` plus wiring in `internal/app`

**Performance Goals**: `search` ≤ 100 ms at 10 000 cards, p95 (SC-001, same as NFR-01);
server ready for the first call ≤ 1 s (SC-003); `about_me` and `recent` ≤ 50 ms at 10 000 cards
(indexes `idx_cards_ns`, `idx_cards_project`)

**Constraints**: `CGO_ENABLED=0` (NFR-04); stdout carries only protocol messages; logs to stderr only;
read-only store, no migrations in `mcp` (NFR-05); profile text redacted before the database (FR-063);
answer text for 8 short cards ≤ 2 000 tokens (FR-052)

**Scale/Scope**: 10 000+ cards; profile file ≤ 64 KB (≈ 5–30 sections); 1–3 MCP servers at the same
time (one per agent)

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan meets it |
|---|---|---|
| I. Local-first | PASS | STDIO only; no network listener (HTTP is FR-54, feature 013); no network call in any tool |
| II. Secrets never cross | PASS | Profile text goes through `internal/redact` before the store (R6); tool answers use only stored, already redacted card text; error texts never echo collected text; SC-006 test |
| III. Cheap by design | PASS | No LLM in any tool and none for profile cards (R5); unchanged profile file is skipped by hash (R7) |
| IV. Single writer | PASS | `mcp` opens the store `ReadOnly` and never migrates (R3); only the `run` daemon writes profile cards |
| V. Quality gates | PASS | `mise run check` per task. No arch rule change: `mcpserver → search, store` and `collector → store, redact` already exist in `.go-arch-lint.yml` |
| VI. Test-first core logic | PASS | Profile parser and tool input validation are written as failing tests first; `collector` coverage stays ≥ 80 % (NFR-08) |
| VII. Spec-driven | PASS | Spec Traceability filled; the CLI contract of feature 002 for `mcp` is replaced by [contracts/cli-mcp.md](contracts/cli-mcp.md) |
| VIII. Simplicity, few deps | PASS (justified) | One new module, the MCP Go SDK, named in the constitution's Technical Constraints (R1: why, alternative hand-written JSON-RPC, MIT, maintained by the MCP project with Google). No new table, no migration |
| IX. Tolerant to drift | PASS | A bad profile file keeps the old cards and raises a warning (R8); bad tool input is a tool error, never a crash (R4) |
| X. Windows-first | PASS | Default profile path under `%APPDATA%\memortex\`; CRLF and BOM in `profile.md` handled (R5); STDIO tested on Windows and Linux |

**Post-design re-check (after Phase 1)**: PASS. The design adds one module and no schema change.
The main risk is that the SDK changes its API between minor versions; it is isolated in
`internal/mcpserver` and pinned in `go.mod`.

## Project Structure

### Documentation (this feature)

```text
specs/006-mcp-server/
├── plan.md              # This file
├── research.md          # Phase 0: decisions R1–R12
├── data-model.md        # Phase 1: answer shapes, profile rows, settings, warnings
├── quickstart.md        # Phase 1: validation guide
├── contracts/
│   ├── mcp-tools.md     # tool names, inputs, outputs, errors, text form
│   ├── cli-mcp.md       # the `memortex mcp` command (replaces the stub contract of 002)
│   ├── profile-file.md  # profile.md format and mapping to cards
│   └── store-api.md     # new store methods
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 output (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/
├── mcpserver/                 # NEW component (already declared in .go-arch-lint.yml)
│   ├── server.go              # New(opener, opts) *Server; Run(ctx, transport); tool registration
│   ├── tools.go               # handlers: search, get_card, recent, about_me
│   ├── input.go               # argument validation and limits
│   ├── format.go              # compact text form of answers
│   ├── types.go               # structured answer types (ShortCard, FullCard, ...)
│   ├── *_test.go              # in-memory client tests, golden text answers
│   └── testdata/              # golden text answers
├── collector/profile/         # NEW: profile.md → pinned person cards
│   ├── parse.go               # split by "##", BOM/CRLF, limits
│   ├── collector.go           # Sync(ctx): hash check, redact, store write, warnings
│   ├── *_test.go
│   └── testdata/              # profile fixtures (sections, preamble, CRLF, BOM, secrets, bad UTF-8)
├── store/
│   ├── mcpread.go             # NEW: ShortCards by id, CardDetail, RecentCards, ActiveProjects
│   ├── profile.go             # NEW: ReplaceProfileCards (one transaction, keyed by seq)
│   └── *_test.go
├── app/
│   ├── mcp.go                 # CHANGED: real server, lazy ReadOnly store, signals, exit codes
│   ├── profile.go             # NEW: ensure profile source, scheduler job
│   └── run.go / collectors.go # CHANGED: register the profile job
└── config/paths.go            # CHANGED: DefaultProfilePath(configPath)
docs/
├── design/architecture.md     # CHANGED: state, MCP setup
└── mcp-setup.md               # NEW: connect Claude Code and Claude Desktop
```

**Structure Decision**: Two new packages in components that already exist in the architecture
rules: `internal/mcpserver` (component `mcpserver`) and `internal/collector/profile` (component
`collector`). `internal/app` wires both. No new component and no rule change in
`.go-arch-lint.yml`.

## Complexity Tracking

No violations. The one new module (MCP Go SDK) is required by the constitution and is justified in
research R1.
