# Feature Specification: Config Switch for Agent Session Collectors

**Feature Branch**: `042-agent-collector-switch`

**Created**: 2026-12-01

**Status**: Draft

**Input**: User description: "Add a config option to turn off the collection of Claude Code, Codex and
Cursor sessions." (backlog issue #71)

## Clarifications

### Session 2026-12-01

- Q: Segments of an agent that are already in the card queue when its switch goes off: are cards
  still made from them, or do they wait? → A: They wait. No LLM call is made for an off agent;
  the queue goes on when the switch is on again.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). memortex collects the sessions of
AI agents on its own: Claude Code today, Codex with feature 013, Cursor in a later feature. Each
agent collector starts on every daemon run, and the user cannot turn it off. This is a problem in
three cases:

- A test daemon runs on a copy of the real database. It reads the same session folders as the live
  daemon, makes cards for new sessions again and spends money on LLM calls. Today the only way out
  is a manual change of a database row.
- The user does not want one agent in the brain (for example, Codex is used only for private
  experiments).
- The user stopped using an agent and wants no scans, no watchers and no warnings for it.

Terms used in this spec:

- **Agent collector**: the part of the daemon that reads the session files of one AI agent (Claude
  Code, Codex or Cursor) and turns them into segments.
- **Switch**: one setting per agent collector in the user config file, with the values on and off.
- **Collected data**: the session records, segments and cards that a collector already stored.

### User Story 1 - Turn off one agent collector in the config file (Priority: P1)

As the user, I set the switch of one agent to off in the config file and restart the daemon. The
daemon then reads no session files of this agent: no scan, no file watcher, no new segment, no LLM
call for new work of this agent. The other agent collectors and the other sources work as before.

**Why this priority**: This is the core of the feature and the fix for the test-daemon case of
issue #71.

**Independent Test**: Write a config with the Claude Code switch off. Start the daemon over a test
folder that has new Claude Code session files. Check that no Claude Code watcher starts, no scan
runs and no new session record or segment appears, while a Markdown source in the same config syncs.

**Acceptance Scenarios**:

1. **Given** the switch of Claude Code is off, **When** the daemon starts, **Then** it starts no
   watcher and runs no scan for Claude Code session folders, and it creates no new session record,
   segment or queue entry from them.
2. **Given** the switch of Codex is off and the switch of Claude Code is on, **When** the daemon
   runs, **Then** Claude Code sessions are collected as before and Codex sessions are not.
3. **Given** a config file with no switch for an agent, **When** the daemon starts, **Then** the
   collector of this agent is on, as before this feature.
4. **Given** segments of an agent wait in the card queue, **When** its switch is off, **Then** the
   card generator takes none of them and makes no LLM call for them; **When** the switch is on
   again, **Then** they go to the card generator as usual.
5. **Given** the switch of an agent is off, **When** a sync of all sources is started by hand (API,
   tray or panel), **Then** this agent collector does not run and the answer says that it is off in
   the config.

---

### User Story 2 - Collected data stays when a collector is off (Priority: P1)

As the user, I turn a collector off, and nothing that it already collected is lost. Search, the MCP
tools and exports still return the old cards of this agent. When I turn the collector on again, it
continues from where it stopped and creates no duplicates.

**Why this priority**: Intent G-2 (the history belongs to the user and is not lost). A switch that
deletes or hides data would be a trap.

**Independent Test**: Sync a fixture with the collector on. Turn it off and restart. Check that the
old cards are found by search. Add a new session file, turn the collector on, restart, and check
that only the new session is added.

**Acceptance Scenarios**:

1. **Given** a collector with stored session records, segments and cards, **When** its switch is
   set to off, **Then** no stored data of this agent is deleted, and its cards stay in search
   results, MCP answers and exports.
2. **Given** a collector that was off while new session files appeared, **When** its switch is set
   to on again, **Then** the next sync collects the new and changed files from the saved read
   positions and creates no duplicate session record or segment.
3. **Given** a collector is off, **When** its session files are deleted from disk, **Then** the
   stored data does not change, because no scan runs.

---

### User Story 3 - The user sees that a collector is off (Priority: P2)

As the user, I see in the status output, the TUI and the panel that an agent collector is off by
the config, so I do not think it is broken.

**Why this priority**: Intent G-4 (I see what is collected). Without it, an off collector looks
like a stuck one.

**Independent Test**: Turn the Codex switch off. Run `memortex status` and open the sources list of
the local API. Check that Codex is shown as off by the config, with its stored counts.

**Acceptance Scenarios**:

1. **Given** the switch of an agent is off, **When** the user runs the status command or opens the
   TUI or the panel, **Then** the source of this agent is shown with the state "disabled (config)"
   and its stored counts.
2. **Given** a collector is off, **When** its folders are missing or its format warnings are old,
   **Then** no new warning about it is raised, and no "sync failed" or "stalled" state is shown for
   it.

---

### Edge Cases

- The switch is off for an agent that has no source yet (for example, Codex on a fresh database):
  the daemon does not create the default source of this agent; when the switch is on later, the
  default source is created then.
- The switch is off for Cursor, which has no collector yet: the config is valid and the key is
  accepted with no warning; the Cursor feature honors it when it comes.
- The switch has a value that is not on or off (a wrong type): the daemon does not start and names
  the key in the error, as for other wrong config values. The value itself is not shown when it
  can hold a secret.
- An unknown agent name under the switch section: the daemon logs one warning that names the key and
  starts.
- All agent collectors are off: the daemon still runs, serves search, MCP and other sources.
- The switch changes while the daemon runs: the new value applies after a restart (see Assumptions).
- A source of the same agent was turned off in another way before (the source row is disabled): it
  stays off whatever the switch says; the switch can only turn a collector off, not force a disabled
  source on.

## Requirements *(mandatory)*

### Functional Requirements

- **FR-001**: The config file MUST have one switch per agent collector: Claude Code, Codex and
  Cursor. The default of each switch MUST be on.
- **FR-002**: When the switch of an agent is off, the daemon MUST NOT start a watcher, run a scan or
  read session files of this agent, and MUST NOT create session records, segments or queue entries
  from them.
- **FR-003**: The switch MUST NOT change other agent collectors, the Markdown and other sources, the
  card generator, search or MCP.
- **FR-004**: Segments of an agent that are in the card queue (status `pending`) while its switch is
  off MUST wait: the card generator MUST NOT take them and MUST make no LLM call for them. When the
  switch is on again, they go to the card generator by the usual queue rules. Their status, attempts
  and order MUST NOT change while they wait.
- **FR-005**: Turning a switch off MUST NOT delete or change any stored data of the agent: session
  records, segments, cards, sync runs and warnings stay, and its cards stay in search, MCP answers
  and exports. The status views MAY leave out the stored warnings, the backfill progress and the
  result of the last sync run of an off collector (see FR-009).
- **FR-006**: When a switch goes from off to on, the collector MUST continue from the saved read
  positions and MUST NOT create duplicate session records or segments.
- **FR-007**: When the switch of an agent is off and the agent has no source yet, the daemon MUST
  NOT create its default source.
- **FR-008**: A manual sync of all sources MUST skip an off collector, and a manual sync of only this
  source MUST answer that the collector is off in the config, with no error state.
- **FR-009**: The status output, the local API, the TUI and the panel MUST show an off collector
  with the state "disabled (config)", next to its stored counts. An off collector MUST NOT raise new
  warnings and MUST NOT show a failed or stalled state.
- **FR-010**: A switch value of a wrong type MUST stop the daemon start with an error that names the
  key; an unknown agent name MUST give one warning that names the key and MUST NOT stop the start.
- **FR-011**: The config template (the file that `memortex` writes on first run) and the user docs
  MUST describe the switches with their defaults and one example.
- **FR-012**: A switch MUST NOT turn on a source that was disabled in another way; the collector runs
  only when both the switch is on and the source is enabled.

### Key Entities

- **Collector switch**: one on/off setting per agent kind (`claude_code`, `codex`, `cursor`) in the
  user config file; default on.
- **Agent source**: the existing source row of one agent kind; its stored data is not changed by the
  switch.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With a switch off, 0 session files of that agent are read and 0 new segments or queue
  entries of that agent are created during a test run with new session files present.
- **SC-002**: With a switch off, the card generator makes 0 LLM calls for segments of that agent,
  also for segments that were already in the card queue. Work on stored cards (for example, the
  contradiction check) is not part of this criterion.
- **SC-003**: After a switch goes off, 100% of the stored cards of that agent are still found by
  search.
- **SC-004**: After a switch goes on again, 0 duplicate session records or segments appear, and all
  sessions written while it was off are collected in the next sync.
- **SC-005**: A config with no switch keys gives the same collected data and status as before this
  feature (intent SC-9).
- **SC-006**: The user can see in one status command which agent collectors are off.

## Assumptions

- The config file is read at daemon start. A switch change applies after a restart, the same as
  other config keys today; live reload is out of scope.
- The switch is a config file setting for the machine. It is not stored in the database, so a test
  daemon on a copy of the database can have its own config with all collectors off.
- Cursor has no collector yet (FR-83, a feature after 013). This feature reserves and validates the
  Cursor switch; the Cursor feature must honor it.
- The Codex collector comes with feature 013. If 013 is not merged when this feature is built, the
  Codex switch is validated and applied in the same way, and 013 must honor it (a test in each
  feature).
- Other ways to point a collector at another folder (for example, roots in the config file, from
  issue #71) are out of scope. The switch is only on or off.
- Deleting the data of an agent is out of scope (backlog #15, full forget).

## Traceability *(shod-speckit)*

- **Intent**: G-2, G-3, G-4; SC-3, SC-9
- **PRD**: FR-33 (the switch); FR-30, FR-83 (agent collectors that the switch controls); FR-11
  (config file); NFR-05; §5 feature 042
- **Backlog**: issue #71
- **Deferred**: config roots for collectors (issue #71 alternative) → not planned; live config
  reload → not planned; Cursor collector → the Cursor part of FR-83, a feature after 013
