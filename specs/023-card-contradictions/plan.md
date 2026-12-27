# Implementation Plan: Card Contradiction Detection

**Branch**: `023-card-contradictions` | **Date**: 2026-11-15 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/023-card-contradictions/spec.md`

## Summary

A background job in the daemon checks each card against older decision cards of the same project.

1. **Detection** (US1): a new package `internal/contradict` picks up to 3 candidate decisions per
   card with FTS5 (`search.BuildMatch` + `store.SearchCandidates`), sends each pair to the carder's
   cheap LLM provider with a small prompt, and gets `supersedes`, `conflicts` or `none`. A
   `contradictRunner` in `internal/app` runs it after `card.created` and every 15 minutes, newest
   cards first, also for old cards. Results go to `card_links` (`supersedes`, new `conflicts`) and to
   new tables for scans, checked pairs and call cost (migration 0006). The cost counts in the daily
   budget, with its own cap `contradict.daily_usd`.
2. **Marks on reads** (US2): `store.LinkMarks` adds `superseded_by` and `conflicts_with` to
   `get_decisions`, `search`, `recent`, `get_card`, the matching CLI commands and the API answers,
   plus one text line per mark. Cards without marks answer as before.
3. **Reject** (US3): `memortex reject-link <id> <id>` → `POST /links/reject` → the daemon removes
   the automatic links and stores the verdict `rejected`.
4. **Panel and TUI** (US4): show the marks from `apiproto.FullCard` with a way to open the other
   card.

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: existing `modernc.org/sqlite`, `github.com/modelcontextprotocol/go-sdk`,
Bubble Tea (TUI), `html/template` + htmx (panel). Existing packages `store`, `search`, `redact`,
`queue`, `carder` (provider interface), `mcpserver`, `api`, `apiproto`, `apiclient`, `panel`, `tui`,
`app`. New package `internal/contradict`. No new Go module.

**Storage**: SQLite, migration `0006_contradictions.sql` (schema 5 → 6): tables
`contradiction_scans`, `contradiction_pairs`, `contradiction_calls`, two settings
([data-model.md](data-model.md)).

**Testing**: `go test`. Test-first for the core logic (constitution VI): candidate choice, answer
validation, verdict to links, budget cap, retry; fixtures in `internal/contradict/testdata/`. A fake
provider in unit tests. Store tests for the migration, `LinkMarks`, `RecordScan`,
`RejectContradiction`. Runner tests with a fake clock. API, MCP, CLI, panel and TUI tests for the
marks. An `llmeval` build-tag test for SC-001 (manual).

**Target Platform**: Windows 11 (main), macOS arm64, Linux for CI.

**Project Type**: background daemon + MCP STDIO server + CLI in one binary; panel and TUI clients.

**Performance Goals**: marks add ≤ 10% to card and decision reads on 10 000 cards (SC-005): one
indexed query per answer. A contradicting card is marked ≤ 60 min after it appears (SC-002).

**Constraints**: no LLM at search time (constitution III); every LLM input masked (II); only the
daemon writes (IV); detection cost ≤ 20% of card cost and inside the budget (SC-003).

**Scale/Scope**: ≈ 10 000 cards, ≈ 1 000 decisions; backfill of ≈ 10 000 cards × ≤ 3 pairs, spread
over days by the cap; ≈ 30–100 new cards a day.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | Only the configured LLM provider is called; no new network target |
| II. Secrets never cross the boundary | Pass | Card text and the LLM reason are masked with `redact` before the call and before the store (R6); secret fixture test (SC-006) |
| III. Cheap by design | Pass | No LLM at search or read time; FTS5 picks candidates; a pair with unchanged text is never sent twice (R4, R5); every call metered and capped by budget (R7) |
| IV. Single writer | Pass | The runner runs in the daemon; `reject-link` goes through the daemon API (R10); migration 0006 forward-only |
| V. Quality gates | Pass | `mise run check`; new arch component `contradict` → `store`, `search`, `redact`, `carder`, `queue` added to `.go-arch-lint.yml` first (R1) |
| VI. Test-first | Pass | Candidate, validation, verdict, budget and retry logic test-first with fixtures |
| VII. Spec-driven | Pass | Traceability filled; PRD FR-10, FR-45, FR-60 and §5 updated in the polish phase |
| VIII. Simplicity | Pass | No new module; reuses the carder provider, `BuildMatch`, `SearchCandidates`, the runner pattern and the `note` API pattern |
| IX. Tolerant to input drift | Pass | Invalid LLM answers repeat once, then retry with backoff; never crash the daemon (R8) |
| X. Windows-first | Pass | No OS-specific code |

Re-check after Phase 1 design: Pass, no change.

## Project Structure

### Documentation (this feature)

```text
specs/023-card-contradictions/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── cli.md
│   ├── http-api.md
│   ├── llm-io.md
│   └── mcp-tools.md
└── tasks.md
```

### Source Code (repository root)

```text
internal/store/
├── migrations/0006_contradictions.sql   # new tables and settings
├── contradiction.go                     # ScanQueue, RecordScan, RecordScanFailure, RejectContradiction
├── linkmarks.go                         # Marks, LinkMarks
├── graph.go                             # + "conflicts" relation
└── carder.go                            # BudgetUsage adds detection cost
internal/contradict/                     # new component
├── detector.go                          # Detector: scan one card (candidates → LLM → verdicts)
├── candidates.go                        # candidate pairs with BuildMatch + SearchCandidates
├── prompt.go, prompt/system_v1.txt      # input build, masking
├── validate.go, schema/verdict.schema.json
├── budget.go                            # own cap + total budget
└── testdata/                            # fixtures, eval_pairs.json
internal/app/
├── contradict.go                        # contradictRunner (wake, timer, debounce)
├── carder.go, outcomeapi.go, run.go     # wake on card.created, runner registration
└── reject_cli.go                        # reject-link command
internal/mcpserver/                      # marks in types.go, format.go, memory.go, tools.go
internal/api/, internal/apiproto/, internal/apiclient/   # marks in answers, POST /links/reject
internal/panel/web/templates/card.html, internal/panel/page_card.go
internal/tui/card.go
.go-arch-lint.yml                        # component contradict
docs/prd.md, docs/mcp-setup.md           # FR-10, FR-45, FR-60, §5; tool docs
```

**Structure Decision**: one new component `internal/contradict` for the detection logic; the runner,
CLI and wiring stay in `internal/app`; reads change in the existing read packages.

## Complexity Tracking

No violations.
