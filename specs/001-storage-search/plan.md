# Implementation Plan: Storage and Search

**Branch**: `001-storage-search` | **Date**: 2026-11-04 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/001-storage-search/spec.md`

## Summary

Build the local store and the search for `memortex`. Package `internal/store` opens the SQLite
file, makes a backup and applies versioned migrations (migration 1 = `docs/design/schema.sql`),
and gives typed data access for all tables. Package `internal/search` turns RU/EN free text into a
safe FTS5 expression, takes BM25 candidates with filters from the store and re-ranks them in Go
with importance and freshness decay (`docs/design/search.sql`). Settings are read on each use, so
changes need no restart. Details: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: `modernc.org/sqlite` (pure Go, FTS5); standard library only otherwise
(`database/sql`, `embed`, `log/slog`, `unicode`)

**Storage**: SQLite file, WAL mode, schema version 1 (`PRAGMA user_version`)

**Testing**: `go test` (table tests, fixtures in `testdata/`, benchmark for 10,000 cards)

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: internal Go library packages inside the single daemon binary

**Performance Goals**: top-8 search ≤ 100 ms p95 on 10,000 cards (NFR-01, SC-001)

**Constraints**: `CGO_ENABLED=0`; no LLM or network at search time; single writer; idle memory
budget of the daemon (NFR-03) — store uses one write connection and a small reader pool

**Scale/Scope**: 10,000+ cards; one user; up to ~5 concurrent readers

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan complies |
|---|---|---|
| I. Local-first | PASS | Data in one local SQLite file; no network |
| II. Secrets | PASS (n/a) | Store takes already redacted text (feature 003 is upstream); this feature adds no collector or export path |
| III. Cheap by design | PASS | No LLM at search time (FR-017) |
| IV. Single writer | PASS | `ReadWrite` mode only in the daemon, one connection; `ReadOnly` mode with `query_only`; forward-only migrations via `user_version`; backup before upgrade |
| V. Quality gates | PASS | Every task ends with `mise run check`; no linter exceptions planned |
| VI. Test-first | PASS | Query builder and ranking are test-first; fixtures in `testdata/`; coverage of `search` ≥ 80% |
| VII. Traceable | PASS | Spec has Traceability; tasks reference FR/US IDs |
| VIII. Simplicity | PASS | One new module (`modernc.org/sqlite`, justified in R1); own 30-line migrator instead of a library; no generic repository |
| IX. Input drift | PASS (n/a) | No external input format in this feature; query input is fully tolerant (US-2) |
| X. Windows-first | PASS | Paths with spaces and Cyrillic in tests; backup names avoid `:` |

### New third-party modules (constitution VIII)

| Module | Why | Alternatives | License | Maintenance |
|---|---|---|---|---|
| `modernc.org/sqlite` | SQLite with FTS5 and BM25 without cgo (`CGO_ENABLED=0`, NFR-04); named in the constitution Technical Constraints | `mattn/go-sqlite3` (needs cgo); `ncruces/go-sqlite3` (WASM runtime, larger, not in the constitution) | BSD-3-Clause | Active: regular releases that track upstream SQLite |

Post-design re-check (after Phase 1): PASS — no change. Package dependencies follow
`.go-arch-lint.yml` (`search` → `store`; `store` is a leaf).

## Project Structure

### Documentation (this feature)

```text
specs/001-storage-search/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── store.md
│   └── search.md
├── checklists/requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── store/
│   ├── store.go              # Open, modes, pragmas, Close, Version, errors
│   ├── migrate.go            # embedded migrations, backup, rotation
│   ├── migrations/
│   │   └── 0001_init.sql     # = docs/design/schema.sql without connection pragmas
│   ├── cards.go              # Card type + CRUD
│   ├── projects.go
│   ├── sources.go            # sources, sync_runs, source_files
│   ├── items.go              # items, segments
│   ├── graph.go              # entities, card_entities, card_links
│   ├── settings.go
│   ├── candidates.go         # SearchCandidates (BM25 + filters)
│   ├── *_test.go
│   └── testdata/             # old-version fixture DB builders, Cyrillic paths
└── search/
    ├── match.go              # BuildMatch
    ├── rank.go               # score, freshness, tie-breaks
    ├── search.go             # Searcher, Query, Result
    ├── *_test.go             # table tests, ranking, filters, settings, perf
    └── testdata/
        ├── cards.json        # ranking fixture cards
        └── queries.json      # ≥ 20 control queries with target card
```

**Structure Decision**: two packages that already have components in `.go-arch-lint.yml`
(`store`, `search`). No new component is needed. `cmd/memortex` is not changed here
(feature 002 wires it).

## Complexity Tracking

No constitution violations.
