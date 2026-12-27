# Feature Specification: Local API

**Feature Branch**: `007-local-api`

**Created**: 2026-11-07

**Status**: Draft

**Input**: User description: "Local REST + SSE API on 127.0.0.1 with a token for the TUI, tray and panel.
Covers FR-60…FR-62."

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). Features 001–006 collect Claude
Code sessions, turn them into cards and give the cards to AI agents over MCP. The user has no way to
see the daemon state or the cards, except the `status` and `search` commands. Three local clients
come next: the terminal interface `memortex-tui` (feature 014), the tray app `memortex-tray` (feature 008)
and the browser panel `memortex-panel` (feature 009). This feature gives these clients one local API in
the running daemon. The clients never open the database themselves (PRD FR-76).

Terms used in this spec:

- **Daemon**: the running `memortex run` process. It is the only writer of the database.
- **Local API**: the request–answer interface of the daemon. It listens only on the loopback
  address `127.0.0.1` of the user's machine.
- **Client**: a local program that calls the local API, for example `memortex-tui`, `memortex-tray` or
  `memortex-panel`.
- **Endpoint**: one named operation of the local API, for example `/status` or `/search`.
- **Event stream**: the `/events` endpoint. It keeps the connection open and sends daemon events to
  the client when they happen.
- **Event**: one message in the event stream, with a name (for example `card.created`), a time and
  a small set of fields.
- **API token**: a long random secret that the daemon keeps in a file in the configuration folder.
  Each request must carry it.
- **Card**, **short card**, **full card**, **source reference**: the same terms as in feature 006.
- **Score**: the search rank value of a card in a search answer.
- **User pause**: a state that the user turns on from a client. In this state the daemon does not
  start new source syncs and does not generate new cards.

### User Story 1 - Only my local clients can talk to the daemon (Priority: P1)

As the user, I start the daemon. It opens the local API on my machine only. A client that I run
reads the API token from the configuration folder and gets the daemon status. A web page in my
browser, a program on another machine or a program without the token gets nothing.

**Why this priority**: The API gives access to all cards and to daemon control. Without a safe
boundary, no other story can ship (intent G-5, PRD FR-62).

**Independent Test**: Start the daemon with a test configuration. Call `/status` with the correct
token, with a wrong token, without a token, with a browser `Origin` header and with a foreign
`Host` header. Check the answers. Check that the daemon does not listen on other addresses.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** a client calls `/status` with the correct token, **Then**
   the answer contains the daemon state, the version, the start time, the card count, the queue
   counts, the carder state, the user pause flag and the active warnings.
2. **Given** a running daemon, **When** a client calls any endpoint without a token or with a
   wrong token, **Then** the daemon refuses the request with an "unauthorized" error and returns no
   data.
3. **Given** a running daemon, **When** a request comes with an `Origin` header (a browser
   request) or with a `Host` header that is not the loopback address, **Then** the daemon refuses
   it and the answer has no header that allows cross-origin access.
4. **Given** the first start of the daemon with no token file, **When** the daemon starts,
   **Then** it creates the token file with a new random token that only the current user can read.
5. **Given** an existing token file, **When** the daemon starts again, **Then** it uses the same
   token, so clients do not need a new setup.
6. **Given** a running daemon, **When** a client reads the API address and the token from the
   configuration folder, **Then** the client can connect without other setup.

---

### User Story 2 - A client finds and reads cards (Priority: P1)

As the user, I type a query in a client and see the best cards with their scores. I open one card
and see all its details. I see a list of cards by date, with filters by project and type.

**Why this priority**: Search and reading of cards is the main use of the TUI and the panel (PRD
US-7, FR-73, FR-75). It reuses the search of feature 001, so it gives value at once.

**Independent Test**: Fill a test database with known cards. Call `/search`, `/cards`,
`/cards/{id}` and `/graph` with the token and check the order, the fields and the filters.

**Acceptance Scenarios**:

1. **Given** cards about SQLite and Postgres, **When** a client calls `/search` with the query
   "why SQLite", **Then** the answer lists at most 8 short cards by default, best first, each
   with its score, and the SQLite decision card is in it.
2. **Given** cards in two projects and several types, **When** a client calls `/search` with
   filters for project, type and period, **Then** the answer contains only matching cards.
3. **Given** many cards, **When** a client calls `/cards` with a project filter and a page size,
   **Then** the answer lists short cards of that project, newest first, and a cursor for the next
   page.
4. **Given** a card id, **When** a client calls `/cards/{id}`, **Then** the answer is the full
   card: atoms, keywords, importance, pinned flag, entities, related short cards and the source
   reference.
5. **Given** an id that does not exist, **When** a client calls `/cards/{id}`, **Then** the answer
   is a "not found" error.
6. **Given** a card with entities and links, **When** a client calls `/graph` for that card,
   **Then** the answer lists the card, its entities and its linked cards as nodes, and the links
   between them as edges.
7. **Given** a query with only special characters, **When** a client calls `/search`, **Then** the
   answer is an empty list, not an error.

---

### User Story 3 - A client sees what happens at once (Priority: P2)

As the user, I keep the tray or the panel open. When a sync starts or ends, a card appears, the
budget runs out or a source format changes, the client shows it within a second, without polling.

**Why this priority**: Live state is the main job of the tray (PRD US-6, FR-70). Clients can poll
`/status`, so this story is second.

**Independent Test**: Connect a test client to `/events`. Trigger a sync, add a card and raise a
warning in a test daemon. Check the names, the order and the time of the events.

**Acceptance Scenarios**:

1. **Given** a client connected to `/events`, **When** a source sync starts and ends, **Then** the
   client gets `sync.started` and then `sync.finished` with the source name and the counters.
2. **Given** a connected client, **When** the collector puts new segments in the queue, **Then**
   the client gets `segment.queued` with the source and the count.
3. **Given** a connected client, **When** the carder writes a card, **Then** the client gets
   `card.created` with the card id, the title and the project.
4. **Given** a connected client, **When** the daily budget runs out, **Then** the client gets
   `budget.exhausted` with the kind of limit and the resume time.
5. **Given** a connected client, **When** a source raises a format or retention warning, **Then**
   the client gets `format.warning` or `retention.warning` with the source and the message.
6. **Given** a connected client and no events for a long time, **When** the connection stays open,
   **Then** the daemon sends a keep-alive message at a fixed interval, so the client can detect a
   lost connection.
7. **Given** a client that reads events too slowly, **When** its buffer is full, **Then** the
   daemon drops events for that client only, marks the drop in the stream, and the daemon work
   does not slow down.

---

### User Story 4 - A client shows sources, queue and costs (Priority: P2)

As the user, I open the panel and see each source with its last sync and warnings, the queue by
status, and the money that card generation spent today and this month.

**Why this priority**: This is how the user sees "what is collected, what waits and what it costs"
(intent G-4, PRD US-6, US-8, FR-72). The data exists in the database already.

**Independent Test**: Fill a test database with sources, sync runs, segments in all statuses and
LLM calls. Call `/sources`, `/queue` and `/costs` and compare the numbers with the test data.

**Acceptance Scenarios**:

1. **Given** two sources, **When** a client calls `/sources`, **Then** the answer lists each
   source with its kind, its enabled flag, its last sync time and result, its counters and its
   active warnings.
2. **Given** segments in the statuses pending, processing, done, failed and skipped, **When** a
   client calls `/queue`, **Then** the answer gives the count for each status and the most recent
   failed segments with their error text.
3. **Given** LLM calls on several days, **When** a client calls `/costs`, **Then** the answer gives
   the cost and the card count for today and for the current month, the daily limits, and the cost
   per day for the last 30 days.

---

### User Story 5 - A client controls the daemon (Priority: P3)

As the user, I press "sync now" in the tray, or I pause the daemon before a demo and resume it
later. In the panel I change the card model and the daily budget without a daemon restart.

**Why this priority**: The tray menu and the panel settings page need it (PRD FR-71, FR-73, FR-06),
but the user can still use the CLI and the configuration file without it.

**Independent Test**: In a test daemon, call `/sync` to start a sync of all sources and of one
source, to pause and to resume. Change a setting with `/settings` and check that the next use of
the setting sees the new value.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** a client asks `/sync` to sync all sources, **Then** the
   daemon starts a sync of each enabled source and answers at once, before the sync ends.
2. **Given** a source that syncs now, **When** a client asks `/sync` for that source, **Then** the
   daemon does not start a second sync of it and the answer says that the source is busy.
3. **Given** a running daemon, **When** a client turns on the user pause, **Then** the daemon
   starts no new syncs and no new card batches, work in progress ends normally, `/status` shows the
   pause, and MCP search still works.
4. **Given** a paused daemon, **When** the daemon restarts, **Then** the pause stays on until a
   client turns it off.
5. **Given** a paused daemon, **When** a client turns off the pause, **Then** scheduled syncs and
   card generation continue.
6. **Given** a running daemon, **When** a client calls `/settings`, **Then** the answer lists each
   setting that the user can change, with its value, its default and its allowed range or values.
7. **Given** a running daemon, **When** a client changes the daily cost limit to a valid value,
   **Then** the daemon stores it and the next budget check uses it, without a restart.
8. **Given** a running daemon, **When** a client sends an unknown setting or a value out of range,
   **Then** the daemon changes nothing and the answer names the wrong field.

---

### Edge Cases

- The API port is in use by another program: the daemon keeps collecting and generating cards,
  logs one error and shows "API unavailable" in the `status` command.
- The token file is missing, empty or unreadable at start: the daemon creates a new token if the
  file is missing or empty; if it cannot read or write the file, it does not open the local API and
  reports the reason in the log and in `status`.
- The user deletes the token file to rotate the token: the next daemon start creates a new token;
  old clients get "unauthorized" until they read the new file.
- The daemon stops while clients are connected to `/events`: each stream ends cleanly, and the
  daemon does not wait for clients longer than its shutdown timeout.
- A client sends a very large request body or a very long query: the daemon refuses it with a
  "too large" error and does not read the full body.
- Many clients connect to `/events` at the same time: the daemon accepts up to a fixed number of
  streams and refuses more with a clear error.
- A request asks for a page size above the maximum: the daemon uses the maximum.
- The database is busy because the daemon writes: read endpoints still answer (readers run in
  parallel with the writer).
- A client calls `/sync` many times per second: the daemon starts at most one sync per source at a
  time; extra requests do not queue up.
- An event field holds collected text, for example a card title: the text comes from the database,
  where it is masked already; the log of the local API never contains query text or tokens.

## Requirements *(mandatory)*

### Functional Requirements

#### Access and safety (PRD FR-62)

- **FR-001**: The daemon MUST open the local API when it starts in `run` mode, and MUST listen only
  on the loopback address `127.0.0.1`.
- **FR-002**: The API port MUST have a fixed default and MUST be configurable in the daemon
  configuration. The daemon MUST write the actual address to a place in the configuration or data
  folder where clients can read it.
- **FR-003**: The daemon MUST keep the API token in a token file in the configuration folder. If
  the file is missing or empty, the daemon MUST create it with a new random token of at least 256
  bits, readable only by the current user.
- **FR-004**: Every request to every endpoint, the event stream included, MUST carry the API token.
  A request without the correct token MUST get an "unauthorized" error and no data. The token
  comparison MUST take the same time for any wrong token.
- **FR-005**: The local API MUST NOT send any header that allows cross-origin access. It MUST refuse
  requests that carry an `Origin` header and requests with a `Host` header other than the loopback
  address and the API port.
- **FR-006**: The daemon MUST NOT write the token, request bodies or query text to the log. Request
  log lines contain only the endpoint, the result code and the duration.
- **FR-007**: The local API MUST limit the size of request bodies and the length of query text, and
  MUST refuse larger requests with a "too large" error.
- **FR-008**: If the local API cannot start (port in use, token file error), the daemon MUST keep
  its other work, MUST log the reason once and MUST show the API state in the `status` command and
  in its status report.

#### Read endpoints (PRD FR-60)

- **FR-010**: `/status` MUST return the daemon state, the version, the start time, the card count,
  the queue counts, the carder state with its resume time, the user pause flag, the API address and
  the active source warnings. It MUST use the same data as the `status` command.
- **FR-011**: `/search` MUST accept a query text and optional filters: project, card type, period
  (from, to) and a result limit. It MUST use the search of feature 001 and return short cards, best
  first, each with its score. The default limit MUST be 8 and the maximum MUST be 50.
- **FR-012**: `/search` MUST NOT fail on any query text; a query without searchable words MUST
  return an empty list.
- **FR-013**: `/cards` MUST return short cards, newest first, with optional filters for project,
  card type and period, and with cursor-based pages. The default page size MUST be 20 and the
  maximum MUST be 100.
- **FR-014**: `/cards/{id}` MUST return the full card with the same fields as the `get_card` tool of
  feature 006. An unknown id MUST return a "not found" error.
- **FR-015**: `/graph` MUST return, for one card, a node list (the card, its entities, its linked
  cards) and an edge list (card–entity and card–card links with their kind). Graphs of a whole
  project or of the whole database are not part of this feature.
- **FR-016**: `/sources` MUST return each source with its name, kind, enabled flag, sync interval,
  last sync time, last sync result and counters, and its active warnings.
- **FR-017**: `/queue` MUST return the segment count for each status and the 20 most recent failed
  segments with their source, attempt count and error text.
- **FR-018**: `/costs` MUST return the cost and the card count for today and for the current month,
  the daily limits for cost and cards, and the cost and card count per day for the last 30 days.
  Days follow the same day boundary as the daily budget of feature 005.
- **FR-019**: All read endpoints MUST only read the database and MUST work while the daemon
  writes.

#### Control endpoints (PRD FR-60, FR-06)

- **FR-020**: `/sync` MUST start a sync of all enabled sources or of one named source, and MUST
  answer before the sync ends. The answer MUST list which sources started and which were busy.
- **FR-021**: `/sync` MUST let a client turn the user pause on and off. In the pause, the daemon
  MUST NOT start new scheduled or manual syncs and MUST NOT start new card batches; work in progress
  MUST end normally. The pause MUST stay on after a daemon restart until a client turns it off.
- **FR-022**: `/settings` MUST return each user setting with its key, current value, default value
  and allowed range or values. The user settings are the card provider and model, the daily cost and
  card limits, the search half-life and the card thresholds that feature 001 and 005 store.
- **FR-023**: `/settings` MUST let a client change one or more user settings in one request. The
  daemon MUST check all values first; if any value is wrong, it MUST change nothing and name each
  wrong field. Accepted values MUST take effect without a daemon restart.
- **FR-024**: Each endpoint MUST accept only the request methods that its contract defines. A read
  MUST never change state. Any other request method MUST get a "method not allowed" error.

#### Event stream (PRD FR-61)

- **FR-030**: `/events` MUST send the events `sync.started`, `sync.finished`, `segment.queued`,
  `card.created`, `budget.exhausted`, `format.warning` and `retention.warning` when they happen in
  the daemon.
- **FR-031**: Each event MUST have its name, the time and a small set of fields: the source name for
  sync, queue and warning events; the counters for `sync.finished`; the card id, title and project
  for `card.created`; the limit kind and resume time for `budget.exhausted`; the warning text for
  warning events.
- **FR-032**: The daemon MUST send a keep-alive message on each open stream at least every 30
  seconds.
- **FR-033**: A slow client MUST NOT slow down the daemon or other clients. When the buffer of one
  client is full, the daemon MUST drop events for that client and MUST send a "dropped" marker
  with the drop count when the client reads again.
- **FR-034**: The daemon MUST accept at least 8 open streams at the same time and MUST refuse more
  with a clear error.
- **FR-035**: The event stream MUST NOT replay old events. A client that reconnects reads `/status`
  to get the current state.

#### Answers and errors

- **FR-040**: All answers except the event stream MUST be JSON in UTF-8. Errors MUST use one shape:
  an error code, a short message and, for validation errors, the wrong fields.
- **FR-041**: Times in answers and events MUST be in RFC 3339 format with the time zone.
- **FR-042**: The local API MUST describe each endpoint, its inputs and its answer in a contract
  document, so that the clients of features 008, 009 and 014 can rely on it.
- **FR-043**: The feature MUST include a client library for the local API that reads the address
  and the token, calls every endpoint and reads the event stream, so that all three clients share
  one tested client.
- **FR-044**: On shutdown the daemon MUST stop accepting requests, MUST end all open streams and
  MUST finish within its existing shutdown timeout.

### Key Entities

- **API token**: a random secret in a file in the configuration folder. The daemon creates it once;
  clients read it. Deleting the file makes a new token at the next daemon start.
- **API address**: the loopback address and the port of the local API, readable by clients.
- **Status report**: daemon state, version, start time, counts, carder state, user pause flag, API
  state and warnings.
- **Search hit**: a short card with its score.
- **Card page**: a list of short cards and a cursor for the next page.
- **Card graph**: nodes (card, entity) and edges (card–entity, card–card with a kind).
- **Source summary**: source name, kind, enabled flag, interval, last sync, counters, warnings.
- **Queue summary**: counts by segment status and recent failed segments.
- **Cost summary**: today, this month, daily limits and a 30-day series.
- **User setting**: key, value, default, allowed range or values.
- **User pause**: an on/off state of the daemon that survives a restart.
- **Event**: name, time and fields; sent once to each open stream.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With 10,000 cards in the database, a `/search` call returns its answer to a local
  client in 150 ms or less in 95% of calls, without any network or LLM call.
- **SC-002**: An event reaches every connected client in 1 second or less after it happens in the
  daemon, in 95% of events.
- **SC-003**: In a security test, 100% of requests without the correct token, with an `Origin`
  header or with a foreign `Host` header get no data, and the local API is not reachable from any
  address other than the loopback address.
- **SC-004**: With the local API open, 3 connected clients and no requests, the daemon stays within
  100 MB of memory and below 1% CPU on average over 10 minutes.
- **SC-005**: A client sees the effect of "sync now", "pause", "resume" and a settings change in
  `/status` or `/settings` within 2 seconds.
- **SC-006**: In a test where the daemon writes 1,000 cards while clients make 1,000 API calls,
  0 calls and 0 daemon writes fail because of the other side.
- **SC-007**: On the secret test set, 0 secrets and 0 API tokens appear in the daemon log or in any
  API answer.

## Assumptions

- The local API runs inside the daemon process (`memortex run`), because only the daemon writes
  to the database (constitution IV). It is not a separate command.
- The API token lives in its own file in the configuration folder next to `config.toml`. This is how
  this spec reads PRD FR-62 "token from the local configuration file": the daemon does not rewrite
  the user's `config.toml`.
- The client library (FR-043) is part of this feature, because `docs/design/panel-decision.md` and
  `docs/design/tui-decision.md` require one shared client for the TUI, the tray and the panel.
- The tray "pause" menu item (PRD FR-71) is the user pause of FR-021. Restart of the daemon and
  opening logs are tray features (feature 008), not API endpoints.
- `/graph` covers one card and its direct neighbors, for the card view. The full graph view (PRD
  FR-74) is deferred after M2.
- Text in answers and events comes from the database, where `internal/redact` masked it already
  (features 003–005). The API does not mask it again; it only keeps secrets out of its own log.
- Only the `personal` namespace exists now (intent OOS-3), so endpoints have no namespace filter.
- Daemon events already exist for the carder (feature 005) and for warnings (feature 004); this
  feature routes them and the scheduler and collector events to the event stream.
- Remote access is out of scope: the API never listens outside the loopback address (intent OOS-1).

## Traceability *(shod-speckit)*

- **Intent**: G-3, G-4, G-5; SC-1, SC-5, SC-7; OOS-1, OOS-3
- **PRD**: US-6, US-7, US-8; FR-60, FR-61, FR-62; FR-06, FR-14, FR-15, FR-43, FR-76;
  NFR-03, NFR-05
- **Deferred**: FR-70, FR-71 (tray) → feature 008; FR-72, FR-73 (panel) → feature 009; FR-75
  (TUI) → feature 014; FR-74 (full graph view) → after M2; FR-54 (remote MCP over HTTP) → feature
  013
