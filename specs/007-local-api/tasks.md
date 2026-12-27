---

description: "Task list for feature 007 Local API"
---

# Tasks: Local API

**Input**: Design documents from `specs/007-local-api/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (http-api.md,
events.md, access.md, client.md, store-api.md, status-delta.md), quickstart.md

**Tests**: Required. Constitution VI makes the auth middleware, the token file, the event hub and
settings validation test-first. Write each test task first and make sure it fails before its
implementation task. When a test task needs exported API that does not exist yet, add a compiling
stub in the same task (bodies return zero values or `errors.New("not implemented")`), so the
pre-commit lint passes with red tests.

**Secret scanner rule**: Never write a synthetic secret or a sample token as one string literal in
a Go, JSON or Markdown file. Build it at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the
pre-commit hook and in CI.

**Log rule (FR-006)**: No log record may contain the API token, a header value, a query string, a
request body, card text or a setting value. Method, route pattern, status code, duration, ids,
counts and fixed reason codes are allowed.

**Loopback rule (FR-001)**: Every listener in code and tests binds `127.0.0.1` only. Tests use
`127.0.0.1:0` to get a free port.

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US5)

## Path Conventions

- Server: `internal/api/` (component `api`, may depend on `search`, `store`, `queue`, `apiproto`)
- Wire types: `internal/apiproto/` (new leaf component `apiproto`)
- Client: `internal/apiclient/` (new component `apiclient`, may depend on `apiproto`; `config` is common)
- Store: `internal/store/` (new file `apiread.go`; changes in `warnings.go`, `settings.go`)
- Scheduler: `internal/app/scheduler/scheduler.go`; carder: `internal/carder/carder.go`
- Wiring: `internal/app/` (new `api.go`; changes in `run.go`, `runinfo.go`, `status.go`, `carder.go`)
- Config: `internal/config/config.go`, `internal/config/paths.go`

---

## Phase 1: Setup

**Purpose**: Architecture components, package skeletons, config key and paths

- [x] T001 Add components to `.go-arch-lint.yml` per research R12: `apiproto: { in: internal/apiproto/** }` (leaf, no `mayDependOn`), `apiclient: { in: internal/apiclient/** }` with `mayDependOn: [apiproto]`, and change `api` to `mayDependOn: [search, store, queue, apiproto]`; create `internal/api/doc.go` (package comment: local REST + SSE API of the daemon, loopback only, bearer token, link to `specs/007-local-api/contracts/http-api.md`), `internal/apiproto/doc.go` (JSON wire types shared by server and clients, no project imports) and `internal/apiclient/doc.go` (shared client for memortex-tui, memortex-tray, memortex-panel; link to `contracts/client.md`); confirm `mise run check` passes
- [x] T002 [P] Write table tests in `internal/config/config_test.go` for the new key `api_port` per `contracts/status-delta.md`: default `47821` when absent; `0` accepted (API off); "`0` (API off) or 1024–65535; other values → config error with line and column" (test 1, 1023, 65536, -1, a string); then add `APIPort int` to `File`/`Config`/`rawFile` and the validation in `internal/config/config.go`
- [x] T003 [P] Write tests in `internal/config/paths_test.go` for `TokenPath(configPath string) string` (returns `filepath.Join(filepath.Dir(configPath), "api.token")`, path with spaces and backslashes on Windows); then implement it in `internal/config/paths.go`
- [x] T004 [P] Create the wire types in `internal/apiproto/types.go`, `internal/apiproto/events.go` and `internal/apiproto/errors.go` exactly per `data-model.md` §Wire types (Status, WarningDTO, ShortCard, SearchHit, SearchAnswer, CardPage, FullCard, Graph, Source, QueueSummary, CostSummary, Setting, SyncAnswer, Error, Event, SearchParams, CardParams), the event name constants of `contracts/events.md` (`hello`, `sync.started`, `sync.finished`, `segment.queued`, `card.created`, `budget.exhausted`, `format.warning`, `retention.warning`, `dropped`) and the error codes of research R4 with their HTTP status; `APIError` implements `error` without the input values; add a JSON round-trip test in `internal/apiproto/types_test.go` that pins the snake_case field names and "All times: RFC 3339 with offset (UTC in the JSON, `Z`)"

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Server skeleton with routing, JSON and error writers, and the daemon interfaces. All
user stories need these.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T005 Write tests in `internal/api/server_test.go` with `httptest`: an unknown path → 404 `not_found` in the error body shape `{"error":{"code","message","fields"}}`; a known path with a wrong method → 405 `method_not_allowed` with an `Allow` header; `OPTIONS` → 405; no answer has any `Access-Control-*` header; JSON answers have `Content-Type: application/json; charset=utf-8`; a handler panic → 500 `internal` with a fixed message; add a compiling stub `internal/api/server.go` (`type Deps struct{...}` per `internal/api/deps.go`, `New(deps Deps, opts ...Option) *Server`, `(*Server) Handler() http.Handler`, `(*Server) Serve(ctx context.Context, ln net.Listener) error`, `(*Server) Shutdown(ctx context.Context) error`) and `internal/api/deps.go` with the interfaces `StatusSource` (`Status(ctx) (apiproto.Status, error)`), `Syncer` (`Sync(source string) (started, busy []string, err error)`), `Pauser` (`Paused() bool`, `SetPaused(ctx, bool) error`)
- [x] T006 Implement `internal/api/server.go` and `internal/api/respond.go`: `http.ServeMux` with Go 1.22 method patterns for every row of `contracts/http-api.md` (handlers return 501 until their story), `writeJSON`, `writeError(code, fields)` with fixed English messages that never echo input, panic recovery, `http.Server` timeouts per `contracts/access.md` §Timeouts ("`ReadHeaderTimeout` 5 s, `ReadTimeout` 10 s, `IdleTimeout` 60 s"; 30 s write deadline on non-stream endpoints through `http.ResponseController`), and `Serve`/`Shutdown` (a base context that `Shutdown` cancels first, research R13); make T005 green

**Checkpoint**: an `api.Server` serves typed errors on a test listener.

---

## Phase 3: User Story 1 - Only my local clients can talk to the daemon (Priority: P1) 🎯 MVP

**Goal**: The daemon opens the API on loopback with a token; `/status` works; clients discover the
address and token.

**Independent Test**: Start the daemon with a test configuration; call `/status` with the correct
token, a wrong token, no token, an `Origin` header and a foreign `Host`; check the answers and that
only `127.0.0.1` listens.

### Tests for User Story 1

- [x] T007 [P] [US1] Write tests in `internal/api/token_test.go` for `LoadOrCreateToken(path string) (string, error)` per `contracts/access.md` §Token: missing file → new token, "one line, 43 base64url characters (32 random bytes)"; empty or whitespace-only file → new token; existing non-empty token kept byte-for-byte (trailing newline trimmed); two calls on a new file give the same token; the file mode is 0600 on non-Windows (skip on Windows); an unreadable path (a directory) → error that does not contain file content; add a compiling stub `internal/api/token.go`
- [x] T008 [P] [US1] Write table tests in `internal/api/middleware_test.go` per `contracts/access.md` §Request checks, in this order: `Host` not `127.0.0.1:<port>` or `localhost:<port>` → 421 `misdirected_host`; any `Origin` header → 403 `forbidden_origin`; missing, malformed, wrong-length and wrong token → 401 `unauthorized` with `WWW-Authenticate: Bearer`; body over 64 KB → 413 `too_large`; URL over 4 KB → 413; the correct token passes; failed checks return only the error body; a log capture (`slog` handler in memory) shows one debug line per request with method, route pattern, status and duration and never the token, header values, query string or body; 401/403/421 log at most one warn line per code per minute (fake clock); add a compiling stub `internal/api/middleware.go`
- [x] T009 [P] [US1] Write tests in `internal/api/status_test.go`: `GET /status` with a fake `StatusSource` returns the Status JSON of `data-model.md` (golden file `internal/api/testdata/status.golden.json`); a `StatusSource` error → 503 `unavailable`
- [x] T010 [P] [US1] Write tests in `internal/apiclient/client_test.go` against `httptest.NewServer(api.New(...).Handler())`: `Discover` reads `api_addr` from `run.json` in the data folder and the token from `config.TokenPath`, with flag and env overrides like `config.Resolve`; no `run.json` or no `api_addr` → `ErrNotRunning`; connection refused → `ErrNotRunning`; `Status` returns the decoded Status; 401 → `ErrUnauthorized`; another error body → `*apiproto.APIError`; requests carry `Authorization: Bearer` and no `Origin`; `Endpoint.String()` and every error text never contain the token; unknown JSON fields are ignored; add a compiling stub `internal/apiclient/client.go`
- [x] T011 [US1] Write daemon tests in `internal/app/api_test.go` and extend `cmd/memortex/main_test.go`: `memortex run` with `api_port` = a free port writes `api.token` next to the config and `api_addr` into `run.json`; `/status` through `apiclient` returns the running state; the listener address is `127.0.0.1`; `api_port = 0` → no listener, `status` shows `API: off (api_port = 0)`; a busy port → the daemon keeps running, logs one error, and `status` shows `API: failed (port_in_use)`; a token path that cannot be written → `API: failed (token_error)`; `status --json` has `"api": {"state", "addr"}` and `"reason"` only for `failed` per `contracts/status-delta.md`; stop with an open request ends within `shutdown_timeout`

### Implementation for User Story 1

- [x] T012 [US1] Implement `LoadOrCreateToken` in `internal/api/token.go` (`crypto/rand` 32 bytes, `base64.RawURLEncoding`, atomic replace via temp file + rename, mode 0600); make T007 green
- [x] T013 [US1] Implement the middleware chain in `internal/api/middleware.go` (request log → host → origin → bearer with `crypto/subtle.ConstantTimeCompare` → `http.MaxBytesReader` 64 KB and URL limit) and wire it in `internal/api/server.go`; make T008 green
- [x] T014 [US1] Implement the `GET /status` handler in `internal/api/handlers_read.go`; make T009 green
- [x] T015 [US1] Implement `Discover`, `New`, `WithHTTPClient`, `WithTimeout`, the shared request/decode path, `ErrNotRunning`, `ErrUnauthorized` and `Status` in `internal/apiclient/client.go` per `contracts/client.md`; make T010 green
- [x] T016 [US1] Wire the API into the daemon: add `APIAddr string \`json:"api_addr,omitempty"\`` to `RunInfo` in `internal/app/runinfo.go`; create `internal/app/api.go` (`startAPI(ctx, cfg, st, sched, logger) (apiHandle, apiState)`: token, `net.Listen("tcp", "127.0.0.1:<port>")`, `api.New`, a `StatusSource` adapter over `BuildStatus`/`fillStoreStatus` data, reason codes `port_in_use`, `listen_error`, `token_error`); start it in `internal/app/run.go` after `lc.Start` and before `ready`, rewrite `run.json` with `api_addr`, stop it first on shutdown with the remaining `shutdown_timeout`; add the `api` state to `StatusReport` and the `API:` line to `WriteText` in `internal/app/status.go` per `contracts/status-delta.md`; make T011 green

**Checkpoint**: the daemon serves `/status` on loopback with a token; `memortex status` shows
the API state. This is the MVP.

---

## Phase 4: User Story 2 - A client finds and reads cards (Priority: P1)

**Goal**: `/search`, `/cards`, `/cards/{id}` and `/graph` work, and the client has methods for them.

**Independent Test**: Fill a test store with known cards; call the four endpoints and check order,
fields and filters.

### Tests for User Story 2

- [x] T017 [P] [US2] Write store tests in `internal/store/apiread_test.go` (use `internal/store/storetest`) for `CardPage` and `CardGraph` per `contracts/store-api.md`: newest first by `occurred_at DESC, id DESC`; filters project slug, type, period; keyset cursor gives no repeated or missed ids while new cards arrive between pages; "`Limit` outside 1..100 → `ErrInvalidArgument`"; `CardGraph` returns the card, its entities and its directly linked cards with the link kind, `ErrNotFound` for an unknown id; both work on a `ReadOnly` store; add a compiling stub `internal/store/apiread.go`
- [x] T018 [P] [US2] Write handler tests in `internal/api/cards_test.go` with a real temporary store: `/search?q=why SQLite` returns at most 8 hits by default, best first, each with `score`, and the SQLite decision card; filters `project`, `type`, `from`, `to`; `limit` 3 gives 3 and `limit` 500 is clamped to 50; `q` `"(*` → 200 with `hits: []`; missing `q`, bad `type`, bad date → 400 with the parameter in `fields` and no echo of the value; `q` over 1 000 characters → 413; `/cards` default page 20, max 100 (clamped), `next_cursor` empty on the last page, bad cursor → 400; `/cards/{id}` returns the FullCard fields of feature 006 `get_card` (golden `internal/api/testdata/card.golden.json`), unknown id → 404, `id` 0 or text → 400; `/graph?card=<id>` nodes `card:<n>`/`entity:<n>` and edges `mentions` and link kinds, unknown → 404
- [x] T019 [P] [US2] Write client tests in `internal/apiclient/cards_test.go` for `Search`, `Cards`, `Card`, `Graph` against the real handler (params encoded, 404 → `*apiproto.APIError` with code `not_found`)

### Implementation for User Story 2

- [x] T020 [US2] Implement `CardPage` and `CardGraph` in `internal/store/apiread.go` (single queries; cursor = `occurred_at` + `id`); make T017 green
- [x] T021 [US2] Implement the `/search`, `/cards`, `/cards/{id}` and `/graph` handlers in `internal/api/handlers_read.go` and the parameter parsing in `internal/api/params.go` (search through `search.New(store).Search` with `Namespace: "personal"`; the cursor is base64url of `occurred_at|id`; dates are local `YYYY-MM-DD`; FullCard from `store.CardDetail`); make T018 green
- [x] T022 [US2] Implement `Search`, `Cards`, `Card`, `Graph` in `internal/apiclient/client.go`; make T019 green

**Checkpoint**: a client can search and read cards through the API.

---

## Phase 5: User Story 3 - A client sees what happens at once (Priority: P2)

**Goal**: `/events` streams the seven daemon events with keep-alive, drop markers and a stream cap.

**Independent Test**: Connect a test client to `/events`; trigger a sync, add a card and raise a
warning in a test daemon; check names, order and timing.

### Tests for User Story 3

- [x] T023 [P] [US3] Write tests in `internal/api/hub_test.go` per research R7: `Publish` never blocks (a subscriber that never reads does not slow 10 000 publishes); ids increase by one from 1; each subscriber gets every event in order; "Each stream has a buffer of 256 events"; a full buffer drops and counts, and the next delivered frame is preceded by `dropped` with the count, then the counter resets; "At most 16 streams at the same time" (the 17th `Subscribe` fails); `Unsubscribe` frees a slot; add a compiling stub `internal/api/hub.go`
- [x] T024 [P] [US3] Write tests in `internal/api/sse_test.go` with `httptest` and a fake clock: `GET /events` answers `200`, `Content-Type: text/event-stream`, `Cache-Control: no-store`; the first frame is `event: hello` with `version`; frames follow `contracts/events.md` §Frame format (`id:`, `event:`, one `data:` line of JSON with `time`); `: ping` every 15 seconds; the 17th stream → 503 `too_many_streams`; `Last-Event-ID` is ignored; `Shutdown` ends open streams and returns before its context deadline
- [x] T025 [P] [US3] Write tests in `internal/app/scheduler/events_test.go` for the option `WithEvents(func(Event))`: a run sends `sync.started` (source, trigger) after `StartSyncRun`, then `sync.finished` (status `ok`/`partial`/`failed`, `items_new`, `items_updated`, `segments_new`, `segments_skipped`, `parse_errors`, `duration_ms`) after `FinishSyncRun`, then `segment.queued` with `count` only when `segments_new` > 0; a panicking job still sends `sync.finished` with `failed`; no option → no calls; add a compiling stub of the option and the `Event` type in `internal/app/scheduler/scheduler.go`
- [x] T026 [P] [US3] Write tests in `internal/store/warnings_test.go` for `WithWarningHook(func(SourceWarning))`: called after commit for a new warning and for a changed message; not called for the same message again; not called when the insert fails; add a compiling stub of the option in `internal/store/store.go`
- [x] T027 [P] [US3] Write tests in `internal/apiclient/events_test.go` for `Events(ctx)`: frames decode to `apiproto.Event`; `: ping` lines are skipped; unknown event names are passed through; the channel closes on ctx end and on server close, and `Err()` tells why; "`Stream` treats 45 s without any frame (3 missed pings) as a broken stream" (fake clock or short test option)
- [x] T028 [P] [US3] Write tests in `internal/carder/events_test.go` for the event fields of FR-031 per `contracts/events.md`: `card.created` carries `card_id`, `title`, `project` (slug, "" when none) and `type` of the stored card; `budget.exhausted` carries `limit` (`cards` or `usd`, the limit that ran out) and `resume_at` (the next local midnight from `queue.NextMidnight`, RFC 3339); no attribute holds card summary, atoms or segment text; the log emitter in `internal/app/carder.go` still logs only ids, counts and the limit kind (update `internal/app/logsafety_test.go` if it pins the old keys)
- [x] T029 [US3] Write an integration test in `internal/app/api_events_test.go`: in a test daemon with a test registry, a client on `/events` gets `sync.started` and `sync.finished` for a manual trigger, `card.created` from a fake carder provider, and `format.warning` when a source raises a `format` warning; each event arrives within 1 second (SC-002); a `root_missing` warning gives no event

### Implementation for User Story 3

- [x] T030 [US3] Implement the hub in `internal/api/hub.go` (non-blocking fan-out, per-subscriber buffer 256, drop counter, cap 16); make T023 green
- [x] T031 [US3] Implement the `/events` handler in `internal/api/sse.go` (`http.ResponseController` flush and per-write deadline, `hello`, keep-alive ticker 15 s, `dropped` frames, ends on the server base context); make T024 green
- [x] T032 [US3] Implement `WithEvents` and the three event calls in `execute` in `internal/app/scheduler/scheduler.go`; make T025 green
- [x] T033 [US3] Implement `WithWarningHook` in `internal/store/store.go` and the new/changed check in `RaiseWarning` in `internal/store/warnings.go` (same transaction; hook after commit); make T026 green
- [x] T034 [US3] Implement `Events` and `Stream` in `internal/apiclient/events.go`; make T027 green
- [x] T035 [US3] Extend the emitter calls in `internal/carder/batch.go` (`card.created`: title, project slug and type from the `CardInput`/stored row of the same transaction result) and `internal/carder/carder.go` (`budget.exhausted`: `limit` from the budget check, `resume_at` from `queue.NextMidnight`); keep the `Emitter` func type unchanged; make T028 green
- [x] T036 [US3] Wire the events in `internal/app/api.go`, `internal/app/run.go` and `internal/app/carder.go`: one hub per daemon run; the scheduler gets `WithEvents` (publish), the carder emitter calls both the log emitter and the hub, the store opens with `WithWarningHook` mapping kind `format` → `format.warning` and `retention` → `retention.warning` (other kinds: no event); make T029 green

**Checkpoint**: clients see syncs, new cards, budget and warnings live.

---

## Phase 6: User Story 4 - A client shows sources, queue and costs (Priority: P2)

**Goal**: `/sources`, `/queue` and `/costs` return the numbers the panel needs.

**Independent Test**: Fill a test store with sources, sync runs, segments in all statuses and LLM
calls; compare the endpoint answers with the test data.

### Tests for User Story 4

- [x] T037 [P] [US4] Write store tests in `internal/store/apiread_test.go` for `QueueSummary` and `CostSummary` per `contracts/store-api.md`: "`QueueSummary` includes all statuses with a count (0 for absent ones)" (`open`, `pending`, `processing`, `carded`, `skipped`, `failed`); the 20 newest failed segments with source, item title, attempts, `last_error`; "`CostSummary` returns one entry per day in the range, zero days included", oldest first, 30 days; today and month sums by `budget_day`; extend the stub in `internal/store/apiread.go`
- [x] T038 [P] [US4] Write handler tests in `internal/api/overview_test.go` with a real temporary store: `/sources` lists each source with kind, enabled, `interval_s`, last sync (`started_at`, `finished_at`, `status`, `items_new`, `segments_new`, `cards_created`, `parse_errors`, `error?`) and warnings; `/queue` and `/costs` match the seeded data; days follow `queue.BudgetDay` in the local zone (test with a fixed `time.Location`); `limits` come from `budget.daily_usd` and `budget.daily_cards`
- [x] T039 [P] [US4] Write client tests in `internal/apiclient/overview_test.go` for `Sources`, `Queue`, `Costs`

### Implementation for User Story 4

- [x] T040 [US4] Implement `QueueSummary` and `CostSummary` in `internal/store/apiread.go`; make T037 green
- [x] T041 [US4] Implement the `/sources`, `/queue`, `/costs` handlers in `internal/api/handlers_read.go` (sources from `ListSources`, `LastSyncs`, `ListWarnings`; today and month start from `queue.BudgetDay` with an injectable clock and location); make T038 green
- [x] T042 [US4] Implement `Sources`, `Queue`, `Costs` in `internal/apiclient/client.go`; make T039 green

**Checkpoint**: the panel and the tray have all read data.

---

## Phase 7: User Story 5 - A client controls the daemon (Priority: P3)

**Goal**: Sync now, user pause that survives a restart, and validated settings changes.

**Independent Test**: In a test daemon, call `/sync` for all and for one source, pause, restart,
resume; change a setting and check that the next use sees it.

### Tests for User Story 5

- [x] T043 [P] [US5] Write tests in `internal/app/scheduler/pause_test.go` for `WithPaused(func() bool)`: while paused, timer, watcher and manual triggers start no run (a debug log, no warn); a running job ends normally; after resume the next tick starts due sources
- [x] T044 [P] [US5] Write tests in `internal/app/scheduler/report_test.go` for `(*Scheduler) TriggerSources(ctx context.Context, ids []int64) (TriggerReport, error)` (`TriggerReport{Started, Busy, Paused []int64}`; empty `ids` = all enabled sources): the request is handled by the `Run` loop and the answer comes back before the jobs end; a source with a running job is in `Busy` and gets no second run; while `WithPaused` reports true every id is in `Paused` and nothing starts; an unknown or disabled id is in none of the lists; after `ctx` ends or when `Run` is not running → an error, no start; add a compiling stub in `internal/app/scheduler/scheduler.go`
- [x] T045 [P] [US5] Write tests in `internal/carder/pause_test.go` for `WithPaused(func() bool)`: while paused `RunOnce` takes no batch and stores state `paused_user`; a batch in progress ends normally; after resume the carder works again and the state leaves `paused_user`
- [x] T046 [P] [US5] Write table tests in `internal/api/settings_test.go` for the registry and validation of `data-model.md` §User settings registry (all 15 keys with type, default, range or values): a valid int, float, enum and text value each pass; "unknown keys, wrong types and out-of-range values give `invalid_settings` with one entry per wrong field"; `llm.model` "1–100 characters, no control characters"; 0 keys and 21 keys → 400; `daemon.paused` and `profile.path` are unknown keys; error texts never contain the value; add a compiling stub `internal/api/settings.go`
- [x] T047 [P] [US5] Write store tests in `internal/store/settings_test.go` for `SetSettings(ctx, map[string]string)`: all pairs in one transaction (a failure rolls back all), `ErrReadOnly` on a `ReadOnly` store
- [x] T048 [P] [US5] Write handler tests in `internal/api/control_test.go` with fake `Syncer` and `Pauser` and a real store: `POST /sync` with `{}` → 202 with `started` and `busy`; `{"source":"x"}` unknown → 404; while paused → 409 `paused`; `POST /sync/pause` and `/sync/resume` → 200 with `paused`; `GET /settings` lists 15 settings with `value`, `default`, `min`/`max` or `values`, `label`; `PATCH /settings` valid → 200 with the new values; one wrong field among valid ones → 422 and no value changed; bad JSON → 400; `GET` on `/sync` → 405
- [x] T049 [P] [US5] Write a drift test in `internal/app/settings_drift_test.go`: for each registry key, write its min and its max (or each allowed value) to a temporary store and check that `carder.ReadSettings`, the search setting reads and the claude_code collector setting reads return the same value, not the default (research R10)
- [x] T050 [US5] Write daemon tests in `internal/app/pause_test.go`: pause through the API → `status` shows `Paused: yes (since <time>)` and JSON `"paused": true` and carder state `paused_user`; restart the daemon → still paused; resume → scheduled syncs run again; MCP `search` works while paused; a `PATCH /settings` of `budget.daily_usd` is used by the next budget check without a restart (SC-005: visible within 2 seconds)

### Implementation for User Story 5

- [x] T051 [US5] Implement `WithPaused` in `internal/app/scheduler/scheduler.go` (checked in `plan` and `handleTrigger` before `start`); make T043 green
- [x] T052 [US5] Implement `TriggerSources` and `TriggerReport` in `internal/app/scheduler/scheduler.go` (a request with a reply channel on the trigger channel; the `Run` loop reads `sourceState.busy` and the pause check, starts idle sources and replies); keep `Trigger`/`TriggerAll` unchanged for the watchers; make T044 green
- [x] T053 [US5] Implement `WithPaused` and the `paused_user` state in `internal/carder/carder.go`; make T045 green
- [x] T054 [US5] Implement `SetSettings` in `internal/store/settings.go`; make T047 green
- [x] T055 [US5] Implement the registry and validation in `internal/api/settings.go`; make T046 green
- [x] T056 [US5] Implement `POST /sync`, `/sync/pause`, `/sync/resume`, `GET /settings`, `PATCH /settings` in `internal/api/handlers_control.go`; make T048 and T049 green
- [x] T057 [US5] Wire control in `internal/app/api.go` and `internal/app/run.go`: a pause cache read from `daemon.paused` at start ("`"1"` on, absent or `"0"` off"), `SetPaused` writes the setting then updates the cache; pass it to `scheduler.WithPaused` and `carder.WithPaused`; a `Syncer` over `scheduler.TriggerSources` (T052) that maps source names to ids with `store.GetSourceByName` and returns the `Started` and `Busy` lists of the `TriggerReport` by name; add `paused` to `StatusReport` and the `Paused:` line in `internal/app/status.go` per `contracts/status-delta.md`; make T050 green
- [x] T058 [US5] Implement `Settings`, `UpdateSettings`, `Sync`, `Pause`, `Resume` in `internal/apiclient/client.go` with tests in `internal/apiclient/control_test.go`

**Checkpoint**: the tray menu and the panel settings page have all the API they need.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T059 [P] Add a secret test in `internal/app/api_secrets_test.go` (SC-007): seed the store with the secret test set masked by `internal/redact`, call every endpoint and read `/events` while a sync runs, then search all answers and the daemon log file for each raw secret and for the API token; expect 0 matches
- [x] T060 [P] Add a concurrency test in `internal/app/api_concurrency_test.go` (SC-006): the daemon writes 1 000 cards while 4 clients make 1 000 API calls in total; 0 failed calls and 0 failed writes
- [x] T061 [P] Add perf tests in `internal/api/perf_test.go`, skipped in CI like the other p95 tests: `/search` p95 ≤ 150 ms at 10 000 cards (SC-001); event delivery p95 ≤ 1 s with 3 streams (SC-002); record the numbers in `specs/007-local-api/quickstart.md`
- [x] T062 [P] Add an idle resource check to `specs/007-local-api/quickstart.md` §7 and a test helper in `internal/app/measure_test.go` style for SC-004: 3 open streams, no requests, 10 minutes, memory ≤ 100 MB and CPU < 1 %
- [x] T063 [P] Update `docs/design/architecture.md` (local API section: endpoints, token file, `run.json` `api_addr`, event flow scheduler/carder/store → hub → `/events`; §State: feature 007 done, next 014) and add notes to `specs/002-daemon-runtime/contracts/cli.md` and `config.md` that `specs/007-local-api/contracts/status-delta.md` extends them
- [x] T064 [P] Add an item to `docs/prd.md` §7 or a follow-up note in `specs/007-local-api/research.md` R14 that the constitution "Technical Constraints" line about Wails v3 needs a PATCH amendment (do not edit `.specify/memory/constitution.md` in this feature)
- [x] T065 Run `graphify update .`, run `mise run check`, and walk through `specs/007-local-api/quickstart.md` sections 1–7; record the results in the task commit message

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies; T002–T004 in parallel after T001
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories
- **US1 (Phase 3)**: depends on Phase 2 — the MVP; all other stories need its middleware and wiring
- **US2 (Phase 4)**: depends on US1 (T013 middleware, T016 daemon wiring)
- **US3 (Phase 5)**: depends on US1
- **US4 (Phase 6)**: depends on US1; T037 extends the stub file of T017 (run after T017)
- **US5 (Phase 7)**: depends on US1; T057 also touches `internal/app/api.go` after T036
- **Polish (Phase 8)**: depends on all stories

### Within Each User Story

- Test task first (red, with a compiling stub), then the implementation task (green)
- `internal/api/handlers_read.go` is shared by T014, T021, T041: run them in sequence
- `internal/apiclient/client.go` is shared by T015, T022, T042, T058: run them in sequence
- `internal/app/scheduler/scheduler.go` is shared by T032, T051 and T052; `internal/app/api.go` by
  T016, T036, T057; `internal/store/apiread.go` by T020 and T040; `internal/carder/carder.go` by T035
  and T053: run them in sequence
- T035 (carder event fields) runs before T036 (event wiring); T052 (`TriggerSources`) runs before
  T057 (control wiring)

### Parallel Opportunities

- Setup: T002, T003, T004
- US1: T007, T008, T009, T010 (tests in different files)
- US2: T017, T018, T019
- US3: T023–T028
- US4: T037–T039
- US5: T043–T049 (T049 after T046: it uses the registry stub)
- Polish: T059–T064

## Parallel Example: User Story 3

```text
Task: "T023 Hub tests in internal/api/hub_test.go"
Task: "T024 SSE handler tests in internal/api/sse_test.go"
Task: "T025 Scheduler event tests in internal/app/scheduler/events_test.go"
Task: "T026 Warning hook tests in internal/store/warnings_test.go"
Task: "T027 Client stream tests in internal/apiclient/events_test.go"
Task: "T028 Carder event field tests in internal/carder/events_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (access, `/status`, daemon wiring, client discovery).
3. Stop and validate: quickstart §2 and §3.

### Incremental Delivery

1. US1 → a safe API with `/status` (enough for a first tray icon state).
2. US2 → search and cards (enough for `memortex-tui`, feature 014).
3. US3 → live events (tray icon updates).
4. US4 → sources, queue, costs (panel overview).
5. US5 → sync now, pause, settings (tray menu, panel settings); then Polish.
