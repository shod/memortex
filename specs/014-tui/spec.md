# Feature Specification: Terminal Interface (memortex-tui)

**Feature Branch**: `014-tui`

**Created**: 2026-11-08

**Status**: Draft

**Input**: User description: "Terminal interface memortex-tui on Bubble Tea (Bubbles, Lip Gloss) as
a separate command cmd/memortex-tui. Screens: search with project and type filters and an input field, a list of
cards with a score, a card view with atoms and a link to the source, a recent feed by day, daemon
status. Data only through the local REST API on 127.0.0.1 with a token from the config file;
updates through SSE /events. No direct access to SQLite. If the daemon is unavailable, the TUI shows
a clear error and retries the connection. Build with CGO_ENABLED=0 on Windows and Linux. The Update logic
is covered by tests without a terminal. Covers FR-75, FR-76, NFR-04, NFR-05."

## Clarifications

### Session 2026-11-08

- Q: Must memortex-tui pass all shown card text through `internal/redact` again before it shows it?
  → A: No. The text from the local API is already masked in the database (feature 007); the TUI
  shows it as is and depends only on the shared API client.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). Features 001–006 collect Claude
Code sessions, turn them into cards and give the cards to AI agents over MCP. Feature 007 opened a
local API in the running daemon and a shared client library for it. Now the user wants to look at
the cards and the daemon state without an AI agent and without a browser: in a terminal window.
This feature adds `memortex-tui`, a separate terminal program. It is the first of three local clients;
the tray app (feature 008) opens it when the panel (feature 009) is not installed.

Terms used in this spec:

- **TUI**: the `memortex-tui` program. It runs in a terminal window and draws text screens.
- **Daemon**, **local API**, **event stream**, **event**, **API token**: the same terms as in
  feature 007.
- **Card**, **short card**, **full card**, **atom**, **source reference**, **score**: the same terms
  as in features 006 and 007.
- **Screen**: one view of the TUI: search, card view, recent feed or status.
- **Connection state**: what the TUI knows about the daemon: connected, connecting, daemon not
  running, or access refused.
- **Recent feed**: a list of the newest cards, grouped by day.

### User Story 1 - Search cards and read one card (Priority: P1)

As the user, I start `memortex-tui` in a terminal. I type a query, optionally choose a project and a
card type, and press Enter. I see the best cards with their scores. I select one card and see all
its details: summary, atoms, keywords, entities, related cards and where it came from. I go back to
the result list and open another card.

**Why this priority**: Search and reading of cards is the main reason for the TUI (PRD FR-75,
US-7). It gives value alone, without the other screens.

**Independent Test**: Start a test daemon with known cards. Start the TUI against it. Type a query,
set filters, open a card and go back. Check the list, the order, the scores and the card fields.
The same flow also runs as an automated test without a real terminal.

**Acceptance Scenarios**:

1. **Given** a running daemon with cards about SQLite and Postgres, **When** the user types
   "why SQLite" and presses Enter, **Then** the TUI shows at most 8 short cards, best first,
   each with its title, project, type, date and score, and the SQLite decision card is in the list.
2. **Given** a result list, **When** the user sets the project filter and the type filter and
   searches again, **Then** the list shows only cards of that project and type.
3. **Given** a result list, **When** the user selects a card and opens it, **Then** the TUI shows
   the full card: title, summary, atoms, keywords, importance, pinned flag, entities, related cards
   and the source reference.
4. **Given** an open card that is longer than the window, **When** the user scrolls, **Then** the
   TUI shows the rest of the card and the scroll position.
5. **Given** an open card, **When** the user selects a related card, **Then** the TUI opens that
   card; **When** the user goes back, **Then** the TUI shows the previous card or the result list
   with the same selection.
6. **Given** a query without searchable words (for example only special characters), **When** the
   user searches, **Then** the TUI shows "no cards found", not an error.
7. **Given** a query with no matching cards, **When** the user searches, **Then** the TUI shows
   "no cards found" and keeps the query text for editing.

---

### User Story 2 - Clear state when the daemon is not available (Priority: P1)

As the user, I start the TUI when the daemon is not running, or the daemon stops while the TUI is
open. The TUI tells me in plain words what is wrong and what to do. It tries again by itself. When
the daemon comes back, the TUI continues without a restart.

**Why this priority**: The TUI is useless if it hangs or crashes on a missing daemon. The tray
opens the TUI exactly when the user wants to check the daemon (PRD FR-71), so this case is common.

**Independent Test**: Start the TUI without a daemon, then start the daemon. Stop the daemon while
the TUI is open, then start it again. Delete the token file and restart the daemon. Check the
messages and the recovery in each case.

**Acceptance Scenarios**:

1. **Given** no running daemon, **When** the user starts the TUI, **Then** the TUI starts, shows
   "daemon is not running", the command to start it, and the time of the next retry.
2. **Given** the TUI shows "daemon is not running", **When** the daemon starts, **Then** the TUI
   connects within the retry interval and shows the normal screens without any user action.
3. **Given** a connected TUI, **When** the daemon stops, **Then** the TUI shows a "connection lost,
   reconnecting" line, keeps the data that is already on the screen, and retries.
4. **Given** a connected TUI, **When** the daemon restarts with a new API token, **Then** the TUI
   reads the new token and address, and connects again without a restart.
5. **Given** a token that the daemon refuses, **When** a new read of the token file does not help,
   **Then** the TUI shows "access refused" with the path of the token file and keeps retrying.
6. **Given** any connection error, **When** the TUI shows it, **Then** the message does not contain
   the API token.

---

### User Story 3 - See what is new: the recent feed (Priority: P2)

As the user, I open the recent feed and see the newest cards grouped by day, newest day first. I
can limit it to one project. When the daemon creates a new card, it appears in the feed at once.

**Why this priority**: "What did I work on last days" is the second common question (PRD FR-75,
US-7). Search covers part of it, so this story is second.

**Independent Test**: Start a test daemon with cards on several days and projects. Open the feed,
set a project filter, scroll to older days. Add a card in the daemon and check that it appears.

**Acceptance Scenarios**:

1. **Given** cards on several days, **When** the user opens the recent feed, **Then** the TUI shows
   short cards grouped under day headings, newest day first, newest card first in each day.
2. **Given** the recent feed, **When** the user sets a project filter, **Then** the feed shows only
   cards of that project.
3. **Given** the recent feed at its last loaded card, **When** the user scrolls down, **Then** the
   TUI loads the next page of older cards.
4. **Given** the recent feed is open, **When** the daemon creates a new card that matches the
   filter, **Then** the card appears at the top of the feed within 2 seconds, without a manual
   refresh.
5. **Given** a card in the feed, **When** the user opens it, **Then** the TUI shows the full card
   as in User Story 1.

---

### User Story 4 - Check the daemon status (Priority: P2)

As the user, I open the status screen and see whether the daemon is working: its state, version,
start time, card count, queue counts, carder state, the pause flag and active warnings. The screen
changes by itself when a sync starts or ends, a card appears, or the budget runs out.

**Why this priority**: The status answers "is it working and is something wrong" (intent G-4, PRD
FR-75). The tray shows a short form of it, so the TUI view is a detail view.

**Independent Test**: Start a test daemon. Open the status screen. Trigger a sync, add a card, run
out the budget and raise a format warning in the daemon. Check that the screen shows each change.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** the user opens the status screen, **Then** the TUI shows
   the daemon state, the version, the start time, the card count, the queue counts by status, the
   carder state with its resume time, the user pause flag and the active warnings.
2. **Given** the status screen is open, **When** a sync starts and ends in the daemon, **Then** the
   screen shows the running sync and then the new counts within 2 seconds.
3. **Given** the status screen is open, **When** the daily budget runs out, **Then** the screen
   shows the paused carder and its resume time within 2 seconds.
4. **Given** the status screen is open, **When** a source raises a format or retention warning,
   **Then** the screen shows the warning with its source.
5. **Given** the event stream is lost but the daemon still answers, **When** the TUI notices it,
   **Then** the TUI reads the status again and opens a new event stream.

---

### Edge Cases

- The terminal window is smaller than the minimum size: the TUI shows "window too small" with the
  minimum size and draws the screens again when the window grows.
- The user resizes the window: the current screen is drawn again for the new size and keeps the
  selection and the scroll position.
- Card text has Cyrillic letters, emoji, very long words or very long lines: the TUI wraps the text
  to the window width and does not break the layout.
- A card text field contains terminal control characters: the TUI shows them as plain text and does
  not let them change the terminal.
- The user types very fast: the TUI does not send a search request for each key; it searches on
  Enter, and an older answer that arrives late never replaces a newer one.
- A search takes longer than usual: the TUI shows a "searching" mark and stays responsive; the user
  can edit the query or quit.
- The card that the user wants to open was deleted: the TUI shows "card not found" and stays on the
  list.
- The event stream sends a "dropped" marker: the TUI reads the status and the open feed again.
- The event stream sends an unknown event name or unknown fields: the TUI ignores them.
- The daemon is paused by the user: the status screen shows the pause; search and reading still
  work.
- The user quits with the quit key or Ctrl+C at any moment, also during a request: the TUI ends at
  once and the terminal is back to its normal state.
- Two TUI windows run at the same time: both work; each one has its own event stream.
- The configuration folder or the token file is missing: the TUI shows "daemon is not running or
  not set up" with the expected path, and retries.

## Requirements *(mandatory)*

### Functional Requirements

#### Program and connection (PRD FR-75, FR-76)

- **FR-001**: The feature MUST provide `memortex-tui` as a separate command from `memortex`. It
  MUST run in a normal terminal window on Windows (Windows Terminal, PowerShell, cmd) and on Linux.
- **FR-002**: The TUI MUST get all data only through the local API of feature 007 and its shared
  client library. It MUST NOT open the database or any other daemon data file, except the API
  address and token that the client library reads.
- **FR-003**: The TUI MUST find the API address and the token in the same way as the daemon finds
  its paths: command-line flags first, then environment variables, then the default configuration
  folder.
- **FR-004**: The TUI MUST start and stay usable when the daemon is not running. It MUST show the
  connection state on every screen.
- **FR-005**: When the daemon is not available, the TUI MUST retry the connection by itself with a
  growing interval from 1 second up to at most 15 seconds, and MUST show the time of the next
  retry. A user key MUST start a retry at once.
- **FR-006**: After an "unauthorized" answer, the TUI MUST read the address and the token again
  before the next retry, so that a daemon restart with a new token needs no TUI restart.
- **FR-007**: Error messages MUST say in plain words what happened and what the user can do (for
  example the command that starts the daemon, or the path of the token file). They MUST NOT contain
  the API token.
- **FR-008**: The TUI MUST show data that it already loaded while it reconnects, and MUST mark it
  as possibly old.

#### Search and card view (PRD FR-75)

- **FR-010**: The search screen MUST have a query field, a project filter and a card type filter.
  The project filter MUST offer the projects known to the daemon and "all projects". The type
  filter MUST offer the card types and "all types".
- **FR-011**: The TUI MUST send a search when the user presses Enter, not on every key. It MUST
  show only the answer to the latest search.
- **FR-012**: The result list MUST show for each card its title, project, type, date and score,
  best first, with the default limit of the local API (8 cards). The user MUST be able to ask for
  more results up to the maximum of the local API.
- **FR-013**: A search without results MUST show "no cards found" and keep the query and filters.
- **FR-014**: The card view MUST show the full card: title, summary, atoms, keywords, type, project,
  date, importance, pinned flag, entities, related cards and the source reference (source, file
  path and position). Long cards MUST scroll.
- **FR-015**: From the card view, the user MUST be able to open a related card. The TUI MUST keep a
  back history, so that "back" returns to the previous card or list with the same selection.

#### Recent feed (PRD FR-75)

- **FR-020**: The recent feed MUST show short cards newest first, grouped under day headings. Days
  MUST use the local time zone of the user.
- **FR-021**: The recent feed MUST have a project filter and MUST load older cards page by page
  when the user scrolls to the end.
- **FR-022**: When a `card.created` event arrives and the card matches the feed filter, the card
  MUST appear at the top of the feed without a manual refresh.

#### Status (PRD FR-75)

- **FR-030**: The status screen MUST show the daemon state, version, start time, card count, queue
  counts by status, carder state with resume time, user pause flag, API state and active warnings.
- **FR-031**: The status screen MUST update after the events `sync.started`, `sync.finished`,
  `segment.queued`, `card.created`, `budget.exhausted`, `format.warning` and `retention.warning`
  without a manual refresh.
- **FR-032**: The status screen in this feature MUST be read-only. It MUST NOT start syncs, pause
  the daemon or change settings.

#### Live updates

- **FR-040**: While connected, the TUI MUST keep one open event stream. When the stream breaks or
  sends a "dropped" marker, the TUI MUST read the status again, refresh the open screen, and open a
  new stream.
- **FR-041**: The TUI MUST ignore unknown event names and unknown fields.

#### Navigation and display

- **FR-050**: The user MUST be able to switch between the search, recent feed and status screens
  with one key each, and MUST be able to see the keys of the current screen on the screen.
- **FR-051**: All actions MUST work with the keyboard only. Mouse support is optional.
- **FR-052**: The quit key and Ctrl+C MUST end the TUI at once on any screen, also during a request,
  and MUST return the terminal to its normal state.
- **FR-053**: The TUI MUST work in a window of 80 columns and 24 rows or larger. In a smaller window
  it MUST show "window too small" and the minimum size.
- **FR-054**: The TUI MUST wrap long text to the window width, MUST show Cyrillic text correctly,
  and MUST remove terminal control characters from card text before it shows it.
- **FR-055**: Text that the TUI shows MUST come from the local API, where `internal/redact` masked
  it already. The TUI MUST NOT mask the text a second time and MUST NOT depend on
  `internal/redact`; it depends only on the shared API client.
- **FR-056**: The TUI MUST NOT write card text, query text or the API token to any log or file.

#### Build and quality (PRD NFR-04)

- **FR-060**: `memortex-tui` MUST build as one executable for Windows and Linux without native C
  dependencies, with the same build command as the daemon.
- **FR-061**: The behavior of every screen (key handling, state changes, answers and events) MUST be
  testable without a real terminal and without a running daemon.
- **FR-062**: `memortex-tui --version` MUST print the program version and exit.

### Key Entities

- **Connection state**: connected, connecting (with next retry time), daemon not running, access
  refused; plus the last error text without secrets.
- **Search form**: query text, project filter, type filter, result limit.
- **Result list**: short cards with scores, the selected card, the query that produced them.
- **Card view**: one full card, its scroll position, the back history.
- **Recent feed**: short cards grouped by local day, the project filter, the cursor of the next
  page.
- **Status view**: the last status report of the daemon and the time it was read.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With 10,000 cards in the database, the result list appears on the screen in 500 ms or
  less after the user presses Enter, in 95% of searches.
- **SC-002**: A new card or a status change in the daemon appears on the open TUI screen in 2
  seconds or less, in 95% of cases.
- **SC-003**: After the daemon starts or restarts, an open TUI shows data again in 20 seconds or
  less, in 100% of test runs, without a user action.
- **SC-004**: The user finds a known card (search, open, read the source reference) in 30 seconds
  or less, with the keyboard only, in the acceptance test.
- **SC-005**: In tests, 0 TUI screens, messages or files contain the API token, and the TUI opens 0
  database files.
- **SC-006**: The TUI builds for Windows and Linux in CI; its tests pass in CI (Linux) and in
  `mise run check` on Windows; and 100% of the acceptance scenarios of User Stories 1–4 run as
  automated tests without a real terminal.
- **SC-007**: In a 10-minute idle test with the TUI open, the TUI uses at most 50 MB of memory and
  below 1% CPU on average.

## Assumptions

- The local API and its shared client library (feature 007, `specs/007-local-api/contracts/`) are
  complete and are the only data source. The TUI adds no new API endpoints. If a screen needs data
  that the API does not give, the plan changes the API in a separate step.
- The list of projects for the project filter comes from the local API data that exists now (for
  example the projects of sources and cards). If no endpoint lists projects, the plan decides how
  to build the list from existing answers.
- Card types are the fixed card types of feature 005.
- The status screen is read-only. Control actions (sync now, pause, resume, settings) belong to the
  tray (feature 008) and the panel (feature 009).
- The card graph view (PRD FR-74) is deferred after M2. The TUI shows related cards as a list only.
- The TUI does not open the source file of a card in an editor; it shows the source reference.
- Only the `personal` namespace exists now (intent OOS-3), so the TUI has no namespace filter.
- The terminal library choice (Bubble Tea, Bubbles, Lip Gloss) comes from
  `docs/design/tui-decision.md`; the plan justifies the new modules (constitution VIII).
- The tray (feature 008) starts `memortex-tui` in a new terminal window. That start is part of feature
  008, not of this feature.
- macOS is not a target platform (intent OOS-6).

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-4, G-5; SC-1, SC-5; OOS-1, OOS-3, OOS-6
- **PRD**: US-7; FR-75, FR-76; FR-60, FR-61, FR-62 (consumed); NFR-04, NFR-05; §3.8; §5 row 014
- **Deferred**: FR-70, FR-71 (tray, starts the TUI) → feature 008; FR-72, FR-73 (panel) → feature
  009; FR-74 (graph view) → after M2; control actions in a terminal client → not planned
