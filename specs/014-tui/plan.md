# Implementation Plan: Terminal Interface (memortex-tui)

**Branch**: `014-tui` | **Date**: 2026-11-08 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/014-tui/spec.md`

## Summary

Add a second command, `memortex-tui`, a terminal client of the local API (feature 007). The new
package `internal/tui` holds a Bubble Tea v2 model with four screens: search with project and type
filters, card view, recent feed by day, and daemon status (research R1). `cmd/memortex-tui` only calls
`tui.Main`. All data goes through a small `Backend` seam over the shared `internal/apiclient`
(R4); the TUI never opens the database or writes any file (FR-002, FR-056, R11).

A connection state machine retries with 1–15 s intervals, reads `run.json` and `api.token` again
before each retry, and keeps old data on screen with a stale mark (R5). One event stream drives live
updates: events mark the status dirty (one `/status` call per 500 ms at most) and `card.created`
puts the new card at the top of the feed (R6). Sequence numbers drop late answers (R7). Filters use
the fixed card types and the project slugs the TUI has seen (R8). All API text passes a control
character filter before display (R10); secrets are already masked in the database (spec FR-055).

Tests drive `Update` directly with a fake backend, without a terminal (R2). `.go-arch-lint.yml`
gets a `tui` component; `mise.toml` gets CGO-free cross builds of `memortex-tui` (R3, R12).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: `charm.land/bubbletea/v2` v2.1.1, `charm.land/bubbles/v2` v2.2.1,
`charm.land/lipgloss/v2` v2.0.6 (new, MIT, justified in research R1); internal `apiclient`,
`apiproto`, `config`, `version`

**Storage**: N/A. No database access, no files written. Reads only `run.json` and `api.token`
through `apiclient.Discover`

**Testing**: `go test`; `Update` tests with a fake `Backend` and a synchronous command runner for
every acceptance scenario of User Stories 1–4; table tests for the retry intervals, `sanitize`, day
grouping and stale-answer dropping; a few `View` golden files at 80×24 without color in
`internal/tui/testdata/`; adapter tests of the production backend against an `httptest.Server` with
canned JSON and an SSE stream; a test that scans all rendered views for the test token (SC-005)

**Target Platform**: Windows 11 terminals (Windows Terminal, PowerShell, cmd), Linux (CI)

**Project Type**: second command `memortex-tui` in the same Go module, plus the package `internal/tui`

**Performance Goals**: result list on screen ≤ 500 ms after Enter at 10 000 cards (SC-001; the API
part is ≤ 150 ms by feature 007); live changes on screen ≤ 2 s (SC-002); reconnect ≤ 20 s after
the daemon starts (SC-003)

**Constraints**: `CGO_ENABLED=0` for Windows and Linux (NFR-04); only the local API (FR-076,
NFR-05); no token in any output (FR-007); no log or file output (FR-056); idle ≤ 50 MB RAM and
< 1 % CPU (SC-007); minimum window 80×24

**Scale/Scope**: 1 user, 1–2 open TUI windows; 4 screens; 5 API calls (`/status`, `/search`,
`/cards`, `/cards/{id}`, `/events`)

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan meets it |
|---|---|---|
| I. Local-first | PASS | Talks only to `127.0.0.1` through `apiclient`; no other network call; no file written |
| II. Secrets never cross | PASS | Shown text was masked by `internal/redact` before the database (spec FR-055, clarified 2026-11-08); the TUI writes no log (R11); errors never hold the token; SC-005 test scans all views |
| III. Cheap by design | PASS | No LLM call; search is the BM25 search of the API |
| IV. Single writer | PASS | The TUI is a read-only client of the API; no database access; no control endpoint is called (FR-032) |
| V. Quality gates | PASS | `mise run check` per task. New `tui` component in `.go-arch-lint.yml` and `cmd` may depend on `tui` (R3): new components, no disabled rule. Cross builds join `build:cross` (R12) |
| VI. Test-first core logic | PASS | Connection state machine, retry intervals, stale-answer dropping, `sanitize` and day grouping are written as failing tests first |
| VII. Spec-driven | PASS | Spec Traceability filled; contracts in [contracts/](contracts/); clarification recorded in the spec |
| VIII. Simplicity, few deps | PASS | Three new direct modules, all from the design decision `docs/design/tui-decision.md`, justified in R1 (why, alternatives, license, maintenance). No `teatest` (R2). One interface (`Backend`) with two real users (R4). Pure Go, probe build passed |
| IX. Tolerant to drift | PASS | Unknown events and fields are ignored (FR-041); API errors become screen messages, never a crash |
| X. Windows-first | PASS | Windows terminals are the main target; paths come from `config` like the daemon; cross build for Windows in every check |

Post-design re-check (after Phase 1): PASS. The data model and contracts add no storage, no new API
endpoint and no dependency outside R1.

## Project Structure

### Documentation (this feature)

```text
specs/014-tui/
├── plan.md              # This file
├── research.md          # Phase 0: R1–R12
├── data-model.md        # Phase 1: model state and messages
├── quickstart.md        # Phase 1: validation guide
├── contracts/
│   ├── cli.md           # command line, keys, layout, messages
│   └── backend.md       # Backend seam over apiclient, arch rule
├── checklists/
│   └── requirements.md
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
cmd/
└── memortex-tui/
    └── main.go               # os.Exit(tui.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))

internal/tui/
├── doc.go
├── main.go                   # flags, --version, backend setup, tea.NewProgram (R12)
├── backend.go                # Backend + EventStream interfaces, apiclient adapter (R4)
├── model.go                  # root Model, Init, Update dispatch, global keys
├── conn.go                   # ConnState, retry intervals, rediscover (R5)
├── events.go                 # stream wait command, event handling, status ticks (R6)
├── search.go                 # SearchState, filters, pickers (R7, R8)
├── card.go                   # CardState, viewport, history
├── feed.go                   # FeedState, paging, day grouping (R9)
├── status.go                 # StatusState view
├── view.go                   # frame, header, help line, too-small view
├── sanitize.go               # control character filter (R10)
├── keys.go                   # key map (contracts/cli.md)
├── styles.go                 # Lip Gloss styles
├── *_test.go                 # Update tests, adapter tests, golden views
└── testdata/                 # *.golden views, canned API answers, SSE frames

.go-arch-lint.yml             # + tui component; cmd may depend on tui
mise.toml                     # + build:cross:tui:windows, build:cross:tui:linux
go.mod / go.sum               # + charm.land/{bubbletea,bubbles,lipgloss}/v2
```

**Structure Decision**: One new package `internal/tui` and one thin command `cmd/memortex-tui`, the
same pattern as `cmd/memortex` → `internal/app`. The TUI does not import `internal/app`, so the
binary carries no SQLite driver and no daemon code (FR-002).

## Complexity Tracking

No violations. The table stays empty.
