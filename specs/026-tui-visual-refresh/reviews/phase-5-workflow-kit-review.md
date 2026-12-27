# Code Review: Phase 5 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `19bf32a` T020, `8609060` T021,
  `7d112ef` T022, `26c7d90` T023, `3810c58` T024, `11eea1b` T025, `e6b81af` T026, `b28fb83` T027)
- **Base**: `026-tui-visual-refresh` (`32a7acf`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T020–T027
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Design source**: `docs/design/tui-visual.md` "Screens"; `spec.md` FR-015…FR-029; `research.md`
  R5–R7; `contracts/ui-visual.md` "Screen rules"

## Changed files

| File | Change |
|---|---|
| `internal/tui/search.go` | Query box, filter chips, dim column header, `hitRow` with fixed columns, score meter, `typeCell`, `+ N more` line; `listRoom`/`hitRows` take the box, the header and the more line into account. |
| `internal/tui/feed.go` | `feedHeader` (project chip, `N cards`), `dayHeading` with a `╌` rule, `feedRow` with fixed columns; `nonEmpty` removed. |
| `internal/tui/card.go` | Card text redrawn: bold title with `◆ pinned`, meta line with importance meter, sections Summary, Atoms, Related, Source; 13-cell label column (`labelRows`), keyword chips (`flowItems`), `relatedRow`; viewport takes the whole body. |
| `internal/tui/view.go` | Right frame edge as the Card scrollbar (`scrollThumb`); help position for Search (`N/M`), Recent (`N/M`) and Card (`top`/`NN%`/`end`). |
| `internal/tui/status.go` | State line, sections Pipeline, Interfaces, Warnings N / Info; `statusRows` with a 15-cell label column; `carderText`, `apiText`, `mcpText`, `infoRows`, `warningRows`; `mcpFailuresText` returns count and last failure separately. |
| `internal/tui/frame.go` | New `filledBoxes` (queue meter). |
| `internal/tui/view_screens_test.go`, `view_scrollbar_test.go`, `frame_test.go` | New screen tests (score meter, glyphs, `+ N more`, day rule, dash, pinned, meta, sections, chips, queue, carder, mcp), scrollbar tests, `TestFilledBoxes`. |
| `internal/tui/*_test.go` (card, status, status_extra, status_info, review_phase3) | Label expectations moved to the new screen texts. |
| `internal/tui/testdata/*.golden` | Regenerated for the new screens. |

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 1 |
| WARNING | 4 |
| INFO | 5 |

Verified with probe tests in a scratch copy of HEAD (`git archive`; no project file changed):

- **L1 in all profiles**: Search, Recent, Card, Status, and Status with MCP failures and a long
  warning, at 80×24 and 120×40, in TrueColor, ANSI256, ANSI, Ascii and NoTTY: every line has the
  window width.
- **No-color mode**: no `\x1b` in Ascii and NoTTY on any screen. Bold through `Inherit` adds no
  escape code without color.
- **Selection background**: in TrueColor the selected rows of Search, Recent and Card Related keep
  `48;2;38;48;74` after every inner reset up to the right frame edge (`reapplyStyle` in `listRow`
  works for the new styled columns). Search and Recent titles are bold (`1;…`); see CRITICAL-1 for
  Card.
- **Cell width**: the new code cuts every column with `fitLine`, `rightAlign` or `ansi.Truncate`.
  No `len()` or `fmt` width verb measures display text (`len` is used only for counts and the
  rune index of the cursor).
- **Behavior kept**: search paging (`+ more` key, list scroll), pickers on Search and Recent,
  `(stale)` marks, the `i` info toggle (replaces the Warnings section), related selection over
  related and marked ids, exchange lines (header in `exchange`, details indented, `warning:` lines
  in `warn`), warnings `… and N more`, Recent `more` line.
- **Golden files vs mockups**: Search, Recent, Card and Status match the mockups apart from the
  accepted differences (header and `+ N more` column, single-word Card position) and sample data
  (day label format of feature 023, column widths). `status_mcp_failures.golden` and
  `search_empty.golden`: see WARNING-1, WARNING-2 and INFO-1.
- **Test label changes (T021–T026)**: the changed expectations check the same facts with the new
  labels; `importance ■■■■□` and `origin`/`cloudpc` on one line are stronger than before. One
  check depends on the fixture count; see INFO-5.

## Findings

### CRITICAL-1 — The selected Related row on Card has no bold title

- **Category**: Spec compliance (FR-015)
- **File**: `internal/tui/card.go:549`, `internal/tui/card.go:514`
- **Problem**: `relatedRow` renders the title with `fg` = `selText` when the row is selected, without
  `title` (bold). The TrueColor probe shows `\x1b[38;2;213;216;223;48;2;38;48;74mRelated 3-1` with
  no `1;`, while Search and Recent give `\x1b[1;…`. The marked-id rows (`Card #id`) go through
  `listRow` with plain text, so they are not bold either. FR-015 says the selected row MUST have a
  bold title. The no-color golden file and the Search-only color test cannot see this.
- **Recommendation**: In `relatedRow` use a `title` style as `hitRow`/`feedRow` do
  (`th.selText.Inherit(th.title)` when selected) for the title column; render the `Card #id` text
  with the same style when selected. Add a TrueColor assert that the selected Related row contains
  `\x1b[1;`.

### WARNING-1 — Cut Status and Card rows touch the right frame edge

- **Category**: Correctness / visual consistency (FR-031, design mockups)
- **File**: `internal/tui/card.go:344` (`cardRow`); visible in
  `internal/tui/testdata/status_mcp_failures.golden:12`
- **Problem**: `cardRow` fits `" "+content` to `m.width-2`, so content may use `width-3` cells,
  but the layout width `cardWidth()` is `width-4`. Any row whose value is not wrapped (the `mcp`
  value, a long `api` reason, the carder text, warning rows, info rows) is cut at the last inner
  cell: `11:…│`, and the probe shows `very …│` for a long warning. Every other line keeps one space
  before `│`, and the old status cut (`room = width-4`) kept it too.
- **Recommendation**: Cut the content to `cardWidth()` before the padding, for example
  `fitLine(" "+truncate(content, m.cardWidth()), m.width-2)` in `cardRow`, or call `fitLine` with
  `cw` in `statusRows` and `warningRows`. Add a test that a long warning row ends with `… │`.

### WARNING-2 — At 80 columns the MCP line shows no error and no full time

- **Category**: Spec compliance (FR-029, research R5 "keep every content line")
- **File**: `internal/tui/status.go:200`, `internal/tui/status.go:274-286`
- **Problem**: `mcpText` puts the count and the whole `last: <tool> at <time> — <error>` in one value
  and does not wrap it. At 80×24 the line is cut at `2026-11-08 11:…`, so the error text
  (`daemon unreachable`) and the minutes are lost. The old layout showed `daemon un…`. FR-029 asks
  for the count "with the last failure", and the error is the part the user needs. Other long
  values on this screen (`syncing`, `exchange`) already wrap to the value column with `plain`.
- **Recommendation**: Pass the count as the first value and the `last: …` text, wrapped with
  `wrapPlain(last, vw)` and rendered `dim`, as continuation values of `statusRows("mcp", …)`. Then
  update `status_mcp_failures.golden` and check `daemon unreachable` in `TestScreensStatus`.

### WARNING-3 — Card shows the old scrollbar and position while a card loads

- **Category**: Correctness (FR-026, research R7)
- **File**: `internal/tui/view.go:285-286`, `internal/tui/view.go:45`, `internal/tui/view.go:274`
- **Problem**: `hasCardScrollbar` is true on the Card screen also when `m.card.card == nil`, and
  `loadCard` does not reset the viewport. The probe (a long card at the end, then `loadCard` of
  another id) shows `Loading card…` with the thumb at the bottom of the edge and `end` in the help
  line. The same happens when the body shows a connection message instead of the card. The
  position belongs to the previous card.
- **Recommendation**: Return false from `hasCardScrollbar` when `m.card.card == nil` (and when
  `bodyText` does not show the card); or clear the viewport content in `loadCard`. Add a test:
  after `loadCard` the edge is all `│` and the help line has no position.

### WARNING-4 — Selected rows lose the type color of the glyph

- **Category**: Spec compliance (FR-016), visual
- **File**: `internal/tui/search.go:537`
- **Problem**: `typeCell` sets `glyphStyle = th.selDim` for a selected row, so `◆`, `○` and `▲` are
  drawn in `selDim` (`38;2;169;176;194`) on Search, Recent and Card Related. FR-016 says a type
  MUST show its glyph in its color (decision `warn`, note `path`, fix `bad`); FR-015 maps only
  `dim` text to `selDim`. The selected row, the one the user looks at, is the only row without the
  type color.
- **Recommendation**: Keep the glyph color in the selected row: render the glyph with
  `glyphStyle.Inherit(th.selRow)` (color plus selection background), and keep `selText` for the
  name. Add a TrueColor assert for the glyph color in the selected row.

### INFO-1 — The empty Search state repeats the query and the filters

- **Category**: Maintainability / visual
- **File**: `internal/tui/search.go:327-329`, `internal/tui/testdata/search_empty.golden:8-9`
- **Problem**: `Query: …` and `Project: all projects   Type: all types` come from feature 014
  (T018). `specs/014-tui/contracts/cli.md` asks only for `No cards found.` with the query and
  filters kept; the query box and the chips now show both. The lines use other words than the
  chips (`all projects` vs `all`). They are not required, but they do show the last searched
  values (`s.last`), which can differ from the box after an edit.
- **Recommendation**: Keep only `No cards found.`, or keep the lines and say in a comment that
  they show the searched values. No test depends on them except the golden file.

### INFO-2 — Card stale mark and contradiction lines differ from research R5

- **Category**: Spec compliance (research R5, minor)
- **File**: `internal/tui/card.go:464`, `internal/tui/card.go:467`, `internal/tui/card.go:470`
- **Problem**: R5 places `(stale)` after the title in `dim`; the code puts it at the end of the
  meta line. R5 gives `Superseded by` / `Conflicts with` a `warn` label and `dim` ids; the code
  renders the whole line in `warn`.
- **Recommendation**: Move the stale mark to the first title row (inside `tw`), and render the ids
  with `th.dim`.

### INFO-3 — The Search chips do not sanitize the filter values

- **Category**: Robustness (possible)
- **File**: `internal/tui/search.go:593`
- **Problem**: `chipsLine` writes `s.project` and `s.typ` as they are; `feedHeader` passes the
  project through `sanitize`, and the picker sanitizes the options only when it draws them. The
  old filter line had the same gap, so this is not new, but the two headers now differ.
- **Recommendation**: Wrap both values with `sanitize`, as `feedHeader` does.

### INFO-4 — `1 results` and `1 cards`

- **Category**: Text
- **File**: `internal/tui/search.go:569`, `internal/tui/feed.go:387`
- **Problem**: The count has no singular form; `mcpFailuresText` already has one.
- **Recommendation**: Use `result`/`card` for a count of 1.

### INFO-5 — Test gaps after the label changes

- **Category**: Test quality
- **File**: `internal/tui/status_info_test.go:57`, `internal/tui/view_profile_test.go:82`
- **Problem**: The negative check `strings.Contains(v, "Warnings 1")` passes trivially if the
  fixture count changes; the old `warnings:` matched any count. The color profile test covers only
  Search, so selected rows on Recent and Card and the Status colors (warn title, bad bold count)
  have no color test; CRITICAL-1 and WARNING-4 pass all tests.
- **Recommendation**: Check `"Warnings "` in the info toggle test. Extend `TestViewColorProfiles`
  (TrueColor) to Recent, Card (selected Related row: bold, `selBg` to the edge) and Status.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- Known and accepted, not reported: the TITLE header and `+ N more` start in the row title column;
  `+ N more` counts hits below the visible rows (the API has no total); the Card help position is
  one word (`top` / `NN%` / `end`, research R7); wide characters and ASCII mode tests are phase 6;
  untracked `untitled.md` and `docs/design/panel-visual*` are not part of this work.

## Fix status

- CRITICAL-1, WARNING-1 to WARNING-4, INFO-1, INFO-3, INFO-4 and INFO-5 are fixed before the phase
  squash. Each fix has a test in `internal/tui/review_phase5_fix_test.go`; the tests fail on the
  code before the fix. The golden files `search_empty.golden` and `status_mcp_failures.golden`
  are regenerated.
- INFO-2 (`(stale)` position and link label colors on Card) stays open.

REVIEW_RESULT: critical=1 warning=4 info=5
