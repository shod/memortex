# Feature Specification: Panel (memortex-panel)

**Feature Branch**: `009-panel`

**Created**: 2026-11-08

**Status**: Draft

**Input**: User description: "Panel memortex-panel as a local web interface per
docs/design/panel-decision.md: a separate command cmd/memortex-panel on 127.0.0.1, pages on Go
html/template and htmx, files embedded with embed, no node and no CDN. Pages: summary, search with
filters and ratings, card, feed by day and project, sources, queue and cost, settings.
The tray opens the panel with a one-time token link, the panel swaps it for a cookie. Data only
through the local API with the same client as memortex-tui; daemon events from SSE /events are passed to
the browser. All shown text goes through internal/redact. Graph is out of scope. Build with
CGO_ENABLED=0 on Windows and Linux. Covers FR-72, FR-73, FR-76, NFR-04."

## Clarifications

### Session 2026-11-08

- Q: Must memortex-panel pass all shown card text through `internal/redact` again before it shows it?
  → A: No. The text from the local API is already masked in the database (feature 007); the panel
  shows it as is and depends only on the shared API client, same as the TUI (feature 014).

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). The daemon (features 001–007)
collects sessions and makes cards. The TUI (feature 014) shows them in a terminal. The tray
(feature 008) shows the daemon state and has an "Open interface" item. Now the user wants a richer
view in the web browser: a summary page, search, the card, the feed, sources, queue and cost, and
settings. This feature adds `memortex-panel`, a small local web server that shows these pages on the
user's own machine. It is the last of the three local clients.

Terms used in this spec:

- **Panel**: the `memortex-panel` program. It is a small web server on the loopback address
  (`127.0.0.1`) that the user opens in the browser.
- **Page**: one screen of the panel in the browser: summary, search, card, feed, sources, queue and
  cost, or settings.
- **Login link**: a link with a **one-time login code** that the tray (or the `open` command) opens
  in the browser. The panel accepts each code once and for a short time.
- **Panel session**: the browser's right to use the panel after a login link. The browser keeps it
  in a cookie (a small value that the browser sends back to the panel with each request).
- **Daemon**, **local API**, **event stream**, **event**, **API token**, **status report**,
  **user pause**, **setting**: the same terms as in feature 007.
- **Card**, **short card**, **full card**, **atom**, **source reference**, **score**: the same terms
  as in features 006, 007 and 014.
- **Live update**: a change on an open page that comes from a daemon event, without a page reload.

### User Story 1 - Open the panel and see the summary (Priority: P1)

As the user, I choose "Open interface" in the tray. My browser opens the panel without a password
prompt. I see the summary page: the progress of each source, the newest cards, a quick search field,
and the spend today and this month. The page changes by itself when the daemon makes a card or
finishes a sync.

**Why this priority**: This is the entry point of the panel (PRD FR-72) and the safe way in (the
login link). Without it no other page is reachable.

**Independent Test**: Start a test daemon with known data. Run `memortex-panel open`. Check that the
browser gets a working login link, the summary shows the right numbers, and a new card appears on
the summary without a reload. Try the same login link a second time and check that it fails.

**Acceptance Scenarios**:

1. **Given** a running daemon and no panel server, **When** the user runs `memortex-panel open` (or
   chooses "Open interface" in the tray), **Then** the panel server starts in the background, the
   default browser opens a login link, and the summary page shows without a password prompt.
2. **Given** a panel server that already runs, **When** the user runs `memortex-panel open` again,
   **Then** no second server starts and a new browser tab opens the summary page.
3. **Given** a login link that was used once, **When** anyone opens it again, **Then** the panel
   refuses it and shows "This link is no longer valid. Open the panel from the tray again."
4. **Given** the summary page, **When** the user looks at it, **Then** it shows for each source its
   name, last sync time and result, and new items; the 10 newest cards; a search field; the spend
   and card count today and this month against the daily budget.
5. **Given** the summary page is open, **When** the daemon creates a card or a sync ends, **Then**
   the summary shows the change within 2 seconds, without a reload.
6. **Given** the quick search field on the summary, **When** the user types a query and presses
   Enter, **Then** the search page opens with the results of that query.
7. **Given** a browser without a panel session, **When** it opens any panel page directly,
   **Then** the panel shows "Open the panel from the tray or run `memortex-panel open`" and no data.

---

### User Story 2 - Search and read cards (Priority: P1)

As the user, I search the cards with filters for project, card type and period. I see the best
cards with their scores. I open one card and read all of it: summary, atoms, keywords, entities,
related cards and where it came from.

**Why this priority**: Search and reading are the main reason to look at the cards (PRD FR-73,
US-7). This story gives value alone, also without the other pages.

**Independent Test**: With a test daemon with known cards: search with and without filters, open a
card, open a related card, use the browser Back button. Check order, scores and card fields.

**Acceptance Scenarios**:

1. **Given** cards about SQLite and Postgres, **When** the user searches "why SQLite", **Then**
   the page shows at most 8 short cards, best first, each with title, project, type, date and
   score, and the SQLite decision card is in the list.
2. **Given** a result list, **When** the user sets the project, type and period filters and
   searches again, **Then** the list shows only matching cards, and the address in the browser
   keeps the query and filters (the user can bookmark or reload it).
3. **Given** a result list, **When** the user asks for more results, **Then** the list grows up to
   the maximum of the local API.
4. **Given** a result, **When** the user opens it, **Then** the card page shows title, summary,
   atoms, keywords, type, project, date, importance, pinned flag, entities, related cards (as links)
   and the source reference.
5. **Given** a card page, **When** the user opens a related card and then presses the browser Back
   button, **Then** the previous card shows again.
6. **Given** a query with no matching cards or with only special characters, **When** the user
   searches, **Then** the page shows "No cards found" and keeps the query and filters.
7. **Given** a card id that does not exist, **When** the user opens its card page, **Then** the page
   shows "Card not found" with a link to search.

---

### User Story 3 - Browse the feed by day and project (Priority: P2)

As the user, I open the feed and see the newest cards grouped by day, newest day first. I can limit
it to one project and load older days. New cards appear at the top by themselves.

**Why this priority**: "What did I do last days" is the second common question (PRD FR-73). Search
covers part of it.

**Independent Test**: With cards on several days and projects: open the feed, set a project,
load older cards, add a card in the daemon and check that it appears.

**Acceptance Scenarios**:

1. **Given** cards on several days, **When** the user opens the feed, **Then** the page shows short
   cards under day headings, newest day first, newest card first in each day, in the user's local
   time zone.
2. **Given** the feed, **When** the user chooses a project, **Then** the feed shows only cards of that
   project.
3. **Given** the end of the loaded feed, **When** the user asks for older cards, **Then** the next
   page of older cards appears below without a reload.
4. **Given** the feed is open, **When** the daemon creates a card that matches the project filter,
   **Then** the card appears at the top within 2 seconds.

---

### User Story 4 - Check sources, queue and cost, and control syncs (Priority: P2)

As the user, I open the sources page and see each source with its state, last sync and warnings. I
start a sync of one source or of all sources, and I pause or resume the daemon. On the queue and
cost page I see the segment counts, the recent failed segments, and the spend per day for the last
30 days against my budget.

**Why this priority**: This answers "what is collected, what waits, what failed and what it costs"
(intent G-4, PRD FR-73, US-8).

**Independent Test**: With a test daemon: open both pages; start a sync of one source; pause and
resume; make a segment fail; check the numbers and the live updates.

**Acceptance Scenarios**:

1. **Given** the sources page, **When** the user looks at it, **Then** each source shows its name,
   kind, enabled flag, sync interval, last sync (time, result, new items, new cards, parse errors,
   error text) and its active warnings.
2. **Given** the sources page, **When** the user presses "Sync now" for one source or for all,
   **Then** the daemon starts the sync, and the page shows "syncing" and later the result without
   a reload.
3. **Given** a source that syncs now, **When** the user presses "Sync now" for it again, **Then** the
   page says that the sync already runs; it does not show an error.
4. **Given** a running daemon, **When** the user presses "Pause", **Then** the daemon pauses, the page
   shows "Paused" and a "Resume" button, and "Sync now" buttons are disabled.
5. **Given** the queue and cost page, **When** the user looks at it, **Then** it shows the segment
   count per status, the 20 newest failed segments with the error, the spend and card count today
   and this month, the daily limits, and the spend per day for 30 days.
6. **Given** the queue and cost page is open, **When** the daily budget runs out, **Then** the page
   shows that the carder is paused and when it resumes, within 2 seconds.

---

### User Story 5 - Change settings (Priority: P3)

As the user, I open the settings page and change the card model and the daily budget. The panel
checks my values and tells me which one is wrong. The daemon uses the new values without a restart.

**Why this priority**: Needed for US-8 (budget and model), but the defaults work, and a change is
rare.

**Independent Test**: With a test daemon: open settings, change two values, save; enter a value out
of range and save; check the messages and the stored values.

**Acceptance Scenarios**:

1. **Given** the settings page, **When** the user looks at it, **Then** each setting shows its label,
   current value, default value and the allowed range or values.
2. **Given** the settings page, **When** the user changes two values and saves, **Then** both values
   are stored, the page shows "Saved", and the next status read shows the effect.
3. **Given** a value out of range, **When** the user saves, **Then** nothing is stored and the page
   shows the message next to the wrong field; the other entered values stay in the form.
4. **Given** the user has not changed anything, **When** the user saves, **Then** the page shows
   "No changes" and sends nothing.
5. **Given** a setting, **When** the user chooses "Reset to default" for it and saves, **Then** the
   stored value is the default value.

---

### Edge Cases

- The daemon is not running when the panel starts or while a page is open: every page shows "The
  daemon is not running" with the command to start it, keeps the data it already shows (marked as
  possibly old), and recovers by itself when the daemon comes back.
- The daemon restarts with a new API token: the panel reads the token again and continues; the
  browser does not need a new login.
- The panel port is in use by another program: `memortex-panel open` shows a clear message with the
  port and how to change it, and exits with a non-zero code.
- A web page from another site tries to send a request to the panel: the panel refuses it (no
  session cookie for that site, wrong origin), and nothing changes.
- A request comes with a host name other than the loopback address and the panel port: the panel
  refuses it.
- Card text has HTML or script parts: the page shows them as plain text; they never run.
- Card text has Cyrillic letters, emoji, very long words or very long lines: the page wraps them and
  the layout does not break.
- The browser loses the live-update connection (sleep, network change): the page reconnects and
  reloads the changed parts.
- The event stream of the daemon sends a "dropped" marker: the panel tells open pages to reload
  their data.
- Many browser tabs are open: each tab gets live updates; the panel keeps at most one event stream
  to the daemon.
- The panel session is older than its lifetime: the next request shows the "open the panel from the
  tray" page.
- Two settings saves happen from two tabs: the last save wins; each tab shows the stored values
  after its own save.
- The daemon refuses a settings change (for example a value that became invalid): the page shows
  the daemon message next to the field.
- The browser has no JavaScript: pages still show data and forms still work with full page loads;
  only live updates and partial loads are missing.

## Requirements *(mandatory)*

### Functional Requirements

#### Program and access (PRD FR-73, FR-76)

- **FR-001**: The feature MUST provide `memortex-panel` as a separate command from `memortex`,
  `memortex-tui` and `memortex-tray`. The panel server MUST listen only on the loopback address
  `127.0.0.1`.
- **FR-002**: The panel MUST get all daemon data and send all daemon actions only through the local
  API of feature 007 and the same shared client library as `memortex-tui`. It MUST NOT open the
  database or any other daemon data file, except the API address and token that the client library
  reads.
- **FR-003**: The browser MUST NOT talk to the daemon directly. The API token MUST stay inside the
  panel server and MUST NOT appear in any page, address, cookie, script or panel log.
- **FR-004**: The panel port MUST have a fixed default that is different from the daemon API port,
  and MUST be configurable. The panel MUST find its configuration in the same way as the TUI and the
  tray: command-line flags first, then environment variables, then the default configuration
  folder.
- **FR-005**: `memortex-panel open` MUST implement the contract `specs/008-tray-app/contracts/panel-open.md`:
  start the panel server in the background without a console window when it does not run, make a
  one-time login code, open the login link in the default browser, and exit 0; exit 1 with one short
  line on stderr when it cannot start the server or the browser. The stderr line MUST NOT contain
  the login code.
- **FR-006**: Only one panel server MUST run per data folder. `memortex-panel open` MUST use the running
  server when there is one.
- **FR-007**: A one-time login code MUST be random, MUST be valid for at most 60 seconds, and MUST
  work only once. On success the panel MUST start a panel session in a cookie that scripts cannot
  read and that the browser sends only to the panel itself, and MUST redirect to an address without
  the code.
- **FR-008**: Every page and action except the login link MUST require a valid panel session. A
  request without one MUST show the "open the panel from the tray" page and no data.
- **FR-009**: Every request that changes something (sync, pause, resume, settings) MUST use a
  non-GET method and MUST be refused unless its origin is the panel itself.
- **FR-010**: The panel MUST refuse requests whose host is not `127.0.0.1:<panel port>` or
  `localhost:<panel port>`.
- **FR-011**: A panel session MUST end after 12 hours, and all sessions MUST end when the panel
  server stops.
- **FR-012**: The panel server MUST stop by itself after 60 minutes without any request and without
  any open live-update connection. `memortex-panel open` starts it again.

#### Summary page (PRD FR-72)

- **FR-020**: The summary page MUST show for each source its name, last sync time and result, and
  the items and cards of the last sync; the 10 newest short cards; a quick search field; and the
  spend and card count for today and for this month with the daily limits.
- **FR-021**: The summary page MUST update the source progress, the newest cards and the spend after
  the events `sync.started`, `sync.finished`, `card.created` and `budget.exhausted`, without a
  reload.

#### Search and card pages (PRD FR-73)

- **FR-030**: The search page MUST have a query field and filters for project (with "all
  projects"), card type (with "all types") and period (from and to dates). The query and filters
  MUST be part of the page address.
- **FR-031**: The result list MUST show for each card its title, project, type, date and score, best
  first, with the default limit of the local API, and MUST let the user ask for more results up to
  the API maximum.
- **FR-032**: A search without results MUST show "No cards found" and keep the query and filters.
- **FR-033**: The card page MUST show the full card: title, summary, atoms with their types,
  keywords, type, project, date, importance, pinned flag, entities, related cards as links and the
  source reference (source, file path and position). Each card MUST have its own page address.
- **FR-034**: A card that does not exist MUST show "Card not found" with a link to search.

#### Feed page (PRD FR-73)

- **FR-040**: The feed page MUST show short cards newest first, grouped under day headings in the
  user's local time zone, with a project filter that is part of the page address.
- **FR-041**: The feed page MUST load older cards page by page on user request, without a reload.
- **FR-042**: When a `card.created` event arrives and the card matches the feed filter, the card MUST
  appear at the top of an open feed page without a reload.

#### Sources, queue and cost pages (PRD FR-73)

- **FR-050**: The sources page MUST show each source with its name, kind, enabled flag, sync
  interval, last sync details and active warnings.
- **FR-051**: The sources page MUST let the user start a sync of one source or of all enabled
  sources, and MUST show "already running" for a source that syncs now.
- **FR-052**: The sources page MUST show the user pause state and MUST let the user pause and
  resume. While paused, the "Sync now" buttons MUST be disabled.
- **FR-053**: The queue and cost page MUST show the segment count per status, the 20 newest failed
  segments with their error, the spend and card count today and this month, the daily limits, and
  the spend per day for the last 30 days.
- **FR-054**: The sources, queue and cost views MUST update after the events `sync.started`,
  `sync.finished`, `segment.queued`, `budget.exhausted`, `format.warning` and `retention.warning`,
  without a reload.

#### Settings page (PRD FR-73, US-8)

- **FR-060**: The settings page MUST show each user setting of the local API with its label,
  current value, default value and allowed range or values, with an input that fits its type.
- **FR-061**: Saving MUST send only the changed values in one request. When the daemon refuses any
  value, nothing MUST change, and the page MUST show each daemon message next to its field and keep
  the entered values.
- **FR-062**: Each setting MUST have a "reset to default" choice.

#### Live updates

- **FR-070**: While at least one page is open, the panel MUST keep at most one event stream to the
  daemon and MUST pass the events that the open pages need to each browser tab.
- **FR-071**: When the daemon stream breaks or sends a "dropped" marker, the panel MUST open a new
  stream and MUST tell open pages to reload their data. Unknown event names and fields MUST be
  ignored.
- **FR-072**: When the daemon is not available, every page MUST show a clear "daemon is not running"
  state with the start command, MUST keep data it already shows marked as possibly old, and MUST
  recover by itself within 20 seconds after the daemon is back.

#### Display and safety

- **FR-080**: Every text from the API MUST be shown as plain text: HTML and script parts in card
  text MUST NOT run.
- **FR-081**: Text that the panel shows MUST come from the local API, where `internal/redact` masked
  it already. The panel MUST NOT mask the text a second time and MUST NOT depend on
  `internal/redact`; it depends only on the shared API client (same rule as the TUI, feature 014).
- **FR-082**: The panel MUST NOT write card text, query text, the API token, login codes or session
  values to any log or file.
- **FR-083**: Every page MUST work without JavaScript with full page loads; live updates and partial
  loads MAY need JavaScript.
- **FR-084**: All page files (templates, styles, scripts) MUST be part of the program. The panel
  MUST NOT load anything from the internet and MUST NOT need any other tool to build it.

#### Build and quality (PRD NFR-04)

- **FR-090**: `memortex-panel` MUST build as one executable for Windows and Linux without native C
  dependencies, with the same build command as the daemon.
- **FR-091**: Every page, action and live update MUST be testable without a real browser and without
  a running daemon.
- **FR-092**: `memortex-panel --version` MUST print the program version and exit.

### Key Entities

- **Login code**: a random one-time value with a creation time; valid at most 60 seconds; used at
  most once.
- **Panel session**: a random value in a cookie, its creation time and its end time (12 hours).
- **Page view**: the data one page shows, the time it was read, and an "possibly old" flag when the
  daemon is not available.
- **Live-update subscriber**: one open browser tab that receives page update notices.
- **Settings form**: the shown settings, the values the user entered, and the messages per field.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: From "Open interface" in the tray to a visible summary page takes 3 seconds or less on
  the user's machine, in 95% of tries.
- **SC-002**: With 10,000 cards, a search result page shows in 500 ms or less after the user submits
  the query, in 95% of searches.
- **SC-003**: A new card or a status change in the daemon shows on an open page in 2 seconds or less,
  in 95% of cases.
- **SC-004**: In tests, 0 pages, addresses, cookies, scripts or log lines contain the API token; a
  used or expired login code gives access in 0 cases; a cross-site request changes data in 0
  cases; card text with script parts runs in 0 cases.
- **SC-005**: The user finds a known card (search, open, read the source reference) in 30 seconds or
  less in the acceptance test.
- **SC-006**: The panel builds for Windows and Linux in CI; its tests pass in CI (Linux) and in
  `mise run check` on Windows; and the acceptance scenarios of all user stories run as automated
  tests without a real browser.
- **SC-007**: In a 10-minute idle test with one open summary page, the panel server uses at most 50
  MB of memory and below 1% CPU on average.

## Assumptions

- The local API and its shared client library (feature 007) give all data and actions that the
  pages need: `/status`, `/search`, `/cards`, `/cards/{id}`, `/sources`, `/queue`, `/costs`,
  `/settings`, `/sync` (with pause and resume) and `/events`. The panel adds no API endpoints. If a
  page needs data that the API does not give, the plan changes the API in a separate step.
- The list of projects for the filters comes from existing API answers, in the same way as in the
  TUI (feature 014).
- The tray (feature 008) starts `memortex-panel open`; the contract is
  `specs/008-tray-app/contracts/panel-open.md`. The panel is installed when the `memortex-panel`
  program is next to `memortex-tray` or on the system search path.
- The page technology (Go templates on the server and htmx for partial updates, files in the
  program) comes from `docs/design/panel-decision.md` and the constitution; the plan chooses the
  htmx version and justifies it (constitution VIII).
- The card graph view (PRD FR-74) is deferred after M2. The card page shows related cards as a list
  of links only.
- The panel does not open the source file of a card in an editor; it shows the source reference.
- Only the `personal` namespace exists now (intent OOS-3), so there is no namespace filter.
- The panel is for one user on one machine. There are no user accounts; the login link from the
  tray is the only way in (intent OOS-1).
- Page texts are in English, like the TUI and the tray.
- macOS is not a target platform (intent OOS-6). The browser is the user's default browser on
  Windows 11; current versions of Edge, Chrome and Firefox are the targets.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-4, G-5; SC-3, SC-5; OOS-1, OOS-3, OOS-6
- **PRD**: US-7, US-8; FR-72, FR-73, FR-76; FR-60, FR-61, FR-62 (consumed); FR-71 (tray "Open
  interface", consumed); NFR-04; §3.8; §5 row 009
- **Deferred**: FR-74 (graph view) → after M2; a separate panel window (`go-webview2` or Wails) →
  not planned in M2
