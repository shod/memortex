# Implementation Plan: Card Quality and Card Feedback

**Branch**: `028-card-quality-feedback` | **Date**: 2026-11-17 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/028-card-quality-feedback/spec.md`

## Summary

The brain measures its own cards and collects marks from agents and the user.

1. **Quality build** (US1): a new package `internal/quality` classifies cards with deterministic code:
   thin cards (short summary and no atoms, or a summary that repeats the title) and near-duplicate
   groups (word-set Jaccard inside one project and namespace, no LLM, no embeddings). A
   `qualityRunner` in `internal/app` runs it at start, every hour and on request
   (`POST /quality/rebuild`). It writes one row per card to `card_quality` and one row to
   `quality_state` (migration 0007). The report (`store.QualityReport`) is computed on read from these
   tables plus usage and marks, so project and namespace filters are plain SQL.
2. **Marks** (US2): a new MCP tool `rate_card(id, verdict, reason?)` and a CLI command
   `memortex rate` post to `POST /feedback`. The daemon validates, masks the reason with
   `internal/redact`, drops a repeat within 10 minutes, and writes `card_feedback` plus the counters in
   `card_feedback_counts` in one transaction. Only the latest 20 marks per card keep their rows.
3. **Rank** (US3): `store.SearchCandidates` joins `card_feedback_counts`; `search.Score` multiplies by
   a feedback factor (net wrong ×0.3, net useful ×1.2, settings). `ShortCard`, `FullCard` and the API
   answers get a `feedback` object (counts and `marked_wrong`) when a card has marks.
4. **Usage** (US4): the MCP server sends the ids of returned and opened cards to `POST /usage` in the
   background (2 s timeout, the same pattern as `POST /mcp/failures`). The daemon adds them to
   `card_usage` (counts and the last time; no query text).
5. **Clients** (US1, US5): `memortex status` and `GET /status` get a quality summary line; a new
   `GET /quality` endpoint; a panel page `/quality` with live update; feedback buttons on the panel
   card page; a quality row on the TUI status screen.

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: existing `modernc.org/sqlite`, `github.com/modelcontextprotocol/go-sdk`,
Bubble Tea (TUI), `html/template` + htmx (panel). Existing packages `store`, `search`, `redact`,
`mcpserver`, `api`, `apiproto`, `apiclient`, `panel`, `tui`, `app`. New package `internal/quality`.
No new Go module.

**Storage**: SQLite, migration `0007_card_quality.sql` (schema 6 → 7): tables `card_feedback`,
`card_feedback_counts`, `card_usage`, `card_quality`, `quality_state`. Marks and usage are keyed on
the card `uid` so they survive a batch re-process; `card_quality` uses `ON DELETE CASCADE` on
`cards(id)`; the quality build removes orphan rows. Seven new settings ([data-model.md](data-model.md)).
`docs/design/schema.sql` is brought up to schema 7 (it still shows schema 5 and misses the 0006
tables).

**Testing**: `go test`. Test-first for the core logic (constitution VI): thin rule, tokenizer,
duplicate grouping, feedback validation and masking, feedback factor in the rank. Fixtures in
`internal/quality/testdata/` (a labeled set for SC-001). Store tests for the migration, cascade,
dedup window, mark pruning, usage upsert and report queries. Runner tests with a fake clock. API,
MCP, CLI, panel (golden) and TUI (golden) tests. A search benchmark for SC-005.

**Target Platform**: Windows 11 (main), macOS arm64, Linux for CI.

**Project Type**: background daemon + MCP STDIO server + CLI in one binary; panel and TUI clients.

**Performance Goals**: search top 8 ≤ 100 ms on 10 000 cards with 5 000 marks (SC-005, NFR-01): one
indexed join. Quality build on 10 000 cards ≤ 5 s and ≤ 50 MB extra memory during the build
(SC-006). `GET /quality` ≤ 200 ms on 10 000 cards.

**Constraints**: no LLM in search, build or report (constitution III); reasons masked before store,
log and answer (II); only the daemon writes (IV); usage holds no query text (FR-005).

**Scale/Scope**: ≈ 10 000 cards, ≈ 100 projects (largest ≈ 3 000 cards); ≈ 50–500 usage posts a day;
marks in the hundreds.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | No new network target; usage and marks stay local and are not exported (FR-030) |
| II. Secrets never cross the boundary | Pass | The reason goes through `redact` in the daemon before store and log (R4); the API answer and the panel show only the masked text; secret fixture test (SC-004) |
| III. Cheap by design | Pass | No LLM anywhere in the feature; duplicates by word sets (R2); rank change is one join (R5) |
| IV. Single writer | Pass | MCP, CLI and panel write through `POST /feedback` and `POST /usage`; the runner runs in the daemon; migration 0007 forward-only (R3, R6) |
| V. Quality gates | Pass | `mise run check`; new arch component `quality` → `store`, `redact` added to `.go-arch-lint.yml` first (R1) |
| VI. Test-first | Pass | Thin rule, grouping, validation, rank factor test-first with fixtures |
| VII. Spec-driven | Pass | Traceability filled; PRD FR-03, FR-10, FR-50, FR-60, FR-73, §5 updated in the polish phase |
| VIII. Simplicity | Pass | No new module; reuses the `record_note` write path, the `mcp_failures` background post, the runner pattern and `LinkMarks`-style read marks |
| IX. Tolerant to input drift | Pass | A bad usage or feedback post gives a 4xx and never stops the daemon; the build skips unreadable rows and counts them |
| X. Windows-first | Pass | No OS-specific code |

Re-check after Phase 1 design: Pass, no change.

## Project Structure

### Documentation (this feature)

```text
specs/028-card-quality-feedback/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── http-api.md
│   ├── mcp-tools.md
│   ├── cli.md
│   └── ui.md
└── tasks.md
```

### Source Code (repository root)

```text
internal/store/
├── migrations/0007_card_quality.sql   # new tables and settings
├── feedback.go                        # AddFeedback (dedup, prune, counters), FeedbackMarks
├── usage.go                           # AddUsage
├── quality.go                         # QualityInput (cards for the build), SaveQuality, QualityReport, QualitySummary
└── candidates.go                      # + Useful, Wrong from card_feedback_counts
internal/quality/                      # new component
├── thin.go                            # thin rule
├── tokens.go                          # word sets for duplicates
├── dups.go                            # candidate pairs by inverted index, Jaccard, union-find groups
├── build.go                           # Build: input cards → per-card results + stats
├── feedback.go                        # Validate, Mask (redact) for marks
└── testdata/                          # labeled fixture set
internal/search/rank.go, search.go     # feedback factor, settings, Result.Useful/Wrong
internal/app/
├── quality.go                         # qualityRunner (start, hourly, rebuild)
├── feedbackapi.go                     # feedback and usage recorders for the API
├── rate_cli.go                        # rate command
├── mcpdaemon.go                       # RateCard, ReportUsage
├── status.go                          # Quality line
└── run.go, api.go, cli.go             # wiring
internal/mcpserver/                    # rate_card tool, usage middleware, feedback in types/format
internal/api/, internal/apiproto/, internal/apiclient/   # /feedback, /usage, /quality, /quality/rebuild, status field, events
internal/panel/                        # page_quality.go, quality.html, card page form, nav, hub events
internal/tui/status.go                 # quality row
.go-arch-lint.yml                      # component quality
docs/design/schema.sql, docs/design/architecture.md, docs/prd.md, docs/mcp-setup.md
```

**Structure Decision**: one new component `internal/quality` for pure logic (classification,
grouping, mark validation); the runner, CLI and wiring stay in `internal/app`; storage in
`internal/store`; reads change in the existing read packages.

## Complexity Tracking

No violations.
