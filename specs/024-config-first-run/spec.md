# Feature Specification: Config File on First Run and Locations Info

**Feature Branch**: `024-config-first-run`

**Created**: 2026-11-16

**Status**: Draft

**Input**: User description: "Config file on first run and a locations/info view. (1) On the first daemon start, when config.toml does not exist at the resolved config path, the daemon creates it: a commented template with examples of the keys and no active settings, so behavior stays the same as with defaults. The daemon never overwrites an existing file; a write failure is logged and does not stop the daemon. (2) The TUI and the web panel show an info block with: the config.toml path, the data folder, the daemon log path, the api.token path, the API port and API state, the instance name, and the exchange state (on/off and sync.dir). The data comes from the local API, not from reading files in the clients. Motivation: on a new machine (for example a Cloud PC) the user has no config.toml and does not know where to create it."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - The config file exists after the first start (Priority: P1)

I install memortex on a new machine (for example a Cloud PC) and start the daemon. After the
start, the config file is in its standard place. It lists every setting I can change, with the
default value and a short explanation. All lines are comments, so the daemon works exactly as
before. To turn on the card exchange, I open the file, remove the comment mark on two lines and
set my values.

**Why this priority**: Without a config file the user does not know where the file goes or which
keys exist. This blocks the card exchange setup on a second machine, which is the trigger for this
feature.

**Independent Test**: Start the daemon with no config file. Check that the file exists at the
config path, that every line with a setting is a comment, and that the daemon status is the same
as a start with no file.

**Acceptance Scenarios**:

1. **Given** no config file at the config path, **When** the daemon starts, **Then** the daemon
   creates the file, and the folder of the file if it is missing.
2. **Given** the created file, **When** the daemon reads it at the next start, **Then** the
   effective settings are the same as with no file (all defaults).
3. **Given** a config file that already exists (also an empty file), **When** the daemon starts,
   **Then** the daemon does not change the file.
4. **Given** the config folder is read-only, **When** the daemon starts, **Then** the daemon logs
   one warning with the path and the reason, and it runs with the defaults.
5. **Given** the created file, **When** the user removes the comment mark from one example line,
   **Then** the line is a valid setting, and the daemon applies it at the next start.

---

### User Story 2 - I see where the files are in the TUI and the panel (Priority: P2)

I open the TUI or the web panel. An info block shows where my config file, data folder, log file
and API token file are. It also shows the API port and state, the instance name and the exchange
state. I copy the config path and open the file to change a setting.

**Why this priority**: The user finds the files without documentation or a file search. It also
shows at once if the exchange is off or if the API failed.

**Independent Test**: Start the daemon, open the TUI and the panel, and compare each value in the
info block with the real paths and settings.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** I open the info block in the TUI, **Then** I see the
   config file path, the data folder, the log file path, the API token file path, the API port,
   the API state, the instance name and the exchange state.
2. **Given** a running daemon, **When** I open the info block in the panel, **Then** I see the
   same values as in the TUI.
3. **Given** `[sync] dir` is not set, **When** I open the info block, **Then** the exchange state
   shows "off" and a hint that names the setting to set.
4. **Given** `[sync] dir` is set, **When** I open the info block, **Then** the exchange state shows
   "on" and the sync folder path.
5. **Given** the daemon does not run, **When** I open the TUI or the panel, **Then** the client
   shows its usual "daemon unavailable" state and no stale values.

---

### Edge Cases

- The daemon starts with `--config <path>` and the file does not exist: the daemon creates the
  template at that path, with the same rules.
- A command other than `run` (for example `status` or `search`) finds no config file: it does not
  create the file.
- Two daemon starts at the same moment: only one daemon runs (single-instance rule). The second
  start never writes a half file over a file of the first.
- The daemon stops in the middle of the write: no half-written config file stays at the config
  path.
- The config folder is on a file system that cannot make the file safely (no hard links): the
  daemon does not create the file, logs one warning (FR-007), and runs with the defaults.
- The config file exists but has an error: the daemon behaves as today (config error), and it does
  not replace the file.
- The paths have spaces or non-Latin letters: the info block shows them exactly.
- The API token file path is shown, but the token value is never shown or sent.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: At the start of `run`, when no file exists at the resolved config path, the daemon
  MUST create a config file at that path, and its folder if it is missing.
- **FR-002**: The created file MUST contain every key that the config file accepts, each as a
  comment line with its default value (or an example value when there is no default) and a short
  explanation. Keys are grouped by their table (`[instance]`, `[sync]`, and the others).
- **FR-003**: Loading the created file MUST give the same effective configuration as loading no
  file.
- **FR-004**: Each example line MUST become a valid setting when the user removes only the comment
  mark.
- **FR-005**: The daemon MUST NOT change, replace or rewrite a file that exists at the config path.
- **FR-006**: The daemon MUST write the file so that a stop or crash during the write never leaves
  a half-written file at the config path.
- **FR-007**: When the daemon cannot create the file, it MUST log one warning with the path and the
  reason, and continue to start with the defaults.
- **FR-008**: When the daemon creates the file, it MUST log one information line with the path.
- **FR-009**: The created file MUST start with a header that says what the file is, that lines
  starting with `#` are comments, and that the daemon reads the file at start.
- **FR-010**: The created file MUST contain no secrets and no values taken from the user's
  environment, except paths that are defaults on this machine.
- **FR-011**: The daemon MUST give the clients the info values through the local API: the config
  file path, whether the config file exists, the data folder, the daemon log file path, the API
  token file path, the API port, the API state, the instance name, the exchange state (on or off)
  and the sync folder (when on).
- **FR-012**: The TUI MUST show the info values in an info block that the user can open from the
  existing status view.
- **FR-013**: The panel MUST show the same info values on one of its pages.
- **FR-014**: The TUI and the panel MUST take the info values only from the local API. They MUST
  NOT read the config file or the data folder themselves.
- **FR-015**: The info values MUST NOT include the API token value or any other secret.
- **FR-016**: When the exchange is off, the info block MUST name the setting that turns it on.

### Key Entities

- **Config template**: The text of the created config file. It holds a header and one commented
  example line for each accepted key, grouped by table. It has no active settings.
- **Locations info**: The set of info values from FR-011 that the daemon reports and the clients
  show.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a machine with no config file, the file exists at the config path within 5
  seconds after the first daemon start, in 100% of test runs on Windows and Linux.
- **SC-002**: For every key the config file accepts, the created file has an example line; a test
  that removes the comment mark from each line in turn gives a valid config every time.
- **SC-003**: A daemon start with the created file and a start with no file give the same status
  output (except the "config file exists" value).
- **SC-004**: A new user turns on the card exchange on a second machine in under 5 minutes, using
  only the info block and the created file, with no documentation.
- **SC-005**: Every value in the info block of the TUI and the panel matches the real path or
  setting in 100% of test runs.

## Assumptions

- "First start" means a `run` start that finds no file at the resolved config path. A later start
  after the user deletes the file creates it again.
- The template lists the keys of the current version only. The daemon does not add new keys to an
  existing file after an upgrade.
- The `status` CLI output does not change in this feature, except where the shared status data
  gains new fields.
- The TUI and the panel already show a daemon status view; the info block extends it and needs no
  new screen navigation model.
- The default paths stay as in PRD FR-11 (Windows) and the XDG rules on Linux.

## Traceability *(shod-speckit)*

- **Intent**: G-3, G-4, SC-6
- **PRD**: FR-10, FR-11, FR-15 (config and log paths); FR-60, FR-62, FR-76 (local API, token,
  clients only through the API); FR-73 (panel); FR-75 (TUI); FR-84 (exchange setup)
- **Deferred**: none
