# Implementation Plan: Config File on First Run and Locations Info

**Branch**: `024-config-first-run` | **Date**: 2026-11-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/024-config-first-run/spec.md`

## Summary

1. **Config template** (US1): a new file `internal/config/template.toml` (embedded with `embed`)
   holds a header and one commented example line for every key that `rawFile` accepts, grouped by
   table. `config.EnsureFile(path)` creates the file only when no file exists. It writes a temp
   file in the same folder and publishes it with a hard link, which fails when the target exists,
   so the daemon never overwrites a file and never leaves a half file (research R1). `runDaemonWith`
   calls it after it takes the single-instance lock and opens the log, so the info line or the
   warning goes to the daemon log (FR-007, FR-008). Other commands do not call it.
2. **Locations info in the API** (FR-011): `apiproto.Status` gets an `info` object with the config
   path, a "config file exists" flag, the data folder, the log file, the token file, the API port,
   the instance name and the sync folder. `statusSource.Status` fills it from `config.Config` and one
   `os.Stat` of the config file. The token value is never read for it (FR-015).
3. **TUI** (US2): the status screen gets a toggle key `i` that shows the info block instead of the
   warnings part ([contracts/ui-info.md](contracts/ui-info.md)).
4. **Panel** (US2): the settings page gets a "Files and locations" block from the same status
   answer.

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library (`embed`, `os`), existing `github.com/pelletier/go-toml/v2`,
Bubble Tea (TUI), `html/template` + htmx (panel). Existing packages `config`, `app`, `apiproto`,
`apiclient`, `tui`, `panel`. No new Go module and no new package.

**Storage**: none. No schema change. One new file on disk: the config file itself.

**Testing**: `go test`. Test-first for the template (constitution VI):

- the template loads to the same `Config` as no file (FR-003, SC-003);
- every `toml` tag of `rawFile` and its tables has an example line (reflection test, SC-002);
- each example line, uncommented alone, loads without error (FR-004, SC-002);
- `EnsureFile` creates the folder and the file, keeps an existing (also empty) file, and reports an
  error for a read-only folder; no temp file stays behind.
App tests: `run` creates the file and logs one info line; a failed write logs one warning and the
daemon starts. API, TUI and panel tests for the info values (golden files where they exist).

**Target Platform**: Windows 11 (main), Linux (CI and the open source check), macOS arm64.

**Project Type**: background daemon + CLI in one binary; panel and TUI clients.

**Performance Goals**: the template write adds < 50 ms to the daemon start. `GET /status` adds one
`os.Stat`.

**Constraints**: the created file changes no setting (FR-003); never overwrite (FR-005); clients
read only the API (PRD FR-76, constitution IV); no secret in the info values (FR-015, II).

**Scale/Scope**: about 15 config keys; one new status object; two client views.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|-----------|-------|--------|
| I. Local-First | The config file and the info values stay on the machine; the API listens on `127.0.0.1` only. | PASS |
| II. Secrets | The template has no secret; the info block has the token **path**, never the token. No collected text is involved, so no new redaction path. | PASS |
| III. Cheap by Design | No LLM call. | PASS |
| IV. Single Writer | Only the daemon writes the config file; TUI and panel read through the API. | PASS |
| V. Quality Gates | No rule is disabled; `mise run check` per task. | PASS |
| VI. Test-First | Template and `EnsureFile` tests come first; fixtures in `internal/config/testdata/`. | PASS |
| VII. Spec-Driven | Spec 024 with Traceability (G-3, G-4; FR-10, FR-11, FR-60, FR-75, FR-76, FR-84). | PASS |
| VIII. Simplicity | Standard library only; no new package; the template is a static embedded file. | PASS |
| IX. Tolerant to Input Drift | Not affected; a config error keeps today's behavior. | PASS |
| X. Windows-First | Paths with spaces and non-Latin letters, `%APPDATA%`; hard link and fallback tested on Windows and Linux. | PASS |

Post-design re-check: PASS. The design adds no package, no dependency and no arch rule change
(`app` already depends on `config` and `apiproto`; `tui` and `panel` on `apiproto` and `apiclient`).

## Project Structure

### Documentation (this feature)

```text
specs/024-config-first-run/
├── plan.md              # This file
├── research.md          # Phase 0
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   ├── config-template.md   # template text rules
│   ├── status-info.md       # info object of GET /status
│   └── ui-info.md           # TUI and panel views
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
internal/config/
├── template.toml        # NEW: embedded config template
├── template.go          # NEW: Template(), EnsureFile()
├── template_test.go     # NEW
└── testdata/            # NEW fixtures (expected header, key list)
internal/apiproto/
└── types.go             # CHANGED: Status.Info, type DaemonInfo
internal/app/
├── run.go               # CHANGED: EnsureFile in runDaemonWith after lock and log
├── api.go               # CHANGED: statusSource fills Info
└── *_test.go            # NEW tests
internal/tui/
├── status.go            # CHANGED: info block, key i
├── keys.go              # CHANGED: key help
└── *_test.go
internal/panel/
├── page_settings.go     # CHANGED: info block data
├── web/templates/settings.html  # CHANGED: "Files and locations" block
└── *_test.go
docs/setup.md            # CHANGED: config file note (English)
docs/design/architecture.md  # CHANGED: one line on the template and the info object
```

**Structure Decision**: single Go module; changes stay in the existing packages listed above.

## Complexity Tracking

No violations.
