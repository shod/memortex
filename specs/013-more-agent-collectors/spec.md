# Feature Specification: Codex Session Collector

**Feature Branch**: `013-more-agent-collectors`

**Created**: 2026-11-27

**Status**: Draft

**Input**: User description: "Collector of Codex sessions for memortex, through the common collector
interface. Covers FR-83 (Codex part). Same pipeline as the Claude Code collector (specs/004,
docs/design/spec-collector-claude-code.md): read the session files of Codex incrementally, split
them into dialogs and runs, compress long autonomous runs into digests, and save segments for card
generation. The source kind is `codex`; the store already allows this kind, and the daemon now
warns once about an unknown kind `codex`. Replace the warning with a real collector. Rules: the
project comes from the working folder (cwd) of the session and uses the existing rules
(specs/015-auto-projects, 016-worktree-projects, 017-project-map); all collected text goes through
internal/redact before the database; an unknown input format or a bad line gives a counter and a
warning, and the daemon does not crash; sessions that the daemon starts itself are not collected;
import of the old history on the first start; a finished session is searchable in 45 minutes or
less. Reuse the code shared with the Claude Code collector instead of copying it; move shared parts
to the common collector layer only if needed. Tests use fixtures in testdata/ and include a seeded
secret. Out of scope: the Cursor collector (a separate feature after this one), MCP over HTTP
(FR-54, backlog #37), and any change of the Claude Code collector behavior. Traceability: FR-83,
feature 013 `013-more-agent-collectors`, NFR-02, NFR-06, intent G-1."

## Clarifications

### Session 2026-11-27

- Q: Should memortex start collecting Codex sessions by itself on every machine, or only after the
  user turns the Codex source on? → A: Automatically: the daemon creates an enabled `codex` source
  on start; with no Codex folder the source stays quiet, with no warnings.
- Q: Should memortex also import Codex sessions that the user has archived in Codex (moved to its
  archive folder), or only the active ones? → A: Both: active and archived sessions are imported,
  and a move to the archive does not create a duplicate.
- Q: Should memortex collect Codex sessions that were started without a person at the keyboard
  (non-interactive runs that scripts or other tools start), or only the sessions the user runs by
  hand? → A: All sessions, including non-interactive ones; unwanted ones are removed only by the
  excluded folders and the shared filters.
- Q: When the working folder changes inside one Codex session, which project should the session
  belong to? → A: The whole session belongs to the project of its first working folder.
- Q: Which project should a Codex Desktop chat get when it runs in the default chat folder that
  Codex Desktop makes for each new chat (`<Documents>\Codex\<YYYY-MM-DD>\<chat name>`)? → A: No
  project, the same as a session in an unknown folder; a chat name never becomes a project.

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). Besides Claude Code, the user
works in Codex (the command-line agent and the editor and desktop clients that write the same local
session files). Today memortex knows nothing about this work: a Codex source is allowed in the
database, but the daemon only warns that it has no job for it. This feature makes Codex work
searchable in the same way as Claude Code work: the daemon reads the Codex session files on its
own, keeps the history in the local database, and cuts it into clean segments that the card
generator (feature 005) turns into search cards.

Terms used in this spec (the same meaning as in specs/004-claude-code-collector):

- **Codex session file**: one session file that Codex writes on the local disk, one event per line.
- **Session record**: one entry in the database for one session (an "item").
- **Segment**: one real user message plus everything until the next real user message, as clean
  text.
- **Dialog segment** / **Run segment**: a normal piece of a conversation / a long autonomous run
  stored as a short digest.
- **Closed segment**: a segment that can no longer grow; only closed segments go to the card queue.
- **Read position**: the byte position in a session file up to which the collector already read.
- **Injected context**: text that Codex adds to a session on its own (environment details, project
  instruction files such as `AGENTS.md`, system and developer instructions). It looks like a user
  message in the file, but the user did not type it.

### User Story 1 - Finished Codex sessions reach the database without user action (Priority: P1)

As the user, I do nothing by hand: my Codex sessions appear in the database as session records with
clean segments, linked to the right project. My messages, the assistant answers, short tool step
markers and errors are in the segments. Injected context, hidden reasoning, tool output noise and
token counters are not.

**Why this priority**: This is the core value of the feature (PRD FR-83, intent G-1). Without it,
the agents connected to memortex know nothing about the work done in Codex.

**Independent Test**: Put the fixture `codex_dialog` into a test root folder. Run one sync. Check
that one session record of the `codex` source and one or more dialog segments exist; that the
segment text has the user and assistant lines, the error and one-line tool markers; and that it has
no injected context, no hidden reasoning and no successful tool output.

**Acceptance Scenarios**:

1. **Given** a Codex root folder with one new session file, **When** a sync runs, **Then** the
   database has one session record of the `codex` source with the session id, the project, the
   title (the first real user message, at most 120 characters), the file path, and the start and
   end times.
2. **Given** a session file with user messages, injected context, assistant text, hidden
   reasoning, tool calls, tool results and token counters, **When** it is processed, **Then** each
   segment starts with a real user message, keeps user and assistant text in full, shows each tool
   call as one short marker line, keeps only the last 20 lines of failed tool results, and drops
   injected context, hidden reasoning, successful tool output and counters.
3. **Given** session files that sit in nested folders below the root (for example, folders by
   date), **When** a sync runs, **Then** all of them are found.
4. **Given** a session whose working folder matches the project rules of features 015 and 016
   (and of feature 017 when it exists), **When** it is processed, **Then** the session record links
   to the same project that a Claude Code session in the same folder gets; **Given** an unknown
   working folder, **Then** the record follows the same rules as a Claude Code session and no error
   occurs.
5. **Given** a session that is too short or a segment that has only commands and no text, **When**
   it is processed, **Then** its segments get the status `skipped` with the reason `too_short` or
   `commands_only`, by the same thresholds as Claude Code sessions, and never go to the card queue.

---

### User Story 2 - New Codex work is picked up fast and only once (Priority: P1)

As the user, a new message in my active Codex session appears in the database within seconds. A
segment goes to the card queue when the next user message starts or after the idle time. A daemon
restart, a resumed session or a repeated sync does not create duplicates and does not cause paid
work again.

**Why this priority**: Freshness (PRD NFR-02: searchable within 45 minutes) and cost (intent SC-3)
depend on this.

**Independent Test**: Process the fixture `codex_resume`, then append `codex_resume_appended` to the
same file, then process again. Check that only new segments appear with the next sequence numbers.
Run a third sync with no file change and check that nothing new appears.

**Acceptance Scenarios**:

1. **Given** the daemon runs and watches the Codex root folders, **When** a new line is written to
   a session file, **Then** the new text is in a segment in the database no later than 10 seconds
   after the write.
2. **Given** an open last segment, **When** the next real user message starts **or** the session is
   idle for the idle time, **Then** the segment becomes closed and enters the card queue with the
   status `pending`; before that it is not in the queue.
3. **Given** a processed file, **When** the daemon restarts and syncs with no file change, **Then**
   no new segment and no new queue entry is created.
4. **Given** a resumed Codex session (new lines appended to the same file), **When** it is
   processed, **Then** only new segments are created with the next sequence numbers, and segments
   that already have cards do not change.
5. **Given** a file that ends in the middle of a line, **When** it is processed, **Then** no error
   occurs, the incomplete line is not read, and it is read in full on the next sync.
6. **Given** a file that became shorter than the read position, **When** it is processed, **Then**
   the collector reads it again from the start, rebuilds only segments that are still `pending`,
   and does not touch segments that already have cards.
7. **Given** the file watcher misses an event, **When** the periodic full scan runs, **Then** the
   changed file is found by its size and modification time and processed.

---

### User Story 3 - The old Codex history is imported on the first start (Priority: P2)

As the user, when I update memortex, all the Codex sessions that are already on my disk are
imported once, so the agents know my past Codex work, not only the work after the update.

**Why this priority**: The old history is a large part of the value (intent G-1, G-2), but the
daily flow (US1, US2) works without it.

**Independent Test**: Put 50 fixture session files into the root folder, start the collector with
an empty state, and check that all 50 sessions are processed and that the progress is reported as
"N of M sessions processed".

**Acceptance Scenarios**:

1. **Given** a database that has no Codex data and a root folder with many existing session files,
   **When** the first sync runs, **Then** all files are processed and the daemon reports the
   progress as the number of processed sessions out of the total.
2. **Given** an archived Codex session (moved by Codex to its archive folder), **When** a sync
   runs, **Then** it is imported like any other session and is not a duplicate of the same session
   that was read before it was moved.
3. **Given** a database that already has Claude Code data, **When** the Codex import runs, **Then**
   the Claude Code data does not change.

---

### User Story 4 - Long autonomous Codex runs become one short digest (Priority: P2)

As the user, after a long autonomous Codex run (for example, a non-interactive run over a task
list), I want one short digest of the run instead of hundreds of steps, so that the card generator
makes one run card plus a few event cards (PRD US-4).

**Why this priority**: Long runs are the most valuable and the most expensive sessions; the core
flow works without the digest.

**Independent Test**: Process the fixture `codex_run_night` (1 user message, 300 tool calls, 3
commits, 5 errors). Check that it gives exactly one run segment of at most 12 000 characters with
all digest parts.

**Acceptance Scenarios**:

1. **Given** a segment that reaches the run thresholds of the Claude Code collector (tool calls, or
   duration with tool calls), **When** it is closed, **Then** its kind is `run`; otherwise its kind
   is `dialog`.
2. **Given** a run segment, **When** its text is built, **Then** the text is a digest made by the
   same fixed rules as for Claude Code, without an LLM: the task, the plan at start and at end, the
   commit messages, the changed files grouped by folder, the errors with the number of attempts
   until the fix, important assistant notes, the final assistant message and the statistics line.
3. **Given** any closed segment, **When** it is stored, **Then** its statistics hold the number of
   tool calls, changed files, errors, commits, the first and last plan, and the duration.

---

### User Story 5 - Codex history is safe and the daemon is not disturbed (Priority: P2)

As the user, I am sure that tokens and passwords from my Codex sessions do not get into the
database (PRD US-5), that my history stays after the files are deleted (intent G-2), that the
daemon does not index sessions it starts itself (PRD FR-32), and that a change of the Codex file
format gives a warning, not a crash (PRD NFR-06).

**Why this priority**: Secrets are a non-negotiable rule (constitution II) and format drift is
expected (constitution IX). The redaction library and the warning path already exist; this story
wires them in and proves them for Codex.

**Independent Test**: Process the fixture `codex_secrets` and check that no seeded secret is in any
segment text, session record or log. Process the fixtures `codex_garbage_5pct` and
`codex_garbage_25pct` and check that both are processed and only the second raises a format
warning.

**Acceptance Scenarios**:

1. **Given** the fixture `codex_secrets` with seeded secrets, including secrets inside tool
   commands and tool output, **When** it is processed, **Then** no secret value is in any segment
   text, in the session record title or metadata, or in the logs, and each segment stores its count
   of replacements.
2. **Given** a processed session file, **When** the file is deleted from disk, **Then** after the
   next sync the file state is `gone`, and the session record, its segments and its cards stay.
3. **Given** a session whose working folder is in the exclude list (the list always contains the
   folder where the daemon runs its own card generation), **When** it is processed, **Then** all
   its segments get the status `skipped` with the reason `excluded`.
4. **Given** a file with 5% lines that are not valid, **When** it is processed, **Then** the valid
   lines are processed, the bad lines are counted in the sync run, and no format warning is raised;
   **Given** 25% bad lines (more than 20% in one sync), **Then** a format warning ("the Codex format
   may have changed") is raised and the file is still processed.
5. **Given** a line with an unknown event type or a missing field, **When** it is processed,
   **Then** the line is skipped or a default value is used, and processing continues.
6. **Given** the daemon starts, **When** the Codex source has a job, **Then** the warning "no job
   factory for source kind" is no longer logged for it.

---

### User Story 6 - Codex work is visible as Codex everywhere (Priority: P3)

As the user, I see the Codex source next to the Claude Code source in the status output, the TUI
and the panel (sessions seen, segments, warnings, sync state), and cards made from Codex sessions
show Codex as their source.

**Why this priority**: Visibility (intent G-4) helps to trust the data, but the value for agents
comes from US1–US5.

**Independent Test**: Run a sync over a fixture and check that the status output and the sources
list of the local API show the `codex` source with its counters, and that a card made from a Codex
segment names `codex` as its source.

**Acceptance Scenarios**:

1. **Given** a Codex sync ran, **When** the user opens the daemon status, the TUI or the panel,
   **Then** the Codex source is listed with its sync counters and warnings.
2. **Given** a card made from a Codex segment, **When** it is opened in the card view of the local
   API or the MCP `get_card` tool, or written by the export, **Then** its source is shown as
   `codex`, not as a Claude Code session.

---

### Edge Cases

- No Codex root folder exists (Codex is not installed): the source stays quiet, no warning is
  raised on every sync, and the Claude Code source works as before.
- The same session id appears in two files (for example, before and after Codex moved it to the
  archive folder): one session record is kept and no segment is duplicated.
- A Codex session has no working folder in its first lines (an old or partial file): the session
  record has no project and no error occurs; a working folder found later in the file is used.
- The working folder changes inside one session: the project follows the first working folder of
  the session.
- A Codex Desktop chat in its default chat folder (`<Documents>\Codex\<date>\<chat name>`): the
  session record has no project, and no new project appears for the chat name.
- A Codex command fails and the agent runs it again (for example, a quoting error in a PowerShell
  command): the error is kept as the last lines of the failed result and counted as one error with
  its attempts until the fix.
- A session file has Windows line endings (CRLF) or a path with spaces or non-Latin characters: it
  is read and found in the same way as with LF and Latin paths.
- One line is very large (for example, a big tool output): the collector reads it without running
  out of memory and keeps the segment text inside the size limits.
- A file is locked or not readable for a moment: the sync records the error for this file, keeps
  the read position, and tries again on the next sync.
- The daemon stops during processing of a file: the update of one file is all-or-nothing, so the
  next start continues from the last saved read position.
- A session was cut short by the user (an aborted turn): the text up to the abort is kept and the
  segment closes by the usual rules.
- Codex compacts a long session and writes a summary into the file: when the summary is a readable
  message or item, it is kept as a summary line, as for Claude Code; an unknown item type gives the
  generic marker and never breaks the sync (the real shape is open, tasks T014 and T041).

## Requirements *(mandatory)*

### Functional Requirements

#### Source and scheduling

- **FR-001**: The daemon MUST run a real collector job for sources of kind `codex`, through the same
  sync scheduler path as the Claude Code collector (timer, watcher and manual triggers), and MUST
  NOT log the "no job factory" warning for this kind any more.
- **FR-002**: On start, the daemon MUST create a default enabled `codex` source when none exists,
  whether or not Codex is installed on the machine, with the default Codex root folders of the
  platform (the active session folder and the archive folder of Codex, honoring the Codex home
  folder override when it is set); an existing source row MUST stay unchanged.
- **FR-003**: The Codex source configuration MUST support the same options as the Claude Code
  source: root folders (a root may be a Windows path or a WSL path), excluded working folders and
  excluded project patterns.
- **FR-004**: A missing Codex root folder MUST NOT stop the other roots or the other sources; when
  no root of the default source exists, the source MUST stay quiet (no repeated warning), and when a
  root that the user configured by hand does not exist, a warning MUST be logged once.

#### Discovery and incremental reading

- **FR-005**: The collector MUST find Codex session files at any depth below a root folder and MUST
  react to file changes within 10 seconds while the daemon runs, including files in new nested
  folders, without a restart.
- **FR-006**: The collector MUST run a full scan on the source sync interval and compare file size
  and modification time with the saved state, so that missed change events do not lose data.
- **FR-007**: The collector MUST read each file from its saved read position, MUST process only
  complete lines, and MUST save the read position together with the session record and new segments
  as one all-or-nothing update.
- **FR-008**: When a file is shorter than the read position, the collector MUST read it again from
  the start and rebuild only segments with the status `pending`; segments that already have cards
  MUST NOT change.
- **FR-009**: A repeated sync of an unchanged file MUST NOT create segments, queue entries or any
  card-generation work.
- **FR-010**: The collector MUST mark a file that no longer exists as `gone` and MUST NOT delete
  its session record, segments or cards.
- **FR-011**: The collector MUST read both the active and the archived Codex sessions, and MUST keep
  one session record per Codex session id, even when the same session is found in more than one
  file or root (for example, after Codex moves it to the archive folder); a move MUST NOT create a
  duplicate record or duplicate segments, and MUST NOT mark the session data as lost.

#### Session records and projects

- **FR-012**: Each session record MUST hold the session id, the project, the title (the first real
  user message, cut to 120 characters), the file path, metadata (working folder, git branch when
  known, Codex version, the Codex client that wrote the session, root folder), and the times of the
  first and last line.
- **FR-013**: The project MUST be derived from the working folder of the session with the same
  shared project rules as Claude Code sessions (features 015, 016, and 017 when it exists), after
  redaction of the folder path. The whole session and all its segments MUST belong to the project
  of the first working folder of the session; a later change of the working folder MUST NOT change
  the project.
- **FR-013a**: A session whose first working folder is a default chat folder of Codex Desktop (a
  folder for one chat below the Codex Desktop workspace folder, named by date and chat, for example
  `<Documents>\Codex\2026-11-27\new-chat`) MUST get no project; the date folder or the chat name
  MUST NOT become a project. A session that Codex Desktop runs in any other folder (for example, a
  repository folder) MUST follow FR-013.

#### Normalization and segmentation

- **FR-014**: The collector MUST turn Codex lines into segment text by the same rules as the Claude
  Code collector (design document §6): user and assistant text in full, failed tool results as the
  last 20 lines, one marker line per tool call (file edits and patches with the paths, shell
  commands cut to 160 characters, plan updates with "done of total", web searches with the query,
  other tools by name), and a summary after compaction in full when Codex writes it as a message or
  item that the collector can read (no such item is known from real samples yet, so an unknown item
  gives the generic marker until a sample shows the real shape). When the agent runs a script that
  calls tools, the markers MUST come from the finished tool items that the script produced (one
  marker per command or search); a script that produced no such item MUST give one marker with the
  tool name.
- **FR-015**: The collector MUST drop injected context, hidden reasoning, successful tool output,
  token and rate counters, settings snapshots and changes, and other system lines; injected context
  MUST NOT start a segment and MUST NOT become the session title. Injected context MAY appear at any
  point of a session (for example, a note about new tools before a later turn), not only at the
  start.
- **FR-015a**: When Codex writes the same event twice (once as the text sent to the model and once
  as a finished item for its own interface), the collector MUST use it only once in the segment
  text and in the statistics.
- **FR-016**: Segmentation, closing (next real user message or idle time), the dialog/run split,
  the run digest, the statistics and the skip filters (`too_short`, `excluded`, `commands_only`)
  MUST follow the rules and thresholds of the Claude Code collector (specs/004 FR-013…FR-020).
- **FR-017**: Segments of a resumed session MUST get the next sequence numbers; existing segments
  MUST NOT change.

#### Self-exclusion and secrets

- **FR-017a**: The collector MUST collect interactive and non-interactive Codex sessions in the
  same way; a session MUST NOT be skipped only because no person typed in it. Sessions are skipped
  only by the excluded folders, the excluded project patterns and the shared filters.
- **FR-018**: The exclude list of the Codex source MUST always contain the working folder where the
  daemon runs its own card generation, even when the user configuration does not list it (PRD
  FR-32).
- **FR-019**: All collected text (segment text, session title, metadata, working folder) MUST pass
  through the shared redaction step before it is stored, logged or used to derive the project; each
  segment MUST store its count of replacements and a content fingerprint of the final text.

#### Tolerance and observability

- **FR-020**: A line that is not valid MUST be skipped and counted in the sync run; an unknown event
  type MUST be skipped without an error; a missing field MUST get a default value. Bad input MUST NOT
  stop the daemon or lose the read position.
- **FR-021**: When more than 20% of the lines in one sync are not recognized, the collector MUST
  raise a format warning for the Codex source.
- **FR-022**: Each sync MUST record a sync run with sessions seen, new, updated, segments new and
  skipped, and bad-line count; warnings MUST be visible in the daemon status output, the local API
  and its event stream, the TUI and the panel, in the same way as Claude Code warnings.
- **FR-023**: During the first sync over existing Codex files, the daemon MUST report backfill
  progress as the number of processed sessions out of the total.
- **FR-024**: Cards made from Codex segments MUST carry the `codex` source in every place that
  shows the source of a Claude Code card: the card view of the local API (`/cards/{id}`), the MCP
  `get_card` and `get_decisions` answers, the carder input and the Obsidian export. Search result
  lists (the local API, the MCP `search` tool and the CLI) show a source name only for Markdown
  cards, the same for every agent; a source name in these lists is out of scope of this feature.

#### Shared code and boundaries

- **FR-025**: The Codex collector MUST reuse the logic it shares with the Claude Code collector
  (segmentation, run digest, filters, file tracking) instead of a copy; shared logic MAY move to a
  common collector layer only when this feature needs it.
- **FR-026**: The observable behavior of the Claude Code collector MUST NOT change: its existing
  tests MUST pass without changes to their expectations.

### Key Entities

- **Codex source**: the configured source of kind `codex`; holds the root folders, the excluded
  working folders and the excluded project patterns.
- **Tracked file**: one Codex session file path with its size, modification time, read position,
  last line id and time, state (`active`, `idle`, `gone`) and link to its session record.
- **Session record**: one Codex session; session id, project, title, file path, metadata, first and
  last time.
- **Segment**: a piece of one session, with the same fields and statuses as a Claude Code segment
  (sequence number, kind, line range, times, clean text, statistics, fingerprint, replacement count,
  status, skip reason).
- **Sync run** and **Warning**: as for the Claude Code source, linked to the Codex source.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A new message in an active Codex session is in the database within 10 seconds after
  it is written to the file, in 95% of cases.
- **SC-002**: A finished Codex session is found by search 45 minutes or less after its last message
  (PRD NFR-02), with the same time split as for Claude Code (ready for the card queue within 31
  minutes).
- **SC-003**: A repeated sync over unchanged Codex files creates 0 new segments and 0 queue
  entries; a resumed session changes 0 existing segments that have cards.
- **SC-004**: The night-run fixture with 300 tool calls gives exactly 1 run segment of at most
  12 000 characters.
- **SC-005**: 0 seeded secrets from the Codex secrets fixture appear in segment text, session
  records or logs.
- **SC-006**: 0 injected-context blocks appear in segment text or session titles of the fixtures.
- **SC-007**: After a Codex session file is deleted, 100% of its session data stays in the database.
- **SC-008**: Files with 5% and 25% bad lines are both processed without a stop; only the 25% file
  raises a format warning.
- **SC-009**: The first sync over 1 000 existing Codex sessions completes without a crash and shows
  progress the whole time.
- **SC-010**: 0 changes in the expected results of the existing Claude Code collector tests.
- **SC-011**: An agent connected over MCP finds a decision that was made only in a Codex session
  with its first search query (intent G-1, SC-4).

## Assumptions

- Features 001–007, 015, 016 and the Claude Code collector (004) are done and are used as they are.
  Feature 017 (`017-project-map`) is not done yet; the Codex collector uses the shared project
  function, so it gets the 017 rules when they are added, with no change in this feature.
- The database already allows the `codex` source kind and has the tables this feature needs (tracked
  files, session records, segments, sync runs, warnings). If the plan finds a missing column, it adds
  a forward-only migration.
- The Codex session format is not documented and may change. Two real Codex Desktop sessions
  (version 0.171, 2026-11-27) were reviewed for this spec: each line has a time and a running line
  number; each turn has a start and an end mark; user and assistant messages, commands with their
  exit codes and hidden reasoning appear both as model input and as finished interface items;
  injected context and settings snapshots appear at the start and between turns. The plan records
  the full format in research, adds samples of a Codex CLI session, a non-interactive run, file
  edits, plan updates, a resumed and an archived session, and builds synthetic fixtures with no real
  secrets, names or e-mail addresses. A third session (4 turns) showed that Codex Desktop runs every
  tool through one script tool: shell commands, web searches and tool lookups all go through it,
  and only the finished interface items name the real command or search. A later copy of the same
  session file (2 more turns) kept the earlier bytes unchanged and only added lines at the end, and
  showed a file edit: a patch sent through the script tool and a finished file-change item with the
  path, the change type and the full new file content. The marker keeps only the path (and the
  change type for a deleted file); file content from a file-change item MUST NOT go into the segment
  text.
- Codex can change files through shell commands (for example, an installer), not only through its
  file-edit tool. The changed-files statistic counts only the files that the session shows as
  edited; files changed by shell commands are not counted.
- The Codex command-line agent and the Codex editor and desktop clients write the same local session
  files, so one collector covers them. Codex cloud tasks have no local session files and are out of
  scope.
- Codex does not delete old session files on its own, so this feature has no retention check like
  the Claude Code `cleanupPeriodDays` warning; if research shows a retention setting, a warning is
  added in the same way.
- The Codex source uses the same segmentation and filter thresholds as the Claude Code source; the
  plan decides whether they are shared settings or separate settings with the same defaults.
- The card generator (feature 005) does not run Codex itself today; the self-exclusion rule protects
  against a future card provider that runs Codex in the card work folder.
- Out of scope: the Cursor collector (a separate feature), MCP over HTTP (PRD FR-54, backlog #37),
  Codex checks in the `doctor` command (they come with the `init` feature, #9), and any change of the
  Claude Code collector behavior.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-2, G-3, G-4, G-5; SC-2, SC-3, SC-4, SC-5
- **PRD**: US-3, US-4, US-5, US-10; FR-83 (Codex part); FR-20, FR-32; NFR-02, NFR-06, NFR-08; §5
  feature 013; design `docs/design/spec-collector-claude-code.md` §6, §7, §9 (rules reused)
- **Deferred**: FR-83 Cursor part → a separate feature after 013; FR-54 (MCP over HTTP, listed for
  013 in PRD §5, moved out of the §5 row by this feature) → backlog #37; Codex checks in `doctor` → `init` feature (#9); explicit project
  rules → feature 017 (FR-05)
