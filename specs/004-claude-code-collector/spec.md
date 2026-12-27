# Feature Specification: Claude Code Session Collector

**Feature Branch**: `004-claude-code-collector`

**Created**: 2026-11-05

**Status**: Draft

**Input**: User description: "Claude Code session collector strictly following
docs/design/spec-collector-claude-code.md, including acceptance criteria §12 and test data §13.
Covers FR-30…FR-32, NFR-02, NFR-06."

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). The user works with Claude Code
every day. Claude Code writes each session to a local transcript file and deletes old files after
some time. This feature reads these transcript files without user action, keeps the history in the
local database, and cuts it into short, clean pieces of text ("segments") that the card generator
(feature 005) turns into search cards.

Terms used in this spec:

- **Transcript file**: one session file that Claude Code writes, one event per line.
- **Session record**: one entry in the database for one session (an "item").
- **Segment**: one user message plus everything until the next user message, as clean text.
- **Dialog segment**: a normal segment of a conversation.
- **Run segment**: a segment of a long autonomous agent run; it holds a short digest, not all steps.
- **Closed segment**: a segment that can no longer grow; only closed segments go to the card queue.
- **Read position**: the byte position in a transcript file up to which the collector already read.

### User Story 1 - Finished sessions reach the database without user action (Priority: P1)

As the user, I do nothing by hand: my Claude Code sessions appear in the database as session
records with clean segments. Tool output noise, hidden reasoning and system lines do not get into
the segments. My messages, the assistant answers, short tool step markers and errors do.

**Why this priority**: This is the core value of the feature (PRD US-3). Without it, no cards and
no search results exist for Claude Code work.

**Independent Test**: Put the fixture `dialog_bugfix` into a test root folder. Run one sync. Check
that one session record and one or two dialog segments exist, and that the segment text has user
and assistant lines, the error, and one-line tool markers, but no tool output and no hidden
reasoning.

**Acceptance Scenarios**:

1. **Given** a root folder with one new transcript file, **When** a sync runs, **Then** the
   database has one session record with the session id, the project, the title (the first real
   user message, at most 120 characters), the file path, and the start and end times.
2. **Given** a transcript with user messages, assistant text, hidden reasoning, tool calls and
   tool results, **When** it is processed, **Then** each segment starts with a user message, keeps
   user and assistant text in full, shows each tool call as one short marker line, keeps only the
   last 20 lines of failed tool results, and drops hidden reasoning, successful tool output, meta
   lines and slash-command output.
3. **Given** a session folder that also contains sub-agent files and large tool-result files,
   **When** a sync runs, **Then** only the main session file is read.
4. **Given** a session whose working folder matches a known project path (case-insensitive,
   longest prefix wins), **When** it is processed, **Then** the session record links to that
   project; **Given** an unknown working folder, **Then** the record has no project and no error
   occurs.
5. **Given** a session that is too short (fewer than 2 user messages and fewer than 500
   characters), **When** it is processed, **Then** its segments get the status `skipped` with the
   reason `too_short` and never go to the card queue.
6. **Given** a segment that has only slash commands and no text, **When** it is processed,
   **Then** it gets the status `skipped` with the reason `commands_only`.

---

### User Story 2 - New work is picked up fast and only once (Priority: P1)

As the user, a new message in my active session appears in the database within seconds. A segment
goes to the card queue when the next user message starts or after 30 minutes of silence. A daemon
restart or a repeated sync does not create duplicates and does not cause paid work again.

**Why this priority**: Freshness (PRD NFR-02: a session is searchable within 45 minutes) and cost
(intent SC-3) depend on this. Duplicates would waste money and pollute search.

**Independent Test**: Process the fixture `resume`, then append `resume_appended` to the same file,
then process again. Check that only new segments appear with the next sequence numbers. Run a
third sync with no file change and check that nothing new appears.

**Acceptance Scenarios**:

1. **Given** the daemon runs and watches the root folders, **When** a new line is written to a
   transcript file, **Then** the new text is in a segment in the database no later than 10 seconds
   after the write.
2. **Given** an open last segment, **When** the next user message starts **or** no new line comes
   for 30 minutes (the `cc.idle_minutes` setting), **Then** the segment becomes closed and enters
   the card queue with the status `pending`; before that it is not in the queue.
3. **Given** a processed file, **When** the daemon restarts and syncs with no file change, **Then**
   no new segment and no new queue entry is created.
4. **Given** a session continued with `--resume` (new lines appended to the same file), **When** it
   is processed, **Then** only new segments are created with the next sequence numbers, and segments
   that already have cards do not change.
5. **Given** a file that ends in the middle of a line (the agent is still writing), **When** it is
   processed, **Then** no error occurs, the incomplete line is not read, and it is read in full on
   the next sync.
6. **Given** a file that became shorter than the read position (rewritten or cut), **When** it is
   processed, **Then** the collector reads it again from the start, rebuilds only segments that are
   still `pending`, and does not touch segments that already have cards.
7. **Given** the file watcher misses an event (sleep, network or WSL path), **When** the periodic
   full scan runs (every `sync_interval_s`, default 900 seconds), **Then** the changed file is
   found by its size and modification time and processed.
8. **Given** the daemon starts for the first time with many existing transcript files, **When** the
   first sync (backfill) runs, **Then** all files are processed and the daemon reports progress as
   "N of M sessions processed".

---

### User Story 3 - Long autonomous runs become one short digest (Priority: P2)

As the user, after a night-long agent run over a task list, I want one short digest of the run,
not a wall of 300 steps, so that the card generator makes one run card plus a few event cards
(PRD US-4).

**Why this priority**: Long runs are the most valuable and the most expensive sessions. Without a
digest they either cost too much or produce useless cards. The core flow (US1, US2) works without
it, so it is P2.

**Independent Test**: Process the fixture `run_night` (1 user message, 300 tool calls, 3 commits,
5 errors). Check that it gives exactly one run segment of at most 12 000 characters with all digest
parts.

**Acceptance Scenarios**:

1. **Given** a segment with at least 40 tool calls (`cc.run_min_tool_calls`), **or** at least 30
   minutes long (`cc.run_min_minutes`) with at least 10 tool calls, **When** it is closed, **Then**
   its kind is `run`; otherwise its kind is `dialog`.
2. **Given** a run segment, **When** its text is built, **Then** the text is a digest made by fixed
   rules without any LLM: the task (the user message in full), the plan at start and at end, the
   commit messages, the changed files grouped by folder (top 10 folders), the errors with the
   number of attempts until the fix, up to 15 important assistant notes (up to 400 characters each),
   the final assistant message in full, and the statistics line.
3. **Given** the fixture `run_night`, **When** it is processed, **Then** the run segment text has
   at most 12 000 characters.
4. **Given** any closed segment, **When** it is stored, **Then** its statistics hold the number of
   tool calls, changed files, errors, commits, the first and last plan, and the duration.

---

### User Story 4 - The history is safe: no secrets, no loss, no self-indexing (Priority: P2)

As the user, I am sure that tokens and passwords from my sessions do not get into the database
(PRD US-5), that my history stays in the database after Claude Code deletes old files (intent G-2),
and that the daemon does not index its own card-generation sessions (PRD FR-32).

**Why this priority**: Secrets are a non-negotiable rule (constitution II), but the redaction
library already exists (feature 003); this story wires it in and proves it. Loss protection and
self-exclusion are short rules on top of US1.

**Independent Test**: Process the fixture `secrets` and check that no test secret is in any
segment text. Delete a processed file, sync, and check that the session record and its segments
are still there and the file is marked as gone.

**Acceptance Scenarios**:

1. **Given** the fixture `secrets` with one secret of each supported type, **When** it is
   processed, **Then** no secret value is in any segment text, in the session record title or
   metadata, or in the logs, and each segment stores its count of replacements.
2. **Given** a processed transcript file, **When** the file is deleted from disk, **Then** after the
   next sync the file state is `gone`, and the session record, its segments and its cards stay.
3. **Given** a session whose working folder is in the exclude list (the list always contains the
   folder where the daemon runs its own card generation), **When** it is processed, **Then** all its segments
   get the status `skipped` with the reason `excluded` and never go to the card queue.

---

### User Story 5 - Format changes and risky settings are visible, not fatal (Priority: P3)

As the user, when Claude Code changes its file format or when its settings will delete my old
sessions, I get a warning. The daemon does not crash and does not lose its place (PRD NFR-06,
FR-31).

**Why this priority**: The transcript format is internal and not documented. Warnings protect the
data over time, but they are not needed for the first useful result.

**Independent Test**: Process the fixtures `garbage_5pct` and `garbage_25pct`. Check that both are
processed, that bad lines are counted, and that only the second one raises a format warning. Start
the daemon with a Claude Code settings file without `cleanupPeriodDays` and check the retention
warning.

**Acceptance Scenarios**:

1. **Given** a file with 5% lines that are not valid, **When** it is processed, **Then** the valid
   lines are processed, the bad lines are skipped and counted in the sync run, and no format warning
   is raised.
2. **Given** a file with 25% lines that are not valid (more than 20% in one sync), **When** it is
   processed, **Then** it is processed and a format warning ("the Claude Code format may have
   changed") is raised.
3. **Given** a line with an unknown event type or a missing field, **When** it is processed,
   **Then** the line is skipped or a default value is used, and processing continues.
4. **Given** the Claude Code settings file has no `cleanupPeriodDays` or a value less than 365,
   **When** the daemon starts, **Then** it raises a retention warning that the status output shows;
   the daemon never changes that settings file.
5. **Given** a configured root folder that does not exist, **When** a sync runs, **Then** a warning
   is logged for that root and the other roots are processed.

---

### Edge Cases

- A transcript file has Windows line endings (CRLF): lines are read the same as with LF.
- A path has spaces or non-Latin characters: the file is found and processed.
- A new project folder appears while the daemon runs: the watcher starts to watch it without a
  restart.
- One line in a file is very large (for example, a big pasted log): the collector reads it without
  running out of memory and keeps the segment text inside the size limits.
- A file is locked or not readable for a moment: the sync records the error for this file, keeps
  the read position, and tries again on the next sync.
- The daemon stops during processing of a file: the update of one file is all-or-nothing, so the
  next start continues from the last saved read position.
- A session file appears in two roots (Windows and WSL): each path is tracked on its own; the
  session record is shared by session id, so no duplicate record appears.
- A summary after `/compact` appears in a session: it is kept in full as a summary line.
- A changed normalization rule in a new daemon version: only `pending` segments are rebuilt.

## Requirements *(mandatory)*

### Functional Requirements

#### Discovery and watching

- **FR-001**: The collector MUST read the list of root folders, the excluded working folders and
  the excluded project patterns from the Claude Code source configuration; a root folder may be a
  Windows path or a WSL path.
- **FR-002**: The collector MUST treat only transcript files that sit directly in a project folder
  as sessions and MUST skip everything in session sub-folders (sub-agent files, tool-result files).
- **FR-003**: The collector MUST react to file changes within 10 seconds while the daemon runs
  (change detection with a short wait of about 5 seconds to group fast writes), and MUST start to
  watch new project folders without a restart.
- **FR-004**: The collector MUST run a full scan on the source sync interval and compare file size
  and modification time with the saved state, so that missed change events do not lose data.
- **FR-005**: The collector MUST mark a file that no longer exists as `gone` and MUST NOT delete
  its session record, segments or cards.

#### Incremental reading

- **FR-006**: The collector MUST read each file from its saved read position and MUST process only
  complete lines; an incomplete last line MUST stay unread until the next sync.
- **FR-007**: The collector MUST save the read position, the last line id and time, the size and
  the modification time after each file, together with the session record and new segments, as
  one all-or-nothing update.
- **FR-008**: When a file is shorter than the read position, the collector MUST read it again from
  the start and rebuild only segments with the status `pending`; segments that already have cards
  MUST NOT change.
- **FR-009**: A repeated sync of an unchanged file MUST NOT create segments, queue entries or any
  card-generation work.

#### Session records

- **FR-010**: The collector MUST keep one session record per session id, with: the session id, the
  kind `session`, the project (matched by the working folder from the lines, case-insensitive with
  normalized slashes, longest prefix wins, empty when no project matches), the title (the first real
  user message, cut to 120 characters), the file path, metadata (working folder, git branch, Claude
  Code version, root folder), and the times of the first and last line.

#### Normalization

- **FR-011**: The collector MUST turn user and assistant lines into segment text by the rules of
  the collector design document §6: user text in full; assistant text in full; failed tool results
  as the last 20 lines; one marker line per tool call (file edits and writes with the path, commands
  cut to 160 characters, sub-agent tasks with their description, plan updates with "done of total",
  other tools by name); slash commands as their name only; summaries after `/compact` in full.
- **FR-012**: The collector MUST drop hidden reasoning, successful tool output, meta lines,
  side-chain lines, slash-command output, file snapshots and system lines.
- **FR-013**: The collector MUST collect statistics for each segment: tool calls, changed files
  (unique paths), errors, commits, the first and last plan, and the duration.

#### Segmentation

- **FR-014**: A segment MUST start at a real user message and MUST include everything until the
  next real user message; tool results inside user lines MUST NOT start a new segment.
- **FR-015**: A segment MUST become closed when the next user message starts or after
  `cc.idle_minutes` (default 30) without new lines in the session; only closed segments MAY enter
  the card queue. The open segment MAY be stored but MUST NOT be in the queue.
- **FR-016**: A segment MUST be a run segment when it has at least `cc.run_min_tool_calls` (default
  40) tool calls, or lasts at least `cc.run_min_minutes` (default 30) with at least 10 tool calls;
  otherwise it MUST be a dialog segment.
- **FR-017**: The text of a run segment MUST be a digest made by fixed rules without an LLM, with
  the parts listed in the collector design document §7.3 (task, plan at start and end, commits,
  changed files by folder, errors with attempts until fix, up to 15 notes of up to 400 characters,
  final message, statistics), and MUST fit into 12 000 characters for the `run_night` fixture.
- **FR-018**: Segments of a resumed session MUST get the next sequence numbers; existing segments
  MUST NOT change.

#### Filters

- **FR-019**: Before the card queue, the collector MUST mark segments as `skipped` with a reason:
  `too_short` (the whole session has fewer than `cc.min_user_turns` user messages and fewer than
  `cc.min_chars` characters), `excluded` (the working folder is in the exclude list),
  `commands_only` (only slash commands without text). The collector MUST make this decision when a
  segment closes, based on the session as it is at that time; a skipped segment stays skipped.
- **FR-020**: The exclude list MUST always contain the working folder where the daemon runs its own
  card generation, even when the user configuration does not list it (PRD FR-32).

#### Secrets

- **FR-021**: All collected text (segment text, session title, metadata) MUST pass through the
  shared redaction step before it is stored or logged; each segment MUST store its count of
  replacements and a content fingerprint of the final text.

#### Tolerance and warnings

- **FR-022**: A line that is not valid MUST be skipped and counted in the sync run; an unknown
  event type MUST be skipped without an error; a missing field MUST get a default value. Bad input
  MUST NOT stop the daemon or lose the read position.
- **FR-023**: When more than 20% of the lines in one sync are not recognized, the collector MUST
  raise a format warning.
- **FR-024**: At start, the daemon MUST check `cleanupPeriodDays` in the Claude Code settings file
  and MUST raise a retention warning when it is missing or less than 365; the daemon MUST NOT change
  that file.
- **FR-025**: A missing root folder MUST cause a warning, not an error, and MUST NOT stop the other
  roots.

#### Observability

- **FR-026**: Each sync MUST record a sync run with sessions seen, new, updated, segments new and
  skipped, and bad-line count; warnings (format, retention) MUST be visible in the daemon status
  output and in the log.
- **FR-027**: During the first sync over existing files, the daemon MUST report backfill progress
  as the number of processed sessions out of the total.
- **FR-028**: The collector MUST plug into the daemon's existing sync scheduler as the job for the
  Claude Code source kind, so that timer, watcher and manual triggers use the same path.

### Key Entities

- **Claude Code source**: the configured source of kind `claude_code`; holds the root folders, the
  excluded working folders and the excluded project patterns.
- **Tracked file**: one transcript file path with its size, modification time, read position, last
  line id and time, state (`active`, `idle`, `gone`) and link to its session record.
- **Session record**: one session; session id, project, title, file path, metadata, first and last
  time.
- **Segment**: a piece of one session; sequence number, kind (`dialog` or `run`), first and last
  line id, start and end time, clean text, text length, statistics, content fingerprint, replacement
  count, status (`open` while it can still grow, `pending`, `skipped`, and later statuses owned by
  feature 005) and skip reason.
- **Sync run**: one sync of the source; counts and bad-line count, status, safe error text.
- **Warning**: a format or retention warning with its time and a short safe text.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A new message in an active session is in the database within 10 seconds after it is
  written to the file, in 95% of cases.
- **SC-002**: A finished session is ready for the card queue within 31 minutes after its last
  message, so that the 45-minute search target (PRD NFR-02) leaves at least 14 minutes for card
  generation.
- **SC-003**: A repeated sync over unchanged files creates 0 new segments and 0 queue entries.
- **SC-004**: A resumed session creates only new segments; 0 existing segments with cards change.
- **SC-005**: The night-run fixture with 300 tool calls gives exactly 1 run segment of at most
  12 000 characters.
- **SC-006**: 0 test secrets from the secrets fixture appear in segment text, session records or
  logs.
- **SC-007**: After a transcript file is deleted, 100% of its session data stays in the database.
- **SC-008**: 0 sessions from the daemon's own card-generation folder are indexed.
- **SC-009**: Files with 5% and 25% bad lines are both processed without a stop; only the 25% file
  raises a format warning.
- **SC-010**: The first sync over 1 000 existing sessions completes without a crash and shows
  progress the whole time.

## Assumptions

- Feature 001 (database schema and repositories), feature 002 (daemon, scheduler, status, logs)
  and feature 003 (redaction library) are done and are used as they are.
- The database schema version 1 already has the tables and settings this feature needs (tracked
  files, session records, segments, sync runs, `cc.*` settings). If the plan finds a missing column,
  it adds a forward-only migration.
- Feature 005 owns everything after a segment enters the queue: batches for the LLM, queue order,
  daily budgets, retries and back-off, and card creation.
- The tray (feature 008) and the live event stream (feature 007) do not exist yet. In this feature
  warnings and backfill progress are visible in the daemon status output and the log; later features
  show them in the tray.
- Test fixtures are synthetic and have no real secrets; they live with the collector tests.
- Sub-agent files, Codex/Cursor and other agents, work projects (`namespace=work`), and Spec Kit or
  git as sources are out of scope (design document §1, PRD FR-81, FR-83).

## Traceability *(shod-speckit)*

- **Intent**: G-2, G-3, G-4, G-5; SC-2, SC-3, SC-5, SC-6
- **PRD**: US-3, US-4, US-5; FR-30, FR-31, FR-32; NFR-02, NFR-06; design
  `docs/design/spec-collector-claude-code.md` §1–§7, §9–§13
- **Deferred**: design §7.4 batches and §8 queue order, budget and back-off → feature 005
  (FR-40…FR-46); the card parts of design §12 criteria 6 and 8 → feature 005; tray display of
  warnings and progress (US-6) → feature 008; SSE events of design §11 → feature 007; other agent
  collectors → feature 013 (FR-83)
