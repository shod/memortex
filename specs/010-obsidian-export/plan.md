# Implementation Plan: Obsidian Export

**Branch**: `010-obsidian-export` | **Date**: 2026-11-11 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/010-obsidian-export/spec.md`

## Summary

The daemon writes the cards, entities and projects as Markdown notes into a folder that the user sets
in the new config key `[export] obsidian_dir`. A new leaf package `internal/export/obsidian` renders one
note per card, entity and project, and syncs the folder against a manifest file in it
(`.memortex-export.json`). Each run reads one consistent snapshot from the store, renders all notes in
memory, and writes only the notes whose content hash changed or whose file is missing (research R2).
Notes that are no longer in the snapshot are removed, but only files in the manifest (R4). Each file is
written to a temporary file and then renamed (R6). All text passes `redact.Default()` before rendering
(R8).

In the daemon, an export Runner runs at start, after `card.created` and `sync.finished` events (with a
30 s debounce), and once an hour as a fallback (R9). It reads through its own `ReadOnly` store, so it does
not block the single writer connection (R10). A new command `memortex export [--dir] [--json]` runs
the same export once and prints the counts. A lock file in the export folder makes the daemon run and the
command run one after the other (R11).

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: standard library (`encoding/json` for YAML-safe property values, `crypto/sha256`,
`os`, `path/filepath`); existing `internal/redact`, `internal/store`, `internal/platform` (lock). No new
module (research R5).

**Storage**: SQLite read only (tables `cards`, `projects`, `entities`, `card_entities`, `card_links`,
`items`, `sources`). No migration. Export state is a JSON manifest file in the export folder (R3).

**Testing**: `go test`; golden note files in `internal/export/obsidian/testdata/`; folder sync tests on
`t.TempDir()`; store snapshot tests on a temporary database; config tests with TOML inputs; app tests for
the Runner triggers and the CLI command

**Target Platform**: Windows (main), Linux (CI); `CGO_ENABLED=0`

**Project Type**: Go daemon with a CLI (`cmd/memortex`)

**Performance Goals**: first export of 10 000 cards < 2 min; a run with no changes < 5 s (spec SC-006);
the snapshot read < 2 s on 10 000 cards

**Constraints**: the export never writes to the database (FR-018); it touches only files in its manifest
(FR-012); no card text in logs (002 FR-026); full note paths stay below 240 characters on Windows (R7)

**Scale/Scope**: up to 10 000 cards, a few hundred entities, about 20 projects; one user

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | Files go only to a local folder that the user sets; no network |
| II. Secrets never cross the boundary | Pass | Every text field passes `redact.Default()` before rendering, including the title that gives the file name (R8, FR-017); secret test set in testdata |
| III. Cheap by design | Pass | No LLM call; deterministic rendering |
| IV. Single writer, many readers | Pass | The export reads through a `ReadOnly` store and writes no row (R10, FR-018) |
| V. Quality gates | Pass | `mise run check` before done; the new component is added to `.go-arch-lint.yml` first |
| VI. Test-first | Pass | Rendering, name sanitizing and folder sync are core logic: golden and table tests first |
| VII. Spec-driven, traceable | Pass | `## Traceability` is filled in spec.md |
| VIII. Simplicity, few dependencies | Pass | No new module; a hand-written YAML writer with JSON-quoted strings (R5); full render each run instead of change tracking (R2) |
| IX. Tolerant to input drift | Pass | A bad atom JSON or a missing source gives a note without that part and a counter, not a failed run |
| X. Windows-first | Pass | Reserved names, forbidden characters, path length, rename over an existing file and locked files are covered (R6, R7) |

Post-design re-check (after Phase 1): no violation. One arch rule change: a new component `export`
(`internal/export/**`) that may depend on `store` and `redact`. `app` already may depend on any project
package.

## Project Structure

### Documentation (this feature)

```text
specs/010-obsidian-export/
├── plan.md              # this file
├── research.md          # Phase 0: decisions R1–R12
├── data-model.md        # Phase 1: snapshot, note, manifest, config
├── quickstart.md        # Phase 1: validation steps
├── contracts/
│   ├── note-format.md        # file layout, names, frontmatter and body of each note kind
│   ├── export-cli.md         # memortex export
│   └── export-config.md      # [export] obsidian_dir
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
.go-arch-lint.yml                     # changed: component export (internal/export/**) → store, redact

internal/store/
├── export.go                         # new: ExportSnapshot (one read transaction)
└── export_test.go                    # new

internal/export/obsidian/
├── doc.go                            # new
├── names.go                          # new: file and folder names (sanitize, short id, length cap)
├── names_test.go                     # new: table tests (reserved names, characters, Cyrillic, length)
├── render.go                         # new: card, entity and project notes (frontmatter + body)
├── render_test.go                    # new: golden tests
├── yaml.go                           # new: property writer (JSON-quoted scalars, lists)
├── yaml_test.go                      # new
├── manifest.go                       # new: load, save (atomic), pending entries
├── manifest_test.go                  # new
├── sync.go                           # new: Export(ctx, Snapshot, dir) → Report; write, skip, remove
├── sync_test.go                      # new: incremental, user files, missing files, renames, failures
├── secrets_test.go                   # new: secret corpus never reaches a file
└── testdata/                         # golden notes, snapshot fixtures, secret cases

internal/config/
├── config.go                         # changed: [export] obsidian_dir, validation, Config.ObsidianDir
└── config_test.go                    # changed

internal/app/
├── export.go                         # new: runExport (lock + read-only store + Export), exportRunner
├── export_test.go                    # new: triggers, debounce, failure keeps the daemon alive
├── export_cli.go                     # new: memortex export
├── export_cli_test.go                # new
├── cli.go                            # changed: command table entry
├── run.go                            # changed: start the export Runner when obsidian_dir is set
├── carder.go                         # changed: card.created wakes the export Runner
└── api.go                            # changed: sync.finished wakes the export Runner

docs/design/architecture.md           # changed: export component row and arch rule
```

**Structure Decision**: The export logic is a new leaf-like package `internal/export/obsidian`. It
depends only on `store` (snapshot types) and `redact`. It knows nothing about the daemon, the lock or the
scheduler. `internal/app` owns the wiring: config, lock, read-only store, triggers and the CLI command.
This keeps the export testable with plain values and folders.

## Complexity Tracking

No Constitution violation. One arch rule change (new component `export`) is listed above; it follows the
existing layer pattern and needs the usual human approval of `.go-arch-lint.yml` changes.
