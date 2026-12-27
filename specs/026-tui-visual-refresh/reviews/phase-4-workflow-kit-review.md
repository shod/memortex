# Code Review: Phase 4 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `f103965` T017, `fc89d09` T018, `b6a66d8` T019)
- **Base**: `026-tui-visual-refresh` (`5ff8821`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T017, T018, T019
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Design source**: `docs/design/tui-visual.md` "Color roles"; `spec.md` FR-001…FR-005; `research.md` R1; `contracts/ui-visual.md` "Color roles"

## Changed files

| File | Change |
|---|---|
| `internal/tui/view_profile_test.go` | New: Search with hits at 80×24 for TrueColor, ANSI256, ANSI and NoTTY; frame and `selBg` codes, ANSI reverse video and no background, no escape in NoTTY, window width on every line. |
| `internal/tui/theme_test.go` | New `TestThemeBackgroundOnlyOnAllowedStyles` (reflection over all theme styles) and `TestReapplyFgAfterInnerReset`. |
| `internal/tui/view.go` | `bodyLines` passes each wrapped line through the new `reapplyFg`, which puts the `fg` opening sequence after every `\x1b[m` and `\x1b[0m`. |
| `internal/tui/main.go`, `model.go` | `noColor` flag from `NO_COLOR` (set and not empty); `Update` ignores `tea.ColorProfileMsg` when it is set. |
| `internal/tui/main_test.go`, `model_test.go` | Flag from the environment (`"1"` and `""`); plain view with `noColor` after a TrueColor profile message. |

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 0 |
| WARNING | 3 |
| INFO | 4 |

Verified with a probe test in a scratch copy of HEAD (no project file changed):

- **Reset forms**: Lip Gloss v2.0.6 emits only `\x1b[m`. Search, Recent, Card and Status at 80×24 and 120×40 in TrueColor, ANSI256 and ANSI have no `\x1b[0m` and no combined `\x1b[0;…m` reset. `reapplyFg` therefore covers every reset that reaches it today (see INFO-1).
- **No double insert, no corruption**: the two replacements are disjoint (the inserted `fg` open contains neither reset form), so a reset is never processed twice. The `fg` open is a pure SGR with no width.
- **Wrap**: a styled span that crosses a wrap point keeps its color on the next line, and plain text after it gets `fg`. Every wrapped part is ≤ `w-2` cells; extra `fg` opens (for example `\x1b[38;2;213;216;223m\x1b[38;2;213;216;223meta`) are harmless.
- **No-op without color**: NoTTY and Ascii `fg` render no sequence; ANSI-16 `fg` is `lipgloss.NewStyle()` (role `fg` = default fg), so the line stays byte-identical. ANSI256 inserts `\x1b[38;5;253m`.
- **selRow and tabActive**: not touched. List rows (rowMark lines) skip `reapplyFg`, and the tab line is built by `topLine`. See WARNING-1 and WARNING-2 for what this leaves open.
- **L1**: every line has the window width on the four screens, at both sizes, in all three color profiles.
- **ANSI-16 selected row**: the row uses `\x1b[7m` and no background code; the active tab keeps its accent background, which FR-004 allows. See WARNING-3 for the marker glyph.
- **NO_COLOR**: `getenv("NO_COLOR") != ""` matches the no-color.org rule (set and not empty). `newTheme` is called only in `newModel`, `Main` (NoTTY) and the guarded `ColorProfileMsg` branch, so no other path brings colors back.
- **FR-004**: no style except `tabActive`, `selRow`, `chip` and their source roles `selBg` and `chipBg` sets a background, in all four profiles.

## Findings

### WARNING-1 — List rows and help rows never get the `fg` color

- **Category**: Spec compliance (FR-001, FR-002, design "Color roles")
- **File**: `internal/tui/view.go:271-273`, `internal/tui/search.go:440`, `internal/tui/search.go:446`
- **Problem**: `bodyLines` returns rowMark lines as they are, so neither `fg` nor `reapplyFg` applies to them. In TrueColor the probe shows `\x1b[38;2;213;216;223m> sqlite` for the query line but `Card 02  alpha  decision …` with no color for the unselected hit rows, and the selected row text has `selBg` but no `fg`. The design gives `fg` = `#D5D8DF` / 253 for "body text, values", so list rows, picker rows, card related rows and the plain parts of help rows show in the terminal default color, next to body text in `fg`. T018 fixed the reset problem only for wrapped lines.
- **Recommendation**: Apply `fg` to pre-laid rows too: in `listRow`, render the unselected text as `m.theme.fg.Render(reapplyFg(text, m.theme.fg))` and the selected text with `m.theme.fg.Inherit(m.theme.selRow)`; or do it once in `bodyLines` for rowMark lines (before `fitLine`, so the width does not change). Add a TrueColor assert that an unselected hit row contains the `38;2;213;216;223` sequence.

### WARNING-2 — The selected row loses its background after any inner styled part

- **Category**: Correctness (latent; the same reset problem as T018)
- **File**: `internal/tui/search.go:446`
- **Problem**: `m.theme.selRow.Render(fitLine(text, …))` has the same flaw that `reapplyFg` fixes for `fg`: an inner reset ends the background. The probe gives `\x1b[48;2;38;48;74ma \x1b[38;2;122;162;247mx\x1b[m b\x1b[m`, so `b` and the padding after it lose `selBg`. Today the row text is plain, so nothing shows. Phase 5 puts type glyphs, `selDim` labels and meters into the row (T020–T027), and then the FR-015 rule "selection background across the full inner width" breaks.
- **Recommendation**: Generalize `reapplyFg` to any style (for example `reapplyStyle(s string, st lipgloss.Style)`) and use it for the selected row text (`selRow`, and `fg` together with it). Add a TrueColor test with a styled part inside the selected row that checks `48;2;38;48;74` is active up to the right edge.

### WARNING-3 — On ANSI-16 the `▌` marker is drawn inverted

- **Category**: Spec compliance (design "Color roles" / "Glyphs": `▌` in `accent`), visual
- **File**: `internal/tui/search.go:444`
- **Problem**: `accent.Inherit(selRow)` gives `\x1b[7;94m▌` on ANSI-16. Reverse video swaps the colors, so the cell background becomes bright blue and the half block is drawn in the terminal background color. The user sees a dark left half and a blue right half, not a blue left bar, and the dark half also breaks the reversed row band. `TestViewColorProfiles` checks only that the row has reverse video, so it does not see this.
- **Recommendation**: On ANSI-16 draw the glyph with `accent` only (no reverse), or with `selRow` only (no accent); keep the TrueColor and 256 path as it is. Add a check in the ANSI case of `TestViewColorProfiles` for the exact SGR before `▌`.

### INFO-1 — `reapplyFg` matches only two literal reset forms

- **Category**: Robustness (possible)
- **File**: `internal/tui/view.go:297-299`
- **Problem**: A combined reset such as `\x1b[0;1m` or `\x1b[;1m` stays unhandled (the probe gives `a\x1b[0;1mb` unchanged). Lip Gloss v2.0.6 does not emit it today, but a dependency update or a hand-built sequence could, and then the text after it silently loses `fg`.
- **Recommendation**: Either match SGR sequences with a regexp and insert the open after any sequence whose first parameter is empty or `0`, or write the assumption ("Lip Gloss emits only `\x1b[m`") in the doc comment with a test that fails when a view contains another reset form.

### INFO-2 — No view-level test covers the `reapplyFg` call in `bodyLines`

- **Category**: Test quality
- **File**: `internal/tui/theme_test.go:290-311`, `internal/tui/view_profile_test.go:78-142`
- **Problem**: `TestReapplyFgAfterInnerReset` calls the helper directly, and `TestViewColorProfiles` does not look at the body `fg`. If the call at `view.go:275` is removed, all tests stay green. There is also no ANSI256 case for the helper.
- **Recommendation**: Add a TrueColor view case with a body line that has an inner styled part (for example the "Card not found." line or the status body) and check that the text after it starts with the `fg` sequence.

### INFO-3 — `reapplyFg` renders the `fg` style once per body line

- **Category**: Performance (minor)
- **File**: `internal/tui/view.go:275`, `internal/tui/view.go:293`
- **Problem**: `fg.Render("x")` runs for every body line on every frame. The cost is small, but the value depends only on the theme.
- **Recommendation**: Compute the open sequence once in `newTheme` (for example a `fgOpen string` field) and pass it to the helper.

### INFO-4 — The background test uses `unsafe` and a wider allow list than the task

- **Category**: Maintainability
- **File**: `internal/tui/theme_test.go:265-286`
- **Problem**: The test reads unexported fields with `reflect.NewAt` and `unsafe.Pointer`. T018 names `tabActive`, `selRow` and `chip`; the test also allows `selBg` and `chipBg` (correct, they are their sources, but not written in the task). The test also does not check `Reverse`, so a reverse-video style outside the selected row would pass.
- **Recommendation**: Keep it, but add one comment line on why `selBg`/`chipBg` are allowed, and also flag `GetReverse()` on non-allowed styles.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- Known and accepted, not reported: screen layouts, chips, meters and glyphs on screens (phase 5); Bubble Tea already sends an Ascii profile when `NO_COLOR` is set (the `noColor` flag is an explicit guard); untracked `untitled.md` and `docs/design/panel-visual*` are not part of this work.

## Fix status

- WARNING-1 to WARNING-3, INFO-1 and INFO-2 are fixed before the phase squash: list and help rows
  use `fg`, `reapplyStyle` re-opens `fg` or `selText` after every reset form (`\x1b[m`,
  `\x1b[0m`, `\x1b[0;…m`), the ANSI-16 `▌` uses `gutterSel` (accent, no reverse), and new tests
  cover each fix, including a view-level test of the `bodyLines` reapply through `layoutBody`.
- INFO-3 and INFO-4 stay open.

REVIEW_RESULT: critical=0 warning=3 info=4
