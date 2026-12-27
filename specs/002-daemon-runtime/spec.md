# Feature Specification: Daemon Runtime

**Feature Branch**: `002-daemon-runtime`

**Created**: 2026-11-04

**Status**: Draft

**Input**: User description: "Daemon skeleton: subcommands run/status/search/mcp/version, config and Windows data paths,
single instance, autostart at login without administrator rights, graceful
shutdown, logs with rotation, sync scheduler. Covers FR-10…FR-15, NFR-03, NFR-04."

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person, Windows 11). The user installs one
program file, turns on autostart once and then forgets about it. Other parts of the product
(collectors, card generator, MCP server, local API) plug into the runtime that this feature gives.

### User Story 1 - Start the daemon and see that it works (Priority: P1)

The user runs the program with the `run` command. The daemon starts in the background work mode,
opens or creates its store, and waits for work. In a second terminal the user runs `status` and sees
that the daemon is running, since when, where its data lives and what is in the store.

**Why this priority**: Every other feature runs inside this process. Without a running daemon and a
way to check it, nothing else can be delivered or tested (G-3).

**Independent Test**: On a clean machine profile, start `run`. Run `status` from another terminal.
Check the output. Stop the daemon. Run `status` again.

**Acceptance Scenarios**:

1. **Given** a machine with no data folder and no configuration file, **When** the user runs `run`,
   **Then** the daemon creates the data folder and the store with default settings and keeps
   running.
2. **Given** a running daemon, **When** the user runs `status`, **Then** the output shows "running",
   the process identifier, the start time, the paths of the configuration, the store and the logs,
   the store structure version and the main counters (cards, queued segments, failed segments,
   last sync time).
3. **Given** no running daemon and an existing store, **When** the user runs `status`, **Then** the
   output shows "not running" and the same store counters, and the command ends with a distinct
   exit code.
4. **Given** any state, **When** the user runs `version`, **Then** the output shows the program
   version, the source revision and the build date.
5. **Given** an unknown command or a wrong flag, **When** the user runs the program, **Then** it
   prints a short usage text and ends with a usage-error exit code.

---

### User Story 2 - Only one daemon writes to the store (Priority: P1)

The user (or autostart) starts `run` a second time while one daemon already works. The second
process does not start a second writer. It reports that a daemon already runs, shows its process
identifier, and ends.

**Why this priority**: The product rule is "one writer, many readers" (NFR-05). Two writers can
damage the queue and create duplicate cards.

**Independent Test**: Start `run`. Start `run` again. Check the message and exit code of the second
process. Kill the first process hard. Start `run` again and check that it starts.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** the user runs `run` again, **Then** the second process
   prints that the daemon already runs (with its process identifier) and ends with the
   "already running" exit code within 2 seconds.
2. **Given** a daemon that was killed without a clean stop, **When** the user runs `run`, **Then**
   the new daemon starts normally. A stale lock from the dead process does not block it.
3. **Given** a running daemon, **When** the user runs `status`, `search` or `mcp`, **Then** these
   commands work at the same time and do not count as a second daemon.

---

### User Story 3 - Clean stop without lost or stuck work (Priority: P1)

The user stops the daemon: presses Ctrl+C, closes the console, logs off or shuts down Windows. The
daemon stops new work, rolls back unfinished store changes, returns segments that were "in progress"
to the queue, writes a final log line and exits.

**Why this priority**: The daemon runs all day and stops often (sleep, reboot, updates). Stuck
"in progress" segments never become cards; half-written data breaks search (G-2, SC-6).

**Independent Test**: Start the daemon with a test job that holds segments "in progress" and an open
store change. Send a stop signal. Check the store after exit.

**Acceptance Scenarios**:

1. **Given** a running daemon with segments in status "processing", **When** the user sends a stop
   signal, **Then** after exit these segments have status "pending" and keep their attempt counters.
2. **Given** a store change that is not committed at stop time, **When** the daemon stops, **Then**
   the store holds no part of that change.
3. **Given** a stop signal, **When** running jobs do not finish in the stop time limit (default
   10 seconds), **Then** the daemon cancels them, still returns their segments to the queue and
   exits.
4. **Given** a daemon that crashed and left segments in status "processing", **When** the daemon
   starts next time, **Then** it returns these segments to "pending" before it starts new work.
5. **Given** a clean stop, **When** the daemon exits, **Then** the exit code is 0 and the last log
   record says "stopped" with the reason.

---

### User Story 4 - Sync runs by itself on a schedule (Priority: P1)

While the daemon runs, it starts the sync of every enabled source at that source's interval
(default 15 minutes). Sources come from later features (Claude Code collector first). The scheduler
makes sure one source never has two syncs at the same time and that a long sleep of the computer
does not cause a burst of missed runs.

**Why this priority**: The product promise is "nothing by hand" (US-3, G-3) and "a session is
searchable within 45 minutes" (SC-2). The schedule is what makes this happen.

**Independent Test**: Register a fake source with a short interval in a test configuration. Let the
daemon run for several intervals. Check the run log: count of runs, no overlap, one run after a
simulated sleep.

**Acceptance Scenarios**:

1. **Given** an enabled source with interval N, **When** the daemon runs, **Then** it starts one
   sync of that source soon after start (within 1 minute) and then every N seconds.
2. **Given** a sync of a source that takes longer than its interval, **When** the next start time
   comes, **Then** the scheduler skips that start. It never runs two syncs of one source at once.
3. **Given** the computer slept for 3 hours, **When** it wakes up, **Then** each source gets one
   sync soon after wake-up, not one sync for every missed interval.
4. **Given** a sync that fails with an error, **When** the next interval comes, **Then** the
   scheduler starts the next sync as usual. The error is in the log and in the sync history.
5. **Given** a disabled source, **When** the daemon runs, **Then** the scheduler does not start its
   sync.
6. **Given** a changed interval of a source in the store, **When** the next planning step comes,
   **Then** the scheduler uses the new interval without a daemon restart.
7. **Given** no sources at all, **When** the daemon runs, **Then** it stays idle and healthy.
8. **Given** a request for an immediate sync from another part of the daemon, **When** the source
   is idle, **Then** the scheduler starts the sync at once; **When** the source is busy, **Then**
   the request is merged with the running sync and does not start a second one.

---

### User Story 5 - Daemon starts by itself at Windows login (Priority: P2)

The user runs `install-autostart` once, as a normal user without administrator rights. After the
next Windows login the daemon starts in the background without a console window. The user can turn
this off with `uninstall-autostart`.

**Why this priority**: Autostart is needed for "a week without my help" (SC-6), but the user can
start the daemon by hand while other features are built.

**Independent Test**: Run `install-autostart` under a normal user. Check the per-user autostart
record. Log off and log in. Check `status`. Run `uninstall-autostart`. Check that the record is gone.

**Acceptance Scenarios**:

1. **Given** a normal user without administrator rights, **When** the user runs
   `install-autostart`, **Then** the command succeeds and does not ask for elevation.
2. **Given** an installed autostart, **When** the user logs in to Windows, **Then** the daemon
   starts in `run` mode with no visible console window.
3. **Given** an installed autostart, **When** the user runs `install-autostart` again, **Then**
   there is still exactly one autostart record, and it points to the current program path.
4. **Given** an installed autostart, **When** the user runs `uninstall-autostart`, **Then** the
   record is removed. **Given** no autostart record, **When** the user runs `uninstall-autostart`,
   **Then** the command reports "not installed" and succeeds.
5. **Given** any state, **When** the user runs `status`, **Then** the output shows whether autostart
   is installed and the program path it points to.
6. **Given** a non-Windows system, **When** the user runs `install-autostart`, **Then** the command
   reports "not supported on this platform" and ends with an error exit code.

---

### User Story 6 - Configuration and data paths (Priority: P2)

The user finds the configuration file and the data in standard per-user Windows folders. The user
can move the data (for example to another disk) with a flag or an environment variable, and run a
test copy of the daemon next to the real one.

**Why this priority**: Defaults must work with no setup (G-3). Overrides are needed for tests,
for the CI on Linux, and for a separate test copy.

**Independent Test**: Run `status` with defaults, with an environment variable and with a flag.
Check the shown paths and which one wins.

**Acceptance Scenarios**:

1. **Given** no overrides on Windows, **When** the daemon starts, **Then** it reads the
   configuration file from the per-user roaming application data folder (`memortex\config.toml`)
   and keeps the store and logs in the per-user local application data folder (`memortex\`).
2. **Given** a path set both by an environment variable and by a flag, **When** the daemon starts,
   **Then** the flag wins. Order of priority: flag, then environment variable, then configuration
   file, then default.
3. **Given** a configuration file that does not exist, **When** the daemon starts, **Then** it uses
   defaults and does not fail.
4. **Given** a configuration file with a syntax error or an unknown key, **When** the daemon starts,
   **Then** it does not start. It prints the file path, the line and the problem, and ends with a
   configuration-error exit code.
5. **Given** two daemons with different data folders, **When** both run, **Then** each has its own
   lock, store and logs, and both work.
6. **Given** Linux (CI), **When** the daemon starts with no overrides, **Then** it uses the standard
   per-user configuration and data folders of that system.

---

### User Story 7 - Logs that help and never leak secrets (Priority: P2)

The user opens the log folder to see what the daemon did and why something failed. Old logs rotate
and do not fill the disk. No secret and no collected session text is in the logs.

**Why this priority**: Logs are the main tool to fix problems in a background process (G-4). A
leaked token in a log breaks G-5.

**Independent Test**: Run the daemon with a small rotation size. Produce many log records. Check the
file count and sizes. Feed a configuration with a token and collected text with a secret through the
daemon. Search the log files for them.

**Acceptance Scenarios**:

1. **Given** a running daemon, **When** the current log file reaches the size limit (default
   10 MB), **Then** the daemon starts a new file and keeps at most the configured number of old
   files (default 5). Older files are deleted.
2. **Given** a configuration value that is a secret (a token or an API key), **When** the daemon
   logs its configuration at start, **Then** the log shows the value as masked.
3. **Given** collected session text that contains a secret, **When** the daemon processes it,
   **Then** no log record contains that text. Log records carry only identifiers, counts, durations,
   error kinds and paths.
4. **Given** a log level in the configuration, **When** the daemon runs, **Then** it writes only
   records of that level and higher (default "info").
5. **Given** the `run` mode, **When** the daemon also runs in a console, **Then** it writes the same
   records to the console; **Given** the `mcp` mode, **Then** it writes nothing to standard output
   except the protocol.

---

### User Story 8 - Debug search from the command line (Priority: P3)

The developer runs `search "<query>"` to check what the agent would get. The command prints the top
cards with their score, type, project, date and identifier. It works with or without a running
daemon and never writes to the store.

**Why this priority**: A debug tool. The ranking itself is feature 001; this only exposes it.

**Independent Test**: Load fixture cards into a store. Run `search` with filters. Compare the output
with the expected top cards.

**Acceptance Scenarios**:

1. **Given** a store with cards, **When** the user runs `search "sqlite migration"`, **Then** the
   output lists at most the default number of cards (8) in rank order with score, title, type,
   project, date and identifier.
2. **Given** the flags for project, type, period, namespace and limit, **When** the user runs
   `search`, **Then** the results respect these filters.
3. **Given** a running daemon that writes to the store, **When** the user runs `search`, **Then**
   the search works and the daemon is not blocked.
4. **Given** a flag for machine-readable output, **When** the user runs `search`, **Then** the
   output is a JSON list with the same fields.
5. **Given** no store at the data path, **When** the user runs `search`, **Then** the command
   reports that the store is missing and does not create it.

---

### Edge Cases

- The data folder is on a disk that is full or read-only: `run` reports the problem and exits with
  an error; it does not start half-working.
- The store has a newer structure version than the program knows (the user went back to an old
  program file): `run` refuses to start and says so; read-only commands report the same.
- The configuration file is saved while the daemon runs: the file is read only at start; a change
  needs a restart. Tunable settings live in the store and change without restart (feature 001).
- The program file moved after `install-autostart`: `status` shows that autostart points to a
  missing file; running `install-autostart` again fixes the record.
- The user deletes the lock file while the daemon runs: the daemon keeps its claim on the lock, so a
  second `run` still sees a running daemon.
- A stop signal comes during start-up (before the store is open): the daemon exits cleanly with no
  store changes.
- A second stop signal during a clean stop: the daemon exits at once; the next start returns
  "processing" segments to the queue (User Story 3, scenario 4).
- A source has a sync interval below 60 seconds: the scheduler uses 60 seconds and logs one
  warning, so a wrong setting cannot load the computer.
- A sync job fails with an error that contains collected text: the sync history and the log get
  only the error kind and a safe message from our code, never the collected text.
- The clock jumps (time zone change, manual change): the scheduler plans by elapsed time, so no
  burst of runs and no long silence.
- `mcp` starts while no daemon runs: it still works as a reader of the store.
- The log folder cannot be written: the daemon reports this once to standard error and keeps
  working without file logs.

## Requirements *(mandatory)*

### Functional Requirements

#### Commands

- **FR-001**: The product MUST be one program file with the commands `run`, `status`, `search`,
  `mcp`, `version`, `install-autostart` and `uninstall-autostart`, and a short help text for each.
- **FR-002**: The program MUST end with documented exit codes: 0 success, and separate codes for
  usage error, configuration error, "already running", "not running" (for `status`) and general
  failure.
- **FR-003**: `run` MUST open the store, apply store structure upgrades (feature 001), recover stuck
  work (FR-016), start the scheduler and stay in the foreground of its process until a stop signal.
- **FR-004**: `status` MUST show: running or not, process identifier and start time (when running),
  configuration path, data path, log path, store structure version, counters of cards, queued and
  failed segments, the last sync time per source, and the autostart state. It MUST support a
  machine-readable (JSON) output.
- **FR-005**: `search` MUST run the feature 001 search with query text, filters (namespace,
  project, type, period) and a limit, and print the ranked results; it MUST open the store as a
  reader only.
- **FR-006**: `mcp` MUST be a reader-only entry point that talks over standard input and output.
  The tools behind it come from feature 006; until then it MUST report that no tools are available
  and exit with a general-failure code, with no output on standard output.
- **FR-007**: `version` MUST print the program version, the source revision and the build date.

#### Configuration and paths

- **FR-008**: On Windows the default configuration file MUST be `memortex\config.toml` in the
  per-user roaming application data folder; the default data folder (store, logs, lock) MUST be
  `memortex\` in the per-user local application data folder. On Linux the standard per-user
  configuration and data folders MUST be used.
- **FR-009**: The configuration path and the data path MUST be overridable by a flag and by an
  environment variable, with the priority flag > environment variable > configuration file >
  default.
- **FR-010**: A missing configuration file MUST mean "all defaults". A configuration file with a
  syntax error, an unknown key or an invalid value MUST stop the start with a message that names
  the file, the line (when known) and the problem.
- **FR-011**: The configuration file MUST hold only start-up settings (paths, log level and
  rotation, stop time limit). Tunable product settings stay in the store (feature 001, FR-06).
- **FR-012**: `run` MUST create the data folder and its sub-folders when they do not exist.

#### Single instance

- **FR-013**: Only one `run` per data folder MUST be active at a time. The claim MUST be held by the
  operating system for the life of the process, so a crashed or killed daemon never leaves a lock
  that blocks the next start.
- **FR-014**: A second `run` on the same data folder MUST report "already running" with the process
  identifier of the active daemon and end with the "already running" exit code.
- **FR-015**: `status`, `search` and `mcp` MUST NOT take the single-instance claim.

#### Stop and recovery

- **FR-016**: On start, `run` MUST return all segments in status "processing" to "pending" before it
  starts any job, and write the count to the log.
- **FR-017**: On a stop signal (Ctrl+C, console close, logoff, system shutdown, or a termination
  request), the daemon MUST: stop starting new jobs, ask running jobs to stop, wait up to the stop
  time limit (configuration key `shutdown_timeout`, default 10 seconds), roll back store changes that are not committed, return the
  segments of unfinished jobs to "pending" without a new attempt count, close the store and exit
  with code 0.
- **FR-018**: A second stop signal during a stop MUST end the process at once.

#### Autostart

- **FR-019**: `install-autostart` MUST register a per-user start at Windows login that runs the
  current program file in `run` mode with no visible console window, with no administrator rights
  and no elevation prompt.
- **FR-020**: `install-autostart` MUST be repeatable: it MUST leave exactly one record that points
  to the current program path and current data-path overrides.
- **FR-021**: `uninstall-autostart` MUST remove the record and MUST succeed with a "not installed"
  message when there is no record.
- **FR-022**: On systems other than Windows, both autostart commands MUST report "not supported on
  this platform" and end with a general-failure code.

#### Logs

- **FR-023**: The daemon MUST write structured log records (time, level, component, message,
  fields) to a file in the data folder, and in `run` mode also to the console when one is attached.
- **FR-024**: Log files MUST rotate by size (default 10 MB) and keep a limited number of old files
  (default 5); both values MUST be configurable.
- **FR-025**: The log level MUST be configurable (debug, info, warn, error; default info).
- **FR-026**: Log records MUST NOT contain collected text (session content, card text, queries from
  agents). They carry identifiers, counts, durations, error kinds and paths only. Configuration
  values marked as secret MUST appear masked.
- **FR-027**: In `mcp` mode, nothing except the protocol MUST go to standard output; logs go to
  standard error only.

#### Scheduler

- **FR-028**: The scheduler MUST start a sync of each enabled source once within 1 minute after
  `run` starts, and then at the source's interval (store setting per source, default 900 seconds).
- **FR-029**: The scheduler MUST never run two syncs of the same source at the same time. A start
  time that comes while the source is busy MUST be skipped, not queued.
- **FR-030**: After a sleep or a clock jump, the scheduler MUST start at most one sync per source
  for all missed intervals.
- **FR-031**: A failed or panicking sync MUST NOT stop the scheduler or other sources; the error MUST
  go to the log and to the sync history (feature 001 store).
- **FR-032**: The scheduler MUST pick up added, removed, enabled, disabled and re-timed sources from
  the store without a restart, at the latest at the next planning step (at most 1 minute).
- **FR-033**: Other parts of the daemon MUST be able to request an immediate sync of one source or
  of all sources; a request for a busy source MUST merge with the running sync.
- **FR-034**: Sources MUST plug into the scheduler through one common job contract, so that later
  features (collectors, card generation, export) add jobs without changes to the runtime.

### Key Entities

- **Configuration**: start-up settings read once at start — configuration path, data path, log
  level, log rotation size and file count, stop time limit. Comes from file, environment and flags.
- **Data folder**: the per-user folder that holds the store, the log files and the single-instance
  lock.
- **Single-instance lock**: the claim that one `run` holds on a data folder; it records the process
  identifier and start time for `status` and for the "already running" message.
- **Job**: a unit of background work that the scheduler starts (for example "sync source X"); has a
  name, an interval, an enabled flag, and a "busy" state.
- **Sync run**: one execution of a sync job; its result (start, end, counts, error) goes to the sync
  history in the store (feature 001).
- **Autostart record**: the per-user entry that starts the daemon at login; holds the program path
  and the arguments.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a clean user profile, `run` with no configuration reaches the "waiting for work"
  state in under 3 seconds and `status` shows it as running.
- **SC-002**: In 100 repeated tries, a second `run` on the same data folder never becomes a second
  writer, and reports "already running" in under 2 seconds every time.
- **SC-003**: In 100 repeated tries of "stop during work" (clean stop and hard kill), the store has
  0 segments left in "processing" after the next start, and 0 partly written changes.
- **SC-004**: A clean stop finishes within the stop time limit plus 2 seconds in 100% of tries.
- **SC-005**: After `install-autostart` by a normal user, the daemon runs after the next login in
  100% of tries, with no window and no elevation prompt.
- **SC-006**: Over a 24-hour run with a 15-minute interval, each enabled source gets 96 ± 2 syncs
  (minus sleep time), with 0 overlapping syncs and no burst after wake-up.
- **SC-007**: In idle state (no sources busy), the daemon uses at most 100 MB of memory and less
  than 1% of one CPU core on average over 10 minutes (NFR-03).
- **SC-008**: On a control set that sends known secrets and session text through the daemon, 0 of
  them appear in any log file.
- **SC-009**: Log files in the data folder never exceed (count + 1) × rotation size.
- **SC-010**: The program builds as one file with no C toolchain, on Windows and on Linux, with one
  standard build command (NFR-04).

## Assumptions

- One user per machine and per data folder; no shared or service-account mode (OOS-1).
- The store, its structure upgrades, the sync history and per-source settings (enabled flag,
  interval) come from feature 001; this feature only uses them.
- No source exists yet in this feature. The scheduler is tested with fake jobs; the Claude Code
  collector (feature 004) is the first real job.
- The `mcp` command in this feature is an entry point only; feature 006 adds the tools. The local
  API and the "sync now" button come from features 007 and 008; they use the immediate-sync request
  from FR-033.
- Masking of secrets inside collected text is feature 003. This feature keeps logs safe by never
  logging collected text (FR-026), not by masking it.
- The configuration file is read only at start; a change of start-up settings needs a restart.
- A per-user login start (not a Windows service) is enough, because the daemon must see the user's
  own folders and needs no rights beyond the user's.
- Linux is supported only for CI and tests (OOS-6); autostart on Linux is out of scope.
- Default values (15-minute interval, 10-second stop time limit, 10 MB × 5 log files, info level)
  follow the architecture document and common practice and can change in `/speckit-clarify`.

## Traceability *(shod-speckit)*

- **Intent**: G-3, G-4, G-5; SC-2, SC-6, SC-7
- **PRD**: US-3; FR-10…FR-15; NFR-03, NFR-04, NFR-05 (single writer); §5 feature 002
- **Deferred**: MCP tools behind `mcp` (FR-50…FR-53) → feature 006; secret masking of collected
  text (FR-20, FR-21) → feature 003; first real sync job (FR-30) → feature 004; "sync now" over the
  local API and SSE events `sync.started` / `sync.finished` (FR-60, FR-61) → feature 007; tray menu
  "restart daemon" (FR-71) → feature 008
