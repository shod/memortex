---

description: "Task list for the panel visual refresh"
---

# Tasks: Panel Visual Refresh

**Input**: Design documents from `specs/027-panel-visual-refresh/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ui.md, quickstart.md

**Tests**: Requested by the spec (FR-041…FR-044) and by constitution principle VI. Test tasks come
before the code they check. A red test may commit with an API stub.

**Organization**: Tasks are grouped by user story. All code is in `internal/panel/`.

**Look reference for every task**: `docs/design/panel-visual.md` and the mockup of the page in
`docs/design/panel-visual/`. Class names, parts and template functions: `contracts/ui.md`.

**Rules for every task**: no `style` attribute, no `<style>` element, no external URL, no new
script. Keep every route, form field name, htmx id, `hx-trigger` and existing user text of
`specs/009-panel/contracts/routes.md` and `live.md`. After a template change, regenerate the golden
files with `mise exec -- go test ./internal/panel -update` and review the diff.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US5)

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Vendored fonts and their serving.

- [x] T001 Download the pinned `@ibm/plex-sans` and `@ibm/plex-mono` npm tarballs and copy the Latin-1 and Cyrillic split `woff2` files of Sans 400, 500, 600 and Mono 400, 500 (10 files) to `internal/panel/web/static/fonts/`; copy the SIL OFL 1.1 text to `internal/panel/web/static/fonts/OFL.txt` (research R2; if the package has no Cyrillic split, use the complete `woff2` of the five weights and write the reason)
- [x] T002 Add the IBM Plex records to `internal/panel/web/static/VENDOR.md`: package versions, source URLs, final file names, SHA-256 per file, license SIL OFL 1.1 with the license text, reason (research R2)
- [x] T003 [P] Write a failing test in `internal/panel/handler_test.go` (new file): `GET /static/fonts/<file>.woff2` answers 200 with `Content-Type: font/woff2` and `Cache-Control: max-age=86400`; `GET /static/fonts/OFL.txt` and `GET /static/VENDOR.md` answer 404 (research R3)
- [x] T004 Serve `.woff2` in `staticHandler` in `internal/panel/handler.go`: set `Content-Type: font/woff2` in the handler, not through the MIME table; keep 404 for other extensions; make T003 pass

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Tokens, base styles, shell, side status and shared helpers. Every page needs them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

### Tests first

- [x] T005 [P] Write failing table tests for `stateOf` in `internal/panel/state_test.go`: `ok`, `enabled`, `running` → ok; `paused`, `partial` → warn; `failed`, `error`, `errors`, `down` → fail; `never synced`, `disabled`, `unknown` and any other word → none; the word is never empty (data-model StateBadge)
- [x] T006 [P] Write failing table tests for `cardType` in `internal/panel/cardtype_test.go`: for `note`, `decision`, `error_fix`, `task`, `howto`, `idea`, `person`, `run`, `outcome` the class is `type-<name>`, the name is the store name (`error_fix` stays `error_fix`, FR-023) and the glyph is the SVG of the design; an unknown type gives `type-unknown`, the `note` glyph and its own name; every glyph has `viewBox="0 0 10 10"`, `aria-hidden="true"` and no `style` (data-model CardTypeStyle)
- [x] T007 [P] Write failing tests for `views.sideStatus` and the part `side-status` in `internal/panel/side_test.go`: daemon answers, not paused → Daemon ok `running`, Sync ok `running`; paused → Sync warn `paused`; daemon down with no cache → Daemon fail `down`, Sync none `unknown`; refused → Daemon fail `error`; the address is the panel listen address; `GET /parts/side-status` returns `id="side-status"` with the four triggers of contracts/ui.md (data-model SideStatus)
- [x] T008 [P] Write a failing contrast test in `internal/panel/contrast_test.go`: parse the light `:root` block, the dark `@media (prefers-color-scheme: dark)` block and the nine type color rules of `internal/panel/web/static/panel.css`; check that both blocks define all 17 tokens; text tokens `--text`, `--muted`, `--faint`, `--accent`, `--ok`, `--warn`, `--fail` ≥ 4.5:1 on `--bg`, `--surf`, `--raised`; `--on-accent` on `--accent` ≥ 4.5:1; every type color ≥ 4.5:1 on `--surf`; in both themes (research R11, SC-002)

### Implementation

- [x] T009 [P] Implement `stateOf` and the `StateBadge` type in `internal/panel/state.go`; register `stateOf` in `renderFuncs` in `internal/panel/render.go`; make T005 pass
- [x] T010 [P] Implement `cardType`, `CardTypeStyle` and the table of nine constant SVG glyphs in `internal/panel/cardtype.go`; register `cardType` in `renderFuncs`; make T006 pass
- [x] T011 Write the base of `internal/panel/web/static/panel.css`: the 17 tokens with light values on `:root` and dark values in `@media (prefers-color-scheme: dark)`, `color-scheme: light dark`, the `@font-face` rules for the 10 font files with `font-display: swap` and `unicode-range`, the sans and mono stacks, the type scale of the design "Typography", and no literal color outside the token blocks and the type rules; make T008 pass (research R1, R2)
- [x] T012 Add the shared components to `internal/panel/web/static/panel.css` with the class names of contracts/ui.md: `.panel`, `.panel-head`, `.panel-body`, `.tiles`, `.tile*`, `.state*`, `.type*` (nine colors per theme), `.card-row`, `.card-meta`, `.card-summary` (two-line clamp), `.chip`, `.notice`, buttons (`.primary`, `.ghost`, disabled opacity 0.45), inputs and selects, tables in `.table-wrap`, `meter` with its WebKit and Mozilla pseudo-elements (research R6, R12)
- [x] T013 Add `Side SideStatus` and `Header string` to `Page` in `internal/panel/render.go`; implement `views.sideStatus(ctx)` with `loadView` and cache key `side` in `internal/panel/side.go`; pass the panel listen address from `internal/panel/serve.go` to the views; add `side-status` to `partsHandler` in `internal/panel/page_summary.go`; fill `Side` in every page handler; make T007 pass (research R5)
- [x] T014 Rewrite the shell in `internal/panel/web/templates/layout.html`: `.shell` wrapping row; `.side` with the name `brain` + `panel`, six links with a 16 px inline stroke SVG icon each (`stroke="currentColor"`, `aria-hidden="true"`), `aria-current="page"` on the active link; the sub-templates `side-nav`, `side-status` (Daemon and Sync badges, address), `state` and `card-type`; `.main` with `.page-head` (`h1` and the header form slot); the `status-banner` block keeps its id, place and htmx attributes and uses `.notice` with a fail dot (FR-010…FR-014, FR-024)
- [x] T015 Add the shell layout rules to `internal/panel/web/static/panel.css`: side `flex: 1 1 208px`, main `flex: 999 1 560px` with `min-width: 0` and padding `0 28px 40px`, content max 1240 px, menu items 34 px high, the active item style, the status block (design "Shell")
- [x] T016 Extend `internal/panel/nojs_test.go`: every full page has the side status block with a Daemon and a Sync badge and a word, without JavaScript (FR-041, FR-012)
- [x] T017 Regenerate the golden files in `internal/panel/testdata/` for the new shell and review the diff against the mockups; run `mise run check`

**Checkpoint**: Foundation ready — the shell and the shared components work on every page.

---

## Phase 3: User Story 1 - One shell on every page (Priority: P1) 🎯 MVP

**Goal**: The side menu, the status block, the header and the theme are right on all seven pages.

**Independent Test**: Render each page against fixtures; check the side menu, the current-page
mark, the status block and the header in the golden files; open the panel in light and dark themes.

- [x] T018 [US1] Write failing tests in `internal/panel/render_test.go`: each of the seven pages marks exactly one link with `aria-current="page"` (Card marks none); the header form is the quick search on Summary, Card, Sources and Queue, the project filter on Feed and none on Search and Settings (design "Shell")
- [x] T019 [US1] Move the quick search form and the Feed project filter into the `.page-head` slot through `Page.Header` in `internal/panel/page_summary.go`, `page_card.go`, `page_sources.go`, `page_queue.go`, `page_feed.go` and their templates in `internal/panel/web/templates/`; keep the form fields and actions; make T018 pass
- [x] T020 [US1] Add the narrow-window rules to `internal/panel/web/static/panel.css`: the side menu stacks above the content, titles and summaries wrap with `overflow-wrap: anywhere`, only `.table-wrap` scrolls horizontally (FR-014, SC-006)
- [x] T021 [US1] Regenerate the golden files of the seven pages and review the diff; run `mise run check`

**Checkpoint**: US1 works on its own: every page has the new shell.

---

## Phase 4: User Story 2 - Scan cards fast (Priority: P1)

**Goal**: Card rows with the type label and a two-line summary on Summary, Search and Feed.

**Independent Test**: Render Summary, Search and Feed with fixture cards of all nine types and one
unknown type; check the type class, glyph, name and the summary clamp class in the golden files.

- [x] T022 [P] [US2] Add fixture cards of all nine types and one unknown type, with a five-line summary and an emoji and CJK title, to the panel test backend in `internal/panel/helpers_test.go` or `internal/panel/testdata/api/`
- [x] T023 [P] [US2] Write failing tests for `hhmm` and `weekday` in `internal/panel/render_test.go`: local `15:04`, `-` for the zero time; English weekday name in the local zone (research R8)
- [x] T024 [P] [US2] Write failing tests for the search view in `internal/panel/page_search_test.go`: `TopScore` is the largest score of the page; the meter max is `TopScore` if > 0, else 1 (all zero scores give empty meters, no error); `Rank` is offset + index + 1; the "More results" part computes its own `TopScore` (research R7)
- [x] T025 [US2] Implement `hhmm` and `weekday` in `internal/panel/render.go` and register them; make T023 pass
- [x] T026 [US2] Add `TopScore` and `Rank` to the search view in `internal/panel/page_search.go`; make T024 pass
- [x] T027 [US2] Add the `card-row` sub-template to `internal/panel/web/templates/layout.html`: type label, title link, project and date in one wrapping `.card-meta` line, summary in `.card-summary` (FR-025)
- [x] T028 [US2] Rewrite the "Newest cards" panel in `internal/panel/web/templates/summary.html` with card rows and the "Open feed" link; keep the `summary-cards` id and triggers (FR-030)
- [x] T029 [US2] Rewrite `internal/panel/web/templates/search.html`: the filter form in a panel (Query, Project, Type, From, To, primary "Search"), the "Results" panel with card rows, rank on the left, score number and a 72 px `<meter>` on the right, "More results" as a centered button; keep form field names and htmx targets (FR-032)
- [x] T030 [US2] Rewrite `internal/panel/web/templates/feed.html`: one panel per day with the date (mono) and the weekday in the title, rows with `hhmm` time and the project only, "Older cards" as a centered button; keep the `feed-top` part, the cursor link and its htmx attributes (FR-033)
- [x] T031 [US2] Regenerate the golden files of Summary, Search and Feed and review the diff; run `mise run check`

**Checkpoint**: US1 and US2 work: the card lists are fast to scan.

---

## Phase 5: User Story 3 - Status pages at a glance (Priority: P2)

**Goal**: Tiles, state badges and the notice on Summary, Sources and Queue and cost.

**Independent Test**: Render Summary, Sources and Queue with fixtures for a paused and a running
state; check tiles, badges, the notice and the 30-day list in the golden files.

- [x] T032 [P] [US3] Write failing tests in `internal/panel/page_queue_test.go`: `MaxDaySpend` is the largest daily spend formatted with `money`, `$0.00` when all days are zero; a zero tile value and a zero-spend day carry the faint class (data-model Queue and cost view)
- [x] T033 [US3] Add `MaxDaySpend` and the zero flags to the queue view in `internal/panel/page_queue.go`; make T032 pass
- [x] T034 [US3] Rewrite the `summary-cost` part in `internal/panel/web/templates/summary.html` as the tile row (Spend today with limit and meter, Cards today with limit and meter, Spend this month with card count, MCP failures 24 h), and the paused notice with a link to Sources above it only when paused; keep the id and triggers (FR-030)
- [x] T035 [US3] Rewrite the `summary-sources` part in `internal/panel/web/templates/summary.html`: a "Sources" panel with the link "Manage", per source the name, a state badge with the last result and the line `<last sync> · +N items · +N cards` or `no sync yet`, and the last row `Exchange` with its state; keep the id and triggers (FR-031)
- [x] T036 [US3] Rewrite `internal/panel/web/templates/sources.html`: the sync bar (paused: notice "Syncing is paused. No source will sync until you resume.", primary "Resume", disabled "Sync all sources"; running: "Pause" and "Sync all sources"), the "All sources" panel with the table in `.table-wrap` (Source with kind, State badge, Interval, Last sync, Result badge with `items N · segments N · cards N · parse errors N`, Warnings, "Sync now"); keep the `sources-list` part and the form posts (FR-035)
- [x] T037 [US3] Rewrite `internal/panel/web/templates/queue.html`: section "Queue" with six tiles (Open, Pending, Processing, Carded, Skipped, Failed), panel "Failed segments" (table or "No failed segments."), section "Spend and limits" with the three spend tiles, panel "Last 30 days" with rows `day · spend · cards · meter` in `.days` (two CSS columns) and the largest daily spend in the title row; keep the `queue-counts` and `cost` parts (FR-036)
- [x] T038 [US3] Add the `.days` rule (`columns: 2 340px`) and the tile row details to `internal/panel/web/static/panel.css`
- [x] T039 [US3] Regenerate the golden files of Summary, Sources and Queue (paused and running fixtures) and review the diff; run `mise run check`

**Checkpoint**: US3 works: status pages read at a glance.

---

## Phase 6: User Story 4 - Read one card in two columns (Priority: P2)

**Goal**: The Card page in a main and a side column.

**Independent Test**: Render the Card page with a fixture card that has atoms, related cards,
keywords, entities, a "Superseded by" and a "Conflicts with" link; check the golden file.

- [x] T040 [P] [US4] Extend the card fixture in `internal/panel/page_card_test.go` (or `internal/panel/testdata/api/`) with atoms, related cards, keywords, entities, importance, pinned, superseded-by, conflicts-with and origin; write failing assertions for the header id (`#<id>`), the panel counts and the "Details" rows
- [x] T041 [US4] Rewrite `internal/panel/web/templates/card.html`: header `Card` + `#<id>` (mono, faint); `.cols` with `.col-main` (panel with meta line, title, text at most 72ch; panels "Atoms" and "Related cards" with type labels and counts) and `.col-side` (panel "Details" as `dl`: Importance and "Pinned", Source, Record, Path, Superseded by, Conflicts with, Origin; panel "Keywords" as chips; panel "Entities"); make T040 pass (FR-034)
- [x] T042 [US4] Add the `.cols`, `.col-main`, `.col-side` and card text rules to `internal/panel/web/static/panel.css` (main `flex: 3 1 520px`, side `flex: 1 1 300px`)
- [x] T043 [US4] Regenerate the Card golden file and review the diff; run `mise run check`

**Checkpoint**: US4 works: one card reads in two columns.

---

## Phase 7: User Story 5 - See changed settings (Priority: P3)

**Goal**: Settings in four groups with the changed mark and count.

**Independent Test**: Render Settings with fixture values where two fields differ from defaults;
check the groups, the badges, the count and the disabled state of "Reset".

- [x] T044 [P] [US5] Write failing tests in `internal/panel/page_settings_test.go`: groups in the order LLM, Cost and limits, Search, Sessions and cards with the keys of research R9; an unknown key goes to a last group "Other", which is absent when empty; `Changed` compares by type ("int and float by parsed number, bool by value, enum and text by exact string", so `0.1` equals the default `0.10`); `ChangedCount` counts them; a `text` field has `ShowRange` false
- [x] T045 [P] [US5] Write a failing test that every key of the daemon settings table in `internal/api/settings.go` has a group in the panel table; place it where `.go-arch-lint.yml` allows the import, or check the full key list of the panel fixture in `internal/panel/testdata/api/` (research R9)
- [x] T046 [US5] Implement the group table, `settingGroup`, `Changed`, `ShowRange` and `ChangedCount` in `internal/panel/page_settings.go`; make T044 and T045 pass; keep every form field name and the save, 422, 502 and 503 behavior
- [x] T047 [US5] Rewrite `internal/panel/web/templates/settings.html`: "Files and locations" first as a `dl` panel; the count row with the primary "Save" above and under the form; one panel per group; a setting row with the label, `Default: …` and `Range: …` (only when `ShowRange`), a `changed` badge, the control (170 px, mono, `.changed` border when changed) and a ghost "Reset" button that is disabled when the value is the default (FR-037…FR-039)
- [x] T048 [US5] Add the setting row and form width (880 px) rules to `internal/panel/web/static/panel.css`
- [x] T049 [US5] Regenerate the Settings golden file and review the diff; run `mise run check`

**Checkpoint**: All user stories work.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T050 Write `internal/panel/markup_test.go`: render all seven pages and every part of `/parts/{name}` with fixtures (paused, running, daemon down); fail on `style=`, `<style`, `http://`, `https://`, and on any `src` or `href` that does not start with `/`, `#` or `?`; fail on a `<script>` other than `/static/htmx.min.js` and `/static/live.js` (research R10, FR-043, SC-001)
- [x] T051 [P] Update `specs/009-panel/contracts/routes.md`: add `side-status` to the `/parts/{name}` list and `.woff2` fonts to `/static/*` (contracts/ui.md "Routes")
- [x] T052 [P] Update `docs/design/panel-visual.md` "Open points": fonts are vendored IBM Plex, the label is `error_fix`, the "LLM model name" field shows no range (spec Clarifications)
- [x] T053 Run `mise exec -- go test ./internal/panel -p 1` and `mise run check`; fix any failure without disabling a rule
- [x] T054 Run the manual check of `specs/027-panel-visual-refresh/quickstart.md` in both themes, at 360 px width and without JavaScript; write the result in the task note (SC-004, SC-005, SC-006)
- [x] T055 Run `graphify update .`

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup (the font files for `@font-face`); blocks all stories.
- **US1 (Phase 3)**: depends on Foundational.
- **US2 (Phase 4)**: depends on Foundational; uses the header slot of US1 only for the Feed filter
  (T030 after T019).
- **US3 (Phase 5)**: depends on Foundational; T034 and T035 edit `summary.html` after T028.
- **US4 (Phase 6)**: depends on Foundational.
- **US5 (Phase 7)**: depends on Foundational.
- **Polish (Phase 8)**: depends on all stories.

### Within Each Story

- Tests first, then view model code, then templates, then CSS, then the golden files.
- `panel.css` and `layout.html` are shared files: tasks that edit them run one after another.

### Parallel Opportunities

- T003 with T001/T002.
- T005, T006, T007, T008 together; then T009 and T010 together.
- T022, T023, T024 together.
- US4 and US5 can run in parallel with US3 after Foundational, except their `panel.css` tasks.
- T051 and T052 together.

---

## Parallel Example: Foundational tests

```text
Task: "T005 stateOf table tests in internal/panel/state_test.go"
Task: "T006 cardType table tests in internal/panel/cardtype_test.go"
Task: "T007 sideStatus tests in internal/panel/side_test.go"
Task: "T008 contrast test in internal/panel/contrast_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and check: every page has the new shell, the status block and the theme.

### Incremental Delivery

1. Setup + Foundational → the shell and components are ready.
2. US1 → shell on every page (MVP).
3. US2 → card lists.
4. US3 → status pages.
5. US4 → Card page.
6. US5 → Settings.
7. Polish → markup test over all pages, contract and design doc updates, manual check.
