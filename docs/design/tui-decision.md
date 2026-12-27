# memortex: TUI (memortex-tui)

Date: 2026-11-04

## Decision

Use **Bubble Tea** (Charm) + Bubbles + Lip Gloss. The TUI is a thin client of the local daemon API. It does not open SQLite itself (the "one writer, many readers" rule).

## Links

- Bubble Tea: <https://github.com/charmbracelet/bubbletea>
- Bubbles (components): <https://github.com/charmbracelet/bubbles>
- Lip Gloss (styles): <https://github.com/charmbracelet/lipgloss>

Versions (research R1 of feature 014): `charm.land/bubbletea/v2` v2.1.1, `charm.land/bubbles/v2` v2.2.1,
`charm.land/lipgloss/v2` v2.0.6.

## 3 options

**1. Bubble Tea** — Elm model (Model, Update, View). Ready-made components: list, text input, table, viewport. `Update` is a pure function and is easy to test (`teatest`). Pure Go, no CGO. Downside: more code for a complex layout.

**2. tview** (`rivo/tview`) — ready-made widgets (Table, TextView, Flex, Form), mouse support out of the box. Downsides: imperative style, callbacks, harder tests.

**3. gocui / termui** — low level, few components, weak development. Not suitable for searching and viewing cards.

## Why Bubble Tea

- Tests run without a terminal. This fits the test-first rule.
- Large ecosystem and good Windows support.
- Text input + list + viewport is the scenario for search / get_card / recent.
- Pure Go, like `modernc.org/sqlite` (NFR-04, `CGO_ENABLED=0`).

## Steps before /speckit-specify

1. ~~Add requirements FR-75 and FR-76 to `docs/prd.md` §3.8.~~ Done 2026-11-05.
2. ~~Add the row `014-tui` to the table in §5.~~ Done 2026-11-05.
3. ~~Add the `tui` component to `.go-arch-lint.yml` (depends only on the API client, not on `store`).~~ Done in feature 014.
4. ~~Build feature 007 (`local-api`) — without it the TUI has nothing to call.~~ Done: feature 007 is ready.

### Proposal for the PRD

- **FR-75**: TUI `memortex-tui` in the terminal: search with filters, card list, card view, `recent` feed, daemon status.
- **FR-76**: The TUI works only through the local API (FR-60…FR-62) and does not open the database itself.

| # | Feature | Stage | Covers | Depends on |
|---|---|---|---|---|
| 014 | `014-tui` | M2 | FR-75, FR-76, NFR-04, NFR-05 | 007 |

## Input for /speckit-specify

"Terminal interface memortex-tui built on Bubble Tea (Bubbles, Lip Gloss) as a separate command cmd/memortex-tui. Screens: search with project and type filters and an input field, a card list with a score, a card view with atoms and a link to the source, a recent feed grouped by day, daemon status. Data only through the local REST API on 127.0.0.1 with a token from the config file; updates through SSE /events. No direct access to SQLite. If the daemon is not available, the TUI shows a clear error and retries the connection. Build with CGO_ENABLED=0 on Windows and Linux. The Update logic is covered by tests without a terminal. Covers FR-75, FR-76, NFR-04, NFR-05."

> Clarification 2026-11-08 (`specs/014-tui/spec.md`): the second `internal/redact` pass is removed from the input. The collected text is already masked by `internal/redact` before it is written to the database (FR-055 of the spec).

## Notes

- Do not mix with 008 (tray) and 009 (panel). The TUI is a separate binary.
- 2026-11-05: the tray (008) also moves to pure Go without a webview. The tray mini-window (FR-72) moves to the panel (009). The tray menu opens `memortex-tui` if there is no panel.
- 2026-11-05: the panel (009) is a local web UI on Go + htmx, not Wails ([panel-decision.md](panel-decision.md)). The tray mini-window is replaced by the summary page of the panel.
