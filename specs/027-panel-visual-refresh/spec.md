# Feature Specification: Panel Visual Refresh

**Feature Branch**: `027-panel-visual-refresh`
**Created**: 2026-11-17
**Status**: Draft
**Input**: User description: "Visual refresh of memortex-panel by docs/design/panel-visual.md and the mockups in docs/design/panel-visual/: color tokens as CSS custom properties with light and dark values chosen by prefers-color-scheme; a side menu with a daemon and sync status block instead of the top link row; panels, tiles, state badges, a notice and styled meters; card types as a colored glyph plus name, the same colors and glyphs as the TUI for decision, note and fix; card rows with a two-line summary on Summary, Search and Feed; the Card page in two columns; the Sources table with state badges; queue counts and spend as tiles and the last 30 days in two columns; settings in four groups with a changed mark. Routes, forms, htmx targets, SSE events and texts stay as in specs/009-panel/contracts/routes.md. All styles are classes in panel.css: the CSP allows no inline style. No CDN and no new script; every page still works without JavaScript. The fonts decision (vendored IBM Plex or system stacks) is taken in clarify. Golden files are regenerated. Covers FR-72, FR-73."

The visual source of truth is `docs/design/panel-visual.md` (color tokens, card types, typography,
shell, components, the seven pages, the data the templates need) and the mockups in
`docs/design/panel-visual/`. This spec states what must be true; it does not repeat the design.

## Clarifications

### Session 2026-11-17

- Q: Which fonts should memortex-panel use: vendored IBM Plex or the system stacks? → A: Vendor IBM
  Plex Sans and IBM Plex Mono as woff2 (five weights, Latin and Cyrillic, SIL OFL, VENDOR.md).
- Q: Which label text should the panel show for the `error_fix` card type? → A: `error_fix`, the
  store name.

## User Scenarios & Testing *(mandatory)*

### User Story 1 - One shell on every page (Priority: P1)

A user opens `memortex-panel` in a browser. Every page has a side menu with the six page links and a
status block that shows the daemon state and the sync state. The page has a header with the title
and, on some pages, a quick search or a filter. The colors follow the system theme, light or dark.

**Why this priority**: The shell, the color tokens and the shared components are on every page.
All other stories use them.

**Independent Test**: Render each page against fixture data. Check the side menu, the current-page
mark, the status block and the header in the regenerated golden files. Open the panel in a browser
with the system theme set to light and to dark.

**Acceptance Scenarios**:

1. **Given** any page, **When** it is shown, **Then** the side menu shows the name, six links with
   an icon each, and the link of the current page has `aria-current="page"`.
2. **Given** the daemon is running and syncing is paused, **When** any page is shown, **Then** the
   status block shows `Daemon` with an ok badge, `Sync` with a warn badge `paused`, and the panel
   address.
3. **Given** the daemon becomes unreachable, **When** the status block refreshes, **Then** the
   `Daemon` badge shows the fail state, and the daemon banner above the content shows the notice
   with a fail dot, as now.
4. **Given** the system theme is dark, **When** a page is shown, **Then** all colors come from the
   dark token values; **Given** the theme is light, **Then** they come from the light values.
5. **Given** a narrow window, **When** a page is shown, **Then** the side menu stacks above the
   content and no part of the page needs horizontal scrolling, except wide tables in their wrapper.

---

### User Story 2 - Scan cards fast (Priority: P1)

On Summary, Search and Feed the user sees cards as rows: a colored type label with a glyph, the
title link, the project, the date and a summary of at most two lines. The type colors and glyphs
for decision, note and fix are the same as in `memortex-tui`.

**Why this priority**: Cards are the main data of the panel. Fast scanning of card lists is the
main reason for the refresh.

**Independent Test**: Render Summary, Search and Feed with fixture cards of all nine types. Check
the type class, glyph and name in each row, and the summary clamp class.

**Acceptance Scenarios**:

1. **Given** cards of each of the nine types, **When** a card list is shown, **Then** each row shows
   the glyph and the type name in the type color, and the titles start in one column.
2. **Given** a card with an unknown type, **When** it is listed, **Then** the row shows the `note`
   glyph in the muted color and the type name.
3. **Given** a card summary of five lines, **When** it is listed, **Then** only two lines show and
   the rest is cut.
4. **Given** the Search page with results, **When** it is shown, **Then** each row has the rank on
   the left and the score with a meter on the right; the meter maximum is the top score of the page.
5. **Given** the Feed page, **When** it is shown, **Then** each day is a panel with the date and the
   weekday in the title, each row shows the time as `HH:MM` and the project only.

---

### User Story 3 - Status pages at a glance (Priority: P2)

On Summary, Sources and Queue and cost the user sees counts and spend as tiles, states as colored
badges with a word, and a notice when syncing is paused.

**Why this priority**: These pages answer "what is collected, what is queued, what failed and what
it costs" (G-4). They already work; the refresh makes them faster to read.

**Independent Test**: Render Summary, Sources and Queue with fixtures for a paused and a running
state. Check tiles, badges, the notice and the 30-day list in the golden files.

**Acceptance Scenarios**:

1. **Given** syncing is paused, **When** Summary is shown, **Then** a notice "Syncing is paused."
   with a link to Sources is above the tiles; **Given** syncing runs, **Then** there is no notice.
2. **Given** Summary, **When** it is shown, **Then** the tile row shows spend today and cards today
   with their limits and meters, spend this month and MCP failures in 24 h.
3. **Given** Sources with one failed source, **When** it is shown, **Then** the row shows a fail
   badge with the word, the result line with item, segment, card and parse error counts, and a
   "Sync now" button.
4. **Given** Sources while paused, **When** it is shown, **Then** the bar shows the paused notice,
   the primary "Resume" button and a disabled "Sync all sources" button.
5. **Given** Queue and cost, **When** it is shown, **Then** six queue tiles show the counts and a
   zero count is faint; the last 30 days show in two columns with a meter per day, and the panel
   title row shows the largest daily spend.

---

### User Story 4 - Read one card in two columns (Priority: P2)

On the Card page the user reads the title and the text in the main column, with atoms and related
cards below, and sees details, keywords and entities in a side column.

**Why this priority**: The Card page is the place to read a card; the two columns keep the text
readable and the metadata near.

**Independent Test**: Render the Card page with a fixture card that has atoms, related cards,
keywords, entities, a "Superseded by" link and a "Conflicts with" link. Check the golden file.

**Acceptance Scenarios**:

1. **Given** a card, **When** the page is shown, **Then** the header shows `Card` and the card id,
   and the main column shows the meta line, the title and the text.
2. **Given** a card with atoms and related cards, **When** the page is shown, **Then** each is a
   panel with a count on the right and a type label per row.
3. **Given** a card with superseded-by, conflicts-with and origin links, **When** the page is shown,
   **Then** they are rows in the "Details" panel with links to the cards.
4. **Given** a card with keywords, **When** the page is shown, **Then** the keywords are chips.

---

### User Story 5 - See changed settings (Priority: P3)

On Settings the user sees the fields in four groups. A field that differs from its default shows a
`changed` badge and an accent border, and its "Reset" button is enabled. The page shows the count
of changed fields.

**Why this priority**: Settings change rarely. The groups and the changed mark help, but the page
already works.

**Independent Test**: Render Settings with fixture values where two fields differ from defaults.
Check the groups, the badges, the count and the disabled state of "Reset".

**Acceptance Scenarios**:

1. **Given** Settings, **When** it is shown, **Then** "Files and locations" is the first panel,
   followed by the groups LLM, Cost and limits, Search, and Sessions and cards, in this order.
2. **Given** two fields differ from their defaults, **When** the page is shown, **Then** both show
   `changed`, the count row shows 2, and only their "Reset" buttons are enabled.
3. **Given** a field row, **When** it is shown, **Then** it shows `Default: …` and, for a number
   field, `Range: …`; a text field shows no range.
4. **Given** the user saves the form, **When** the response comes back, **Then** the route, the form
   fields and the result messages are the same as before the refresh.

---

### Edge Cases

- JavaScript is off: every page renders and every form works; the status block shows the state of
  the page load and does not refresh.
- The browser has no `prefers-color-scheme` support: the light values apply.
- A summary or a title has emoji or CJK characters or very long words: the row wraps or is cut and
  never widens the page.
- Search returns one result, or all scores are zero: the meter maximum is at least the top score;
  with a top score of zero all meters are empty and no division error happens.
- Feed has no cards: the existing empty text shows inside the page, as now.
- No source is configured: the Summary "Sources" panel shows only the `Exchange` row.
- A source never synced: the row shows `no sync yet` and a `never synced` badge in the faint color.
- Queue has no failed segments: the panel shows "No failed segments."
- The 30-day list has days with zero spend: those rows are faint, and the largest spend is `$0.00`
  when all days are zero.
- All settings have default values: the count row shows 0 and every "Reset" is disabled.
- A response contains user text with HTML: it is escaped as now; no new raw HTML output.

## Requirements *(mandatory)*

### Functional Requirements

#### Tokens, type and constraints

- **FR-001**: The panel MUST define the 17 color tokens of `docs/design/panel-visual.md` ("Color
  tokens") with their light values by default and their dark values when the system theme is dark.
- **FR-002**: The panel MUST NOT offer a theme switch; the theme follows the system.
- **FR-003**: All styles MUST be classes in the panel stylesheet. Pages MUST NOT contain a `style`
  attribute or a `<style>` element, and the CSP of feature 009 MUST stay unchanged.
- **FR-004**: The panel MUST NOT load anything from a CDN or another host, and MUST NOT add a new
  script.
- **FR-005**: The panel MUST use the type scale and the sans and mono roles of the design
  ("Typography"). The panel MUST serve IBM Plex Sans (400, 500, 600) and IBM Plex Mono (400, 500)
  as vendored woff2 files with the Latin and Cyrillic ranges, embedded in the binary and served from
  the panel host, with a record in `VENDOR.md` (SIL Open Font License, license text included). The
  font stacks keep the system fallbacks of the design for a failed load.
- **FR-006**: A bar whose length comes from data MUST be a styled `<meter>` or `<progress>`, never
  an inline width.

#### Shell

- **FR-010**: Every page MUST use the shell of the design: a side menu with the name, six page links
  with a stroke icon each, and a status block; a page header with `h1` and the page-specific form.
  The top link row MUST go away.
- **FR-011**: The link of the current page MUST have `aria-current="page"` and the active style.
- **FR-012**: The status block MUST show `Daemon` and `Sync` with a state badge each and the panel
  address, on every page. It MUST refresh through htmx with the existing events, like the daemon
  banner, and MUST render the correct state without JavaScript at page load.
- **FR-013**: The daemon banner MUST keep its id, its place and its htmx attributes, and MUST use
  the notice style with a fail dot.
- **FR-014**: The layout MUST wrap: on a narrow window the side menu stacks above the content, and
  only tables scroll horizontally, inside their wrapper.

#### Shared components

- **FR-020**: The panel MUST provide the components of the design ("Components"): panel, tile, tile
  grid, state badge, card type label, card row, keyword chip, meter, notice, buttons (default,
  primary, ghost, disabled), inputs and tables.
- **FR-021**: A state MUST always show as a colored dot plus a word. The words map to states as in
  the design: `ok`, `enabled`, `running` → ok; `paused`, `partial` → warn; `failed`, errors, `down`
  → fail; `never synced`, `disabled` → none.
- **FR-022**: A card type MUST show as a glyph plus the type name in the type color, for all nine
  types of the design ("Card types"). `decision`, `note` and `error_fix` MUST use the glyphs and the
  dark colors of `memortex-tui` (`◆`, `○`, `▲`). An unknown type MUST show the `note` glyph in the
  muted color.
- **FR-023**: The label text of every card type MUST be its store name; the `error_fix` type shows
  `error_fix` (not the short TUI label `fix`), so the label matches the Search type filter.
- **FR-024**: One template part MUST render the card type label on every page.
- **FR-025**: A card row MUST show the type, the title link, the project and the date in one
  wrapping line, and the summary under it, cut to two lines.

#### Pages

- **FR-030**: Summary MUST show the paused notice (only when paused), the tile row, and two columns
  "Newest cards" and "Sources" as in the design. The htmx sections `summary-sources`,
  `summary-cards` and `summary-cost` MUST keep their ids and triggers; `summary-cost` renders the
  tile row.
- **FR-031**: A source row on Summary MUST show the name, a state badge with the last result, and
  one line `<last sync> · +N items · +N cards` or `no sync yet`. The last row MUST be `Exchange`.
- **FR-032**: Search MUST show the filter form in a panel, the results as card rows with the rank
  and a score meter whose maximum is the top score of the page, and "More results" as a button.
- **FR-033**: Feed MUST show the project filter in the header, one panel per day with the date and
  the weekday in the title, rows with the time as `HH:MM` and the project, and "Older cards" as a
  button.
- **FR-034**: Card MUST show two columns: main (meta line, title, text; panels "Atoms" and "Related
  cards" with counts) and side (panels "Details", "Keywords", "Entities"). "Superseded by",
  "Conflicts with" and "Origin" MUST be rows in "Details".
- **FR-035**: Sources MUST show the sync bar (notice and buttons for the paused and the running
  state) and the table with the columns of the design, a state badge, a result badge with the
  counts line, warnings and a "Sync now" button per row.
- **FR-036**: Queue and cost MUST show six queue tiles (a zero value faint), the failed segments
  table or "No failed segments.", the three spend tiles, and the last 30 days in two columns with a
  meter per day; a zero-spend day is faint; the title row shows the largest daily spend.
- **FR-037**: Settings MUST show "Files and locations" first, then the four groups LLM, Cost and
  limits, Search, and Sessions and cards, with the fields of the design in each group.
- **FR-038**: A setting row MUST show the label, `Default: …` and, for a number field, `Range: …`;
  a `changed` badge and an accent border when the value differs from the default; and a "Reset"
  button that is disabled when the value is the default. A text field MUST NOT show a range.
- **FR-039**: Settings MUST show the count of changed fields and the "Save" button above and under
  the form.

#### Compatibility and tests

- **FR-040**: Routes, form fields, htmx targets, SSE events and user texts MUST stay as in
  `specs/009-panel/contracts/routes.md`. New texts are only the labels of the new parts (status
  block, group titles, `changed`, tile labels, panel titles of the design).
- **FR-041**: Every page MUST work without JavaScript; the existing no-JS tests MUST pass.
- **FR-042**: The golden files of all seven pages MUST be regenerated and reviewed against the
  mockups.
- **FR-043**: Tests MUST check that no rendered page has a `style` attribute or a `<style>` element,
  and no URL to another host.
- **FR-044**: Tests MUST check the card type label (class, glyph, name) for the nine types and an
  unknown type, the state word mapping, the changed flag and count, the `HH:MM` time and the score
  meter maximum.
- **FR-045**: All data MUST still come only through the local API (FR-76 of the PRD); the new data
  for the templates (status block state, setting groups, changed flag, top score, largest spend)
  MUST come from data the panel already receives.

### Key Entities

- **Color token**: a named color use (for example `--accent`) with a light and a dark value.
- **State badge**: a state (ok, warn, fail, none) plus the word that shows it.
- **Card type style**: a card type with its glyph, its light and dark colors and its label text.
- **Setting group**: a named, ordered group of settings fields; each field has a default and a
  changed flag.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: 0 rendered pages of the seven contain a `style` attribute, a `<style>` element or a
  URL to another host; all font files load from the panel host.
- **SC-002**: Every text token has a contrast of at least 4.5:1 on the page, panel and raised
  backgrounds, and every card type color at least 4.5:1 on the panel background, in both themes.
- **SC-003**: 0 changes to routes, form fields, htmx targets, SSE events and existing user texts
  against `specs/009-panel/contracts/routes.md`; all existing behavior and no-JS tests pass.
- **SC-004**: The regenerated golden files of the seven pages match the mockups in structure (manual
  review of each page in both themes).
- **SC-005**: A user finds the daemon state, the sync state and the type of a card on any page in
  under 3 seconds (manual check on each page).
- **SC-006**: At a window width of 360 px every page shows without horizontal page scrolling,
  except inside table wrappers.

## Assumptions

- The look is defined fully by `docs/design/panel-visual.md` and its mockups; when this spec and the
  design doc differ, the design doc wins for visual details and this spec wins for behavior.
- Mockup texts are illustrative; golden files keep the fixture data in `internal/panel/testdata`.
- The "LLM model name" setting is a text field and shows no range (the current "Range: 1 to 100"
  is a bug that this feature removes).
- The status block refresh reuses the events and the htmx pattern of the daemon banner; no new SSE
  event and no new API endpoint are needed.
- `memortex-tui` and `memortex-tray` are out of scope; only `memortex-panel` changes. The TUI colors are the
  reference for `decision`, `note` and `error_fix` and do not change.
- Browser support: current versions of Chrome, Edge and Firefox on Windows and Linux, as in
  feature 009.

## Traceability *(shod-speckit)*

- **Intent**: G-4
- **PRD**: FR-72 (Summary page), FR-73 (panel pages); FR-76 kept (data only through the local API);
  NFR-04 kept (pure Go build)
- **Deferred**: none; TUI (FR-75) visuals are feature 026, the graph (FR-74) stays postponed
