# Research: TUI Visual Refresh

## R1. Color per terminal profile

- **Decision**: Build the theme with `lipgloss.Complete(profile)`: each role gets
  `complete(ansi16, ansi256, truecolor)`. Bubble Tea v2 sends `tea.ColorProfileMsg` at start; the
  model rebuilds its theme on this message. `newModel` keeps the no-color theme, so tests stay
  plain unless a test sets a profile.
- **Rationale**: The design gives hand-picked values for 256 and 16 colors. Automatic downsampling
  of the truecolor value picks the nearest color, which is not always the design value (for
  example `selBg` must be reverse video on ANSI-16, not a near-black).
- **Alternatives**: Only truecolor values with automatic downsampling (rejected: wrong values on
  ANSI-16, no reverse video). `compat.CompleteColor` (rejected: it detects the profile from global
  stdout, which tests cannot control).

## R2. Dependencies

- **Decision**: Import `github.com/charmbracelet/colorprofile` (for the `Profile` type) and
  `github.com/charmbracelet/x/ansi` (`Truncate`, `StringWidth`) directly. Both are already
  indirect dependencies of Lip Gloss v2 (`go.mod`), MIT license, maintained by Charm.
- **Rationale**: `ansi.Truncate` cuts by grapheme and display width and keeps escape sequences
  whole. The current `truncate` in `view.go` cuts runes in a loop and does not handle styled text.
- **Alternatives**: Keep the rune loop (rejected: O(n²), breaks styled text, splits graphemes).

## R3. One line-fitting helper

- **Decision**: `fitLine(s string, w int) string` cuts a styled line with `ansi.Truncate(s, w, "…")`
  and pads it with spaces to exactly `w` cells (`lipgloss.Width`). Every body line goes through it
  in `render`, after the screen renderer. The selection background is applied after padding, so it
  covers the full inner width.
- **Rationale**: One place guarantees FR-031: the right frame edge is in the last column on every
  line, whatever a screen renderer does.
- **Alternatives**: Lip Gloss `Width`/`MaxWidth` on the whole body (rejected: wraps instead of
  cutting, and does not pad each line).

## R4. Ambiguous-width glyphs

- **Decision**: A glyph table with two sets: Unicode (design) and ASCII. ASCII mode turns on when
  `MEMORTEX_TUI_ASCII=1`, or when `LC_ALL`, `LC_CTYPE` or `LANG` (first non-empty, in this order)
  starts with `zh`, `ja` or `ko`. Fallbacks: `◆`→`*`, `○`→`o`, `▲`→`!`, `●`→`*`, `◇`→`-`,
  `■`→`#`, `□`→`.`, `▮`→`#`, `▯`→`.`, `▌`→`>`. Frame glyphs stay.
- **Rationale**: Width libraries count ambiguous glyphs as one cell; a terminal in a CJK locale may
  draw two. The program cannot measure the real terminal width of a glyph without a cursor
  position query, which is slow and unreliable on conhost. An environment rule is simple and
  testable.
- **Alternatives**: Cursor position report probe at start (rejected: adds startup delay, fails
  in some terminals). Windows user locale through `x/sys/windows` (deferred: Windows Terminal draws
  these glyphs narrow in practice; the env variable covers the rest).

## R5. Existing content that the mockups do not show

The mockups are a sample. Feature 014, 023 and 024 added lines that the mockups leave out. They
stay, placed as follows:

| Existing line | New place |
|---|---|
| Card: `Superseded by`, `Conflicts with` (023) | under the meta line, `warn` label, `dim` ids |
| Card: `Origin` (020) | Source section, label `origin` |
| Card: `Entities` | Atoms section, label `entities` (as in the mockup) |
| Card: marked ids in Related (`Card #id`) | rows in the Related section |
| Card: `(stale)` | after the title, `dim` |
| Status: exchange lines (020, 025) | Interfaces section, label `exchange` |
| Status: `syncing: …` | Pipeline section, label `syncing` |
| Status: info block, key `i` (024) | replaces the Warnings section, title `Info` |
| Status: `(stale)` | after the state line |
| Search/Recent: picker lines | below the chips, rows with the gutter |
| Full help (`?`) | section title `Keys`, key in `fg` bold, label `dim` |

- **Rationale**: FR-040 forbids loss of content; tests of 023 and 024 check these lines by text.
  Where a test checks an exact old label (for example `queue: pending 5`), the expectation changes
  with the golden files only; behavior tests that check state stay.

## R6. Score meter and importance meter

- **Decision**: Score meter filled cells = `round(clamp(score, 0, 1) × 5)`. Importance meter
  filled cells = `clamp(importance, 0, 5)` (importance is 1..5 in the card schema). Queue meter:
  `min(count, 5)` cells per group.
- **Rationale**: Matches the mockups (0.84 → 4, 0.44 → 2). Clamping covers bad API values.

## R7. Card scrollbar

- **Decision**: The right frame edge of body line `i` is `┃` (accent) when
  `i` is in `[top, top+thumb)` of the scrollbar, else `│` (line). `thumb = max(1, round(h × h /
  total))`, `top = round(offset × (h − thumb) / max(1, total − h))`. When the card fits, the full
  edge is `┃` and the help line shows no position; otherwise `top`, `NN%` or `end`. The old
  status line under the viewport goes away, so the viewport gets one more row.
- **Rationale**: Matches the mockup and frees one row.

## R8. Golden files

- **Decision**: Regenerate all `testdata/*.golden` with the existing update flag of the golden
  helper, then review each diff against the mockups by hand. New fixture `testdata/api/wide.json`
  holds an emoji title (`🚀 Launch notes`) and a CJK title (`検索の設計`).
