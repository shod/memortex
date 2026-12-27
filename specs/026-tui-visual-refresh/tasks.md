---

description: "Task list for the TUI visual refresh"
---

# Tasks: TUI Visual Refresh

**Input**: Design documents from `specs/026-tui-visual-refresh/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ui-visual.md,
contracts/cli-layout.md, quickstart.md

**Tests**: Requested by the spec (FR-041, FR-042, FR-043) and by constitution principle VI. Test
tasks come before the code they check. A red test may commit with an API stub.

**Organization**: Tasks are grouped by user story. All code is in `internal/tui/`.

**Look reference for every task**: `docs/design/tui-visual.md` (mockups) and
`specs/026-tui-visual-refresh/contracts/ui-visual.md` (checkable rules).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US4)

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: Dependencies and fixtures.

- [x] T001 Move `github.com/charmbracelet/colorprofile` and `github.com/charmbracelet/x/ansi` from the indirect block to the direct `require` block of `go.mod` (no version change, research R2); run `mise exec -- go mod tidy` and confirm that `go.sum` does not get new modules.
- [x] T002 [P] Add the fixture `internal/tui/testdata/api/wide.json`: a search answer in the shape of `internal/tui/testdata/api/search.json` with 3 hits, one title `🚀 Launch notes`, one title `検索の設計と実装のメモ` (longer than the title column), one ASCII title; and a full card in the shape of `card.json` with the title `🚀 検索 FTS5 notes` (research R8).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The theme, the glyph set and the frame helpers that every screen uses.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T003 [P] Write `internal/tui/theme_test.go` (red): a table of 13 roles × 3 profiles (`colorprofile.TrueColor`, `ANSI256`, `ANSI`) with the values of `docs/design/tui-visual.md` "Color roles" (39 cases, FR-043, SC-002); `selBg` on `ANSI` gives reverse video and no background; `chipBg` on `ANSI` gives no background; `fg` on `ANSI` gives no foreground; profiles `Ascii` and `NoTTY` give empty styles (rendered text has no `\x1b`, FR-005). Glyph tests: `glyphsFor(false)` returns the Unicode set and `glyphsFor(true)` the ASCII set of `data-model.md` "Glyph set"; `asciiMode(env)` is true for `MEMORTEX_TUI_ASCII=1`, for `LC_ALL=ja_JP.UTF-8`, for `LANG=zh_CN` when `LC_ALL` and `LC_CTYPE` are empty, for `LC_CTYPE=ko_KR`; false for `LANG=en_US.UTF-8`, `LANG=ru_RU.UTF-8` and an empty env (research R4).
- [x] T004 [P] Write `internal/tui/frame_test.go` (red): `fitLine` returns exactly `w` cells for plain ASCII, a styled string, `🚀` titles and CJK titles, ends a cut text with `…`, never splits a wide character (FR-030…FR-032, research R3); `meter(score)` gives `round(clamp(score,0,1)×5)` filled cells for 0, 0.09, 0.44, 0.84, 1, 1.7, −0.2; `boxes(n)` gives `min(max(n,0),5)` cells (research R6); `sectionTitle("Summary", w)` is the title, a space and `─` to width `w`; `rowGutter(true)` is `▌` and `rowGutter(false)` is two spaces; `chip("sqlite")` is ` sqlite ` in no-color mode; `scrollThumb(h, total, offset)` follows research R7 (full edge when `total ≤ h`, thumb at top for offset 0, at bottom for the last offset).
- [x] T005 Create `internal/tui/theme.go`: type `theme` with one `lipgloss.Style` per role of `data-model.md` "Theme", derived styles `tabActive`, `selRow`, `chip`, `title`, `sectionTitle`, `key`, and a `glyphs` field; `newTheme(p colorprofile.Profile, ascii bool) theme` built with `lipgloss.Complete(p)` (research R1); `glyphsFor(ascii bool)`; `asciiMode(getenv func(string) string) bool`; a `typeGlyph(t string) (glyph string, style lipgloss.Style)` per `data-model.md` "Card type mapping". Make T003 green.
- [x] T006 Create `internal/tui/frame.go`: `fitLine` with `ansi.Truncate(s, w, "…")` and space padding measured with `lipgloss.Width`; `meter`, `boxes`, `sectionTitle`, `rowGutter`, `chip`, `scrollThumb`, and `rightAlign(left, right string, w int) string` that puts `right` at the end of a `w`-cell line and cuts `left` first. Replace the rune-loop `truncate` in `internal/tui/view.go` with a call to `ansi.Truncate` (keep the name `truncate` so callers do not change). Make T004 green.
- [x] T007 Replace `styles` with `theme` in `internal/tui/model.go` and `internal/tui/styles.go`: the `Model` field becomes `theme theme`; `newModel` builds `newTheme(colorprofile.NoTTY, false)`; delete `styles.go` and move every `m.styles.X` use to the matching role (`border`→`line`, `ok`→`ok`, `bad`→`bad`, `dim`→`dim`, `title`→`title`, `tabActive`→`tabActive`, `tab`→`dim`, `body`→`fg`). All existing tests and golden files stay green (no visual change yet).
- [x] T008 Handle `tea.ColorProfileMsg` in `Model.Update` in `internal/tui/model.go`: rebuild `m.theme = newTheme(msg.Profile, m.ascii)`. In `internal/tui/main.go` remove `m.styles = newStyles(true)`, set `m.ascii = asciiMode(getenv)` (the `getenv` parameter of `Main`) and keep the no-color start theme until the message arrives. Add a test in `internal/tui/model_test.go`: a `tea.ColorProfileMsg{Profile: colorprofile.TrueColor}` makes `View()` contain `\x1b[`; `colorprofile.NoTTY` gives no `\x1b`.

**Checkpoint**: Theme and helpers ready; screens look as before.

---

## Phase 3: User Story 1 - Read a screen at a glance (Priority: P1) 🎯 MVP

**Goal**: Rounded frame, filled active tab, selected row with `▌` and background, help line as key
plus label, on all screens.

**Independent Test**: No-color golden files of the four screens show the new frame (rules L1…L7
of `contracts/ui-visual.md`); a TrueColor render shows the active tab background.

### Tests for User Story 1

- [x] T009 [P] [US1] Write `internal/tui/view_frame_test.go` (red): for each screen (Search with hits, Recent, Card, Status) at 80×24 and 120×40 in no-color mode check rules L1…L7 of `contracts/ui-visual.md`: every line has the window width; line 1 starts with `╭─ memortex-tui` and ends with `─╮`; the last line starts with `╰─` and ends with `─╯`; body lines start and end with `│`; the active tab is ` 1 Search ` without brackets; help hints have no `·`; the selected row starts with `▌ `. Also: with a TrueColor theme the active tab text carries the accent background (`48;2;122;162;247`).

### Implementation for User Story 1

- [x] T010 [US1] Rewrite `topLine` and `headerLeft` in `internal/tui/view.go`: `╭─` + `memortex-tui` in `title`+`accent` bold + two spaces + tabs separated by two spaces (active: ` N Name ` in `tabActive`; inactive: `dim`; short form keeps only the number, contract order unchanged) + `─` fill in `line` + ` <conn> ` + `─╮` (FR-011, FR-012, FR-017). Keep the cut order and `connParts` texts of `specs/014-tui/contracts/cli.md`.
- [x] T011 [US1] Rewrite `bottomLine` in `internal/tui/view.go`: `╰─` + hints `key label` (key in `key` style, label in `dim`) separated by two spaces + `─` fill + optional position in `dim` + `─╯` (FR-013). Add a `helpPosition() string` method on `Model` that returns `""` for now (screens fill it in US3).
- [x] T012 [US1] Change `render` and `bodyLines` in `internal/tui/view.go`: side edges `│` in `line`; every body line goes through `fitLine(line, inner)` (FR-031); keep the "Window too small" message.
- [x] T013 [US1] Replace `marker` in `internal/tui/search.go` with `rowGutter`, and apply `theme.selRow` across the full inner width (pad with `fitLine` before the style) to the selected row in `hitLines` (`internal/tui/search.go`), `feedLines` (`internal/tui/feed.go`), picker lines and the related rows of `cardText` (`internal/tui/card.go`) (FR-015). Inside the selected row use `selDim` for dim parts.
- [x] T014 [US1] Restyle the full help (`?`) in `bodyText` of `internal/tui/view.go`: `sectionTitle("Keys", …)` and rows `key` (bold) + `dim` label in a fixed key column.
- [x] T015 [US1] Regenerate the golden files with `mise exec -- go test ./internal/tui/ -run Golden -update`; review each diff in `internal/tui/testdata/*.golden` against rules L1…L7; make T009 green.
- [x] T016 [US1] Replace the "Screen layout" example block of `specs/014-tui/contracts/cli.md` with the block of `specs/026-tui-visual-refresh/contracts/cli-layout.md` and add its reference line (FR-040). Change no other line of the contract.

**Checkpoint**: All screens have the new frame, tabs, selection and help line.

---

## Phase 4: User Story 2 - Colors that work in every terminal (Priority: P1)

**Goal**: Each profile renders with its design values.

**Independent Test**: Render the Search screen with each profile forced and check the escape
codes of four roles.

### Tests for User Story 2

- [x] T017 [P] [US2] Write `internal/tui/view_profile_test.go` (red until T018): render Search with hits at 80×24 for `TrueColor`, `ANSI256`, `ANSI`, `NoTTY`. TrueColor: the frame uses `38;2;59;65;80`, the selected row `48;2;38;48;74`. ANSI256: frame `38;5;238`, selected row `48;5;236`. ANSI: the selected row uses reverse video (`7`) and no background code; chips have no background. NoTTY: no `\x1b`. Every line has the window width in all four (escape codes do not count).

### Implementation for User Story 2

- [x] T018 [US2] Fix the theme or renderers in `internal/tui/theme.go` and `internal/tui/view.go` until T017 is green. Check FR-004: no style sets a background except `tabActive`, `selRow` and `chip`; add an assertion for this in `internal/tui/theme_test.go`.
- [x] T019 [US2] Respect `NO_COLOR` in `internal/tui/main.go`: when `NO_COLOR` is set and not empty, keep the NoTTY theme and ignore `tea.ColorProfileMsg` (`m.noColor` flag checked in `Update`, `internal/tui/model.go`). Add a test in `internal/tui/model_test.go`.

**Checkpoint**: US1 and US2 together are the MVP.

---

## Phase 5: User Story 3 - Screen-specific visuals (Priority: P2)

**Goal**: The four screens match the mockups of `docs/design/tui-visual.md`, with every existing
content line kept (research R5).

**Independent Test**: Regenerated golden files match the mockup structure; behavior tests of
features 014, 023, 024 and 025 pass.

### Tests for User Story 3

- [x] T020 [P] [US3] Write `internal/tui/view_screens_test.go` (red): Search row with score 0.84 contains `▮▮▮▮▯ 0.84`; types decision, note, fix show `◆ decision`, `○ note`, `▲ fix`, an unknown type `person` shows `person` without a glyph (FR-016); `+ 12 more` appears when more results exist (FR-022); Recent shows a day heading `today ╌…` that reaches the frame (FR-023) and `—` for a card without a project; Card shows `◆ pinned` for a pinned card, the meta line with `importance ■■■■□` for importance 4, section titles `Summary`, `Atoms`, `Related`, `Source` (FR-024), and keyword chips; Status with queue 7/2/1 shows `■■■■■ 7 pending   ■■ 2 processing   ■ 1 failed` (FR-028), `◇ paused` for carder `paused_budget` (FR-029), and `● 3 failures` for an MCP count of 3.

### Implementation for User Story 3

- [x] T021 [US3] Rewrite `searchBody`, `queryLine` and `hitLines` in `internal/tui/search.go` per `contracts/ui-visual.md` "Screen rules" Search: inner rounded query box (border `accent` while the input has focus, `line` otherwise) with `N results` right-aligned (`rightAlign`); chips `project: <v> ▾` and `type: <v> ▾` with `p / t filter` right-aligned; `dim` column header; rows with the gutter, title (grows with width), project in `project` role, type glyph + name, date, `meter` + score `%.2f` in `dim`; `+ N more` line (FR-020…FR-022). Keep "No cards found.", "Card not found." and the picker texts. Set the help position `sel/total`.
- [x] T022 [US3] Rewrite `feedBody` and `feedLines` in `internal/tui/feed.go`: header line `project` + chip `<project or all projects> ▾` and `N cards` right-aligned; a day heading per group as `dim` bold label + space + `╌` in `line` to the frame; rows: gutter, title, project or `—` (`dim`), type glyph + name, time `HH:MM` right-aligned (FR-023). Keep the paging and `(stale)` behavior. Set the help position `sel/total`.
- [x] T023 [US3] Rewrite `cardText` and `cardBody` in `internal/tui/card.go` per `contracts/ui-visual.md` Card and research R5: title bold + `◆ pinned` (`warn`) right-aligned; meta line; `Superseded by` / `Conflicts with` under the meta line; sections Summary, Atoms (atoms, `keywords` as chips, `entities`), Related (rows with gutter, including marked `Card #id` rows), Source (`from`, `file` in `path` role, `id`, `origin`); labels `dim` in a 13-cell column (FR-024, FR-025). Remove the old percent status line under the viewport and give the viewport its row back (`layoutCard`).
- [x] T024 [US3] Add the Card scrollbar in `internal/tui/view.go`: when the screen is Card, the right edge of body line `i` is `┃` (`accent`) inside `scrollThumb(...)`, else `│` (`line`); the help position is `top`, `NN%`, `end`, or empty when the card fits (FR-026, research R7).
- [x] T025 [US3] Rewrite `statusBody` in `internal/tui/status.go` per `contracts/ui-visual.md` Status and research R5: state line (`● running` in `ok` bold, other states in `warn`/`bad`), `v<version>`, `up since <time>` in `dim`, `updated N s ago` right-aligned, `(stale)`; Pipeline (`cards`, `queue` with `boxes` per group in `warn`/`accent`/`bad`, `carder` with `◇ paused` + reason + resume time, `paused`, `syncing`); Interfaces (`api` with `● on`, `mcp` via `mcpFailuresText`, exchange lines); `Warnings N` section in `warn` with `▲` lines, or the `Info` section when `i` is on (FR-027…FR-029). Labels `dim` in a 15-cell column. Keep the texts that tests of features 023…025 check, only re-labeled per R5.
- [x] T026 [US3] Update the expectations of existing tests in `internal/tui/*_test.go` that compare exact old labels (for example `queue: pending 5`, `Importance: 4`, `★ Pinned`, `[1 Search]`) to the new labels. Change only label text, not the checked state. List every changed assertion in the commit body.
- [x] T027 [US3] Regenerate the golden files (`-update`), review each against the mockups of `docs/design/tui-visual.md`, and make T020 green.

**Checkpoint**: All four screens match the design.

---

## Phase 6: User Story 4 - Wide characters never break the frame (Priority: P2)

**Goal**: Emoji and CJK titles keep the frame aligned; ASCII mode works.

**Independent Test**: The new golden files with the wide fixture, and the width check on every
line.

### Tests for User Story 4

- [x] T028 [P] [US4] Write `internal/tui/view_wide_test.go`: load `testdata/api/wide.json`; render Search with the hits, Recent with the same cards and the Card view at 80×24 and 100×30; assert every line has the window width (SC-001); assert the CJK title is cut with `…` and no half character; compare with new golden files `internal/tui/testdata/search_wide.golden` and `internal/tui/testdata/card_wide.golden` (FR-042).
- [x] T029 [P] [US4] Write a test in `internal/tui/view_wide_test.go`: with `ascii` true, the Search and Status screens contain none of `◆ ○ ▲ ◇ ■ □ ▮ ▯ ▌` and contain `*`, `#`, `>`; every line has the window width (FR-033).

### Implementation for User Story 4

- [x] T030 [US4] Fix any renderer in `internal/tui/search.go`, `internal/tui/feed.go`, `internal/tui/card.go` that pads or cuts a column with `len` or `fmt` width verbs: use `fitLine` / `lipgloss.Width` for every fixed column. Generate the two wide golden files with `-update`, review them, and make T028 and T029 green.

**Checkpoint**: All stories done.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T031 [P] Run `internal/tui/secrets_test.go` and the stale tests unchanged; confirm the token never appears in the new frame lines (FR-007 of feature 014).
- [x] T032 [P] Add a short "Look" line to `docs/design/architecture.md` (TUI part) that points to `docs/design/tui-visual.md`, if the TUI part exists there.
- [x] T033 Run `mise run check`; fix every finding without disabling a linter.
- [x] T034 Run `graphify update .`.
- [ ] T035 Do the manual check of `specs/026-tui-visual-refresh/quickstart.md` (Windows Terminal 80×24 and 120×40, `MEMORTEX_TUI_ASCII=1`, `NO_COLOR=1`, conhost) and record the result in the PR body.

---

## Dependencies & Execution Order

- Phase 1 → Phase 2 → US1 (Phase 3) → US2 (Phase 4) → US3 (Phase 5) → US4 (Phase 6) → Polish.
- US2 needs the theme (Phase 2) and the frame of US1 (T017 checks frame codes).
- US3 needs US1 (gutter, help position, `fitLine` in `render`).
- US4 needs US3 renderers (it checks their columns).
- Within each phase: tests first, then code, then golden regeneration.

### Parallel Opportunities

- T001 and T002; T003 and T004; T009 with T010 prep; T017; T020; T028 and T029; T031 and T032.
- Phase-runner runs all tasks sequentially; [P] marks only independent files.

## Implementation Strategy

### MVP

1. Phases 1 and 2.
2. US1 and US2: new frame and colors on all screens.
3. Stop and check by hand in Windows Terminal.

### Incremental Delivery

1. US3: screen visuals one screen per task.
2. US4: wide-character safety and ASCII mode.
3. Polish and the manual check.
