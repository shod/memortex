# Feature Specification: Tray App (memortex-tray)

**Feature Branch**: `008-tray-app`

**Created**: 2026-11-08

**Status**: Draft

**Input**: User description: "Tray app memortex-tray in pure Go without a webview, a separate command
cmd/memortex-tray: icon states and a tooltip with counters, menu (sync, pause, open
interface, logs, restart daemon, exit). Open interface opens the panel if installed, otherwise
memortex-tui in a terminal. Talks to the daemon only through the local API and SSE. Build with CGO_ENABLED=0 on
Windows and Linux. Covers FR-70, FR-71, FR-76, NFR-04. Depends on 007, 014. PRD §7 open question:
the tray library (for example fyne-io/systray) — check the build with CGO_ENABLED=0 on Windows and Linux
(NFR-04), decide before the plan."

## Clarifications

### Session 2026-11-08

- Q: How does the tray stop a running daemon cleanly for "Restart daemon"? → A: A new local API
  call asks the daemon to shut down cleanly; this feature adds it to the local API and the shared
  client.
- Q: Does the tray app get its own autostart at Windows login in this feature? → A: Yes:
  `memortex-tray install-autostart` and `uninstall-autostart`, per user, like the daemon; the tray
  app does not start the daemon by itself at its start.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). The daemon (features 001–007)
works in the background without a window. Feature 007 gave it a local API, an event stream and a
shared client library. Feature 014 gave a terminal interface, `memortex-tui`. Now the user wants to see
at a glance whether the daemon works, and to control it with two clicks, without a terminal. This
feature adds `memortex-tray`, a small separate program that shows an icon in the Windows notification
area (the "tray").

Terms used in this spec:

- **Tray app**: the `memortex-tray` program. It shows one icon in the notification area and a menu.
- **Icon state**: what the icon shows: idle, syncing, warning or daemon not available.
- **Tooltip**: the short text that appears when the mouse pointer stays on the icon.
- **Tray menu**: the list of actions that opens when the user clicks the icon.
- **Daemon**, **local API**, **event stream**, **event**, **API token**, **status report**,
  **user pause**: the same terms as in feature 007.
- **TUI**: the `memortex-tui` program of feature 014.
- **Panel**: the `memortex-panel` program of feature 009 (a local web interface in the browser).

### User Story 1 - See the daemon state at a glance (Priority: P1)

As the user, I look at the tray icon and know if the daemon is idle, syncing, has a problem or does
not run. When I hold the mouse pointer on the icon, I see short counts: cards, queue, today's spend
and the current state. The icon changes by itself when something happens in the daemon.

**Why this priority**: This is the main reason for the tray app (PRD FR-70, US-6, intent G-4). It
gives value alone, also without any menu action.

**Independent Test**: Start a test daemon. Start the tray app. Check the icon state and the tooltip.
Trigger a sync, add a card, raise a warning, run out the budget, stop the daemon. Check that the
icon and the tooltip follow each change. The state logic also runs as an automated test without a
real notification area.

**Acceptance Scenarios**:

1. **Given** a running daemon with no work, **When** the user starts the tray app, **Then** the icon
   shows "idle" and the tooltip shows the card count, the queue count, today's spend and "idle".
2. **Given** the tray app runs, **When** a sync starts in the daemon, **Then** the icon shows
   "syncing" within 2 seconds; **When** the sync ends, **Then** the icon goes back to "idle" and the
   tooltip shows the new counts within 2 seconds.
3. **Given** the tray app runs, **When** the daemon raises a format or retention warning, or the
   budget runs out, **Then** the icon shows "warning" and the tooltip names the cause.
4. **Given** the user pause is on, **When** the user looks at the tooltip, **Then** it shows
   "paused".
5. **Given** the tray app runs, **When** the daemon stops, **Then** the icon shows "daemon not
   available" within 5 seconds and the tooltip says that the daemon does not run.
6. **Given** the icon shows "daemon not available", **When** the daemon starts, **Then** the tray app
   connects by itself and shows the real state, without a user action.

---

### User Story 2 - Control the daemon from the tray menu (Priority: P1)

As the user, I click the tray icon and choose "Sync now" to collect new sessions at once. Before a
demo I choose "Pause", and later "Resume". When something looks wrong, I choose "Open logs" or
"Restart daemon".

**Why this priority**: The control actions are the second half of PRD FR-71. Without them the user
needs a terminal for the most common actions.

**Independent Test**: Start a test daemon and the tray app. Use each menu item. Check the effect in
the daemon (sync started, pause flag, process restarted) and the change of the icon.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** the user chooses "Sync now", **Then** the daemon starts a
   sync of all enabled sources and the icon shows "syncing".
2. **Given** a running daemon without the user pause, **When** the user opens the menu, **Then** the
   menu shows "Pause"; **When** the user chooses it, **Then** the daemon turns on the user pause and
   the menu item changes to "Resume".
3. **Given** a paused daemon, **When** the user chooses "Resume", **Then** the daemon turns off the
   pause and the menu item changes to "Pause".
4. **Given** any state, **When** the user chooses "Open logs", **Then** the system file manager opens
   the daemon log folder.
5. **Given** a running daemon, **When** the user chooses "Restart daemon", **Then** the daemon stops
   cleanly, starts again without a console window, and the tray app shows the real state again
   within 20 seconds.
6. **Given** no running daemon, **When** the user opens the menu, **Then** the menu offers "Start
   daemon" in place of "Restart daemon", and "Sync now" and "Pause" are not available.
7. **Given** a control action fails (for example the daemon refuses it), **When** the error comes
   back, **Then** the tray app shows a short message with the cause and does not exit.

---

### User Story 3 - Open the interface from the tray (Priority: P2)

As the user, I choose "Open interface" in the tray menu. If the panel is installed, my browser opens
the panel. If not, a terminal window opens with `memortex-tui`.

**Why this priority**: It connects the tray with the full interfaces (PRD FR-71). The user can also
start the TUI by hand, so this story is second.

**Independent Test**: Without the panel program, choose "Open interface" and check that a new
terminal window with `memortex-tui` opens. Put a test panel program in place, choose "Open interface"
again, and check that the panel open command runs.

**Acceptance Scenarios**:

1. **Given** the panel is not installed, **When** the user chooses "Open interface", **Then** a new
   terminal window opens and runs `memortex-tui`.
2. **Given** the panel is installed, **When** the user chooses "Open interface", **Then** the tray
   app asks the panel to open itself in the browser and does not start the TUI.
3. **Given** neither the panel nor `memortex-tui` can be found, **When** the user chooses "Open
   interface", **Then** the tray app shows a message that names the missing programs and where it
   looked for them.
4. **Given** the daemon does not run, **When** the user chooses "Open interface", **Then** the
   interface still opens (it shows its own "daemon is not running" state).

---

### User Story 4 - Quit the tray app (Priority: P3)

As the user, I choose "Exit" in the tray menu. The icon goes away. The daemon keeps working.

**Why this priority**: Needed, but simple and without risk.

**Independent Test**: Start a test daemon and the tray app. Choose "Exit". Check that the tray app
process ends, the icon is gone, and the daemon still runs.

**Acceptance Scenarios**:

1. **Given** the tray app runs, **When** the user chooses "Exit", **Then** the icon disappears and
   the tray app ends within 2 seconds.
2. **Given** a running daemon, **When** the tray app ends, **Then** the daemon keeps running and its
   status is unchanged.
3. **Given** a normal user without administrator rights, **When** the user runs
   `memortex-tray install-autostart`, **Then** the command succeeds, and after the next Windows login
   the tray icon appears without a console window.
4. **Given** an installed tray autostart, **When** the user runs `memortex-tray uninstall-autostart`,
   **Then** the record is removed and the tray app does not start at the next login.

---

### Edge Cases

- The tray app starts before the daemon (for example both at Windows login): it shows "daemon not
  available" and connects when the daemon is ready.
- The daemon restarts with a new API token: the tray app reads the token again and connects without
  a restart.
- The token file is missing or the daemon refuses the token: the icon shows "daemon not available",
  and the tooltip says "access refused" with no token value.
- A second copy of the tray app starts: it detects the first copy and exits, so there is only one
  icon.
- The event stream breaks or sends a "dropped" marker: the tray app reads the status again and opens
  a new stream.
- Unknown event names or unknown fields arrive: the tray app ignores them.
- Several warnings are active at the same time: the icon shows "warning" and the tooltip names the
  newest one and the number of others.
- "Sync now" is chosen several times fast: the daemon starts at most one sync per source (feature
  007); the tray app does not show an error for this.
- "Restart daemon" is chosen while a restart is in progress: the tray app ignores the second choice.
- The daemon does not stop within its shutdown timeout during a restart: the tray app shows an error
  and the current state; it does not start a second daemon.
- The notification area is not available (for example on Linux without a tray host): the tray app
  writes a clear message and exits with a non-zero code.
- The log folder does not exist yet: "Open logs" opens the nearest existing parent folder or shows
  the expected path.
- The tooltip text is longer than the system limit: the tray app shortens it and keeps the state
  word.

## Requirements *(mandatory)*

### Functional Requirements

#### Program and connection (PRD FR-70, FR-76)

- **FR-001**: The feature MUST provide `memortex-tray` as a separate command from `memortex` and
  `memortex-tui`. On Windows it MUST run without a console window.
- **FR-002**: The tray app MUST get all daemon data and send all daemon actions only through the
  local API of feature 007 and its shared client library. It MUST NOT open the database or any other
  daemon data file, except the API address and token that the client library reads.
- **FR-003**: The tray app MUST find the API address and the token in the same way as the TUI:
  command-line flags first, then environment variables, then the default configuration folder.
- **FR-004**: The tray app MUST start and stay usable when the daemon is not running. It MUST retry
  the connection by itself with a growing interval from 1 second up to at most 15 seconds.
- **FR-005**: After an "unauthorized" answer, the tray app MUST read the address and the token again
  before the next retry.
- **FR-006**: While connected, the tray app MUST keep one open event stream. When the stream breaks
  or sends a "dropped" marker, it MUST read the status again and open a new stream. It MUST ignore
  unknown event names and unknown fields.
- **FR-007**: Only one tray app MUST run per user session. A second start MUST exit with a short
  message and exit code 0.

#### Icon and tooltip (PRD FR-70)

- **FR-010**: The icon MUST show exactly one of four states: idle, syncing, warning, daemon not
  available. Each state MUST have a different picture that a user can tell apart without color
  alone.
- **FR-011**: The tray app MUST choose the state with this priority: daemon not available, then
  warning, then syncing, then idle. "Warning" covers active format and retention warnings and a
  carder paused by the budget.
- **FR-012**: The tooltip MUST show the state word, the card count, the queue count, today's spend
  and, when on, "paused". When the state is "warning" or "daemon not available", the tooltip MUST
  name the cause.
- **FR-013**: The icon and the tooltip MUST update after the events `sync.started`,
  `sync.finished`, `segment.queued`, `card.created`, `budget.exhausted`, `format.warning` and
  `retention.warning`, without a user action.
- **FR-014**: The tooltip and all messages MUST NOT contain the API token, card text or session
  text.

#### Tray menu (PRD FR-71)

- **FR-020**: The tray menu MUST have these items in this order: "Sync now", "Pause" or "Resume",
  "Open interface", "Open logs", "Restart daemon" or "Start daemon", "Exit".
- **FR-021**: "Sync now" MUST ask the daemon through the local API to sync all enabled sources.
- **FR-022**: "Pause" and "Resume" MUST turn the user pause of feature 007 on and off. The item text
  MUST follow the pause flag from the status report.
- **FR-023**: When the daemon is not available, "Sync now" and "Pause"/"Resume" MUST be disabled.
- **FR-024**: "Open logs" MUST open the daemon log folder in the system file manager. The folder path
  MUST come from the status report when the daemon runs, and from the default daemon path rules when
  it does not.
- **FR-025**: "Restart daemon" MUST stop the running daemon cleanly and start it again in the
  background without a console window. The clean stop MUST use a new local API call that asks the
  daemon to shut down. This feature adds the call to the local API and its shared client library.
  The call MUST require the API token like every other call (PRD FR-62), MUST answer before the
  daemon stops, and MUST run the normal clean shutdown of the daemon within its shutdown timeout.
  The tray app MUST wait until the daemon no longer answers before it starts a new daemon.
- **FR-026**: When the daemon is not available, the menu MUST show "Start daemon", which starts the
  daemon in the background without a console window.
- **FR-027**: The tray app MUST find `memortex` in the folder of `memortex-tray` first, then on the
  system search path.
- **FR-028**: Only one restart or start MUST run at a time. The tray app MUST NOT start a second
  daemon while one still runs.
- **FR-029**: "Exit" MUST end only the tray app. It MUST NOT stop the daemon.
- **FR-030**: When an action fails, the tray app MUST show a short message with the cause and what
  the user can do, and MUST keep running.

#### Open interface (PRD FR-71)

- **FR-040**: "Open interface" MUST open the panel when the panel is installed, else `memortex-tui` in a
  new terminal window.
- **FR-041**: The panel counts as installed when the `memortex-panel` program is in the folder of
  `memortex-tray` or on the system search path. The tray app MUST then start the panel's "open" command,
  which opens the browser. The browser login with a one-time token belongs to the panel (feature
  009); the tray app does not handle that token.
- **FR-042**: To open the TUI, the tray app MUST start a new terminal window that runs `memortex-tui`
  with the same address and token settings as the tray app. It MUST use the default terminal of the
  system.
- **FR-043**: When no interface program is found, the tray app MUST show a message with the program
  names and the folders where it looked.

#### Build and quality (PRD NFR-04)

- **FR-050**: `memortex-tray` MUST build as one executable for Windows and Linux without native C
  dependencies, with the same build command as the daemon.
- **FR-051**: The state logic (icon state, tooltip text, menu item state) and the menu actions MUST
  be testable without a real notification area and without a running daemon.
- **FR-052**: `memortex-tray --version` MUST print the program version and exit.
- **FR-054**: `memortex-tray install-autostart` MUST add one per-user autostart record that starts the
  tray app at Windows login, without administrator rights and without a console window. A second
  run MUST keep exactly one record that points to the current program path.
  `memortex-tray uninstall-autostart` MUST remove the record and MUST succeed when no record exists.
  On a non-Windows system both commands MUST end with a clear "not supported" message and a
  non-zero exit code. This mirrors the daemon autostart of feature 002.
- **FR-055**: At its start, the tray app MUST NOT start the daemon by itself. Only the "Start
  daemon" and "Restart daemon" menu items start it.
- **FR-053**: The tray app MUST NOT write card text, session text or the API token to any log or
  file.

### Key Entities

- **Connection state**: connected, connecting (with next retry time), daemon not running, access
  refused; plus the last error text without secrets.
- **Tray state**: the icon state, the cause of a warning, the counts for the tooltip, the pause flag
  and the time of the last status read.
- **Menu model**: the menu items with their text and enabled flag, made from the tray state.
- **Interface choice**: panel found, TUI found, or none; with the program paths.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A state change in the daemon (sync start or end, new card, warning, budget out) shows
  on the icon and in the tooltip in 2 seconds or less, in 95% of cases.
- **SC-002**: When the daemon stops, the icon shows "daemon not available" in 5 seconds or less; when
  it starts again, the icon shows the real state in 20 seconds or less, in 100% of test runs.
- **SC-003**: The user starts a sync, pauses, resumes, opens the logs or opens the interface with at
  most 2 clicks from the icon.
- **SC-004**: "Restart daemon" brings the daemon back to "running" in 20 seconds or less, with
  exactly one daemon process afterwards, in 100% of test runs.
- **SC-005**: In tests, 0 tooltips, messages or files contain the API token or card text, and the
  tray app opens 0 database files.
- **SC-006**: The tray app builds for Windows and Linux in CI; its tests pass in CI (Linux) and in
  `mise run check` on Windows; and the acceptance scenarios of User Stories 1, 2 and 4 run as
  automated tests without a real notification area.
- **SC-007**: In a 10-minute idle test, the tray app uses at most 30 MB of memory and below 1% CPU on
  average.

## Assumptions

- The local API and its shared client library (feature 007) are complete. `/status`, `/sync`
  (sync and user pause) and `/events` give all data and actions that the tray needs, except the
  daemon stop for "Restart daemon". This feature adds one shutdown call to the local API (FR-025);
  feature 007 stated that restart is a tray feature.
- Today's spend for the tooltip comes from the status report or the `/costs` answer of feature 007.
- The tray library is chosen in the plan (research). It must work without native C dependencies on
  Windows and Linux (PRD §7 open question, NFR-04); the plan justifies the new module (constitution
  VIII). A candidate is `fyne-io/systray`.
- Linux is a build and CI target only (intent OOS-6). The tray app must build and its tests must
  pass on Linux; a manual run on a Linux desktop is not required.
- The tray app has its own per-user autostart (FR-054), separate from the daemon autostart. The
  user turns on both once; the tray app shows "daemon not available" until the daemon is ready.
- The tray app does not show system notifications (toast messages) for events in this feature; the
  icon and tooltip are the only live display. Error messages for failed menu actions use a simple
  system message.
- The panel (feature 009) is not built yet. This feature detects it and calls its "open" command;
  feature 009 provides that command. Until then, "Open interface" always opens the TUI.
- The menu labels are in English, like the TUI.
- Text that the tray shows comes from the local API, where `internal/redact` masked it already
  (feature 007). The tray app shows only counts, states and warning causes; it does not depend on
  `internal/redact`.
- Only the `personal` namespace exists now (intent OOS-3).

## Traceability *(shod-speckit)*

- **Intent**: G-3, G-4, G-5; SC-5, SC-6; OOS-1, OOS-3, OOS-6
- **PRD**: US-6; FR-70, FR-71, FR-76; FR-60, FR-61, FR-62 (consumed); FR-75 (TUI, started by the
  tray); NFR-04; §3.8; §5 row 008; §7 tray library question
- **Deferred**: FR-72, FR-73 (panel and its token login) → feature 009; FR-74 (graph view) → after
  M2; toast notifications → not planned in M2
