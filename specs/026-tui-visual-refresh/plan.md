# Implementation Plan: TUI Visual Refresh

**Branch**: `026-tui-visual-refresh` | **Date**: 2026-11-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/026-tui-visual-refresh/spec.md`

## Summary

Restyle the four `memortex-tui` screens (Search, Recent, Card, Status) to the look of
`docs/design/tui-visual.md`. Behavior, keys, messages and connection states of
`specs/014-tui/contracts/cli.md` stay. The work is in `internal/tui` only:

- a theme of 13 color roles, resolved per terminal color profile with `lipgloss.Complete`
  (research R1), rebuilt when Bubble Tea sends `tea.ColorProfileMsg`;
- a glyph table with an ASCII fallback set (R4);
- frame helpers: rounded top and help lines, section titles, list rows with a gutter, chips,
  meters, and one `fitLine` helper that pads and cuts every body line by display width (R3);
- new body renderers per screen that keep every existing content line (R5);
- regenerated golden files and new golden and profile tests.

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2` (already direct);
`github.com/charmbracelet/colorprofile` and `github.com/charmbracelet/x/ansi` move from indirect to
direct (R2). No new module.

**Storage**: N/A

**Testing**: `go test` with no-color golden files in `internal/tui/testdata/*.golden`; table tests
for the theme per profile; width tests over every rendered line.

**Target Platform**: Windows 11 terminals first (Windows Terminal, conhost), Linux terminals for CI.

**Project Type**: CLI/TUI client of the local API (`cmd/memortex-tui`, `internal/tui`).

**Performance Goals**: A full redraw stays well under one frame (16 ms) at 120×40; no extra API
calls.

**Constraints**: 80×24 minimum; `CGO_ENABLED=0`; data only through the local API (FR-76); no
background paint; no Nerd Font glyphs.

**Scale/Scope**: 4 screens, about 6 source files changed, 7 golden files regenerated, 2-3 new.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|---|---|---|
| I. Local-first | PASS | No network or data change. |
| II. Secrets never cross | PASS | Display only. Text still passes `sanitize` from feature 014; the token never appears (secrets tests stay). |
| III. Cheap by design | PASS | No LLM call. |
| IV. Single writer | PASS | The TUI reads only through the API. |
| V. Quality gates | PASS | `mise run check` per task; no linter exception planned. |
| VI. Test-first | PASS | Golden, width and profile tests come before the renderers (tasks order). |
| VII. Spec-driven | PASS | Spec has Traceability (FR-75, G-4). |
| VIII. Few dependencies | PASS | Two modules move from indirect to direct; both are already in `go.sum` and come from the same maintainers as Lip Gloss (R2). |
| IX. Tolerant to drift | PASS | Unknown card types show their name without a glyph. |
| X. Windows-first | PASS | Windows Terminal and conhost profiles are in the manual check; ASCII mode for ambiguous fonts. |

Post-design re-check: PASS, no violations.

## Project Structure

### Documentation (this feature)

```text
specs/026-tui-visual-refresh/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── ui-visual.md       # the visual contract: roles, glyphs, line rules per screen
│   └── cli-layout.md      # the new "Screen layout" text for specs/014-tui/contracts/cli.md
└── tasks.md
```

### Source Code (repository root)

```text
internal/tui/
├── theme.go          # NEW: color roles, theme per profile, glyph set, ASCII mode
├── theme_test.go     # NEW: 13 roles × 3 profiles, no-color, ASCII mode
├── frame.go          # NEW: fitLine, sectionTitle, row gutter, chip, meter, scrollbar
├── frame_test.go     # NEW: width tests (emoji, CJK, ANSI), meter rounding
├── styles.go         # REMOVED or reduced: replaced by theme.go
├── view.go           # top line, help line, body frame, card scrollbar edge
├── search.go         # query box, chips, columns, score meter, "+ N more"
├── feed.go           # chip header, day rules, rows
├── card.go           # title line, meta line, sections, chips, related rows
├── status.go         # state line, sections, queue meters, carder, MCP, warnings
├── model.go          # handle tea.ColorProfileMsg; keep newModel no-color
├── main.go           # ASCII mode from env; no forced color
├── view_wide_test.go # NEW: golden with emoji + CJK titles (FR-042)
└── testdata/
    ├── *.golden                 # regenerated
    ├── search_wide.golden       # NEW
    ├── card_wide.golden         # NEW
    └── api/wide.json            # NEW fixture: emoji and CJK titles

specs/014-tui/contracts/cli.md   # "Screen layout" example replaced (FR-040)
```

**Structure Decision**: All code stays in the `tui` component of `.go-arch-lint.yml`. No new
package: the theme and frame helpers have one user (the TUI), so a separate package would be an
abstraction without a second use (principle VIII).

## Complexity Tracking

No violations.
