# Code Review: Phase 2 — 026-tui-visual-refresh

- **Scope**: `git diff 026-tui-visual-refresh...HEAD` (commits `e6bf848` T003, `20642a9` T004, `fc84925` T005, `13ffc76` T006, `433bc0a` T007, `a2d9cd1` T008)
- **Base**: `026-tui-visual-refresh` (`8af785c`)
- **Feature**: `specs/026-tui-visual-refresh`
- **Tasks**: T003, T004, T005, T006, T007, T008
- **Rules skills**: none configured (`.claude-project.json` → `review.rules` is absent)
- **Design source**: `docs/design/tui-visual.md` "Color roles" and "Glyphs"; `research.md` R1, R3, R4, R6, R7; `data-model.md`

## Changed files

| File | Change |
|---|---|
| `internal/tui/theme.go` | New: `theme` (13 role styles + 6 derived styles + glyph set), `roleColors`, `newTheme`, `glyphsFor`, `asciiMode`, `typeGlyph`. |
| `internal/tui/theme_test.go` | New: 39 role × profile cases, ANSI-16 special cases, no-color profiles, derived styles, glyph sets, `asciiMode`, `typeGlyph`. |
| `internal/tui/frame.go` | New: `fitLine`, `meter`, `boxes`, `sectionTitle`, `rowGutter`, `chip`, `scrollThumb`, `rightAlign`. |
| `internal/tui/frame_test.go` | New: tests for all frame helpers (wide chars, styled text, meters, thumb). |
| `internal/tui/view.go` | `truncate` now calls `ansi.Truncate`; `styles` uses moved to theme roles. |
| `internal/tui/model.go` | Field `theme theme` and `ascii bool`; `newModel` uses the NoTTY theme; `tea.ColorProfileMsg` rebuilds the theme and re-lays the card. |
| `internal/tui/main.go` | Start theme `newTheme(colorprofile.NoTTY, asciiMode(os.Getenv))`. |
| `internal/tui/model_test.go` | New `TestColorProfileMsgRebuildsTheme`. |
| `internal/tui/card.go`, `feed.go` | `m.styles.X` → `m.theme.X`. |
| `internal/tui/styles.go` | Deleted. |

## Summary

| Severity | Count |
|---|---|
| CRITICAL | 0 |
| WARNING | 1 |
| INFO | 5 |

Verified against the design and the contract:

- All 13 roles × 3 profiles in `theme.go:82-94` match `docs/design/tui-visual.md` "Color roles" exactly (hex, 256 index, 16 index).
- ANSI-16 special cases: `fg` has no foreground, `chipBg` has no background, `selBg`/`selRow` use reverse video and no background (`theme.go:139-143`). `bad` uses 9, `selDim` uses 7, as in the design.
- `Ascii` and `NoTTY` give fully empty styles, derived styles included (`theme.go:104-106`), so golden files stay plain (FR-005).
- `asciiMode` checks `MEMORTEX_TUI_ASCII=1` first, then the first non-empty of `LC_ALL`, `LC_CTYPE`, `LANG` in this order, and stops at that first non-empty value (R4). The test covers "LC_ALL en wins over LANG zh".
- Glyph sets match `data-model.md` "Glyph set"; frame and connection glyphs are not in the set, as required.
- `truncate` keeps the `w <= 0` guard and the name; `ansi.Truncate(s, w, "…")` gives the same result as the old rune loop for `w = 1` (`"…"`), and keeps escape sequences whole.
- `tea.ColorProfileMsg`: Bubble Tea v2.1.1 sends it at start (after `colorprofile.Detect`, so `NO_COLOR` gives `Ascii` → no-color theme) and again on an `RGB`/`Tc` capability upgrade. `Update` rebuilds the theme with the stored `ascii` flag and calls `layoutCard`, which re-renders the cached card text and keeps the scroll offset. The start theme in `Main` has no color until the message arrives (T008).
- The T007 role mapping (`border`→`line`, `tab`→`dim`, `body`→`fg`, others same name) is applied everywhere; no `styles` reference is left in code.
- `.go-arch-lint.yml` has `depOnAnyVendor: true`, so the new direct imports of `colorprofile` and `x/ansi` need no component change.

## Findings

### WARNING-1 — `Main` reads the ASCII mode from the process environment, not from its `getenv` parameter

- **Category**: Maintainability / test quality
- **File**: `internal/tui/main.go:83`
- **Problem**: `Main` gets an injected `getenv func(string) string` and passes it to `newAPIBackend` (`main.go:80`), but `m.ascii = asciiMode(os.Getenv)` bypasses it. Tests that call `Main` with a fake environment (`main_test.go`) get the glyph mode of the host (for example `MEMORTEX_TUI_ASCII` or a CJK `LANG` on a CI runner), and no test can check that `Main` turns ASCII mode on. T008 says `asciiMode(os.Getenv)` literally, but this adds a second way to read the environment next to the existing injection pattern.
- **Recommendation**: Use `m.ascii = asciiMode(getenv)` and drop the `os` import. `cmd/memortex-tui` already passes `os.Getenv` as `getenv`. Optionally add a `Main` test that sets `MEMORTEX_TUI_ASCII=1` in the fake env and checks the model's `ascii` flag. Update the T008 text to match.
- **Status**: Fixed in the phase squash: `Main` now calls `asciiMode(getenv)`, the `os` import is
  gone, and the T008 text says `asciiMode(getenv)`.

### INFO-1 — The color profile is selected twice in `roleColors.color`

- **Category**: Maintainability
- **File**: `internal/tui/theme.go:64-78`
- **Problem**: The `switch` already picks the value for the profile, then `lipgloss.Complete(p)(c, c, c)` selects again among three identical values. The result is correct (for any unexpected profile the switch falls to `c16` and `Complete` returns `NoColor`), but the second dispatch does nothing useful and hides the intent of R1 (`complete(ansi16, ansi256, truecolor)`).
- **Recommendation**: Either call `lipgloss.Complete(p)(lipgloss.Color(c16), lipgloss.Color(c256), lipgloss.Color(truecolor))` with empty-value handling, or drop `Complete` and keep the switch. No behavior change.

### INFO-2 — Possible: inner style resets clear the `fg` color of the body

- **Category**: Correctness (visual)
- **File**: `internal/tui/view.go:236`
- **Problem**: Possible. `bodyLines` now wraps the whole body in `theme.fg`. On a color profile, a styled part inside a body line (for example `title`, `dim`) ends with a full SGR reset, so the rest of that line falls back to the terminal default foreground instead of `fg`. In phase 2 the styled parts sit on their own lines, so the visible effect is small. Phase 3 (T012, `fitLine` per line) and later phases add more inline styles.
- **Recommendation**: In phase 3, style the plain segments of a line with `fg` directly, or do not wrap the whole body in `fg` (the design says `fg` is for "body text, values", which the screen renderers can apply).

### INFO-3 — `rightAlign` is wider than `w` when `right` alone does not fit

- **Category**: Correctness (edge case)
- **File**: `internal/tui/frame.go:117-124`
- **Problem**: When `lipgloss.Width(right) >= w`, `left` becomes `""` and the result is `right` with its full width, so the line is wider than `w`. The doc comment promises "exactly w cells". Callers that pass the result through `fitLine` are safe; direct callers are not.
- **Recommendation**: Cut `right` too when `rw > w` (or document that callers must pass the line through `fitLine`). Add a test case with a `right` part wider than `w`.

### INFO-4 — Small test gaps for ANSI-16 derived styles and the card re-layout

- **Category**: Test quality
- **File**: `internal/tui/theme_test.go:90-105`, `internal/tui/model_test.go:354-364`
- **Problem**: `TestThemeANSIFallbacks` checks `selBg` and `chipBg` but not the derived `selRow` (reverse) and `chip` (no background) on ANSI, which phase 3 uses on screens. `TestColorProfileMsgRebuildsTheme` checks the header only; it does not open a card, so the `layoutCard` call after `ColorProfileMsg` (the reason it exists: cached styled text) has no test.
- **Recommendation**: Add asserts for `selRow.GetReverse()` and `chip` background on ANSI. Add a case with an open card that checks the card title carries an escape code after a TrueColor message.

### INFO-5 — `asciiMode` prefix match is broad and case-sensitive; `theme` has no `profile` field

- **Category**: Spec compliance (minor)
- **File**: `internal/tui/theme.go:178-186`, `internal/tui/theme.go:16-39`
- **Problem**: `strings.HasPrefix(v, "ko")` also matches non-CJK locales such as `kok_IN` (Konkani); upper-case values are not matched. R4 says only "starts with zh, ja or ko", so this follows the letter of the spec. Separately, `data-model.md` "Theme" lists a `profile` field that `theme` does not have; no code needs it yet.
- **Recommendation**: Optionally match the language part only (`zh`, `ja`, `ko` followed by `_`, `.`, `@` or end). Either add `profile` to `theme` when a phase needs it, or remove it from `data-model.md`.

## Checks not repeated here

- Formatting, lint, architecture and tests are covered by `mise run check` (phase CHECKS).
- Known and accepted, not reported: `boxes()` pads to 5 cells with `boxOff` (T004 test expects it); `theme.go`/`frame.go` helpers not yet used by production screens (phases 3–6); some doc comments still say "styles"; untracked `untitled.md` and `docs/design/panel-visual*` are not part of this work.

REVIEW_RESULT: critical=0 warning=1 info=5
