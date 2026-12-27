# Implementation Plan: Panel (memortex-panel)

**Branch**: `009-panel` | **Date**: 2026-11-08 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/009-panel/spec.md`

## Summary

Add `memortex-panel`, a local web server on `127.0.0.1:47822` that shows the pages summary, search,
card, feed, sources, queue and cost, and settings in the user's browser. Pages are Go
`html/template` with htmx 2.0.11 for partial updates; all files are embedded (R1). The panel is a
thin client of the local API through `internal/apiclient` and keeps the daemon token on the server
(R8). The tray runs `memortex-panel open`, which starts the server when needed, gets a one-time login
code and opens the browser; the server swaps the code for an `HttpOnly`, `SameSite=Strict` session
cookie (R3). One upstream event stream fans out to browser tabs over the panel's own SSE route and
a 40-line script (R2). Guards stop foreign hosts, cross-site writes and inline scripts (R4).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library (`net/http`, `html/template`, `embed`, `crypto/rand`);
vendored static file `htmx.min.js` 2.0.11 (0BSD). No new Go module. Internal: `internal/apiclient`,
`internal/apiproto`, `internal/platform` (`StartDetached` from 008, new `OpenURL`),
`internal/config`, `internal/logging`, `internal/version`.

**Storage**: None for user data. Runtime files in the data folder: `panel.lock`, `panel.json`,
`panel.secret` (R3, R6). Sessions and login codes live in memory only.

**Testing**: `go test` with `httptest` (pages, guards, login, SSE fan-out), golden HTML files, a
fake backend, and an integration test against `internal/api.New` with fake deps. `mise run check`.

**Target Platform**: Windows 11 (target) with Edge/Chrome/Firefox; Linux (build and CI).

**Project Type**: Local web application (server-rendered), separate binary.

**Performance Goals**: summary visible ≤ 3 s from "Open interface" (SC-001); search page ≤ 500 ms at
10 000 cards (SC-002); live update ≤ 2 s (SC-003).

**Constraints**: `CGO_ENABLED=0` (NFR-04); loopback only; no CDN or internet (FR-084); works without
JavaScript (FR-083); idle ≤ 50 MB RAM, < 1% CPU (SC-007); no token, code, cookie, query or card text
in logs (FR-082).

**Scale/Scope**: One user, a few tabs. 7 pages, about 12 templates, 4 POST actions, 2 SSE routes
(browser `/live`, upstream `/events`).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| # | Principle | Status | Notes |
|---|-----------|--------|-------|
| I | Local-first | PASS | Loopback only; no internet loads (FR-084, CSP `default-src 'self'`). |
| II | Secrets never cross the boundary | PASS | Text is already redacted in the DB (clarification 2026-11-08, FR-081). The daemon token stays on the server (FR-003); logs carry route patterns only (R12); tests check pages, cookies and logs for the token (SC-004). |
| III | Cheap by design | PASS | No LLM call. |
| IV | Single writer | PASS | No DB access; settings and syncs go through the API, the daemon writes. |
| V | Quality gates | PASS | New component `panel` in `.go-arch-lint.yml` before code; no rule disabled. The vendored `htmx.min.js` is excluded from linters by path only (generated/vendor file, one path). |
| VI | Test-first | PASS | Guards, login codes, sessions, hub fan-out, settings diff and page handlers are test-first. |
| VII | Spec-driven, traceable | PASS | Traceability filled; the open command follows the 008 contract. |
| VIII | Simplicity, few dependencies | PASS | No new Go module; one vendored file with version and hash (R1); own `live.js` instead of an extension (R2); no shared client kit yet (R8). |
| IX | Tolerant to input drift | PASS | Unknown events and fields ignored (FR-071). |
| X | Windows-first | PASS | `OpenURL` and detached start in `internal/platform` with tests on both OS; Windows paths with spaces in tests. |

**Post-design re-check (after Phase 1)**: PASS. One project-wide config key (`panel_port`) is added in
`internal/config` with the same rules as `api_port`.

## Project Structure

### Documentation (this feature)

```text
specs/009-panel/
├── plan.md
├── research.md          # R1–R12
├── data-model.md        # view models, session, login code, hub
├── quickstart.md
├── contracts/
│   ├── cli.md           # memortex-panel open / serve / --version, exit codes, files
│   ├── routes.md        # HTTP routes of the panel, guards, headers
│   ├── live.md          # browser SSE /live: event names and fields
│   └── config-delta.md  # panel_port in config.toml
├── checklists/requirements.md
└── tasks.md
```

### Source Code (repository root)

```text
cmd/memortex-panel/
└── main.go                      # os.Exit(panel.Main(os.Args[1:], ...))

internal/panel/                  # new component "panel": depends on apiclient, apiproto, platform (+ common)
├── doc.go
├── main.go                      # Main: open, serve, --version
├── open.go                      # open command (R6)
├── serve.go                     # server life: lock, panel.json, secret, idle stop
├── backend.go                   # Backend interface + apiBackend (R8)
├── auth.go                      # login codes, sessions, /login, /_login-code, /_ping (R3)
├── guard.go                     # host, session, origin middleware, headers (R4)
├── hub.go                       # upstream events → /live fan-out (R2)
├── views.go                     # view models + per-page last-good cache (R10)
├── render.go                    # template set, helpers (dates, money, scores)
├── page_summary.go  page_search.go  page_card.go  page_feed.go
├── page_sources.go  page_queue.go   page_settings.go
├── feed.go                      # day grouping, project list (R9)
├── web/
│   ├── templates/*.html         # layout, pages, partials
│   └── static/{htmx.min.js, live.js, panel.css, VENDOR.md}
└── *_test.go, testdata/

internal/platform/               # + OpenURL (open_windows.go / open_other.go from 008)
internal/config/                 # + panel_port, PanelLockPath, PanelInfoPath, PanelSecretPath, PanelLogPath
.go-arch-lint.yml                # + component panel; cmd mayDependOn panel
mise.toml                        # cross builds for memortex-panel; build includes it
```

**Structure Decision**: Same layout as `memortex-tui` and `memortex-tray`: thin `cmd/memortex-panel`, all
logic in `internal/panel`, OS code in `internal/platform`. Templates and static files live under
`internal/panel/web/` and are embedded with `//go:embed`.

## Implementation Notes

- **Dependency on 008**: `platform.StartDetached` and the `open_*.go` files come from feature 008
  (tasks T025/T033/T034 of 008). Implement 009 after 008, as PRD §5 orders.
- **Order**: (1) arch component, config key, paths; (2) serve + auth + guards (US1 base);
  (3) backend, layout, summary, hub (US1); (4) search and card (US2); (5) feed (US3);
  (6) sources, queue and cost, actions (US4); (7) settings (US5); (8) open command, polish.
- **No-JS rule**: every link and form works as a normal request; htmx attributes only add partial
  swaps (`hx-boost` on the layout, `hx-get`/`hx-trigger` on live parts). POST actions answer
  `303` to the page (PRG) for normal requests and a partial for `HX-Request: true`.
- **Coverage**: `internal/panel` targets ≥ 80% lines (not in the NFR-08 list, but core for safety).

## Complexity Tracking

No constitution violations.
