---

description: "Task list for feature 014 Terminal Interface (memortex-tui)"
---

# Tasks: Terminal Interface (memortex-tui)

**Input**: Design documents from `specs/014-tui/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (cli.md, backend.md),
quickstart.md

**Tests**: Required. Spec FR-061 and SC-006 ask for all acceptance scenarios as tests without a
real terminal; constitution VI makes the connection state machine, retry intervals, stale-answer
dropping, `sanitize` and day grouping test-first. Write each test task first and make sure it
fails before its implementation task. When a test task needs exported or package API that does not
exist yet, add a compiling stub in the same task (bodies return zero values or
`errors.New("not implemented")`), so the pre-commit lint passes with red tests.

**Test style (research R2)**: Drive `Update` directly. Build the model with the fake backend and a
fixed clock and location, send messages, run the returned `tea.Cmd` with the helper `runCmd`, feed
the result back. Do not use `teatest` and do not start a real terminal.

**Secret scanner rule**: Never write a sample token as one string literal in a Go, JSON or Markdown
file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the
pre-commit hook and in CI.

**No-output rule (FR-056, R11)**: `internal/tui` writes no log and no file. Card text, query text
and the token never go to stderr or stdout outside the Bubble Tea view.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US4)

## Path Conventions

- Command: `cmd/memortex-tui/main.go` (component `cmd`, may depend on `app` and `tui`)
- TUI: `internal/tui/` (new component `tui`, may depend on `apiclient`, `apiproto`; `config` and
  `version` are common)
- Test helpers: `internal/tui/helpers_test.go`; golden views and canned answers:
  `internal/tui/testdata/`
- Build: `mise.toml`, `.go-arch-lint.yml`, `go.mod`, `go.sum`

---

## Phase 1: Setup

**Purpose**: Architecture component, modules, command skeleton and cross builds

- [x] T001 Add the `tui` component to `.go-arch-lint.yml` per `contracts/backend.md` §Architecture rule: `tui: { in: internal/tui/** }` with `mayDependOn: [apiclient, apiproto]`, and change `cmd` to `mayDependOn: [app, tui]`; create `internal/tui/doc.go` (package comment: Bubble Tea client of the local API for `memortex-tui`, no database access, no file output, link to `specs/014-tui/contracts/cli.md`); confirm `mise run check` passes
- [x] T002 Add the modules of research R1 with `mise exec -- go get charm.land/bubbletea/v2@v2.1.1 charm.land/bubbles/v2@v2.2.1 charm.land/lipgloss/v2@v2.0.6`; add a compiling stub `internal/tui/main.go` with `func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int` that returns 0, and the package variable `var runProgram = func(m tea.Model) error { _, err := tea.NewProgram(m).Run(); return err }` (it imports `tea "charm.land/bubbletea/v2"`; T013 replaces it in tests, so the import has a real user and the `unused` linter passes; do not add an unused unexported func); create `cmd/memortex-tui/main.go` (`os.Exit(tui.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))`, package comment "Command memortex-tui is the terminal interface of the second brain"); run `mise exec -- go mod tidy`; confirm `govulncheck` in `mise run check` passes
- [x] T003 [P] Add cross builds of `memortex-tui` to `mise.toml` per research R12: tasks `build:cross:tui:windows` (`env = { GOOS = "windows", CGO_ENABLED = "0" }`, `go build -o bin/.cross/memortex-tui-windows.exe ./cmd/memortex-tui`) and `build:cross:tui:linux` (same for Linux, `bin/.cross/memortex-tui-linux`), and add both to `depends` of `build:cross`; confirm `mise run check` builds them

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Backend seam, text filter, test helpers, root model with screens and keys, basic
connect, event stream plumbing, command line. All user stories need these.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 [P] Write table tests in `internal/tui/sanitize_test.go` for `sanitize(s string) string` per research R10: C0 controls except `\n` are removed; `\t` becomes 4 spaces; ESC (`\x1b`) and a full CSI sequence like `"\x1b[2J"` are removed (the printable rest may stay, but no ESC remains); C1 controls (`\u0080`–`\u009f`) are removed; Cyrillic, CJK and emoji pass unchanged; `\r\n` becomes `\n`; invalid UTF-8 becomes `�`; add a compiling stub `internal/tui/sanitize.go`
- [x] T005 Implement `sanitize` in `internal/tui/sanitize.go` with `unicode.IsControl` and a small state machine that drops ESC sequences; make T004 green
- [x] T006 [P] Write adapter tests in `internal/tui/backend_test.go` against an `httptest.Server` on `127.0.0.1:0` that serves canned JSON from `internal/tui/testdata/api/*.json` and an SSE body from `internal/tui/testdata/api/events.sse`: `newAPIBackend(o config.Overrides, getenv)` with a temp data folder (`run.json` with `api_addr`, `api.token` next to the config) → `Status`, `Search`, `Cards`, `Card` return the decoded types; `Events` yields the events of the SSE file and closes; a missing `run.json` → `errors.Is(err, apiclient.ErrNotRunning)`; after the test rewrites `api.token` and the server starts to accept only the new token, a call returns `apiclient.ErrUnauthorized`, then `Rediscover()` and the next call succeed; `Paths()` returns the `run.json` and `api.token` paths; no error text contains the token (build it with the secret builder); calls from 8 goroutines during a `Rediscover` pass with `-race`; add a compiling stub `internal/tui/backend.go` with the `Backend` and `EventStream` interfaces exactly per `contracts/backend.md`
- [x] T007 Implement `internal/tui/backend.go`: `apiBackend` with a mutex-guarded `*apiclient.Client` built by `apiclient.Discover` + `apiclient.New`; `Rediscover` swaps it; `Events` wraps `*apiclient.Stream` with a `Close` that cancels its context; `Paths` uses `config.Resolve`, `config.RunInfoPath` and `config.TokenPath`; make T006 green
- [x] T008 Create the test helpers in `internal/tui/helpers_test.go` (after T006: `fakeBackend` implements the `Backend` and `EventStream` interfaces of the T006 stub): `fakeBackend` (records calls with their params; scripted answers and errors per method; a controllable `fakeStream` with `Send(apiproto.Event)` and `End(err)`; `Rediscover` counter; a test token from the secret builder that it never puts in an answer), `runCmd(cmd tea.Cmd) []tea.Msg` (runs a command and flattens `tea.BatchMsg` and sequences; skips `tea.Tick` commands unless asked with `runTick`), `newTestModel(t, fb) Model` (fixed clock `2026-11-08T12:00:00+01:00`, location `Europe/Warsaw` loaded with a fallback to `time.FixedZone("CET", 3600)`, window 100×30), `key(s string) tea.KeyPressMsg`, and `send(m, msgs...) (Model, []tea.Msg)` that runs `Update` and the returned commands until no message is left
- [x] T009 Write tests in `internal/tui/model_test.go` for the root model per `contracts/cli.md` and `data-model.md` §Root model: `Init` calls `Rediscover` then `Status`; a `Status` answer → `conn.phase == connected`, then a `Cards` call with limit 100 fills `projects` (R8) and `Events` opens the stream; `ErrNotRunning` → phase `not_running` (retry logic comes in US2); keys `1`/`/`, `2`, `3` switch to search, feed, status; `?` toggles the full help; `q` and `ctrl+c` return `tea.Quit` on every screen, and `ctrl+c` also with focus in the query field, while `q` typed in the query field goes into the text; a window smaller than 80×24 → `View` is only "Window too small: need at least 80×24, now <w>×<h>." and a bigger window restores the screen with the same state; the header shows `● connected 127.0.0.1:<port>` and never the token; add compiling stubs `internal/tui/model.go`, `internal/tui/view.go`, `internal/tui/keys.go`, `internal/tui/styles.go`
- [x] T010 Implement the root model in `internal/tui/model.go`, `internal/tui/view.go` (frame with header tabs, connection line, body, bottom help line per `contracts/cli.md` §Screen layout), `internal/tui/keys.go` (`key.Binding` map of `contracts/cli.md`) and `internal/tui/styles.go` (Lip Gloss styles; a "no color" mode for golden tests); screens are empty bodies for now; make T009 green
- [x] T011 Write tests in `internal/tui/events_test.go` for the stream plumbing per research R6: after connect the model holds one stream and a wait command; each `fakeStream.Send` arrives as `eventMsg` and the wait is re-armed; an unknown event name and unknown data fields are ignored without error (FR-041); a `dropped` event sets `statusDirty`; stream end with `ErrNotRunning` → phase `not_running`; stream end with another error while `Status` still answers → a `Status` call and a new `Events` call (FR-040); at most one open stream at any time; quit closes the stream; add a compiling stub `internal/tui/events.go`
- [x] T012 Implement `internal/tui/events.go`: `waitEvent(stream) tea.Cmd`, `eventMsg`, `streamOpenedMsg`, `streamClosedMsg`, dispatch by event name to screen handlers (empty for now), `statusDirty` and the 500 ms `statusTickMsg` that calls `Status` only when dirty; every text field of an event goes through `sanitize`; make T011 green
- [x] T013 [P] Write tests in `internal/tui/main_test.go` for `Main` per `contracts/cli.md` §Command line: `--version` prints `memortex-tui <version> (<commit>, <build date>)` from `internal/version` and returns 0; `--help` prints the flags `--config` and `--data-dir` and returns 0; an unknown flag returns 2 with a message on stderr; `--log-level` is not accepted (returns 2); the program start is behind a package variable `runProgram func(m tea.Model) error` that the test replaces, so no terminal starts; a missing daemon does not make `Main` return non-zero before the program runs
- [x] T014 Implement `Main` in `internal/tui/main.go`: `flag.NewFlagSet("memortex-tui", flag.ContinueOnError)` with `--config` and `--data-dir` into `config.Overrides`, `--version`; build `apiBackend`; start `tea.NewProgram(model)` with the alternate screen; a terminal start error → stderr message and 1; make T013 green

**Checkpoint**: `bin/memortex-tui` starts, connects to a running daemon, switches empty screens and
quits; tests run without a terminal.

---

## Phase 3: User Story 1 - Search cards and read one card (Priority: P1) 🎯 MVP

**Goal**: The user searches with project and type filters, sees scored results and reads a full
card with related cards and a back history.

**Independent Test**: With the fake backend (and in quickstart §4 with a real daemon): type a
query, set filters, open a card, open a related card, go back twice; check list, order, scores,
card fields and selection.

### Tests for User Story 1

- [x] T015 [P] [US1] Write tests in `internal/tui/search_test.go` per spec US1 scenarios 1, 2, 6, 7 and `data-model.md` §SearchState: typing does not call `Search`; `enter` calls `Search` once with the query, the filters and `Limit` 8 (FR-011); the list shows at most 8 hits with title, project, type, local date and score, best first (FR-012); `p` opens the project picker with "all projects" + sorted `projects`, `t` opens the type picker with "all types" + `note`, `decision`, `task`, `error_fix`, `howto`, `person`, `idea`, `run` (R8); the chosen filters go into the next `SearchParams`; `+` raises the limit 8 → 20 → 50 and searches again; two searches where the first answer arrives last → only the second answer is shown and the first context is canceled (R7); an empty answer → "No cards found." with the query and filters kept (FR-013); a query of only special characters → "No cards found.", not an error; a `searching` spinner shows while the latest search runs; project slugs of hits join `projects`; all hit text passes `sanitize` (a title with `"\x1b[31m"` shows no ESC); add a compiling stub `internal/tui/search.go`
- [x] T016 [P] [US1] Write tests in `internal/tui/card_test.go` per spec US1 scenarios 3–5 and `data-model.md` §CardState: `enter` on a hit calls `Card(id)` and the view shows title, summary, atoms with their types, keywords, type, project, local date, importance, pinned flag, entities, related cards and the source reference (source name, path, external id) (FR-014); a card longer than the window scrolls with `pgdn`/`end` and shows the scroll percent; `tab` moves through related cards and `enter` opens one; `esc` returns to the previous card, a second `esc` to the result list with the same selection (FR-015); a `not_found` API error → "Card not found." and back to the list; long Cyrillic lines and a 300-character word wrap to the window width without a line wider than the window; add a compiling stub `internal/tui/card.go`
- [x] T017 [P] [US1] Write golden view tests in `internal/tui/view_search_test.go` at 80×24 in "no color" mode: the result list with 8 hits (`testdata/search_list.golden`), the empty result (`testdata/search_empty.golden`) and a full card (`testdata/card_full.golden`); an `-update` flag rewrites the files

### Implementation for User Story 1

- [x] T018 [US1] Implement `internal/tui/search.go`: `SearchState` with `textinput.Model`, filter pickers, `seq` with a cancel func per request, `searchMsg`, the list view and the "+" limit steps; register the search keys; make T015 green
- [x] T019 [US1] Implement `internal/tui/card.go`: `CardState` with `viewport.Model`, related selection, the history stack `{screen, cardID, selection, scroll}`, `cardMsg`, the card body rendered with Lip Gloss width wrapping; make T016 green
- [x] T020 [US1] Create the golden files with `-update`, review them by eye for the layout of `contracts/cli.md`, and make T017 green; commit `internal/tui/testdata/*.golden`

**Checkpoint**: search and card view work end to end against a running daemon. This is the MVP.

---

## Phase 4: User Story 2 - Clear state when the daemon is not available (Priority: P1)

**Goal**: The TUI starts without a daemon, explains the state, retries by itself, picks up a new
token and keeps old data marked as stale.

**Independent Test**: With the fake backend (and in quickstart §3): no daemon at start, daemon
starts, daemon stops, daemon restarts with a new token; check messages, retry times and recovery.

### Tests for User Story 2

- [x] T021 [P] [US2] Write table tests in `internal/tui/conn_test.go` for the state machine of `data-model.md` §ConnState and research R5: retry intervals for attempts 1…7 are 1 s, 2 s, 4 s, 8 s, 15 s, 15 s, 15 s; each failure schedules one `retryTickMsg{attempt}` and a tick for an old attempt is ignored; a retry calls `Rediscover` then `Status`; `r` retries at once and resets the countdown; success resets `attempt` to 0 and opens the stream; the header shows `✕ daemon is not running — retry in <n> s (r)` with the time from the fake clock; the body for `ErrNotRunning` shows "The daemon is not running. Start it with: memortex run"; missing `run.json` or token file shows "The daemon is not running or not set up. Expected files: <run.json path>, <api.token path>" from `Backend.Paths()`; `ErrUnauthorized` → `Rediscover` before the next try; if it stays unauthorized → phase `refused` and "Access refused. The token in <path> does not match the daemon. …" (FR-006, FR-007); add a compiling stub `internal/tui/conn.go`
- [x] T022 [P] [US2] Write tests in `internal/tui/stale_test.go` per spec US2 scenarios 2–4 and FR-008: with search results and an open card on screen, a call that fails with `ErrNotRunning` keeps the data, sets `stale`, and the body title shows `(stale)`; the header shows "connection lost, reconnecting"; after reconnect `stale` is cleared and the open screen reloads (the search runs again with the same params, the open card is fetched again); a daemon restart with a new token (fake: `ErrUnauthorized` once, then success after `Rediscover`) reconnects without user action; the whole sequence "no daemon at start → daemon up after 3 failed tries" connects within 1+2+4+8 s of fake time (SC-003); no `View` output in these tests contains the test token

### Implementation for User Story 2

- [x] T023 [US2] Implement `internal/tui/conn.go`: `ConnState`, `retryInterval(attempt int) time.Duration`, `retryTickMsg`, the error classification with `errors.Is(err, apiclient.ErrNotRunning)`, `errors.Is(err, apiclient.ErrUnauthorized)` and `errors.As(err, *apiproto.APIError)`, user messages per `contracts/cli.md` §Messages shown to the user; route every failed backend call of the screens through it; make T021 green
- [x] T024 [US2] Implement the stale mark and the reload after reconnect in `internal/tui/model.go` and `internal/tui/view.go` (each screen exposes `reload() tea.Cmd`); make T022 green

**Checkpoint**: the TUI survives any daemon state without a restart.

---

## Phase 5: User Story 3 - See what is new: the recent feed (Priority: P2)

**Goal**: Newest cards grouped by local day, a project filter, paging, and live insertion of new
cards.

**Independent Test**: With the fake backend (and in quickstart §5): cards on several days and
projects; open the feed, filter, scroll to load older pages; send `card.created`; check the top.

### Tests for User Story 3

- [x] T025 [P] [US3] Write table tests in `internal/tui/feed_group_test.go` for `groupByDay(cards []apiproto.ShortCard, loc *time.Location, now time.Time) []dayGroup` per research R9: newest day first, newest card first in each day; headings `today`, `yesterday`, else `2026-11-06 (Fri)`; a card at `23:30Z` that is the next day in `Europe/Warsaw` goes under the local day; an empty list gives no groups; add a compiling stub in `internal/tui/feed.go`
- [x] T026 [P] [US3] Write tests in `internal/tui/feed_test.go` per spec US3 scenarios 1–5 and `data-model.md` §FeedState: `2` opens the feed and calls `Cards` with `Limit` 50 and no cursor; `p` opens the project picker and a choice reloads with `Project` set (FR-021); moving the selection to the last card with a non-empty `NextCursor` calls `Cards` with that cursor and appends the page; an empty `NextCursor` makes no call; an old feed answer is dropped (R7); `card.created` with a matching project (or no filter) puts a short card from the event fields at the top within the same `Update` (FR-022); a non-matching project is not added; a card id that is already in `seen` is not added twice, also when a later page contains it; `enter` opens the full card as in US1 and `esc` returns to the feed with the same selection
- [x] T027 [P] [US3] Write a golden view test in `internal/tui/view_feed_test.go`: the feed at 80×24 with cards on three days (`testdata/feed.golden`)

### Implementation for User Story 3

- [x] T028 [US3] Implement `internal/tui/feed.go`: `FeedState`, `groupByDay`, paging with `seq`, the project picker (shared picker code from `internal/tui/search.go`), the `card.created` handler registered in `internal/tui/events.go`, and the feed view; make T025, T026 and T027 green

**Checkpoint**: the feed shows the history by day and new cards appear live.

---

## Phase 6: User Story 4 - Check the daemon status (Priority: P2)

**Goal**: A read-only status screen that follows the daemon through events.

**Independent Test**: With the fake backend (and in quickstart §6): open the status screen; send
`sync.started`, `sync.finished`, `card.created`, `budget.exhausted` and `format.warning`; check
the screen after each.

### Tests for User Story 4

- [x] T029 [P] [US4] Write tests in `internal/tui/status_test.go` per spec US4 scenarios 1–5 and FR-030…FR-032: `3` shows state, version, local start time, card count, queue counts (pending, processing, failed), carder state with local resume time, the user pause flag, the API state and each warning with its source; "updated <n> s ago" uses the fake clock; `sync.started` adds the source to `syncing` at once and `sync.finished` removes it; events set `statusDirty` and the next `statusTickMsg` makes one `Status` call, also after 5 events in a row (R6); `budget.exhausted` → after the status call the carder shows `paused_budget` and its resume time; `format.warning` and `retention.warning` → the warning appears after the status call; the screen has no key that calls `Sync`, `Pause`, `Resume` or `UpdateSettings` (the fake backend has no such methods; assert the call log); a paused daemon shows `paused: yes` and search still works; add a compiling stub `internal/tui/status.go`
- [x] T030 [P] [US4] Write a golden view test in `internal/tui/view_status_test.go`: the status screen at 80×24 with one warning and a paused carder (`testdata/status.golden`)

### Implementation for User Story 4

- [x] T031 [US4] Implement `internal/tui/status.go`: `StatusState`, the `syncing` set, the event handlers for `sync.*`, `segment.queued`, `card.created`, `budget.exhausted`, `*.warning` registered in `internal/tui/events.go`, and the status view; make T029 and T030 green

**Checkpoint**: all four screens work; the TUI is feature complete.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T032 [P] Add a secret test in `internal/tui/secrets_test.go` (SC-005, FR-007): run the acceptance flows of US1–US4 with the fake backend whose errors and paths are built around a test token from the secret builder; collect every `View()` output and every error string; expect 0 matches of the token; also assert that `internal/tui` creates no file (run in `t.TempDir()` as the working folder and check it stays empty)
- [x] T033 [P] Add a test in `internal/tui/arch_test.go` that runs `go list -deps ./cmd/memortex-tui` (skip if `go` is not on `PATH`) and fails if the list contains `modernc.org/sqlite`, `github.com/shod/memortex/internal/store`, `internal/app` or `internal/redact` (FR-002, spec FR-055 clarification)
- [x] T034 [P] Update docs: `docs/design/tui-decision.md` (step 3 done; remove "All shown text goes through internal/redact" (originally in Russian) from the input with a note that the clarification of 2026-11-08 in `specs/014-tui/spec.md` dropped it; library versions of research R1), and `docs/design/architecture.md` (the `memortex-tui` client, its package `internal/tui`, its only path through `apiclient`; §State: feature 014 done, next 008)
- [ ] T035 [P] Add the measurement steps of SC-001 and SC-007 to `specs/014-tui/quickstart.md` §4 and §7 as filled-in results after a manual run on Windows: search time on screen at 10 000 cards and idle memory and CPU of `memortex-tui` over 10 minutes
- [ ] T036 Run `graphify update .`, run `mise run check`, and walk through `specs/014-tui/quickstart.md` sections 1–7 on Windows Terminal and in PowerShell; record the results in the task commit message

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies; T003 in parallel with T002 after T001
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories
- **US1 (Phase 3)**: depends on Phase 2 — the MVP
- **US2 (Phase 4)**: depends on Phase 2; T024 reloads the search and card screens, so run it after
  T018 and T019
- **US3 (Phase 5)**: depends on Phase 2 and US1 (it opens cards through `internal/tui/card.go` and
  reuses the picker of `internal/tui/search.go`)
- **US4 (Phase 6)**: depends on Phase 2 only
- **Polish (Phase 7)**: depends on all stories

### Within Each User Story

- Test task first (red, with a compiling stub), then the implementation task (green)
- `internal/tui/model.go` is shared by T010 and T024; `internal/tui/events.go` by T012, T028 and
  T031; `internal/tui/view.go` by T010 and T024: run them in sequence
- T008 (helpers) runs after T006 (it implements the `Backend` interface) and before every test
  task from T009 on

### Parallel Opportunities

- Setup: T003
- Foundational: T004, T006 (then T008 after T006; T013 after T008)
- US1: T015, T016, T017
- US2: T021, T022
- US3: T025, T026, T027
- US4: T029, T030; US4 can run in parallel with US3 after Phase 2
- Polish: T032–T035

## Parallel Example: User Story 1

```text
Task: "T015 Search tests in internal/tui/search_test.go"
Task: "T016 Card view tests in internal/tui/card_test.go"
Task: "T017 Golden view tests in internal/tui/view_search_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (search and card view).
3. Stop and validate: quickstart §1, §2 and §4 with a running daemon.

### Incremental Delivery

1. US1 → search and read cards in a terminal (the main value).
2. US2 → robust connection; the tray (feature 008) can now start the TUI safely.
3. US3 → recent feed with live cards.
4. US4 → status screen; then Polish.
