# Implementation Plan: Sync export project filter

**Branch**: `025-sync-export-filter` | **Date**: 2026-11-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/025-sync-export-filter/spec.md`

## Summary

A new config key `sync.export_projects` limits which own cards the exchange export writes to the own
instance folder. The design keeps the export stateless:

1. `brainsync.Export` gets the **full** own snapshot and an `ExportFilter`.
2. The tombstone step keeps using the full snapshot. A card that the filter drops is still live, so
   it never gets a tombstone (FR-005, FR-007).
3. The note step gets a **filtered** snapshot (cards of the listed projects, their project notes,
   their entities, links without dropped own targets). The existing manifest logic of
   `obsidian.Export` then removes every note that is not planned any more (FR-004) and writes it
   again when the filter allows it again (FR-006).
4. `ExportReport` gets two counts: `FilteredOut` (card notes removed because of the filter) and
   `Tombstones` (card notes removed because the card is gone). The app uses them instead of
   `len(RemovedCardKeys)`.
5. `GET /status`, `memortex status`, the TUI and the panel show the filter. `POST /exchange` and
   `memortex exchange` report `filtered` (FR-011, FR-013).

No schema change, no new package, no new dependency.

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`), `CGO_ENABLED=0`

**Primary Dependencies**: existing only — `github.com/pelletier/go-toml/v2` (config), standard
library. No new module.

**Storage**: SQLite — no change. The sync folder (files) — fewer card, project and entity notes when
the filter is set. The obsidian manifest of the instance folder tracks the written notes, as before.

**Testing**: `go test` (`mise run test`), table tests, temp folders. Test-first for the filter logic
in `internal/brainsync` (constitution VI). Fixtures are built in code, as in `export_test.go`.

**Target Platform**: Windows 11 first, Linux for CI.

**Project Type**: single Go binary `memortex` (daemon + CLI + local API + TUI + panel).

**Performance Goals**: the filter adds one pass over the snapshot (O(cards + links)). An exchange
with 10k own cards stays within the current run time ±5%.

**Constraints**: a filtered card is never written, not even for one run; a removal because of the
filter never writes a tombstone; the import path does not change.

**Scale/Scope**: about 10 changed Go files, 1 config key, 3 status views, 2 docs.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|-----------|-------|--------|
| I. Local-First | The feature sends **less** data to the shared folder. No new network call. Deleting a note from the folder never deletes a local card (FR-005). | PASS |
| II. Secrets | The filter runs before `obsidian.Export`, which redacts every text field as before (spec FR-014, test T009(e)). No new export path. The status shows only project slugs from the user's own config. | PASS |
| III. Cheap | No LLM call. | PASS |
| IV. Single Writer | Only the daemon (or the `exchange` command under the daemon lock) writes the folder. No schema change, no migration. | PASS |
| V. Quality Gates | `mise run check` per task. No linter exception. | PASS |
| VI. Test-First | `ExportFilter` and the filtered export get failing tests first (`internal/brainsync/export_filter_test.go`, `export_test.go`). | PASS |
| VII. Traceable | `spec.md` has `## Traceability` (G-1, G-5, SC-4, OOS-3; PRD FR-84, FR-80, FR-20, §6; FR-05 as related only). | PASS |
| VIII. Simplicity | No new package, no new type outside `brainsync`/`config`/`apiproto`. No manifest of filtered notes (research R2). | PASS |
| IX. Input Drift | Not a reader. A removal failure of a note stays a per-note failure, as before. | PASS |
| X. Windows-First | Removal uses the existing `removeManifestFile` (cloud placeholders, case-only renames). | PASS |

**Post-design re-check**: PASS. The design adds fields to existing types and one small type
(`ExportFilter`). No violation, so Complexity Tracking stays empty.

## Project Structure

### Documentation (this feature)

```text
specs/025-sync-export-filter/
├── plan.md              # This file
├── research.md          # Phase 0: decisions R1–R8
├── data-model.md        # Phase 1: ExportFilter, ExportReport, config and API fields
├── quickstart.md        # Phase 1: manual validation
├── contracts/
│   ├── sync-export-config.md   # the config key and its rules
│   └── exchange-output.md      # status, POST /exchange and CLI output changes
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/config/
├── config.go                 # CHANGED: rawSync.ExportProjects, File/Config.SyncExportProjects
├── config_test.go            # CHANGED: load, absent, type error with position
├── template.toml             # CHANGED (from feature 024): commented export_projects line
└── testdata/sync-valid.toml  # CHANGED: export_projects example

internal/brainsync/
├── export_filter.go          # NEW: ExportFilter, allows(), apply(snapshot)
├── export_filter_test.go     # NEW: table tests (empty list, no project, entities, links)
├── export.go                 # CHANGED: Export(..., ExportFilter); FilteredOut, Tombstones
├── export_test.go            # CHANGED: filter cases, removal without tombstone, re-add
├── exchange.go               # CHANGED: Deps.ExportFilter passed to Export
└── twoinstances_test.go      # CHANGED: the peer imports only the filtered projects

internal/apiproto/types.go    # CHANGED: ExchangeExport.Filtered, ExchangeStatus.ExportProjects

internal/app/
├── exchange.go               # CHANGED: Deps.ExportFilter from config; counts from ExportReport
├── exchange_cli.go           # CHANGED: Deps.ExportFilter; text line shows "filtered N"
├── api.go                    # CHANGED: buildExchangeStatus fills ExportProjects
├── status.go                 # CHANGED: "export filter:" detail line
└── *_test.go                 # CHANGED: status and CLI output tests

internal/tui/status.go        # CHANGED: one "export filter" line
internal/panel/page_summary.go # CHANGED: one "Export filter" line in the exchange block

docs/setup.md                 # CHANGED: new section "Brain sync: export filter"
docs/design/architecture.md   # CHANGED: one line on the export filter
```

**Structure Decision**: the existing single-binary layout. The filter lives in `internal/brainsync`
next to the import `Filter`, because only the exchange uses it. `.go-arch-lint.yml` needs no change:
no new package and no new import edge (`brainsync` already imports `store` and `export/obsidian`).

**Dependency on feature 024**: feature 024 adds `internal/config/template.toml` and a test that every
config key is in the template. Implement 025 after 024 merges, then add the commented key to the
template. If 025 goes first, 024 must add the key instead (research R7).

## Complexity Tracking

No violations.
