# Implementation Plan: Panel Visual Refresh

**Branch**: `027-panel-visual-refresh` | **Date**: 2026-11-17 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/027-panel-visual-refresh/spec.md`

## Summary

Restyle the seven `memortex-panel` pages to the look of `docs/design/panel-visual.md` and its
mockups. Routes, forms, htmx targets, SSE events and texts of `specs/009-panel/contracts/` stay;
the only route change is one new live part `side-status` and the `.woff2` type for static files
(contracts/ui.md). The work is in `internal/panel` only:

- `panel.css` rewritten: 17 color tokens with light and dark values (R1), the shell, the shared
  components and the page layouts; vendored IBM Plex fonts (R2, R3);
- `layout.html`: side menu with icons and a status block (R5), the page header, sub-templates for
  the card type label and the state badge (R4);
- small view model additions: side status, search top score and rank, feed time and weekday,
  largest daily spend, setting groups and the changed flag (data-model.md);
- the seven page templates rewritten with the new classes;
- regenerated golden files and new tests for markup rules, contrast, types, states and settings.

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: standard library `html/template`, `embed`, `net/http`; htmx 2.0.11 is
already vendored. No new Go module (R14).

**Storage**: N/A

**Testing**: `go test` with golden files in `internal/panel/testdata/*.golden` (`-update` flag),
the existing no-JS and secrets tests, new table tests (R10, R11, R9).

**Target Platform**: Windows 11 first, Linux for CI; current Chrome, Edge and Firefox.

**Project Type**: local web UI client of the local API (`cmd/memortex-panel`, `internal/panel`).

**Performance Goals**: page render time stays as in feature 009 (`perf_test.go` thresholds); one
more local `GET /status` call per full page (R5).

**Constraints**: CSP `default-src 'self'; script-src 'self'; style-src 'self'` unchanged; no
inline style, no CDN, no new script; pages work without JavaScript; `CGO_ENABLED=0`.

**Scale/Scope**: 7 pages, 8 templates, 1 stylesheet, 10 font files (about 250 KB).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Check | Result |
|---|---|---|
| I. Local-first | Fonts are vendored and served from the panel host; no CDN, no network call | PASS |
| II. Secrets | No new path for collected text; templates still escape all user text; `secrets_test.go` stays | PASS |
| III. Cheap by design | No LLM call | PASS |
| IV. Single writer | The panel still only reads through the local API; settings save path unchanged | PASS |
| V. Quality gates | `mise run check` per task; no linter or arch rule change | PASS |
| VI. Test-first | View model helpers (state mapping, card type, changed flag, groups, top score, `hhmm`) get table tests first | PASS |
| VII. Traceable | Spec has `## Traceability` (G-4; FR-72, FR-73, FR-76, NFR-04) | PASS |
| VIII. Few dependencies | No new module; font files recorded in `VENDOR.md` with license and SHA-256 | PASS |
| IX. Input drift | Unknown card type and unknown setting key render (fallback glyph, group "Other") | PASS |
| X. Windows-first | System font fallbacks are Windows fonts first; `.woff2` MIME set by the handler, not the Windows registry (R3) | PASS |

Post-design re-check: PASS. No violations; Complexity Tracking is empty.

## Project Structure

### Documentation (this feature)

```text
specs/027-panel-visual-refresh/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   └── ui.md
├── checklists/
│   └── requirements.md
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
internal/panel/
├── handler.go            # staticHandler: .woff2 (R3)
├── render.go             # Page.Side, Page.Header; new template funcs
├── cardtype.go           # NEW: cardType table and glyphs (R4)
├── state.go              # NEW: stateOf mapping (data-model StateBadge)
├── side.go               # NEW: views.sideStatus, side-status part (R5)
├── page_summary.go       # partsHandler: side-status; tiles data
├── page_search.go        # TopScore, Rank (R7)
├── page_feed.go          # hhmm, weekday (R8)
├── page_queue.go         # MaxDaySpend, zero flags
├── page_settings.go      # groups, Changed, ChangedCount, ShowRange (R9)
├── markup_test.go        # NEW: no inline style / other host on every page (R10)
├── contrast_test.go      # NEW: token and type contrast (R11)
├── *_test.go             # updated page tests
├── testdata/*.golden     # regenerated
└── web/
    ├── templates/        # layout.html and the seven pages rewritten
    └── static/
        ├── panel.css     # rewritten
        ├── VENDOR.md     # + IBM Plex records
        └── fonts/        # NEW: 10 woff2 files + OFL.txt

specs/009-panel/contracts/routes.md   # parts list + side-status; static .woff2
docs/design/panel-visual.md           # "Open points": fonts and error_fix resolved
```

**Structure Decision**: Single Go package `internal/panel`; no new package, so
`.go-arch-lint.yml` does not change.

## Implementation order

1. Foundation: tokens, fonts and static handler, shell and side status, shared sub-templates and
   helpers (blocks every page).
2. Card lists: Summary, Search, Feed (US2, P1).
3. Status pages: Summary tiles and sources, Sources, Queue and cost (US3).
4. Card page (US4).
5. Settings (US5).
6. Markup and contrast tests over all pages, golden review, contract and design doc updates.

## Complexity Tracking

No violations.
