# Implementation Plan: Card Exchange Between Instances

**Branch**: `020-brain-sync` | **Date**: 2026-11-13 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/020-brain-sync/spec.md`

## Summary

Each daemon gets a permanent instance id in `<data_dir>/instance.json`, outside the database (R1). Each
card gets a permanent `uid` (ULID) and an `origin` (the author instance id); schema version 5 adds the
columns, and a Go step fills them for old cards (R3). Re-carding keeps the uid (R4).

When `[sync] dir` is set, a new exchange runner in the daemon runs every 15 minutes, 30 s after a new
card, and on `memortex exchange` (R12). One run has two parts:

1. **Export**: the 010 Obsidian writer in a sync mode writes only own cards to the own instance folder
   `<sync dir>/<name>--<instance id>/`. The card note gets the full card data in its frontmatter and a
   body hash (R6). Cards that are gone get a tombstone file (R8).
2. **Import**: a new package `internal/brainsync` walks the foreign instance folders. It skips cloud
   placeholders, partial and bad files with a warning (R7, R11), reads only new or changed files (R10),
   redacts all text (R15) and applies the project and namespace filter. The new store method
   `ApplyImport` writes cards, entities, projects and manual links in chunks of 500, keyed by
   `(origin, uid)`. It computes the automatic links with the carder rules and never calls an LLM (R9).

The store refuses changes to foreign cards with `ErrForeignCard` (R5). The status, the API, MCP, the
panel and the TUI show the exchange state and the origin of a card (R13).

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: standard library (`crypto/rand`, `crypto/sha256`, `encoding/json`, `os`,
`path/filepath`); existing `internal/export/obsidian`, `internal/redact`, `internal/store`,
`internal/platform`. No new module (R2, R6).

**Storage**: SQLite schema version 5: new columns `cards.uid`, `cards.origin`, `cards.sync_hash`; new
tables `sync_instances`, `sync_files`, `sync_tombstones`, `sync_pending_links`, `exchange_state`,
`exchange_warnings` ([data-model.md](data-model.md)). Files: `<data_dir>/instance.json` and the sync
folder ([contracts/sync-folder.md](contracts/sync-folder.md)).

**Testing**: `go test`; fixtures in `internal/brainsync/testdata/` (good notes, partial notes, bad
frontmatter, unknown format, conflict copies, tombstones, secret corpus); two-instance tests on
`t.TempDir()` with two stores; migration test from schema version 4 with cards; store tests for the
ownership guard; config tests; app tests for the runner, the CLI and the API endpoint

**Target Platform**: Windows 11 (main), Linux (CI); `CGO_ENABLED=0`

**Project Type**: Go daemon with a CLI (`cmd/memortex`)

**Performance Goals**: import of 10,000 cards into an empty database < 2 min (SC-003); repeated import
with no change < 5 s for 10,000 files (SC-004); a card is searchable on the other machine < 15 min after
the file arrives (SC-002)

**Constraints**: no network call (the cloud client copies files); no LLM call and no segment in the
import (FR-010); an instance writes only its own folder (FR-005); no card text in logs and warnings;
a bad file never stops the daemon (FR-015, FR-022); paths below 240 characters on Windows (010 R7)

**Scale/Scope**: 2–4 instances of one user; up to 10,000 cards per instance

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | The daemon reads and writes only local files. The user places the sync folder in a cloud folder, as with the 010 vault (spec Assumptions) |
| II. Secrets never cross the boundary | Pass | Export: the 010 redaction covers the new frontmatter fields. Import: `redact.Default()` on every text field before `ApplyImport` (R15). Secret corpus tests on both sides (SC-005) |
| III. Cheap by design | Pass | No LLM call in the export or the import; no segment, no queue (FR-010) |
| IV. Single writer, many readers | Pass | The import writes through the daemon writer store; the export reads through a `ReadOnly` store. The CLI uses the API when the daemon runs, or takes the daemon lock (R12). Schema change through migration 5, forward-only; the Go identity step only fills NULL values (R3) |
| V. Quality gates | Pass | `mise run check` before done; the new component is added to `.go-arch-lint.yml` first |
| VI. Test-first | Pass | Note parsing, file checks, ULID, import apply and ownership guard are core logic: table and fixture tests first |
| VII. Spec-driven, traceable | Pass | `## Traceability` is filled in spec.md |
| VIII. Simplicity, few dependencies | Pass | No new module: own ULID (R2), own strict frontmatter reader for the format the project writes (R6). The 010 writer is reused, not copied |
| IX. Tolerant to input drift | Pass | Unknown keys are ignored; bad files are skipped, counted and warned, and retried next run (R7) |
| X. Windows-first | Pass | Cloud placeholder check behind `platform.IsCloudPlaceholder` with a Windows and a stub version (R7); OneDrive conflict copies (R11); the instance file under `%LOCALAPPDATA%` (R1) |

Post-design re-check (after Phase 1): no violation. Two architecture rule changes need the usual human
approval:

- new component `brainsync` (`internal/brainsync/**`) that may depend on `store`, `redact`, `export` and
  `platform`;
- `export` stays a leaf over `store` and `redact`; its sync mode needs no new dependency.

## Project Structure

### Documentation (this feature)

```text
specs/020-brain-sync/
├── plan.md              # this file
├── research.md          # Phase 0: decisions R1–R15
├── data-model.md        # Phase 1: instance file, schema 5, Go types, state transitions
├── quickstart.md        # Phase 1: validation steps
├── exchange-flow.md     # input diagram of the exchange
├── contracts/
│   ├── sync-folder.md   # folder layout, header, card note, tombstone, per-file results
│   ├── sync-config.md   # [instance] and [sync] keys
│   └── exchange-cli.md  # memortex exchange, POST /exchange, status, card origin
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
.go-arch-lint.yml                         # changed: component brainsync → store, redact, export, platform

internal/store/
├── migrations/0005_brain_sync.sql        # new: columns and tables of data-model.md
├── identity.go                           # new: WithInstance, EnsureCardIdentity, ErrForeignCard, guard helpers
├── identity_test.go                      # new: old cards get uid/origin; idempotent; foreign writes refused
├── cards.go                              # changed: uid/origin columns; guard in UpdateCard, DeleteCard
├── cardresult.go                         # changed: insertCardTx sets uid/origin; storeCardsTx keeps uids (R4)
├── queue.go, profile.go, outcome.go      # changed: uid/origin on insert, uid kept on replace
├── graph.go                              # changed: guard for manual links on foreign cards
├── backfill_projects.go                  # changed: skips foreign cards
├── export.go                             # changed: OwnOnly option, uid/origin, manual link refs
├── syncimport.go                         # new: ApplyImport, SyncFileStates, tombstones, pending links
├── syncimport_test.go                    # new
├── exchange.go                           # new: exchange_state, exchange_warnings, sync_instances
├── exchange_test.go                      # new
├── mcpread.go, apiread.go                # changed: card detail carries origin id and name
└── store.go                              # changed: open option, EnsureCardIdentity after migrate

internal/export/obsidian/
├── render.go                             # changed: sync mode frontmatter fields, body_sha256, uid file name
├── sync.go                               # changed: Options{Sync bool}; reports removed card keys for tombstones
└── *_test.go                             # changed: golden notes for sync mode

internal/brainsync/                       # new package
├── doc.go
├── ulid.go, ulid_test.go                 # R2
├── instance.go, instance_test.go         # R1: instance.json; folder name; header file
├── frontmatter.go, frontmatter_test.go   # strict reader of the 010 frontmatter subset
├── note.go, note_test.go                 # ParsedNote: validation, body hash, redaction
├── export.go, export_test.go             # sync-mode export, header, tombstones, 30-day prune
├── scan.go, scan_test.go                 # walk foreign folders; R7, R10, R11; filter
├── exchange.go, exchange_test.go         # Run: export + scan + ApplyImport; Report
├── twoinstances_test.go                  # US1, US2, US3 end-to-end on two stores
├── secrets_test.go                       # SC-005
├── perf_test.go                          # SC-003, SC-004 (behind -short skip)
└── testdata/

internal/platform/
├── cloudfile_windows.go                  # new: IsCloudPlaceholder via file attributes
├── cloudfile_other.go                    # new: always false
└── cloudfile_test.go                     # new

internal/config/
├── config.go                             # changed: [instance] name, [sync] dir and filters, validation
└── config_test.go                        # changed

internal/apiproto/
├── types.go                              # changed: ExchangeStatus, ExchangeResult, CardOrigin
└── errors.go                             # changed: codes foreign_card, exchange_off, busy

internal/api/
├── handlers_exchange.go                  # new: POST /exchange
├── server.go                             # changed: route
└── handlers_read.go                      # changed: status exchange block, card origin

internal/apiclient/client.go              # changed: Exchange()
internal/mcpserver/format.go              # changed: "Origin: <name>" for a foreign card
internal/panel/, internal/tui/            # changed: origin line in the card view; exchange block in status

internal/app/
├── exchange.go                           # new: exchange runner (start, 15 min, card.created + 30 s)
├── exchange_test.go                      # new
├── exchange_cli.go                       # new: memortex exchange (API or own process)
├── exchange_cli_test.go                  # new
├── cli.go                                # changed: command table entry
├── run.go                                # changed: load instance, store option, start the runner
├── carder.go                             # changed: card.created wakes the exchange runner
├── status.go                             # changed: Exchange block
└── scheduler/scheduler.go                # changed: skip kind brain_sync without a warning

docs/design/architecture.md               # changed: brainsync component, exchange flow
docs/design/schema.sql                    # changed: schema version 5
```

**Structure Decision**: The exchange logic is a new package `internal/brainsync`. It knows the sync
folder, the note format and the file rules, and it talks to the store through plain values
(`ImportBatch`, `ExportSnapshot`). It does not know the daemon, the scheduler or the API.
`internal/app` owns the wiring: config, instance file, lock, runner, CLI and API handler. The 010
writer gets a sync mode instead of a copy, so the two folders keep one format. The ownership guard sits in
the store, the single writer, so every present and future caller gets it.

## Complexity Tracking

No Constitution violation. One architecture rule change (new component `brainsync`) is listed above; it
follows the existing layer pattern and needs the usual human approval of `.go-arch-lint.yml` changes.
