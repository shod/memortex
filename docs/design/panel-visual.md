# memortex: panel visual design (memortex-panel)

Date: 2026-11-16

Visual design for the seven `memortex-panel` pages: Summary, Search, Feed, Card, Sources, Queue and
cost, Settings. It changes the look and the layout of the pages. Routes, forms, htmx targets, SSE
events and texts stay as in `specs/009-panel/contracts/routes.md`, except the points in
"Data the templates need".

Design canvas (owner only): <https://claude.ai/artifact/GqXLjHFbz7f8e9BZc7Vcz8>.

Reference mockups: [`panel-visual/`](panel-visual/), one static HTML file per page. Open them in a
browser. They are not served by `memortex-panel`. They use inline styles and Google Fonts, which the
panel must not do (see "Constraints"). Card texts in them are illustrative; the counters are a
snapshot of a real panel on 2026-11-16.

| Mockup | Page |
|---|---|
| [`summary.html`](panel-visual/summary.html) | Summary, dark theme |
| [`summary-light.html`](panel-visual/summary-light.html) | Summary, light theme |
| [`search.html`](panel-visual/search.html) | Search |
| [`feed.html`](panel-visual/feed.html) | Feed |
| [`card.html`](panel-visual/card.html) | Card |
| [`sources.html`](panel-visual/sources.html) | Sources |
| [`queue.html`](panel-visual/queue.html) | Queue and cost |
| [`settings.html`](panel-visual/settings.html) | Settings |
| [`type-colors.html`](panel-visual/type-colors.html) | Card type colors, both themes |

## Principles

- A dense developer tool: more data on one screen, small type, tables and rows instead of big boxes.
- Hierarchy comes from color, weight and the monospace face, not from extra boxes.
- Identifiers, numbers, dates, states and card types are monospace. Titles and body text are sans.
- A state is always a colored dot plus a word. Color alone never carries the meaning.
- The theme follows the system (`prefers-color-scheme`). There is no theme switch.
- No gradients, no shadows, no emoji. Panel radius is 6 px, control radius is 5 px.

## Constraints

- The CSP is `default-src 'self'; script-src 'self'; style-src 'self'` (`internal/panel/guard.go`).
  No inline `style` attribute and no `<style>` element. All styles go to
  `internal/panel/web/static/panel.css` as classes.
- A bar whose width comes from data cannot use an inline width. Use a styled `<meter>` (as the
  Queue page does now) or `<progress>`.
- No CDN (feature 009). Fonts are vendored into `web/static` with a record in `VENDOR.md` (IBM Plex
  is under the SIL Open Font License). See "Decisions".
- Every page works without JavaScript (`nojs_test.go`). The design adds no script.
- Inline `<svg>` is allowed by the CSP when it uses presentation attributes (`fill`, `stroke`) and
  no `style` attribute. Use `fill="currentColor"` so CSS sets the color.
- The markup changes, so the golden files in `internal/panel/testdata` are regenerated.

## Color tokens

Define the tokens as CSS custom properties on `:root`: the light values by default and the dark
values inside `@media (prefers-color-scheme: dark)`. Keep `color-scheme: light dark`.

| Token | Use | Dark | Light |
|---|---|---|---|
| `--bg` | page background | `#0E1113` | `#F4F5F6` |
| `--side` | side menu background | `#0B0D0F` | `#ECEEF0` |
| `--surf` | panels, tiles | `#14181B` | `#FFFFFF` |
| `--raised` | active menu item, secondary button, keyword chip | `#1C2226` | `#EEF1F3` |
| `--line` | borders, row rules, empty meter track | `#252C32` | `#D9DEE2` |
| `--text` | titles, values, body text | `#E7EBEE` | `#14181B` |
| `--muted` | summaries, labels, panel titles | `#A3ADB5` | `#4E5963` |
| `--faint` | dates, counters, hints, zero values | `#808B95` | `#5F6A74` |
| `--accent` | links, primary button, meter fill, changed setting | `#6CB0FF` | `#1A5FC4` |
| `--accent-hover` | link hover | `#9CCBFF` | `#12468F` |
| `--on-accent` | text on the primary button | `#0B1420` | `#FFFFFF` |
| `--ok` | ok, enabled, running | `#5BC0A8` | `#156B5B` |
| `--warn` | paused, partial | `#E2A93B` | `#855600` |
| `--fail` | failed, errors, daemon down | `#F0776B` | `#B3261E` |
| `--warn-bg` | notice background | `#2A2212` | `#FBF3DF` |
| `--warn-line` | notice border | `#5A4718` | `#E5CF95` |
| `--input` | input and select background | `#0E1113` | `#FFFFFF` |

Every text token has a contrast of at least 4.6:1 on `--bg`, `--surf` and `--raised` in both themes.

## Card types

A card type is a glyph plus the type name, both in the type color, monospace 12 px, weight 500, no
border and no background. The label has a fixed width of 84 px in list rows, so titles start in one
column. `decision`, `note` and `error_fix` use the dark values and the glyphs of the TUI
(`tui-visual.md`: `warn`, `path`, `bad`; `◆`, `○`, `▲`).

| Type | Glyph | Dark | Light |
|---|---|---|---|
| `note` | ring | `#7DCFFF` | `#1A5FC4` |
| `decision` | filled diamond | `#E0AF68` | `#9A4A00` |
| `error_fix` | filled triangle, point up | `#F7768E` | `#B3243F` |
| `task` | square outline | `#6CCB8A` | `#1F6F3D` |
| `howto` | diamond outline | `#4FC8C8` | `#0B6B6B` |
| `idea` | four-point star | `#E6CC4D` | `#735C00` |
| `person` | filled circle | `#B9A0F7` | `#5B3FB8` |
| `run` | filled triangle, point right | `#A9B4BE` | `#4E5963` |
| `outcome` | check mark | `#E78FD9` | `#8F2A84` |

Every type color has a contrast of at least 6:1 on `--surf` in its theme. The glyph is a second
signal beside the hue.

Glyphs are 10×10 inline SVG with `viewBox="0 0 10 10"` and `aria-hidden="true"`. Shapes
(`C` is `currentColor`):

```text
note      <circle cx="5" cy="5" r="3.4" fill="none" stroke="C" stroke-width="1.5"/>
decision  <path d="M5 .4 9.6 5 5 9.6 .4 5Z" fill="C"/>
error_fix <path d="M5 1 9.6 9H.4Z" fill="C"/>
task      <rect x="1.6" y="1.6" width="6.8" height="6.8" fill="none" stroke="C" stroke-width="1.5"/>
howto     <path d="M5 1.2 8.8 5 5 8.8 1.2 5Z" fill="none" stroke="C" stroke-width="1.5"/>
idea      <path d="M5 .3 6.3 3.7 9.7 5 6.3 6.3 5 9.7 3.7 6.3 .3 5 3.7 3.7Z" fill="C"/>
person    <circle cx="5" cy="5" r="3.8" fill="C"/>
run       <path d="M2 1 9.4 5 2 9Z" fill="C"/>
outcome   <path d="M1.2 5.4 4 8.2 8.8 2.2" fill="none" stroke="C" stroke-width="1.7"
                stroke-linecap="round" stroke-linejoin="round"/>
```

Suggested markup: `<span class="type type-decision">` + the SVG + the type name. One template
function or sub-template renders it everywhere. An unknown type gets the `note` glyph and `--muted`.

## Typography

| Role | Face | Size / weight |
|---|---|---|
| Body | sans | 14 px / 400, line height 1.45 |
| Page title (`h1`) | sans | 20 px / 600 |
| Section title outside a panel (`h2` on Queue) | sans | 15 px / 600 |
| Panel title | mono, upper case, letter spacing 0.06em | 12 px / 500, `--muted` |
| Table header, tile label | mono, upper case, letter spacing 0.06em | 11 px / 500, `--muted` |
| Card title in a list | sans | 14 px / 500 |
| Card summary in a list | sans | 13 px, `--muted`, cut to 2 lines |
| Card title on the Card page | sans | 21 px / 600 |
| Card text on the Card page | sans | 15 px, line height 1.6, at most 72ch |
| Tile value | mono | 24 px / 500 |
| Meta: project, date, counters | mono | 12 px |

Faces: sans `'IBM Plex Sans', 'Segoe UI', system-ui, sans-serif`; mono
`'IBM Plex Mono', Consolas, 'Courier New', monospace`. Weights in use: sans 400, 500, 600; mono 400,
500.

## Shell

- **Layout**: a wrapping flex row. Side menu `flex: 1 1 208px`, main `flex: 999 1 560px` with
  `min-width: 0` and padding `0 28px 40px`. On a narrow window the menu stacks above the content.
  The content column is at most 1240 px wide (880 px for the Settings form).
- **Side menu**: the name `brain` + `panel` (mono), then six links, each 34 px high with a 16 px
  stroke icon. The current page has `--raised` background, weight 600 and an `--accent` icon; it
  keeps `aria-current="page"`. Below the links, a status block: `Daemon` and `Sync` with a state
  badge each, and the panel address in mono.
- **Page header**: `h1` on the left; on the right a quick search form (Summary, Card, Sources,
  Queue), the project filter (Feed) or nothing (Search, Settings). A rule under the header.
- **Daemon banner**: the `status-banner` block keeps its place above the content and its htmx
  attributes. It uses the notice style with `--fail` for the dot.

## Components

| Component | Suggested class | Look |
|---|---|---|
| Panel | `.panel` | `--surf`, 1 px `--line`, radius 6 px; a title row with a rule, then the body with 16 px side padding |
| Tile | `.tile` | as a panel, padding 12×14 px: label, value, optional sub line, optional meter |
| Tile grid | `.tiles` | `grid-template-columns: repeat(auto-fit, minmax(min(200px, 100%), 1fr))`, gap 12 px |
| State badge | `.state .state-ok` / `-warn` / `-fail` / `-none` | 7 px dot + word, mono 12 px, in the state color |
| Card type | `.type .type-<name>` | see "Card types" |
| Card row | `.card-row` | type, title link, project, date in one wrapping line; summary under it; a rule between rows |
| Keyword chip | `.chip` | mono 11 px, `--muted` on `--raised`, 1 px `--line`, radius 3 px |
| Meter | `meter` | 6 px high, radius 3 px, track `--line`, fill `--accent` |
| Notice | `.notice` | `--warn-bg`, 1 px `--warn-line`, radius 6 px, a state dot before the text |
| Button | `button`, `.primary`, `.ghost` | 34 px high, radius 5 px. Default: `--raised` + `--line`. Primary: `--accent` + `--on-accent`, weight 600. Ghost: no border, `--muted`. Disabled: opacity 0.45 |
| Input, select | `input`, `select` | 34 px high, `--input`, 1 px `--line`, radius 5 px; numbers and dates in mono |
| Table | `table` in `.table-wrap` | header as in "Typography", cell padding 10×12 px, row rules `--line`, wrapper with `overflow-x: auto` |

State words map to colors as follows: `ok`, `enabled`, `running` → ok; `paused`, `partial` → warn;
`failed`, errors, `down` → fail; `never synced`, `disabled`, `internal` → none (`--faint`).

## Pages

### Summary

1. Notice "Syncing is paused." with a link to Sources, only when paused.
2. Tile row: Spend today (value, "of $X daily limit", meter), Cards today (the same), Spend this
   month (value, card count), MCP failures, 24 h.
3. Two columns in a wrapping flex row: "Newest cards" (`flex: 3 1 520px`, card rows, link "Open
   feed") and "Sources" (`flex: 1 1 300px`, link "Manage").
4. A source row in the "Sources" panel: name, state badge with the last result, and one mono line
   `<last sync> · +N items · +N cards` or `no sync yet`. An internal source row shows the `internal`
   badge and the mono line `last write <time> · N cards` or `no writes yet`. The last row is
   `Exchange` with its state.

The three htmx sections keep their ids and triggers: `summary-sources`, `summary-cards`,
`summary-cost`. `summary-cost` now renders the tile row.

### Search

1. The filter form in a panel: Query (wide), Project, Type, From, To, primary button "Search".
2. Panel "Results": a card row with the rank number on the left (mono, `--faint`) and the score on
   the right (number in mono 13 px, a 72 px meter under it; the meter maximum is the top score of
   the page).
3. "More results" as a centered default button.

### Feed

1. The project filter sits in the page header.
2. One panel per day. The panel title is the date in mono 13 px `--text` and the weekday in sans
   12 px `--muted`.
3. A card row with the time (`HH:MM`, mono, `--faint`) on the left; the row meta shows the project
   only.
4. "Older cards" as a centered default button.

### Card

The header shows `Card` and the card id (`#1265`, mono, `--faint`). Two columns in a wrapping flex
row.

- **Main** (`flex: 3 1 520px`): a panel with the meta line (type, project, date), the title and the
  text; panel "Atoms" (type + text per row, count on the right); panel "Related cards" (type, title
  link, project per row, count on the right).
- **Side** (`flex: 1 1 300px`): panel "Details" as a `dl` with Importance (and "Pinned"), Source
  (name and record kind), Record (title), Path; panel "Keywords" as chips; panel "Entities" (name
  in mono, kind on the right).

"Superseded by" and "Conflicts with" are rows in "Details" with links to the cards; "Origin" is a
row there too. They are not in the mockup.

### Sources

1. A bar with the sync state and the actions. Paused: the notice "Syncing is paused. No source will
   sync until you resume.", primary "Resume", disabled "Sync all sources". Running: default "Pause"
   and "Sync all sources".
2. Panel "Collectors" with a table: Source (name, kind under it in mono), State (badge), Interval,
   Last sync, Result (badge and a mono line `items N · segments N · cards N · parse errors N`),
   Warnings, and a "Sync now" button per row. When only internal sources exist, the panel shows "No
   collectors yet." When there are no sources, it shows "No sources yet."
3. Panel "Internal sources", only when internal sources exist. The table has: Source (name, kind
   under it in mono), State (the `internal` badge, tone none), Cards, Last write (the time, or `no
   writes yet` in `--faint`), Warnings. This table has no Interval, no `never synced` and no "Sync
   now" button, because the daemon does not sync these sources.

### Queue and cost

1. Section "Queue": six tiles (Open, Pending, Processing, Carded, Skipped, Failed). A zero value is
   `--faint`.
2. Panel "Failed segments": the same table as now, or "No failed segments."
3. Section "Spend and limits": the three spend tiles of Summary.
4. Panel "Last 30 days": rows `day · spend · cards · meter` in two CSS columns
   (`columns: 2 340px`). A day with zero spend is `--faint`. The panel title row shows the largest
   daily spend.

### Settings

1. A row with the count of settings that differ from their defaults and the primary "Save". The
   same row repeats under the form.
2. One panel per group. A setting row: the label and a mono line `Default: … · Range: …` on the
   left; on the right a `changed` badge (when the value differs from the default), the control
   (170 px, mono) and a ghost "Reset" button, disabled when the value is the default. A changed
   input has an `--accent` border.
3. "Files and locations" stays as the first panel, as a `dl`. It is not in the mockup.

Groups: **LLM** (provider, model name, call timeout, largest card input), **Cost and limits** (input
price, output price, daily card limit, daily cost limit, daily contradiction check cost limit),
**Search** (number of results, age half-life), **Sessions and cards** (idle minutes, fewest user
turns, fewest characters, tool calls of a run, minutes of a run, card pairs checked for
contradictions).

## Data the templates need

These points need Go changes, not only templates and CSS:

- **Status block in the side menu**: the layout needs the daemon state and the paused flag on
  every page, and an htmx trigger to refresh the block (like `status-banner`).
- **Setting groups**: every settings field needs a group name and the groups need an order.
- **Changed flag**: every settings field needs "differs from the default", and the page needs the
  count.
- **Feed time**: a template function that prints only `HH:MM`.
- **Search score meter**: the top score of the page as the meter maximum.
- **Card type**: a template function that returns the class and the glyph for a type.
- **Largest daily spend** as a formatted value for the "Last 30 days" title row (the model already
  has the maximum for the meters).

## Decisions

These points were open in the first draft. The spec closes them (feature 027, Clarifications).

- **Fonts**: closed. The panel vendors IBM Plex Sans and IBM Plex Mono as `woff2` files with the
  Latin and Cyrillic ranges. The OFL text and `VENDOR.md` record them. The system stacks stay as the
  fallback. Spec: Clarifications, session 2026-11-17.
- **`error_fix` label**: closed. The panel shows `error_fix`, the store name, not the TUI label
  `fix`. Spec: Clarifications, session 2026-11-17.
- **"LLM model name" range**: closed. This setting is a text field and shows no range. The old
  "Range: 1 to 100" was a bug. Spec: Edge Cases and FR-038.

## Spec Kit input

Input for `/speckit-specify`:

«Visual refresh of memortex-panel by docs/design/panel-visual.md and the mockups in
docs/design/panel-visual/: color tokens as CSS custom properties with light and dark values chosen
by prefers-color-scheme; a side menu with a daemon and sync status block instead of the top link
row; panels, tiles, state badges, a notice and styled meters; card types as a colored glyph plus
name, the same colors and glyphs as the TUI for decision, note and fix; card rows with a two-line
summary on Summary, Search and Feed; the Card page in two columns; the Sources table with state
badges; queue counts and spend as tiles and the last 30 days in two columns; settings in four groups
with a changed mark. Routes, forms, htmx targets, SSE events and texts stay as in
specs/009-panel/contracts/routes.md. All styles are classes in panel.css: the CSP allows no inline
style. No CDN and no new script; every page still works without JavaScript. The fonts decision
(vendored IBM Plex or system stacks) is taken in clarify. Golden files are regenerated. Covers
FR-72, FR-73.»
