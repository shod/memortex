---

description: "Task list for feature 009 Panel (memortex-panel)"
---

# Tasks: Panel (memortex-panel)

**Input**: Design documents from `specs/009-panel/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (cli.md, routes.md,
live.md, config-delta.md), quickstart.md. Feature 008 is implemented (`platform.StartDetached`,
`internal/platform/open_*.go`).

**Tests**: Required. Spec FR-091 and SC-006 ask for all acceptance scenarios as tests without a real
browser; constitution VI makes guards, login codes, sessions, the hub and the settings diff
test-first. Write each test task first and make sure it fails before its implementation task. When a
test task needs API that does not exist yet, add a compiling stub in the same task.

**Test style (research R8)**: `httptest.NewServer(panel.Handler(deps))` with `fakeBackend`, a
`cookiejar`, a fixed clock and `time.Local` set to `Europe/Warsaw` (fallback
`time.FixedZone("CET", 3600)`). Check HTML with golden files in `internal/panel/testdata/*.golden`
(`-update` flag rewrites them) and focused `strings.Contains` checks. Never start a real browser.

**Secret scanner rule**: Never write a sample token, code or secret as one string literal; build it
at run time from parts (copy `secretToken` of `internal/collector/claudecode/secrets_test.go`).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US5)

## Path Conventions

- Command: `cmd/memortex-panel/main.go` (component `cmd`, may depend on `app`, `tui`, `tray`, `panel`)
- Panel: `internal/panel/` (new component `panel`, may depend on `apiclient`, `apiproto`, `platform`;
  `config`, `logging`, `version` are common)
- Templates and static files: `internal/panel/web/templates/`, `internal/panel/web/static/`
- Test helpers: `internal/panel/helpers_test.go`; canned answers `internal/panel/testdata/api/`

---

## Phase 1: Setup

**Purpose**: Component, command skeleton, vendored htmx, builds

- [x] T001 Add the `panel` component to `.go-arch-lint.yml`: `panel: { in: internal/panel/** }` with `mayDependOn: [apiclient, apiproto, platform]`, and add `panel` to `cmd` `mayDependOn`; create `internal/panel/doc.go` (package comment: local web panel, a client of the local API, no database access, link to `specs/009-panel/contracts/routes.md`); confirm `mise run check` passes
- [x] T002 Create `cmd/memortex-panel/main.go` (`os.Exit(panel.Main(os.Args[1:], os.Stdout, os.Stderr, os.Getenv))`, package comment "Command memortex-panel is the local web panel of the second brain") and a compiling stub `internal/panel/main.go` with `func Main(args []string, stdout, stderr io.Writer, getenv func(string) string) int` returning 0
- [x] T003 [P] Vendor htmx per research R1: download `htmx.min.js` of `htmx.org@2.0.11` once from the npm tarball, save it as `internal/panel/web/static/htmx.min.js`, and write `internal/panel/web/static/VENDOR.md` with the version, source URL, license (0BSD, copy the license text from the tarball) and SHA-256; exclude only this file path from the linters and `typos` in their config files with a reason comment; add `internal/panel/web/embed.go` with `//go:embed templates static` into `embed.FS`
- [x] T004 [P] Add cross builds of `memortex-panel` to `mise.toml`: `build:cross:panel:windows` and `build:cross:panel:linux` (`CGO_ENABLED = "0"`, `bin/.cross/memortex-panel-*`), add both to `depends` of `build:cross`; make sure the `build` task builds `./cmd/memortex-panel`

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Config key and paths, backend seam, fakes, server life, auth, guards, layout.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T005 [P] Write tests in `internal/config/config_test.go` and `internal/config/paths_test.go` per `contracts/config-delta.md`: `panel_port` default 47822; 1024 and 65535 accepted; 80 and 70000 fail with the key name; `panel_port == api_port` fails with "panel_port must differ from api_port"; `PanelLockPath`, `PanelInfoPath`, `PanelSecretPath`, `PanelLogPath` give `panel.lock`, `panel.json`, `panel.secret`, `logs/memortex-panel.log` in the data folder (Windows paths with spaces); add compiling stubs
- [x] T006 Implement `panel_port` in `internal/config/config.go` (`File`, `Config`, validation like `api_port`) and the four path helpers in `internal/config/paths.go`; make T005 green
- [x] T007 Define `Backend` in `internal/panel/backend.go` per research R8 (Status, Sources, Queue, Costs, Search, Cards, Card, Settings, UpdateSettings, Sync, Pause, Resume, Events, Rediscover) and implement `apiBackend` over a mutex-guarded `*apiclient.Client` (`apiclient.Discover` + `apiclient.New`; `Rediscover` swaps it); write `internal/panel/backend_test.go` against an `httptest` API that serves canned JSON from `internal/panel/testdata/api/*.json` (same pattern as `internal/tui/backend_test.go`)
- [x] T008 Create test helpers in `internal/panel/helpers_test.go`: `fakeBackend` (scripted answers and errors per method, call log, controllable event stream, a test token from the secret builder), `newTestPanel(t, fb) (*httptest.Server, *http.Client)` with a fixed clock and a cookie jar, `login(t, client)` that gets a code through the auth store and calls `/login`, and `golden(t, name, got)` with the `-update` flag
- [x] T009 [P] Write tests in `internal/panel/auth_test.go` per research R3 and `data-model.md` §LoginCode, §Session: a new code is 43 base64url characters and differs each time; `/login?c=<code>` sets cookie `brain_panel` with `HttpOnly`, `SameSite=Strict`, `Path=/`, no `Domain`, and answers 303 to `/`; the same code a second time → 401 page "This link is no longer valid. Open the panel from the tray again."; a code after 61 s (fake clock) → 401; the 17th code drops the oldest; a session after 12 h → the "open from tray" page; `POST /_login-code` and `GET /_ping` need `Authorization: Bearer <secret>` (wrong or missing → 401); add a compiling stub `internal/panel/auth.go`
- [x] T010 [P] Write tests in `internal/panel/guard_test.go` per `contracts/routes.md` §Guards and research R4: Host `evil.example:47822` → 421; Host `localhost:<port>` → allowed; no cookie on `/`, `/search`, `/cards/1`, `/feed`, `/sources`, `/queue`, `/settings`, `/live` → 401 "open from tray" page that contains no API data; `/static/htmx.min.js` and `/login` work without a cookie; a POST with `Origin: http://evil.example` → 403 and no backend call; a POST without `Origin` and with `Sec-Fetch-Site: cross-site` → 403; a POST with the panel origin → allowed; every answer has the CSP, `nosniff`, `no-referrer` and `no-store` headers; add a compiling stub `internal/panel/guard.go`
- [x] T011 Implement `internal/panel/auth.go` (code store, session store, `/login`, `/_login-code`, `/_ping`, constant-time compare, sweeping) and `internal/panel/guard.go` (middleware chain and headers); make T009 and T010 green
- [x] T012 [P] Write tests in `internal/panel/serve_test.go` per `contracts/cli.md` §serve with a temp data folder and port 0: `serve` writes `panel.secret` (43 chars) and then `panel.json` with `addr`, `pid`, `started_at`; a second `serve` for the same folder → exit 4 "memortex-panel is already running"; a port in use → exit 1 with "port <n> is in use; set panel_port in <config path>"; after 60 min without a request and without a `/live` subscriber (fake clock) the server stops, removes both files and returns 0; a `/live` subscriber keeps it running; add a compiling stub `internal/panel/serve.go`
- [x] T013 Implement `internal/panel/serve.go` (lock with `platform.AcquireLock(config.PanelLockPath)`, listen on `127.0.0.1:<port>`, secret and info files, idle timer, clean stop on context cancel, log through `logging.NewRotatingWriter(config.PanelLogPath)` with method, route pattern, status and duration only per research R12); make T012 green
- [x] T014 Create the layout and render helpers: `internal/panel/web/templates/layout.html` (nav links to summary, search, feed, sources, queue and cost, settings; `hx-boost="true"` on the body; `<script src="/static/htmx.min.js">` and `/static/live.js`; status banner part), `internal/panel/web/static/panel.css` (readable, `overflow-wrap: anywhere`, `white-space: pre-wrap` for card text), `internal/panel/render.go` (template set from `embed.FS`, helpers for local dates, money `$0.00`, scores `0.00`); write `internal/panel/render_test.go`: a title with `<script>alert(1)</script>` renders escaped (FR-080); a grep test fails if any Go file in `internal/panel` uses `template.HTML(` with non-constant input (research R5)

**Checkpoint**: an authenticated empty layout loads; guards and login work; `serve` runs and stops.

---

## Phase 3: User Story 1 - Open the panel and see the summary (Priority: P1) 🎯 MVP

**Goal**: `memortex-panel open` opens the browser on the summary page with live updates.

**Independent Test**: With `fakeBackend`: run `open` against a test server, follow the login link,
check the summary numbers, push `card.created` and check the summary part reload; reuse the link.

### Tests for User Story 1

- [x] T015 [P] [US1] Write tests in `internal/panel/page_summary_test.go` per spec US1 scenarios 4, 6, 7 and `data-model.md` §Summary: sources with name, last sync time and status, items and cards of the last sync; the 10 newest cards (`Cards` with limit 10); today and month spend and card counts against the daily limits; the quick search form is a GET form to `/search`; golden file `testdata/summary.golden`; daemon down (`apiclient.ErrNotRunning`) → banner "The daemon is not running. Start it with `memortex run` or from the tray." and the cached view marked "possibly old" (FR-072); add a compiling stub `internal/panel/page_summary.go`
- [x] T016 [P] [US1] Write tests in `internal/panel/hub_test.go` per `contracts/live.md` and `data-model.md` §Hub: the first `/live` subscriber opens one upstream `Events`; three subscribers share it; each daemon event maps to the browser name and fields of the table (no card text in any message); `format.warning` and `retention.warning` → `warning`; `dropped` → `reload`; unknown events are not passed on; a full subscriber buffer drops the event and queues one `reload`; upstream end → retry 1, 2, 4, 8, 15 s (fake clock) and `reload` after reconnect, `daemon` `down`/`up` messages; the upstream closes 30 s after the last subscriber leaves; keep-alive comment every 25 s; add a compiling stub `internal/panel/hub.go`
- [x] T017 [P] [US1] Write tests in `internal/panel/open_test.go` per `contracts/cli.md` §open and the 008 contract `panel-open.md`: with a running test server (temp `panel.json` + `panel.secret`) → no `serve` start, one `POST /_login-code`, `OpenURL` called with `http://127.0.0.1:<port>/login?c=<code>`, exit 0; without a server → `StartDetached` with `serve` and the same overrides, waits up to 5 s for `/_ping`; server does not come up → exit 1 and one stderr line; `OpenURL` error → exit 1; no stderr line contains the code or the secret; process start and URL open are package variables the test replaces; add a compiling stub `internal/panel/open.go`
- [x] T018 [P] [US1] Write tests in `internal/platform/open_test.go` (extend the 008 file) for `OpenURLCommand(goos, url)`: `windows` → `rundll32.exe url.dll,FileProtocolHandler <url>`; `linux` → `xdg-open <url>`; a URL with `&` stays one argument; add a compiling stub in `internal/platform/open.go`

### Implementation for User Story 1

- [x] T019 [US1] Implement `internal/panel/views.go` (`PageView`, the LRU cache of 64 last good views, banner choice, `Rediscover` once on `ErrUnauthorized`) and `internal/panel/page_summary.go` with `web/templates/summary.html` and the parts `summary-sources`, `summary-cards`, `summary-cost`, `status-banner` under `GET /parts/{name}`; make T015 green
- [x] T020 [US1] Implement `internal/panel/hub.go` and the `GET /live` route; write `internal/panel/web/static/live.js` (`EventSource('/live')`, each message → `htmx.trigger(document.body, 'brain:' + name, data)`; reconnect is the browser default); add `hx-get` + `hx-trigger="brain:<name> from:body"` to the summary parts per `contracts/live.md`; make T016 green
- [x] T021 [US1] Implement `OpenURLCommand` and `OpenURL` in `internal/platform/open.go`, `open_windows.go`, `open_other.go`; make T018 green
- [x] T022 [US1] Implement `internal/panel/open.go` and the `open`, `serve`, `--version` commands in `internal/panel/main.go` (`flag.NewFlagSet`, `--config`, `--data-dir`, `--port` for serve; no command = `open`; unknown → 2); make T017 green; add `internal/panel/main_test.go` for `--version` (`memortex-panel <version> (<commit>, <build date>)`) and usage errors
- [x] T023 [US1] Write an integration test in `internal/panel/integration_test.go`: an `httptest` daemon from `internal/api.New` with fake deps and the hub, a temp data folder with `run.json` and `api.token`; the panel `Handler` with `apiBackend`; log in, load `/`, open `/live`, publish `card.created` in the daemon hub, and receive `card.created` on `/live` within 2 s (SC-003); stop the daemon server and get the banner on `/` with the cached data

**Checkpoint**: the tray "Open interface" shows a live summary. This is the MVP.

---

## Phase 4: User Story 2 - Search and read cards (Priority: P1)

**Goal**: Search with filters and scores; full card page with related links.

**Independent Test**: With `fakeBackend`: search with and without filters, ask for more, open a card,
open a related card, unknown card id.

### Tests for User Story 2

- [x] T024 [P] [US2] Write tests in `internal/panel/page_search_test.go` per spec US2 scenarios 1–3, 6 and `data-model.md` §Search: `GET /search?q=…` calls `Search` once with the query, project, type, from, to and limit 8; the list shows at most 8 hits with title, project, type, local date and score, best first; "more results" links use limit 20, then 50 and no more; `q` longer than 1 000 characters → "query too long" and no API call; an unknown `type` → the filter is ignored with a message; an empty answer → "No cards found" with query and filters kept in the form; the project select lists "all projects" and the projects of research R9 (first `Cards` page with limit 100 plus hit projects, sorted); the type select lists "all types" and the 8 card types; `HX-Request: true` → only the result list partial; golden `testdata/search.golden`; add a compiling stub `internal/panel/page_search.go`
- [x] T025 [P] [US2] Write tests in `internal/panel/page_card_test.go` per spec US2 scenarios 4, 5, 7 and FR-033: `/cards/{id}` shows title, summary, atoms with their types, keywords, type, project, local date, importance, pinned flag, entities, related cards as `<a href="/cards/<id>">` links and the source reference (source, file path, position); card text with `<img src=x onerror=alert(1)>` is escaped; text keeps its line breaks; `not_found` → 404 page "Card not found" with a link to `/search`; a non-number id → 404 page; golden `testdata/card.golden`; add a compiling stub `internal/panel/page_card.go`

### Implementation for User Story 2

- [x] T026 [US2] Implement `internal/panel/page_search.go` and `web/templates/search.html` (GET form, selects, result list partial, "more" links) and the project list in `internal/panel/feed.go` (`projectsFrom(...)`); make T024 green
- [x] T027 [US2] Implement `internal/panel/page_card.go` and `web/templates/card.html`; make T025 green

**Checkpoint**: search and card pages work end to end.

---

## Phase 5: User Story 3 - Browse the feed by day and project (Priority: P2)

**Goal**: Feed grouped by local day, project filter, older pages, live new cards.

**Independent Test**: With cards on several days and projects in `fakeBackend`.

### Tests for User Story 3

- [x] T028 [P] [US3] Write tests in `internal/panel/feed_test.go` and `internal/panel/page_feed_test.go` per spec US3 and FR-040…FR-042: `groupByDay(cards, loc)` puts cards under local-day headings newest first, newest card first in each day, with a card at 23:30 UTC on the next local day in `Europe/Warsaw`; `/feed?project=x` calls `Cards` with the project and limit 20; the "older cards" link has the next cursor and with `HX-Request` returns only the next days partial, which continues a day heading that the previous page started without a second heading; `feed-top` part reloads on `brain:card.created` and shows a new card that matches the filter at the top; golden `testdata/feed.golden`; add compiling stubs

### Implementation for User Story 3

- [x] T029 [US3] Implement `groupByDay` in `internal/panel/feed.go`, `internal/panel/page_feed.go` and `web/templates/feed.html` (parts `feed-top` and next-page); make T028 green

**Checkpoint**: the feed works with live updates.

---

## Phase 6: User Story 4 - Check sources, queue and cost, and control syncs (Priority: P2)

**Goal**: Sources page with sync and pause controls; queue and cost page.

**Independent Test**: With `fakeBackend`: both pages, sync one and all, pause and resume, budget
event.

### Tests for User Story 4

- [x] T030 [P] [US4] Write tests in `internal/panel/page_sources_test.go` per spec US4 scenarios 1–4 and FR-050…FR-052: each source shows name, kind, enabled flag, interval, last sync (time, status, items new, cards created, parse errors, error) and warnings; a source whose `last_sync.finished_at` is empty shows "syncing"; `POST /sync` with `source=claude-code` → `Sync(ctx, "claude-code")` and 303 to `/sources`; empty source → `Sync(ctx, "")`; an answer with the source in `busy` → message "already running", not an error; 409 `paused` → message "The daemon is paused. Resume first."; `POST /pause` → `Pause` and the page shows "Paused", a "Resume" button and disabled sync buttons; `POST /resume` → `Resume`; with `HX-Request` the POST answers return the `sources-list` partial; a POST from a foreign origin changes nothing (backend call log empty); golden `testdata/sources.golden`; add a compiling stub `internal/panel/page_sources.go`
- [x] T031 [P] [US4] Write tests in `internal/panel/page_queue_test.go` per spec US4 scenarios 5–6 and FR-053: counts per status; the 20 newest failed segments with source, time and error; today and month spend and cards; daily limits; 30 day rows oldest first with a CSS bar width relative to the largest day; `budget.exhausted` → the `cost` part shows "carder paused until <local time>"; golden `testdata/queue.golden`; add a compiling stub `internal/panel/page_queue.go`

### Implementation for User Story 4

- [x] T032 [US4] Implement `internal/panel/page_sources.go`, `web/templates/sources.html` (POST forms that work without JavaScript, PRG 303; `hx-post` partial swaps) and the `sources-list` part with its live triggers per `contracts/live.md`; make T030 green
- [x] T033 [US4] Implement `internal/panel/page_queue.go`, `web/templates/queue.html` and the parts `queue-counts` and `cost`; make T031 green

**Checkpoint**: control and cost pages work with live updates.

---

## Phase 7: User Story 5 - Change settings (Priority: P3)

**Goal**: Settings form with type inputs, changed-only save, field messages, reset.

**Independent Test**: With `fakeBackend` and with the integration daemon (`PATCH /settings`).

### Tests for User Story 5

- [x] T034 [P] [US5] Write table tests in `internal/panel/settings_test.go` for `diff(shown []apiproto.Setting, form url.Values) (map[string]any, map[string]string)` per `data-model.md` §SettingsDiff and research R11: unchanged form → empty map; one int and one float changed → two keys with typed values; `"abc"` for an int → a field message and no key; enum outside `values` → a field message; a checkbox absent from the form → `false` for a `bool` setting; "reset" (`reset=<key>`) → the default value; add a compiling stub
- [x] T035 [P] [US5] Write tests in `internal/panel/page_settings_test.go` per spec US5 scenarios 1–5: the page shows label, current value, default and range or values with the input type of R11; saving two changes → one `UpdateSettings` with only those keys, 303 to `/settings?saved=1`, page "Saved"; a 422 `invalid_settings` answer with `fields` → each message under its field, the entered values kept, status 422; no change → "No changes" and no API call; golden `testdata/settings.golden`

### Implementation for User Story 5

- [x] T036 [US5] Implement `diff` in `internal/panel/settings.go`, `internal/panel/page_settings.go` and `web/templates/settings.html`; make T034 and T035 green

**Checkpoint**: all five stories work.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T037 [P] Add a secret test in `internal/panel/secrets_test.go` (SC-004, FR-003, FR-082): run the flows of US1–US5 with a backend whose errors are built around the daemon test token; collect every page body, header, cookie, `/live` message and the panel log written to a temp file; expect 0 matches of the token, of a login code after use, of the panel secret, of a sample query text and of a sample card text in the log
- [x] T038 [P] Add a test in `internal/panel/arch_test.go` that runs `go list -deps ./cmd/memortex-panel` (skip if `go` is not on `PATH`) and fails if the list contains `modernc.org/sqlite`, `internal/store`, `internal/app`, `internal/redact`, `internal/tui`, `internal/tray` or any module not in `go.mod` before this feature (FR-002, FR-081, FR-084); and a test that no template or static file contains `http://` or `https://` except the panel's own origin examples (no CDN, FR-084)
- [x] T039 [P] Add a no-JavaScript test in `internal/panel/nojs_test.go` (FR-083): walk the flows of US2–US5 with plain requests (no `HX-Request` header) and check that each page answers with full HTML and each form action answers 303 to a full page
- [x] T040 [P] Add a performance test in `internal/panel/perf_test.go` for SC-002 against the integration daemon with 10 000 cards (reuse the 007 perf fixture builder): p95 of `GET /search` render time ≤ 500 ms; skip under `-short`
- [x] T041 [P] Update docs: `docs/design/panel-decision.md` (step "How it works" item 5: no second masking, see the clarification of 2026-11-08 in `specs/009-panel/spec.md`; htmx 2.0.11 chosen; own `live.js` instead of the SSE extension); `docs/design/architecture.md` (`memortex-panel`, `internal/panel`, its only path through `apiclient`; §State: feature 009 done, M2 UI complete); `docs/prd.md` §5 input for 009 (remove the redact sentence with a note) and a Changelog line
- [ ] T042 [P] Add the measurements of SC-001 and SC-007 to `specs/009-panel/quickstart.md` as filled-in results after a manual run on Windows
- [ ] T043 Run `graphify update .`, run `mise run check`, and walk through `specs/009-panel/quickstart.md` sections 1–8 on Windows 11 with Edge; record the results in the task commit message

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: needs feature 008 merged; T003, T004 in parallel after T001–T002
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories
- **US1 (Phase 3)**: depends on Phase 2 — the MVP
- **US2 (Phase 4)**: depends on Phase 2 (and T019 `views.go` for the banner)
- **US3 (Phase 5)**: depends on US2 (`feed.go` project list, T026)
- **US4 (Phase 6)**: depends on Phase 2 and T020 (live parts)
- **US5 (Phase 7)**: depends on Phase 2
- **Polish (Phase 8)**: depends on all stories

### Within Each User Story

- Test task first (red, with a compiling stub), then the implementation task (green)
- `internal/panel/main.go` is shared by T002 and T022; `internal/panel/feed.go` by T026 and T029;
  `internal/platform/open*.go` by 008 and T021: run them in sequence
- T008 (helpers) runs after T007 and before every test task in `internal/panel`

### Parallel Opportunities

- Setup: T003, T004
- Foundational: T005, T009, T010, T012 (after T008)
- US1: T015, T016, T017, T018
- US2: T024, T025
- US4: T030, T031; US4 and US5 can run in parallel after Phase 2
- US5: T034, T035
- Polish: T037–T042

## Parallel Example: User Story 1

```text
Task: "T015 Summary page tests in internal/panel/page_summary_test.go"
Task: "T016 Hub tests in internal/panel/hub_test.go"
Task: "T017 Open command tests in internal/panel/open_test.go"
Task: "T018 OpenURL tests in internal/platform/open_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (open from the tray, live summary).
3. Stop and validate: quickstart §1 and §2.

### Incremental Delivery

1. US1 → the tray opens a live summary (the entry point).
2. US2 → search and read cards in the browser.
3. US3 → feed by day and project.
4. US4 → sources, controls, queue and cost.
5. US5 → settings; then Polish.
