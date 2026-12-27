# Feature Specification: TUI Visual Refresh

**Feature Branch**: `026-tui-visual-refresh`
**Created**: 2026-11-16
**Status**: Draft
**Input**: User description: "Visual refresh of memortex-tui by docs/design/tui-visual.md: color roles with truecolor, xterm-256 and ANSI-16 values chosen by the terminal color profile; a rounded frame; the active tab as a filled label; the selected row with a background and a ▌ marker; card type glyphs; a score meter on Search; date group rules on Recent; section titles and a scrollbar on the right frame edge on Card; queue meters and colored states on Status; the help line as key plus label. Screens, keys, messages and connection states stay as in specs/014-tui/contracts/cli.md; its Screen layout example is updated to the new frame. Every body line is cut to the frame width with display-width measurement, so wide and ambiguous-width characters never shift the frame. The no-color mode stays plain text for golden tests; golden files are regenerated and a new golden test covers emoji and CJK titles. Covers FR-75."

The visual source of truth is `docs/design/tui-visual.md` (color roles, glyphs, shared parts, the
four screen mockups and the width rules). This spec states what must be true; it does not repeat
the mockups.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Read a screen at a glance (Priority: P1)

A user opens `memortex-tui` in a normal terminal. Each screen sits in one rounded frame. The active
tab is a filled label, the selected row has a background and a `▌` marker, and the help line shows
each key next to its label. The user sees at once where they are, what is selected and which keys
work.

**Why this priority**: The frame, tabs, selection and help line are on every screen. They give
most of the value and every other story builds on them.

**Independent Test**: Start the TUI against fixture data in a truecolor terminal and in the
no-color mode. Compare the no-color output with the golden files of the four screens, and check
the colored output for the role colors.

**Acceptance Scenarios**:

1. **Given** the TUI runs in an 80×24 window, **When** any screen is shown, **Then** the screen has
   one rounded frame (`╭╮╰╯`), the title `memortex-tui`, the tabs and the connection state on the top
   line, and the help line on the bottom line.
2. **Given** the Search screen is active, **When** the user looks at the top line, **Then** the
   label `1 Search` has the accent background and the other tabs are dim.
3. **Given** a list has a selected row, **When** the screen is drawn, **Then** that row starts with
   `▌`, has the selection background across the full inner width and a bold title.
4. **Given** any screen, **When** the user reads the help line, **Then** each hint shows the key in
   bold body color and the label in dim color, and the hints are the same keys as in
   `specs/014-tui/contracts/cli.md`.
5. **Given** the no-color mode, **When** a screen is drawn, **Then** the output has no escape
   sequences and matches the regenerated golden file.

---

### User Story 2 - Colors that work in every terminal (Priority: P1)

A user runs `memortex-tui` in Windows Terminal (truecolor), in an older terminal with 256 colors, or in
a basic console with 16 colors. The TUI uses the color value that the terminal supports, so text
stays readable everywhere.

**Why this priority**: A color that the terminal cannot show breaks readability for that user. The
roles must work in all three profiles from the first release of the refresh.

**Independent Test**: Render one screen with each of the three color profiles forced. Check that
each role uses its value from the design table for that profile.

**Acceptance Scenarios**:

1. **Given** a truecolor terminal, **When** a screen is drawn, **Then** every color role uses its
   truecolor value from `docs/design/tui-visual.md`.
2. **Given** a 256-color terminal, **When** a screen is drawn, **Then** every role uses its xterm-256
   value.
3. **Given** a 16-color terminal, **When** the selected row is drawn, **Then** it uses reverse video,
   and chips have no background.
4. **Given** a terminal that reports no color support, **When** a screen is drawn, **Then** the
   output is plain text, the same as the no-color mode.

---

### User Story 3 - Screen-specific visuals (Priority: P2)

On Search the user sees a type glyph and a score meter for each result. On Recent the user sees a
dim date label with a dashed rule for each day group. On Card the user sees section titles with
rules, keyword chips and a scrollbar on the right frame edge. On Status the user sees queue meters
and colored states.

**Why this priority**: These visuals make each screen faster to scan, but the screens already work
without them.

**Independent Test**: Compare the no-color output of each screen with its golden file, and check
the glyphs and meters for known fixture values.

**Acceptance Scenarios**:

1. **Given** a search result with score 0.84, **When** the Search list is drawn, **Then** the row
   shows a 5-cell meter with 4 filled cells (`▮▮▮▮▯`) and the number `0.84`.
2. **Given** results of type decision, note and fix, **When** they are listed on any screen,
   **Then** they show `◆`, `○` and `▲` in the warn, path and bad colors.
3. **Given** the Recent feed has cards from three days, **When** the feed is drawn, **Then** each
   day has a heading line with the day label and a `╌` rule to the frame edge.
4. **Given** a card longer than the window, **When** the Card view is drawn, **Then** the right
   frame edge shows `┃` for the visible part and `│` for the rest, and the help line shows `top`,
   a percent or `end`.
5. **Given** the queue has 7 pending, 2 processing and 1 failed items, **When** the Status screen
   is drawn, **Then** the queue line shows at most 5 `■` for pending, 2 for processing and 1 for
   failed, each with its number and label.
6. **Given** the MCP failure count is above zero, **When** the Status screen is drawn, **Then** the
   line shows `● N failures` in the bad color and the last failure, cut to the frame width.

---

### User Story 4 - Wide characters never break the frame (Priority: P2)

A user has cards with emoji or Chinese, Japanese or Korean (CJK) characters in the title. The lists
and the Card view show these titles, and the right frame edge stays in the last column on every
line.

**Why this priority**: A shifted frame makes the whole screen hard to read. User data can hold any
characters, so this must be safe.

**Independent Test**: A golden test with an emoji title and a CJK title in a list row and in the
card title. Every line of the output has the same display width.

**Acceptance Scenarios**:

1. **Given** a card title with an emoji and a CJK title, **When** the Search list, the Recent feed
   and the Card view are drawn, **Then** every line has the display width of the window.
2. **Given** a title longer than its column, **When** the row is drawn, **Then** the title is cut
   at a character boundary and ends with `…`; a wide character is never cut in half.
3. **Given** the ASCII glyph mode is on, **When** any screen is drawn, **Then** the ambiguous-width
   glyphs are replaced by their ASCII fallbacks and the frame stays aligned.

---

### Edge Cases

- The window is exactly 80×24: every screen fits, the right frame edge is in column 80.
- The window is smaller than 80×24: the "Window too small" message from the contract is shown, as
  now.
- The window is wider than 80 columns: rules, the selection background and the help line fill the
  extra width; columns keep their fixed widths and the title column grows.
- The top line does not fit (long connection error with a path): the contract order applies — the
  title first, inactive tabs shrink to numbers, then the path is cut.
- A card has no project: the project column shows `—` in dim color.
- The score is 0 or 1, or outside 0..1: the meter shows 0 or 5 filled cells; values outside the
  range are clamped.
- A queue group has 0 items: the group shows no `■` and keeps its number.
- A card fits on one screen: the scrollbar shows `┃` on the full right edge and the help line shows
  no position.
- Stale data (FR-008 of feature 014): the body title still shows `(stale)`.
- User text contains escape sequences or control characters: the existing sanitizing of feature 014
  still removes them before width measurement.

## Requirements *(mandatory)*

### Functional Requirements

#### Color roles and profiles

- **FR-001**: The TUI MUST define the 13 color roles of `docs/design/tui-visual.md` ("Color roles"),
  each with a truecolor, an xterm-256 and an ANSI-16 value from that table.
- **FR-002**: The TUI MUST pick the value of each role from the color profile of the terminal:
  truecolor, xterm-256, ANSI-16 or no color.
- **FR-003**: In the ANSI-16 profile the selected row MUST use reverse video, and chips MUST have no
  background.
- **FR-004**: The TUI MUST never paint the terminal background. Only the selected row, chips and the
  active tab have a background.
- **FR-005**: The no-color mode MUST produce plain text without escape sequences. Golden tests MUST
  use this mode.

#### Shared parts

- **FR-010**: Every screen MUST sit in one rounded frame (`╭╮╰╯`, `─`, `│`) with no inner vertical
  dividers.
- **FR-011**: The top line MUST show `╭─ memortex-tui` in accent bold, then the tabs, then a `─` rule
  in the line color, then the connection state on the right, then `─╮`.
- **FR-012**: The active tab MUST be the label (for example `1 Search`) with one space of padding on
  each side, accent background and bold on-accent text. Inactive tabs MUST be dim.
- **FR-013**: The help line MUST start with `╰─`, then show hints separated by two spaces, each as a
  key in bold body color and a label in dim color. An optional position (`1/20`, `top`, `NN%`,
  `end`) MUST sit on the right in dim color.
- **FR-014**: A section title MUST be the title in accent bold followed by a `─` rule in the line
  color to the frame. A warning section MUST use the warn color and show a count.
- **FR-015**: A list row MUST start with a two-cell gutter: `▌` and a space when the row is
  selected, two spaces otherwise. The selected row MUST have the selection background across the
  full inner width and a bold title; dim text inside it MUST use the `selDim` role.
- **FR-016**: Every card type of the store MUST show a glyph and a color, as listed in
  `docs/design/tui-visual.md` "Card types" (for example decision `◆` warn, note `○` path,
  error_fix `▲` bad). An unknown type MUST show its name without a glyph in body color.
- **FR-017**: Connection states MUST keep the glyphs and texts of the contract: `● connected` (ok),
  `◌ connecting…` (dim), `✕ …` (bad).

#### Screens

- **FR-020**: Search MUST show the query in an inner rounded box, with the result count on the
  right; the box border MUST be accent while the field has focus and line color otherwise.
- **FR-021**: Search MUST show the project and type filters as chips with `▾`, a dim column header,
  and for each result a 5-cell score meter (`▮▯`, filled cells = score × 5, rounded) and the score
  number.
- **FR-022**: Search MUST show `+ N more` in dim color when more results exist, with `+` in bold.
- **FR-023**: Recent MUST show the project filter as a chip and the card count on the right, and a
  heading line for each day group: the day label in dim bold and a `╌` rule in the line color.
- **FR-024**: Card MUST show the title in bold with `◆ pinned` in warn on the right for a pinned
  card, a meta line (type, project, date, a 5-cell importance meter `■□`), and the sections
  Summary, Atoms, Related and Source with section titles.
- **FR-025**: Card MUST show atom and source labels in dim in a fixed 13-cell column, commands and
  paths in the path color, and keywords as chips with one space of padding on each side.
- **FR-026**: Card MUST use the right frame edge as a scrollbar: `┃` in accent for the visible part
  and `│` in the line color for the rest. The help line MUST show `top`, `NN%` or `end`.
- **FR-027**: Status MUST show the daemon state (`● running` in ok bold), the version and start time
  in dim, and `updated … ago` on the right.
- **FR-028**: Status MUST show the Pipeline, Interfaces and Warnings sections. The queue line MUST
  show one `■` per item, at most 5 per group, with pending in warn, processing in accent and failed
  in bad, and each group's number and label.
- **FR-029**: Status MUST show a paused carder as `◇ paused` in warn with the reason and the resume
  time, and MCP failures above zero as `● N failures` in bad bold with the last failure.

#### Width rules

- **FR-030**: The TUI MUST measure every string by display width (terminal cells), never by bytes
  or runes.
- **FR-031**: The TUI MUST cut every body line to the inner frame width and end a cut text with `…`.
  The right frame edge MUST be in the last column on every line.
- **FR-032**: Wide characters (emoji, CJK) MUST count as two cells in padding and cutting. A cut MUST
  never split a character.
- **FR-033**: The TUI MUST have an ASCII glyph mode that replaces the ambiguous-width glyphs
  (`◆ ○ ● ■ □ ▲ ◇ ▮ ▯ ▌`) with one-cell ASCII fallbacks from a fixed table. The connection state
  texts of the contract (`● connected`, `◌ connecting…`, `✕ …`) keep their glyphs in both modes. The mode MUST turn on
  when the terminal locale is Chinese, Japanese or Korean, or when the user sets the environment
  variable `MEMORTEX_TUI_ASCII=1`.

#### Compatibility and tests

- **FR-040**: Screens, keys, messages and connection states MUST stay as in
  `specs/014-tui/contracts/cli.md`. Only its "Screen layout" example MUST change to the new frame
  and tab style.
- **FR-041**: The golden files of all screens MUST be regenerated in the no-color mode and reviewed
  against the mockups of `docs/design/tui-visual.md`.
- **FR-042**: A new golden test MUST cover an emoji title and a CJK title in a list row and in the
  card title, and MUST check that every output line has the window width.
- **FR-043**: Tests MUST check that each color profile maps the roles to the values of the design
  table.

### Key Entities

- **Color role**: a named use of color (for example `accent`, `selBg`) with three values, one per
  color profile.
- **Color profile**: what the terminal can show: truecolor, xterm-256, ANSI-16 or no color.
- **Glyph set**: the Unicode glyphs of the design and their ASCII fallbacks.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: In all four screens at 80×24 and at 120×40, 100% of output lines have the display
  width of the window, also with emoji and CJK titles.
- **SC-002**: Each of the 13 color roles has the design value in each of the three color profiles
  (39 checks pass).
- **SC-003**: The no-color output of the four screens matches the regenerated golden files, which
  match the mockups of `docs/design/tui-visual.md` in structure.
- **SC-004**: 0 changes to keys, screen names, messages and connection state texts against
  `specs/014-tui/contracts/cli.md`; all existing behavior tests pass with the same checked state.
  Only layout golden files and exact screen label texts (not contract messages) change.
- **SC-005**: A user finds the active tab, the selected row and the key for a given action on any
  screen in under 3 seconds (manual check on each screen).

## Assumptions

- The look is defined fully by `docs/design/tui-visual.md`; when this spec and the design doc
  differ, the design doc wins for visual details and this spec wins for behavior.
- The color profile comes from the terminal detection that the TUI libraries already provide. A
  user can force no color with the usual `NO_COLOR` convention; no new option is added for it.
- The ASCII glyph mode keeps the frame characters (`╭╮╰╯─│┃╌`): they are not ambiguous in the
  common Windows and Linux fonts. Only the listed ambiguous glyphs get fallbacks.
- Mockup sample data is illustrative; golden files keep the fixture data in `internal/tui/testdata`.
- The panel and the tray are out of scope; only `memortex-tui` changes.
- No new data comes from the local API: all shown values (score, importance, pinned, queue counts,
  MCP failures) already exist in the responses that feature 014 uses.

## Traceability *(shod-speckit)*

- **Intent**: G-4
- **PRD**: FR-75 (look of the TUI screens); FR-76 kept (data only through the local API); NFR-04
  kept (pure Go build)
- **Deferred**: none; panel (FR-73) and tray (FR-70) visuals are not part of this feature
