# Implementation Plan: MCP Agent Tools

**Branch**: `018-mcp-agent-tools` | **Date**: 2026-11-11 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/018-mcp-agent-tools/spec.md`

## Summary

Add five MCP tools that agent rules files (`stargazer/memortex.md`) call in the Spec Kit flow, and
make failed calls visible.

1. **Read tools** in `internal/mcpserver` (read-only store, no LLM, no network):
   `get_project_summary`, `get_decisions`, `find_similar_features`, and `search_context` as an alias
   of `search`. New store reads (project summary, decision rows) and two new search filters
   (`Types`, `ExcludeProject`).
2. **First write path**: `record_outcome` hands the outcome to the running daemon over the local API
   (`POST /outcomes`). The daemon validates, masks with `redact`, hashes and stores the outcome as one
   `outcome` card plus one `decision` card per decision, in one transaction, with no LLM. Equal
   content is stored once (unique item key). Outcome cards get importance 4 and link to session cards
   with the auto-link rule of feature 005.
3. **Visible failures**: an SDK middleware answers unknown tool names with the tool list and reports
   every failed call to the daemon (`POST /mcp/failures`). The daemon keeps them in a new table
   (migration 0004). `memortex status`, `GET /status`, the TUI, the tray and the panel show the
   24-hour count and the last error. Without the daemon, the error goes to stderr only.

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: existing `github.com/modelcontextprotocol/go-sdk` v1.8.0 (tools,
receiving middleware), `modernc.org/sqlite` (FTS5, JSON1 `json_each`); existing packages `store`,
`search`, `redact`, `api`, `apiproto`, `apiclient`, `config`. No new Go module.

**Storage**: SQLite. Migration `0004_mcp_failures.sql` (one new table, R8). New card type `outcome`,
importance 4, atom types `reason`/`rejected`/`problem`, source kind `outcome` — values only, no
column change ([data-model.md](data-model.md)).

**Testing**: `go test`; table tests for `internal/outcome`; MCP in-memory client tests on a
two-project fixture (`internal/mcpserver/testdata`); API route tests with `apitest`; an e2e test in
`internal/app` (MCP client → API → store); a 10 000-card benchmark for the read tools.

**Target Platform**: Windows 11 (main), Linux for CI.

**Project Type**: background daemon + MCP STDIO server in one binary (`cmd/memortex`).

**Performance Goals**: on 10 000 cards, `search_context` < 100 ms and the other read tools < 200 ms
(FR-003, SC-002); an outcome is
searchable < 5 s after the call (SC-003; in practice it is in the same request).

**Constraints**: the MCP process never writes the database (constitution IV, 006 FR-003); all outcome
and failure text is masked before store and log (constitution II); 0 LLM calls for outcomes
(constitution III, SC-007); a failure report never delays the tool answer (R10).

**Scale/Scope**: ≈ 10-40 projects, ≈ 10 000 cards, a few outcomes per day, rare failures.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | Local API on 127.0.0.1 only; no network in the read tools; no telemetry — failure records stay in the local store |
| II. Secrets never cross the boundary | Pass | The daemon masks every outcome field and failure text with `redact` before hash, store and log (R4, R10, FR-042); the API answer and logs carry no outcome text; secret test set (SC-004) |
| III. Cheap by design | Pass | No LLM call at search time or for outcomes (SC-007); read tools are SQL + Go only |
| IV. Single writer | Pass | MCP process stays read-only; it hands writes to the daemon over the local API (R1); migration 0004 is forward-only with no data change |
| V. Quality gates | Pass | `mise run check` before done. One new arch component `outcome` (`mayDependOn: [store, redact]`) and `mcpserver` stays `[search, store]` (R2); no rule is disabled |
| VI. Test-first | Pass | `internal/outcome` (validation, mask, hash, build), decision filter, search filters and ranking are core logic: tests first with fixtures in `testdata/` |
| VII. Spec-driven | Pass | Spec has Traceability (intent G-1, G-3, G-4, G-5; PRD US-1, FR-50, FR-53, FR-60, FR-20). The change of 006 FR-002 ("exactly four tools") is stated in spec FR-001 and this plan; the PRD §5 table gets row 018 in this feature (docs task) |
| VIII. Simplicity | Pass | No new module; one new package with a clear second user (API handler + tests); `search_context` reuses the `search` handler |
| IX. Tolerant to input drift | Pass | The tools read atoms with unknown types and broken `atoms_json` without failure (existing `decodeAtoms`); lists accept strings or objects |
| X. Windows-first | Pass | Working folder → project uses `ProjectFromCwd` with Windows paths (R11); quickstart on Windows |

**Post-design re-check (after Phase 1)**: Pass. The design adds one migration (allowed: versioned,
forward-only), one arch component, and one API body-size exception for one route (R14), which is not
a quality-gate exception. No item for Complexity Tracking.

## Project Structure

### Documentation (this feature)

```text
specs/018-mcp-agent-tools/
├── plan.md              # This file
├── research.md          # Phase 0: R1-R14
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   ├── mcp-tools.md     # the five tools, unknown tool, failure reports
│   ├── http-api.md      # POST /outcomes, POST /mcp/failures, status field
│   └── store-api.md     # Go API between packages
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/
├── store/
│   ├── migrations/0004_mcp_failures.sql   # new table (R8)
│   ├── cards.go                           # type outcome, importance 1..4
│   ├── candidates.go                      # Types, ExcludeProject (R13)
│   ├── agentread.go                       # new: ProjectBySlugFold, ProjectSummary, DecisionRows
│   ├── outcome.go                         # new: RecordOutcome (one tx, R4, R5, R7)
│   └── mcpfailures.go                     # new: AddMCPFailure, MCPFailureSummary
├── search/
│   ├── search.go                          # Query.Types, Query.ExcludeProject
│   └── rank.go                            # importanceFactor(4) = 1.75 (R6)
├── outcome/                               # new component: Validate, Mask, Hash, Build, Recorder
│   └── testdata/                          # outcome fixtures, secret set
├── mcpserver/
│   ├── server.go                          # nine tools, WithDaemon, WithCurrentProject
│   ├── middleware.go                      # new: unknown tool + failure reports (R9, R10)
│   ├── agenttools.go                      # new: get_project_summary, get_decisions, find_similar_features
│   ├── outcome.go                         # new: record_outcome tool
│   ├── module.go                          # new: whole-word module match (R12)
│   ├── input.go, types.go, format.go      # new inputs, answers, text formats
│   └── testdata/                          # two-project fixture
├── api/
│   ├── deps.go                            # OutcomeRecorder, MCPFailureRecorder
│   ├── handlers_agent.go                  # new: POST /outcomes, POST /mcp/failures
│   └── middleware.go                      # 256 KiB body limit for /outcomes (R14)
├── apiproto/types.go                      # OutcomeRequest, OutcomeAnswer, MCPFailureReport, Status.MCPFailures
├── apiclient/client.go                    # RecordOutcome, ReportMCPFailure
├── app/
│   ├── mcp.go                             # Daemon adapter (apiclient), current project (R11)
│   ├── api.go                             # wire outcome.Recorder and failure recorder into api.Deps
│   └── status.go                          # MCP failures line and JSON
├── tui/, tray/, panel/                    # show the MCP failures line
.go-arch-lint.yml                          # component outcome; app/api deps unchanged
docs/mcp-setup.md, docs/prd.md             # tool list; PRD §5 row 018, FR-50 list
```

**Structure Decision**: Single Go module, existing layers. The new package `internal/outcome` holds
the write-side logic; `mcpserver` gets the tools and talks to the daemon only through an injected
interface, so its allowed imports do not change.

## Delivery order (input for tasks)

1. Foundation: migration 0004; store type/importance changes; search filters; `internal/outcome`
   skeleton and arch rule.
2. US1 (P1): `ProjectSummary`, `get_project_summary`, `search_context`, `find_similar_features`,
   current project at MCP start.
3. US2 (P2): `DecisionRows`, module match, `get_decisions`.
4. US3 (P3): `outcome` package, `store.RecordOutcome`, `POST /outcomes`, `apiclient`, the
   `record_outcome` tool, app wiring, e2e.
5. US4 (P4): middleware, `POST /mcp/failures`, failure table reads, status/TUI/tray/panel lines.
6. Polish: docs (`docs/mcp-setup.md`, PRD §5 and FR-50 list), benchmark, quickstart run.

## Complexity Tracking

No constitution violations. Nothing to justify.
