# Implementation Plan: Complete project list in the TUI and the web panel

**Branch**: `019-complete-project-list` | **Date**: 2026-11-12 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/019-complete-project-list/spec.md`

## Summary

The project filter of the panel and the project picker of the TUI build their list from the newest
100 cards, so older projects are missing. The daemon gets one new read, `GET /projects`, that
returns every project slug with at least one card (store query with `EXISTS` over `projects`). The
panel reads it on each full page and the TUI reads it on each connect. Both keep the selected
project, merge projects from `card.created` events, and fall back to the projects they already
know when the read fails. Details: [research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27.4 (pinned in `mise.toml`); a few lines of plain JavaScript in
`internal/panel/web/static/live.js`.

**Primary Dependencies**: standard library `net/http`; `modernc.org/sqlite`; Bubble Tea (TUI);
htmx (panel, vendored). No new module.

**Storage**: SQLite (existing `projects` and `cards` tables, index `idx_cards_project`). No
migration.

**Testing**: `go test` through `mise run test`; store tests with `storetest` fixtures; API tests
with `httptest`; panel and TUI tests with the existing fake backends.

**Target Platform**: Windows 11 (main), Linux for CI.

**Project Type**: local daemon with a REST API and two Go clients (TUI, browser panel).

**Performance Goals**: full list visible in under 200 ms after the page or screen is ready, on
10 000 cards (SC-003). The store query is expected in single-digit milliseconds.

**Constraints**: clients use only the local API (FR-010, PRD FR-76); same access check as other
reads (FR-009); no change to `/cards`, `/search` or MCP tools (FR-011).

**Scale/Scope**: hundreds of projects at most; one answer holds the whole list, no paging.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-First | PASS | The read is local (`127.0.0.1`); no new network call. |
| II. Secrets / redact | PASS | No new collected text. Slugs are already in the store and in card answers. The panel and TUI print them through the existing escaping (`html/template`, `sanitize`); `live.js` uses `textContent`. |
| III. Cheap by Design | PASS | No LLM call. |
| IV. Single Writer | PASS | Read-only store method; clients read only through the daemon. No schema change. |
| V. Quality Gates | PASS | `mise run check` per task; no linter or arch-lint exception. Packages `api`, `apiclient`, `apiproto`, `store`, `panel`, `tui` keep their existing allowed dependencies. |
| VI. Test-First | PASS | Store query and client list logic get tests first, with fixtures of 12 projects (SC-001). |
| VII. Spec-Driven | PASS | Spec Traceability: G-4, FR-60, FR-73, FR-75, FR-76. PRD FR-60 endpoint list gets `/projects` in the same change (spec Assumptions). |
| VIII. Simplicity | PASS | No new module, no cache in the daemon, a plain list of strings (R2, R3). |
| IX. Tolerant to drift | N/A | No source reader changes. |
| X. Windows-First | PASS | No OS-specific code. |

**Post-design re-check**: PASS. The design adds one route, one store method, one client method and
two backend methods; no violation.

## Project Structure

### Documentation (this feature)

```text
specs/019-complete-project-list/
├── plan.md              # This file
├── research.md          # Phase 0: decisions R1–R8
├── data-model.md        # Phase 1: project list, Go types, client state
├── quickstart.md        # Phase 1: validation steps
├── contracts/
│   └── http-api.md      # Phase 1: GET /projects, client and store methods
├── checklists/
└── tasks.md             # Phase 2 (/speckit-tasks)
```

### Source Code (repository root)

```text
internal/
├── store/
│   ├── projects.go            # + ProjectsWithCards
│   └── projects_test.go       # + tests (12 projects, empty store, project without cards)
├── apiproto/
│   └── types.go               # + ProjectList
├── api/
│   ├── server.go              # + route "GET /projects"
│   ├── handlers_read.go       # + handleProjects
│   ├── projects_test.go       # new: 200, empty, 401, 503, 500
│   └── perf_test.go           # + GET /projects on 10 000 cards (SC-003)
├── apiclient/
│   ├── client.go              # + Projects
│   └── projects_test.go       # new
├── panel/
│   ├── backend.go             # + Backend.Projects, apiBackend.Projects
│   ├── feed.go                # projectsFrom takes a slug list; projectsPageLimit removed
│   ├── views.go               # + lastProjects (mutex) and the fallback helper
│   ├── page_feed.go           # feedView uses Projects
│   ├── page_search.go         # searchView uses Projects
│   ├── web/static/live.js     # card.created adds a missing <option>
│   └── *_test.go              # fake backends get Projects; SC-001 and FR-008 tests
└── tui/
    ├── backend.go             # + Backend.Projects
    ├── model.go               # projectsCmd/projectsMsg replace cardsCmd/cardsMsg
    ├── events.go              # card.created merges project; dropped reloads the list
    ├── search.go              # newPicker adds the selected project
    └── *_test.go              # fake backend gets Projects; picker tests

docs/
├── prd.md                     # FR-60: + /projects
└── design/architecture.md     # read endpoints: + /projects
```

**Structure Decision**: The existing Go layout. No new package, so `.go-arch-lint.yml` does not
change. The panel and the TUI stay clients of `apiclient` only.

## Complexity Tracking

No violations. The section is empty.
