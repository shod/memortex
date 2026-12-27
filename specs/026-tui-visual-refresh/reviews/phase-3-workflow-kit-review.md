# Code Review: Phase 3 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `f875200` T009, `4e0ffbf` T010, `6dc5c3a` T011, `ef30aa9` T012, `878ccfd` T013, `802bb6c` T014, `9bafa89` T015, `57e372e` T016)
- **Base**: `026-tui-visual-refresh` (`5c20316`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T009, T010, T011, T012, T013, T014, T015, T016
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Design source**: `docs/design/tui-visual.md` "Shared parts", "Glyphs" and the screen mockups; `spec.md` FR-011…FR-017, FR-030, FR-031; `contracts/ui-visual.md` L1…L9; behavior contract `specs/014-tui/contracts/cli.md`

## Changed files

| File | Change |
|---|---|
| `internal/tui/view_frame_test.go` | New: L1…L7 checks on Search, Recent, Card and Status at 80×24 and 120×40; active tab accent background on TrueColor. |
| `internal/tui/view.go` | `topLine`/`headerLeft`: rounded corner, padded tabs, `─╮`. `bottomLine`: `key label` hints with two spaces, hints dropped from the end, `helpPosition`. `render`: `fitLine` per body line. `bodyLines`: per-line wrap, `rowMark` lines kept as they are. New `helpBody`. |
| `internal/tui/search.go` | `marker` replaced by `rowMark` + `listRow` (margin, `rowGutter`, `selRow` padded to the inner width); used by `hitLines` and `pickerLinesFor`. |
| `internal/tui/feed.go`, `card.go` | `feedLines` and the related rows of `cardText` use `listRow`. |
| `internal/tui/testdata/*.golden` | Regenerated for the new frame. |
| `internal/tui/feed_window_test.go`, `review_phase3_test.go`, `review_phase4_test.go` | Expected texts moved from `▸`/`·`/`┌` to `▌`/two spaces/`╭─`. |
| `specs/014-tui/contracts/cli.md` | New "Screen layout" block and the reference line to `ui-visual.md`. |
| `specs/026-tui-visual-refresh/contracts/cli-layout.md`, `ui-visual.md` | Block hint line uses the real search hints; L7 text with the margin space. |

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 1 |
| WARNING | 2 |
| INFO | 5 |

Verified against the design and the contract (with a scratch copy of HEAD and a probe test; no project file changed):

- **L1**: every line has the window width on Search (TrueColor and no color), Recent, Card (TrueColor, related row selected), Status and the full help at 80×24, 120×40 and 200×50. A hit with a 300-cell CJK title and a 105-cell project is cut with `…` and keeps the right edge (L8).
- **Top line**: the cut order of `cli.md` holds. Not running at 80 columns: title dropped, then inactive tabs shrink to `2`, `3`, and the text `✕ daemon is not running — retry in 1 s (r)` stays whole. Refused at 80 columns: the token path is cut at its head (`check /config/ap… — retry in 1 s (r)`), the retry tail stays. At 100 columns the full tabs come back before the title, at 140 columns the title comes back. `connParts` texts are unchanged (L9). The width math (`left + 1 fill + " text " + "─╮"` = `text <= total-left-5`) is correct.
- **Bottom line**: hints use two spaces and no `·` (L6); the fixed-cell math in `bottomLine` is correct with and without a position. At 80 columns no screen drops a hint today (the longest, Card, is 58 cells of 71).
- **`rowMark`**: it never reaches the output from code paths. `bodyLines` strips it before `fitLine`, so `fitLine`/`ansi.Truncate` never see it. `listRow` cuts the row before it adds the mark. In the card, `lipgloss` wrapping keeps the mark at the start of the row line. It does leak when user data holds U+2063 (see INFO-1).
- **Help height**: the full help is 2 + 19 lines = 21 lines; the body has 22 rows at 80×24, so it fits with one spare row (see INFO-2).
- **Contract block**: the four lines of the `cli.md` "Screen layout" block are 80 cells each and match `search_list.golden` lines 1 and 24 exactly. T016 added only the reference line that `cli-layout.md` asks for.
- `go test ./internal/tui/` passes on HEAD.

## Findings

### CRITICAL-1 — The selected related row of the card is padded wider than the card text, so it breaks the card layout and loses the full-width background

- **Category**: Spec compliance (FR-015) / correctness (regression)
- **File**: `internal/tui/search.go:440`, `internal/tui/card.go:321`, `internal/tui/card.go:373`
- **Problem**: `listRow` pads the selected row to `m.width-2` cells, but `cardText` goes through `layoutCard`, which wraps it at `cardWidth()` = `m.width-4`. Two effects, both checked with a probe test:
  1. With a color profile, `lipgloss` drops the padded trailing cells at the wrap, so the `selBg` background ends after the text (`\x1b[48;2;38;48;74m ▌ Related 3-1  note  alpha  2026-11-06\x1b[m` and then plain spaces). FR-015 asks for the selection background across the full inner width; T013 names the related rows of `cardText` explicitly.
  2. A long related title is cut with `…` at 78 cells and then wrapped at 76 cells, so a stray line `Ve…` appears under the selected row. The same row unselected wraps over 4 lines with no cut, so pressing `tab` changes the number of card lines and moves the content below (2 lines vs 4 lines in the probe at 80×40). Before T013 the marker did not change the row length, so selection never changed the layout.
- **Recommendation**: Give `listRow` the target width as a parameter (`m.width-2` for Search, Recent and pickers, `cardWidth()+2` or the width that `layoutCard` uses for the card), or build the related rows after the wrap (wrap the rest of `cardText`, then append pre-laid related rows that are cut with `fitLine` to the full row width). Cut the unselected row to the same width so selection never changes the line count. Add a frame test case with a selected related row in TrueColor that checks the `selBg` sequence covers the full inner width, and a case with a long related title that checks the line count does not change on `tab`.

### WARNING-1 — The `▌` gutter has no accent color

- **Category**: Spec compliance (design contract)
- **File**: `internal/tui/frame.go:74-79`, `internal/tui/search.go:436`
- **Problem**: `docs/design/tui-visual.md` "Color roles" (normative per `contracts/ui-visual.md`) lists `▌` under `accent`, and "Glyphs" says "`▌` selected row marker, `accent`". `rowGutter` returns a plain glyph and `listRow` styles the whole row only with `selRow` (background), so the marker shows in the body color on every screen.
- **Recommendation**: Render the selected glyph with `theme.accent` (inherit the `selBg` background so the background stays continuous), for example in `listRow` or by giving `rowGutter` the theme. Add an assert on the accent foreground sequence in a TrueColor test.

### WARNING-2 — No test covers the full-width selection background or a selected row on the card

- **Category**: Test quality
- **File**: `internal/tui/view_frame_test.go:57`, `internal/tui/view_frame_test.go:116-129`
- **Problem**: `TestFrameLineRules` runs without color, so the FR-015 rule "selection background across the full inner width" is never checked, and the card screen has `selectedRow: false` although `card_full.golden` shows a selected related row. Both gaps let CRITICAL-1 pass. The only TrueColor test checks the active tab.
- **Recommendation**: Set `selectedRow: true` for the card case. Add a TrueColor test per list screen (Search, Recent, picker, card related rows) that finds the `selBg` sequence and checks that the styled part is `inner` cells wide.

### INFO-1 — `rowMark` has two meanings, and user data can carry it

- **Category**: Maintainability / correctness (edge case)
- **File**: `internal/tui/search.go:422-426`, `internal/tui/view.go:270`, `internal/tui/view.go:299-306`, `internal/tui/sanitize.go:91`
- **Problem**: The doc comment says "a zero-width mark at the start of a list row", but `helpBody` also uses it for the section title, an empty line and the key rows, which are not list rows. Its real meaning is "pre-laid line: no wrap, no margin". `sanitize` keeps U+2063 (it is a format character, not a control), so API text can start a body line with it: a card summary that starts with U+2063 loses its margin space (`│summary words…`), and a hit title with U+2063 sends the character to the terminal (invisible in most terminals). The frame test's leak check passes only because its fixtures have no U+2063.
- **Recommendation**: Rename it (for example `preLaid`) and update the doc comment for both uses. Either drop U+2063 in `sanitize`, or replace the in-band mark with a typed body line (for example a `[]bodyLine{text string; preLaid bool}` from the screen renderers).

### INFO-2 — The full help fits at 80×24 with one spare row and cannot scroll

- **Category**: Correctness (future risk)
- **File**: `internal/tui/view.go:292-308`, `internal/tui/keys.go:121`
- **Problem**: 19 bindings + title + blank line = 21 lines in 22 body rows. One more binding plus a second section (phase 5 adds sections to other screens) would cut the last keys silently with no scroll and no position.
- **Recommendation**: Add a test that the full help fits the body at 80×24, so a new binding fails the test instead of being cut.

### INFO-3 — The help section rule touches the right frame edge; the mockups leave one space

- **Category**: Spec compliance (visual, minor)
- **File**: `internal/tui/view.go:300`
- **Problem**: `sectionTitle("Keys", m.width-3, …)` fills to the last inner cell (`│ Keys ───…───│`). Every section title in the design mockups (Card, Status) ends one cell before the frame (`│ Summary ───…─── ┃`). FR-014 says "to the frame", so this is possible, not certain.
- **Recommendation**: Use `m.width-4`, so all section titles in phase 5 can share one width rule, or record the choice in `ui-visual.md`.

### INFO-4 — Hints are dropped from the end, so `? help` and `q quit` go first

- **Category**: Spec compliance (minor)
- **File**: `internal/tui/view.go:227-238`
- **Problem**: When the position text arrives in phase 5, a long position can drop the last hints, which are always `? help` and `q quit` (the Card mockup already shows `q quit` gone next to `top · 60%`). `cli.md` gives no drop order for hints, and the old code also cut the end, so this is no contract break. It does hide the help key that FR-050 of feature 014 relies on.
- **Recommendation**: Decide the drop order before phase 5 (for example, drop screen hints before `? help`) and write it in `ui-visual.md`.

### INFO-5 — The selected row title is not bold

- **Category**: Spec compliance (minor)
- **File**: `internal/tui/theme.go:138`, `internal/tui/search.go:440`
- **Problem**: FR-015 and "Shared parts" ask for a bold title on the selected row. `selRow` is only the background, and `listRow` has no title part. Possibly planned with the phase 5 column layouts, as for `selDim`, but no task names it.
- **Recommendation**: Name it in a phase 5 task (T020–T027) together with `selDim`, or bold the title in `listRow` now.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- Known and accepted, not reported: column layouts, type glyphs, meters, day rules, section titles on screens, Card scrollbar and Status sections (phase 5, T020–T027); `selDim` not used yet; phase 2 INFO-2 (inner style resets clear `fg`, planned for T018); profile and `NO_COLOR` work (phase 4); T013 changed the T009 L7 check to `│ ▌` with one margin space; untracked `untitled.md` and `docs/design/panel-visual*` are not part of this work.

## Fix status

- CRITICAL-1, WARNING-1, WARNING-2 and INFO-1 are fixed before the phase squash: `listRow` fits
  every row to the full inner width, card related rows are not wrapped again, `▌` is `accent`,
  sanitize drops U+2063, and new tests cover the TrueColor selected row, the card line count on
  `tab` and the row mark in API text.
- INFO-2 to INFO-5 stay open; INFO-5 (bold selected title) belongs to phase 5.

REVIEW_RESULT: critical=1 warning=2 info=5
