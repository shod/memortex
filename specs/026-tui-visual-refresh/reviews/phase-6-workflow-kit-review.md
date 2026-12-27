# Code Review: Phase 6 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `6132886` T028, `66ab49d` T029,
  `10bc819` T030)
- **Base**: `026-tui-visual-refresh` (`26b4277`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T028–T030
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Design source**: `docs/design/tui-visual.md` "Glyphs"; `spec.md` FR-032, FR-033, FR-042,
  SC-001; `research.md` R4, R8; `data-model.md` "Glyph set"

## Changed files

| File | Change |
|---|---|
| `internal/tui/view_wide_test.go` | New: width check on Search, Recent and Card with the wide fixture at 80×24 and 100×30 (no color and TrueColor); CJK cut with `…`; golden test; ASCII glyph test on Search and Status with a `tea.ColorProfileMsg` (NoTTY and TrueColor). |
| `internal/tui/testdata/api/wide.json` | New hit 604 with a long CJK title (`decision`); Card summary and keywords get CJK text and an emoji. |
| `internal/tui/testdata/search_wide.golden`, `card_wide.golden` | New golden files (Search + Recent, Card) at 80×24, no color. |

No production file changed. T030 says no renderer pads or cuts display text with `len()` or a
`fmt` width verb; a grep of `internal/tui/*.go` confirms it (`len` counts items only; `fmt` widths
are absent).

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 0 |
| WARNING | 2 |
| INFO | 6 |

Verified with probe tests in a scratch copy of HEAD (`git archive`; no project file changed):

- **The phase tests pass** (`go test ./internal/tui/`).
- **The tests are not trivial**: a mutation of `fitLine` that pads by rune count makes
  `TestWideLineWidth`, `TestWideLineWidthTrueColor` and `TestWideGolden` fail.
- **Wide text on every screen**: Search, Recent, Card and Status with long CJK, Hangul, emoji with
  VS16 (`❤️`), ZWJ sequences (`👨‍👩‍👧`), flags (`🇯🇵`), ambiguous-width text (`± → ①`) and combining
  marks in titles, projects, summary, keywords, atoms, entities, Related, Source, the Status
  version and a warning: every line has the window width at 80×24, 81×24, 83×25, 99×30,
  101×31 and 120×40, in NoTTY and TrueColor; no `U+FFFD`. The Card title and summary wrap CJK text
  correctly; the keyword chip is cut with `…`.
- **Pickers and help**: the Search and Recent project pickers with CJK and ZWJ options and the help
  screen keep the window width (see INFO-5 for the cut picker row).
- **ASCII mode on Card and Status**: every glyph of the set is replaced (`*`, `o`, `#`, `.`, `-`,
  `!`, `>`), also `●` → `*` on Status. The code is correct; the test does not check it (WARNING-2).
- **Recent order in `search_wide.golden`**: not a grouping or sort bug. `groupByDay`
  (`feed.go:36`) sorts newest first, and the test clock is `2026-11-08 12:00 +01:00`
  (`helpers_test.go:385`). Hit 601 is dated `2026-11-10`, two days after the clock, so its group
  is correctly first, above `today`. The fixture date is in the future (INFO-1).

## Findings

### WARNING-1 — The wide-character tests do not cover Status and 120×40 (SC-001)

- **Category**: Test quality / spec compliance (SC-001, FR-042)
- **File**: `internal/tui/view_wide_test.go:30`, `internal/tui/view_wide_test.go:70`
- **Problem**: SC-001 asks for 100% full-width lines "in all four screens at 80×24 and at 120×40,
  also with emoji and CJK titles". `wideSizes` is 80×24 and 100×30, and `wideScreens` has only
  Search, Recent and Card; Status never gets wide text (version, warning source, kind, message).
  `TestFrameLineRules` covers 120×40 only with ASCII text. Also both sizes give an odd title
  column (29 and 49 cells), so a CJK cut always ends exactly at the column end; the branch with a
  one-cell gap before `PROJECT` (`view_wide_test.go:213`, `projCol-2`) is never hit. The probe
  shows the code is correct, so this is a coverage gap, not a bug.
- **Recommendation**: Set `wideSizes` to `{80,24}, {81,24}, {120,40}` (81 gives an even title
  column). Add a `status` entry to `wideScreens` with a CJK warning message and source, built with
  `statusScreenModel`.

### WARNING-2 — The ASCII test does not check the `on` glyph `●` on Status

- **Category**: Test quality (FR-033, data-model "Glyph set")
- **File**: `internal/tui/view_wide_test.go:259`, `internal/tui/view_wide_test.go:296`
- **Problem**: FR-033 lists `●` among the glyphs ASCII mode replaces, and Status draws it three
  times (`● running`, `● on`, `● N failures`, `status.go:162`, `:259`, `:281`). `unicodeGlyphs`
  leaves out `●` because the header `● connected` keeps it, and `wantASCII["status"]` asks only for
  `#`. A mutation that hard-codes `"●"` in place of `th.glyphs.on` in `status.go` passes the whole
  `internal/tui` test suite. The `-` (paused) and `!` (warning) fallbacks are not asserted either.
- **Recommendation**: Check the body lines only (`lines[1:len(lines)-1]`) for `●` in addition to
  `unicodeGlyphs`. Extend `wantASCII["status"]` to `{"#", "* running", "* on", "- paused", "! "}`.

### INFO-1 — The wide fixture has dates after the test clock

- **Category**: Test data
- **File**: `internal/tui/testdata/api/wide.json:3`, `internal/tui/testdata/search_wide.golden:29`
- **Problem**: Hit 601 (and the Card) is dated `2026-11-10`, but `testNow` is `2026-11-08`. The
  Recent golden part shows a future day group above `today`, which a reader takes for a sort bug.
  The `age_days` values (6, 8, 15, 17) assume a clock near `2026-11-16` and do not match the dates
  either. The `yesterday` heading is not shown.
- **Recommendation**: Move the dates to or before the clock (for example 601 on `2026-11-08`, 602
  on `2026-11-07`), fix `age_days`, and regenerate `search_wide.golden`.

### INFO-2 — One check in `requireCutCJK` can never fail

- **Category**: Test quality
- **File**: `internal/tui/view_wide_test.go:176`
- **Problem**: The row comes from `lineWith(lines, "検索の設計と実装のメモ検索")`, so
  `strings.Contains(plain, "検索の設計")` is always true and the `&&` condition is always false.
  The `▸` prefix is not a glyph of the set (the selected marker is `▌`).
- **Recommendation**: Remove the check, or replace it with a check that the text before `…`
  starts with the fixture title prefix.

### INFO-3 — Card wrap and cut of CJK text have no test

- **Category**: Test quality (FR-032)
- **File**: `internal/tui/testdata/api/wide.json:8`
- **Problem**: The Card title and summary in the fixture fit on one line, so `wrapPlain` with CJK
  (title and summary wrap) and the cut of a wide keyword chip are not tested. The probe shows they
  work at 80 and 81 columns.
- **Recommendation**: Give the fixture Card a CJK title and summary longer than the inner width,
  and assert the wrapped lines in `card_wide.golden`.

### INFO-4 — The width check uses the same width table as the renderer

- **Category**: Test quality (possible)
- **File**: `internal/tui/view_wide_test.go:101`, `internal/tui/view_wide_test.go:151`
- **Problem**: Both the renderer (`lipgloss.Width`, `ansi.Truncate`) and the test
  (`ansi.StringWidth`) use `x/ansi` grapheme widths, so a sequence that the library and the
  terminal measure differently passes. The probe shows `❤️` (VS16), `👨‍👩‍👧` (ZWJ) and `🇯🇵` count
  as 2 cells; conhost and some terminals draw VS16 emoji as 1 cell and ZWJ families as up to 6.
  Ambiguous text in titles (`± → ①`) counts as 1 cell, but a CJK-locale terminal draws 2; ASCII
  mode replaces only the glyph set (R4), not title text. The golden file pins only emoji without
  VS16 and plain CJK.
- **Recommendation**: Add one golden case with a known width for a VS16 emoji and a ZWJ sequence,
  so a library update that changes their width shows in a diff. Document in research R4 that
  ambiguous characters in API text are out of scope.

### INFO-5 — A cut picker option touches the right frame edge

- **Category**: Visual consistency (possible; not changed in this phase)
- **File**: `internal/tui/search.go:442`, `internal/tui/search.go:448`
- **Problem**: `listRow` fits the option to `m.width-2`, so a long project name (CJK in the probe)
  ends `…│` with no space before the frame. Other cut rows keep one space (phase 5 WARNING-1 fixed
  this in `cardRow`).
- **Recommendation**: Fit the option text to `m.width-3` in `listRow`, as `cardRow` does.

### INFO-6 — The ASCII test sets the fields by hand, not through Main

- **Category**: Test quality (possible)
- **File**: `internal/tui/view_wide_test.go:277`
- **Problem**: The test sets `m.ascii` and `m.theme` directly, the way `main.go:83-84` does. The
  `tea.ColorProfileMsg` path (`model.go:352`) is covered for NoTTY and TrueColor, and `asciiMode`
  has its own test, but no test checks the wiring in `Main` from the environment to the model.
  Recent and Card in ASCII mode are not checked (the probe shows they are correct).
- **Recommendation**: Optional: build the model through the same helper `Main` uses with
  `MEMORTEX_TUI_ASCII=1` in `getenv`, and add Card (pinned, importance) to `asciiScreens`.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- Known and accepted, not reported: the golden files are no-color plain text; the frame glyphs
  (`╭ ─ │ ┃ ╌`) are not in the ASCII glyph set by design; untracked `untitled.md` and
  `docs/design/panel-visual*` are not part of this work.

## Fix status

- WARNING-1, WARNING-2, INFO-1, INFO-2 and INFO-5 are fixed before the phase squash. The wide tests
  cover Status and the sizes 80×24, 81×24 and 120×40; the ASCII test checks the body glyphs (a
  hard-coded `●` now fails it); the fixture dates are at or before the test clock; `listRow` keeps
  one space before the right frame edge, with `TestWidePickerOptionKeepsSpace`.
- INFO-3, INFO-4 and INFO-6 stay open.

REVIEW_RESULT: critical=0 warning=2 info=6
