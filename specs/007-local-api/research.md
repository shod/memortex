# Research: Local API

Decisions for [plan.md](plan.md). Each item: Decision, Rationale, Alternatives considered.

## R1. HTTP stack: standard library only

- **Decision**: `net/http` with Go 1.22+ patterns (`GET /cards/{id}`), `http.ResponseController`
  for SSE flushes and write deadlines, `encoding/json` for bodies. No router, no SSE module.
- **Rationale**: Constitution VIII (standard library first). The method and path patterns of
  `http.ServeMux` cover all 11 endpoints, with automatic 405 for a wrong method (FR-024). SSE is a
  text format; a 60-line writer is simpler than a dependency.
- **Alternatives considered**: `chi` (no gain over the new mux), `r3labs/sse` (adds a module for a
  small format), gRPC (needs code generation, bad fit for htmx in feature 009).

## R2. Token file

- **Decision**: File `api.token` in the folder of `config.toml` (`config.TokenPath(configPath)`).
  Content: 32 random bytes from `crypto/rand`, base64url without padding, one line. The daemon reads
  it at start; when it is missing or empty after trim, the daemon writes a new one with an atomic
  replace (temp file + rename, the same way as `run.json`). File mode `0600` on Linux; on Windows
  the file inherits the ACL of `%APPDATA%\memortex\`, which only the user and the system can read.
  If the file cannot be read or written, the API does not start (FR-008).
- **Rationale**: FR-003. A separate file keeps the daemon from rewriting the user's `config.toml`
  (spec Assumptions). Rotation = delete the file and restart (spec Edge Cases).
- **Alternatives considered**: token in `config.toml` (the daemon would rewrite a hand-edited file,
  comments lost); token in the database (clients must not open the database, FR-76); Windows DPAPI
  (no gain against a same-user attacker, more code).

## R3. Listener and request checks

- **Decision**: `net.Listen("tcp", "127.0.0.1:<port>")`, port from `api_port` (default `47821`,
  `0` turns the API off). Middleware order: (1) request log wrapper, (2) `Host` must be
  `127.0.0.1:<port>` or `localhost:<port>`, else 421; (3) any `Origin` header → 403; (4) bearer
  token in `Authorization: Bearer <token>`, compared with `crypto/subtle.ConstantTimeCompare`, else
  401 with `WWW-Authenticate: Bearer`; (5) body limit `http.MaxBytesReader` 64 KB, query text limit
  1 000 characters → 413. No CORS headers are ever written, and `OPTIONS` gets 405.
- **Rationale**: FR-001, FR-004, FR-005, FR-007. The `Host` check blocks DNS rebinding; refusing
  `Origin` blocks browser pages, because the panel (feature 009) calls the API from its own Go
  process, not from the browser (`panel-decision.md`).
- **Alternatives considered**: a random port each start (clients must then always read `run.json`;
  a fixed default helps manual tests with `curl`); a Windows named pipe (htmx panel and `curl` tests
  need TCP; FR-60 says `127.0.0.1`).

## R4. Error body and status codes

- **Decision**: All errors are `{"error":{"code":"…","message":"…","fields":[{"name":"…","problem":"…"}]}}`.
  Codes: `unauthorized` 401, `forbidden_origin` 403, `misdirected_host` 421, `not_found` 404,
  `method_not_allowed` 405, `bad_request` 400, `invalid_settings` 422, `too_large` 413,
  `too_many_streams` 503, `unavailable` 503 (store closed during shutdown), `internal` 500.
  Messages are fixed English texts; they never echo input values.
- **Rationale**: FR-040; input values can hold secrets pasted by mistake (same rule as carder
  settings warnings).
- **Alternatives considered**: RFC 9457 problem details (more fields than clients need).

## R5. Request log

- **Decision**: One `debug` line per request: `method`, route pattern (not the raw path), status
  code, duration in ms. Warnings for 401/403/421 at most once a minute per code. The token, the
  headers, the query string and the body are never logged.
- **Rationale**: FR-006, constitution II, SC-007.
- **Alternatives considered**: full access log (leaks query text).

## R6. Address discovery

- **Decision**: After a successful listen, the daemon writes `api_addr` (`127.0.0.1:47821`) into
  `run.json` (new optional field). When the API is off or failed, `api_addr` is absent and `status`
  shows the reason. `apiclient.Discover` resolves the config and data paths like the daemon
  (`config.DefaultPaths` + the same env overrides), reads `run.json` and `api.token`.
- **Rationale**: FR-002; `run.json` already exists for `status` and is removed on stop, so a stale
  address is unlikely.
- **Alternatives considered**: clients read `api_port` from `config.toml` (wrong when the port came
  from a flag or env, and gives no "daemon not running" signal).

## R7. Event hub

- **Decision**: `api.Hub` with `Publish(Event)` (never blocks) and `Subscribe() (*Sub, error)`.
  Each subscriber has a buffered channel of 256 events. When the channel is full, the hub increments
  the subscriber's drop counter and discards the event. Before the next delivered event, the stream
  writes `event: dropped` with `{"count":N}`. Cap: 16 subscribers; the 17th gets 503
  `too_many_streams`. Keep-alive: an SSE comment line `: ping` every 15 seconds. No replay; events
  have an increasing `id` only for client-side ordering.
- **Rationale**: FR-030…FR-035, SC-002, SC-004. A non-blocking publish means a slow client cannot
  slow the scheduler or the carder.
- **Alternatives considered**: unbounded buffers (memory growth), disconnecting slow clients (the
  tray would flap), `Last-Event-ID` replay (FR-035 says no replay; `/status` covers resync).

## R8. Event sources

- **Decision**:
  - Scheduler: new option `scheduler.WithEvents(func(Event))`. `execute` sends `sync.started`
    after `StartSyncRun` and `sync.finished` after `FinishSyncRun` with the run counters; when
    `SegmentsNew > 0` it then sends `segment.queued`.
  - Carder: the existing `carder.Emitter` (already sends `card.created` and `budget.exhausted`) is
    wired to the hub in `app/carder.go` instead of only the log emitter (both run). Today the carder
    sends only `card_id` for `card.created` and `budget_day`/`cards` for `budget.exhausted`. The
    carder gets the missing FR-031 fields: `title`, `project`, `type` for `card.created`, and
    `limit` (`cards` or `usd`) and `resume_at` (next local midnight, `queue.NextMidnight`) for
    `budget.exhausted`. The carder already has these values in memory, so no extra query is needed.
    The `Emitter` func type does not change.
  - Warnings: new store option `store.WithWarningHook(func(SourceWarning))`. `RaiseWarning` calls it
    only when the row is new or its message changed (checked in the same transaction). The app maps
    kind `format` → `format.warning`, `retention` → `retention.warning`; other kinds are not events
    (they are in `/status`).
- **Rationale**: FR-030, FR-031. Each event comes from the code that knows the fact; no polling.
  The store stays a leaf: it calls a plain func.
- **Alternatives considered**: the hub polls the database every second (adds CPU, misses short
  states); a global event bus package that all layers import (adds a dependency edge to every
  layer).

## R9. User pause

- **Decision**: Store setting `daemon.paused` (`"1"` on, absent or `"0"` off). `POST /sync/pause`
  and `POST /sync/resume` set it through the daemon. `scheduler.WithPaused(func() bool)` makes
  `plan` and `handleTrigger` skip new starts while paused (running jobs end normally). The carder
  gets `carder.WithPaused(func() bool)`: `RunOnce` returns "no work" and the carder state becomes
  `paused_user`. The flag is cached in memory in `app` and refreshed on each change, so the check is
  cheap; at start it is read from the store, so the pause survives a restart (FR-021).
- **Sync with a report**: `Trigger`/`TriggerAll` are fire-and-forget and the busy flag of a source
  is private to the scheduler. A new method `(*Scheduler) TriggerSources(ctx, ids) (TriggerReport,
  error)` sends a request with a reply channel on the trigger channel. The `Run` loop starts idle
  sources and replies with `Started`, `Busy` and `Paused` id lists before the jobs end. Empty `ids`
  means all enabled sources. The watchers keep using `Trigger`. `/sync` uses `TriggerSources`, so
  its answer lists busy sources (FR-020).
- **Rationale**: PRD FR-71 tray "pause"; no migration needed. The reply goes through the `Run`
  loop, so the scheduler state keeps one owner and needs no new lock.
- **Alternatives considered**: a new table (migration for one bit); pause only in memory (lost on
  restart, spec scenario 5.4 says it stays).

## R10. Settings registry

- **Decision**: `api.Settings` is a static table: key, type (`int`, `float`, `enum`, `text`),
  default, min/max or allowed values, and a short label. Keys: `llm.provider`, `llm.model`,
  `llm.timeout_s`, `llm.max_card_chars`, `llm.price_in_usd_per_mtok`, `llm.price_out_usd_per_mtok`,
  `budget.daily_cards`, `budget.daily_usd`, `search.top_k`, `search.half_life_days`,
  `cc.idle_minutes`, `cc.min_user_turns`, `cc.min_chars`, `cc.run_min_tool_calls`,
  `cc.run_min_minutes`. `PATCH /settings` validates all fields, then writes all in one transaction
  (new store method `SetSettings`). A test in `internal/app` writes the min and max of each key and
  checks that the real readers (`carder.ReadSettings`, `search`, the claude_code config) read the
  same value back, so the ranges cannot drift. `daemon.paused` and `profile.path` are not in the
  registry.
- **Rationale**: FR-022, FR-023, FR-06 (readers already re-read settings on each use, so changes
  apply without restart).
- **Alternatives considered**: each package exports its own ranges and `api` imports them
  (`api → carder, collector` edges for constants only); a free key/value editor (allows bad values
  that readers then silently replace with defaults).

## R11. New read queries

- **Decision**: `store.CardPage` (keyset pages on `(occurred_at DESC, id DESC)`, filters project
  slug, type, period; cursor = base64 of `occurred_at|id`), `store.CardGraph(id)` (card + entities
  via `card_entities` + linked cards via `card_links`, one level), `store.QueueSummary` (counts by
  status + 20 latest `failed` with `last_error`), `store.CostSummary(today, monthStart, days)`
  (sums from `llm_calls` grouped by `budget_day`). Day strings come from `queue.BudgetDay` with
  the local time zone, the same as the budget (FR-018). `/cards/{id}` reuses `store.CardDetail`
  from feature 006; `/sources` and `/status` reuse the data of `app.BuildStatus`.
- **Rationale**: Indexes `idx_cards_ns`, `idx_cards_project` and the `llm_calls.budget_day` column
  exist; no migration.
- **Alternatives considered**: offset pages (slow and unstable while cards arrive).

## R12. Shared client and architecture components

- **Decision**: `internal/apiproto` holds the JSON types and event names (no imports of other
  project packages). `internal/apiclient` holds `Client` with one method per endpoint and an
  `Events(ctx)` reader that returns a channel of `apiproto.Event` and ends with an error on
  disconnect. `.go-arch-lint.yml`: `apiproto` (leaf), `apiclient: mayDependOn [apiproto]` (config
  is common), `api: mayDependOn [search, store, queue, apiproto]`. Future `tui`, `tray`, `panel`
  components will depend only on `apiclient` and `apiproto`.
- **Rationale**: FR-042, FR-043; `tui-decision.md` and `panel-decision.md` require one client and no
  `store` import in clients.
- **Alternatives considered**: client inside `internal/api/client` (it would belong to component
  `api`, which may import `store`, so the lint could not protect the clients).

## R13. Lifecycle and failures

- **Decision**: `app` starts the API after `lc.Start` succeeds and before `ready` is logged; it
  stops first on shutdown: cancel the base context of all streams (handlers return), then
  `http.Server.Shutdown` with the remaining part of `shutdown_timeout`, then close the listener.
  If listen fails (port in use) or the token fails, `app` logs one `error` line, keeps the daemon
  running, and the status report shows `api.state = "failed"` with a fixed reason
  (`port_in_use`, `token_error`, `listen_error`). `api_port = 0` gives `api.state = "off"`.
- **Rationale**: FR-008, FR-044, spec Edge Cases. `Shutdown` does not end long-lived SSE
  handlers by itself, so the base context must end them first.
- **Alternatives considered**: fail the daemon when the port is busy (collection would stop because
  of a UI problem).

## R14. Constitution text about Wails

- **Decision**: Do not change the constitution in this feature. Report the outdated "Tray and panel:
  Wails v3" line as a follow-up PATCH amendment.
- **Rationale**: Governance: amendments go in a separate change. The API contract is the same for
  any client technology.
- **Alternatives considered**: amend now (mixes governance with feature work).
- **Follow-up (T064)**: The "Technical Constraints" line in `.specify/memory/constitution.md` says
  "Tray and panel: separate Wails v3 application with a React + TypeScript frontend". It is out of
  date. Per `docs/design/architecture.md`, the tray is pure Go, the panel is Go `html/template` +
  htmx in a browser, and the TUI uses Bubble Tea. A PATCH amendment must replace this line with
  "Tray, TUI and panel: Go clients that talk to the daemon only through the local API". Make it in a
  separate governance change, not in feature 007.
