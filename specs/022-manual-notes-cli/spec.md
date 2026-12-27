# Feature Specification: Manual Notes and Memory CLI

**Feature Branch**: `022-manual-notes-cli`

**Created**: 2026-11-14

**Status**: Draft

**Input**: User description: "GitHub issues #20 and #24. #20: let agents and users record a decision
or a short note by hand over MCP. Cards come only from collected sources; a decision made outside an
agent session ('we chose X because Y') is lost. Source kind `manual` and card types `note` and
`decision` already exist in the schema. The text must go through `internal/redact`. Respect intent
OOS-4: a short decision record is in scope, a note editor is not. #24: add CLI commands that mirror
the MCP memory tools — `decisions` (`get_decisions`), `recent`, `card <id>` (`get_card`) and
`note <text>` (the manual record of #20). Support `--json`, `--project`, `--limit` where it makes
sense. Remove the 'debug' label from `search`. CLI and MCP call the same shared code, no duplicated
logic. Use cases: a Claude Code `SessionStart` hook runs `memortex decisions --project <slug>`
and gives past decisions to the agent; scripts, CI and agents without MCP read the memory; fewer
tokens than MCP tool schemas. Done when the commands work with tests and `docs/` has an example
`SessionStart` hook."

## User Scenarios & Testing *(mandatory)*

The user is the owner of the machine (one person). The brain today learns only from collected
sources (sessions, profile, outcomes of `record_outcome`). Two gaps exist:

- A decision made outside an agent session (in a call, on paper, in a chat) never reaches the brain.
  `record_outcome` exists, but it describes the result of a whole implementation, not one short fact.
- The memory tools (`get_decisions`, `recent`, `get_card`) work only over MCP. A hook, a script, CI or
  an agent without MCP cannot read the memory.

This feature adds one write path for short manual records (MCP and CLI) and CLI commands that read the
same memory as the MCP tools. The daemon stays the only writer (constitution IV). All recorded text
goes through secret masking (constitution II). No LLM call is made (constitution III).

### User Story 1 - The user or an agent records a decision by hand (Priority: P1)

The user types `memortex note --project memortex --decision "We keep FTS5 only" --reason
"vector search is out of scope (OOS-2)"`. Or an agent calls the MCP tool `record_note` with the same
data. A card appears at once and later searches and `get_decisions` find it.

**Why this priority**: This closes the gap of #20. Without it, decisions outside sessions are lost,
and the read commands of US2 have nothing new to show.

**Independent Test**: With a running daemon on a fixture database, record one decision through the
CLI and one note through MCP. Check that both cards exist with the right type, project and source
kind, that `search` finds them and that `get_decisions` returns the decision with its reason.

**Acceptance Scenarios**:

1. **Given** the daemon runs, **When** the user records a decision with a text, a reason and a
   project, **Then** one card of type `decision` exists, with source kind `manual`, the project, the
   current time and the reason, and the command prints the card id.
2. **Given** the daemon runs, **When** an agent calls `record_note` with a text and no type, **Then**
   one card of type `note` exists and the tool answer has the card id.
3. **Given** a record was stored, **When** the same project and the same masked text are recorded
   again, **Then** no new card appears and the answer returns the id of the existing card.
4. **Given** the text holds a secret (for example an API token), **When** it is recorded, **Then**
   the stored card has `[REDACTED:<type>]` in its place, and the secret is in no log and no answer.
5. **Given** the daemon does not run, **When** a record is made by CLI or MCP, **Then** the command
   fails with a clear message that the daemon does not run and nothing was saved.
6. **Given** no project is given, **When** the record is made from a folder that belongs to a known
   project, **Then** the record gets that project (the project rule of features 015-016).

---

### User Story 2 - A hook or a script reads the memory without MCP (Priority: P2)

A Claude Code `SessionStart` hook runs `memortex decisions --project memortex --limit 10`. The
output goes into the agent context before the first prompt. A script runs
`memortex recent --days 7 --json` and `memortex card 42 --json`.

**Why this priority**: This is the value of #24: the memory reaches tools without MCP, and the agent
spends fewer tokens because no tool schemas sit in its context.

**Independent Test**: On a fixture database, run `decisions`, `recent` and `card` with and without
`--json`. Compare each answer with the answer of the matching MCP tool on the same database: the
cards, their order and their fields are the same.

**Acceptance Scenarios**:

1. **Given** project `memortex` has decision cards, **When** the user runs `memortex decisions
   --project memortex`, **Then** the output lists the same decisions, in the same order, as
   `get_decisions` for that project, each with its text, reason, date and card id.
2. **Given** cards from the last days exist, **When** the user runs `memortex recent --days 7
   --project memortex`, **Then** the output lists the same cards as the `recent` MCP tool with the
   same arguments.
3. **Given** card 42 exists, **When** the user runs `memortex card 42`, **Then** the output shows
   the same fields as `get_card(42)` (title, summary, atoms, project, date, type, source link).
4. **Given** any read command gets `--json`, **When** it runs, **Then** standard output has only one
   valid JSON value and nothing else.
5. **Given** the store does not exist or the card id is unknown, **When** a read command runs,
   **Then** it prints a clear error on standard error and ends with a non-zero exit code.

---

### User Story 3 - The user connects a SessionStart hook from the docs (Priority: P3)

The user reads one page in `docs/`, copies the example hook into the Claude Code settings, and the
next session starts with the past decisions of the current project.

**Why this priority**: The commands of US2 bring value in daily work only when a hook calls them.
The page is short and depends on US2.

**Independent Test**: Follow the page on a clean machine with a running daemon. Start a Claude Code
session in a project folder and check that the hook output reaches the session context.

**Acceptance Scenarios**:

1. **Given** the example hook is installed, **When** a Claude Code session starts in a known project
   folder, **Then** the session context has the past decisions of that project.
2. **Given** the example hook is installed, **When** the brain has no decisions for the project or
   the store is missing, **Then** the session still starts and the hook adds no error to the context.

---

### Edge Cases

- An empty text, a text over 2000 characters, or a reason over 1000 characters: the record is
  refused with a message that names the limit; nothing is stored.
- The text is very short (one word): it is accepted; the length limit is the only size rule.
- A project slug that the brain does not know: the project is created, as `record_outcome` does.
- No project is given and the current folder has no project: the record is stored without a project.
- Two records at the same time: both are stored, in order.
- The daemon is paused: the record is still stored (pause stops collection, not manual writes).
- A manual card is later found in a collected session (the user typed the same decision in a chat):
  both cards stay; the manual card is not replaced or deleted.
- `card <id>` with an id that is not a number: usage error (exit 2).
- `decisions` without `--project`: the project of the current folder is used. From a folder without
  a project, it is a usage error that asks for `--project` (`get_decisions` also needs a project).
- A read command when the daemon does not run: it still works, because reads do not need the daemon.

## Requirements *(mandatory)*

### Functional Requirements

#### Manual record (issue #20)

- **FR-001**: The system MUST accept a manual record with: `text` (required, 1-2000 characters),
  `type` (`decision` or `note`, default `note`), `reason` (optional, up to 1000 characters, only for
  `decision`), `project` (optional slug) and `tags` (optional list of up to 10 short words).
- **FR-002**: The MCP server MUST offer a new tool `record_note` with the fields of FR-001. It MUST
  have a description and an input schema, like the other tools.
- **FR-003**: The CLI MUST offer `memortex note [flags] <text...>` with the flags `--decision`
  (sets the type), `--reason`, `--project`, `--tag` (repeatable) and `--json`. The text is the
  remaining arguments joined by spaces.
- **FR-004**: Neither the MCP server nor the CLI MUST write the database. Both MUST hand the record
  to the daemon by the same channel as `record_outcome`, and the daemon MUST store it.
- **FR-005**: All record text (text, reason, tags) MUST go through secret masking before it is
  stored, logged or returned.
- **FR-006**: The daemon MUST store a record as one card right away, without an LLM call. The card
  MUST have the given type, source kind `manual`, the project, the time of the call, the tags as
  keywords, and the same importance as outcome cards (higher than automatic cards).
- **FR-007**: A record with the same project, type and masked text as an earlier record MUST NOT make
  a new card. The answer MUST return the id of the existing card and say that it already existed.
- **FR-008**: A manual card MUST be searchable at once and MUST be linked to cards of the same
  project near in time by the existing link rule. A `decision` record MUST appear in
  `get_decisions` with its reason.
- **FR-009**: When no project is given, the record MUST get the project of the caller's current
  folder by the project rule of features 015-016; when the folder has no project, the record has no
  project.
- **FR-010**: When the daemon does not run, `record_note` and `note` MUST fail with a message that the
  daemon does not run and nothing was saved. Nothing MUST be stored in any other place.
- **FR-011**: A record over a limit of FR-001 MUST be refused with a message that names the field and
  the limit.

#### Memory CLI (issue #24)

- **FR-020**: The CLI MUST offer `decisions`, `recent` and `card <id>`. Each MUST return the same
  cards, in the same order and with the same fields, as the MCP tool it mirrors
  (`get_decisions`, `recent`, `get_card`) for the same arguments.
- **FR-021**: The MCP tool and its CLI command MUST use one shared implementation of the query and
  the answer data. Only the output format (MCP text, CLI text, JSON) MAY differ.
- **FR-022**: `decisions` MUST accept `--project`, `--module` and `--limit`; `recent` MUST accept
  `--project`, `--days` and `--limit`; each read command MUST accept `--json`. Defaults are the same
  as the defaults of the MCP tool.
- **FR-023**: With `--json`, standard output MUST hold exactly one valid JSON value. Without it, the
  output MUST be short aligned text that a person and an agent can read.
- **FR-024**: Read commands MUST open the store read-only, like `search` and `mcp` do today. They
  MUST NOT need a running daemon and MUST NOT write anything.
- **FR-025**: Errors MUST go to standard error with the exit codes of the CLI contract of feature 002
  (1 failure, 2 usage error).
- **FR-026**: The help text of `search` MUST no longer call it a debug command.
- **FR-027**: The CLI help MUST list the new commands with one-line summaries.

#### Documentation

- **FR-030**: `docs/` MUST have a page with an example Claude Code `SessionStart` hook that runs
  `decisions` for the current project and passes the output to the session. The page MUST say what
  happens when the store is missing or the project has no decisions.
- **FR-031**: The agent instructions that describe the MCP tools MUST name `record_note` and say
  when to use it and when to use `record_outcome`.

### Key Entities *(include if feature involves data)*

- **Manual record**: one `record_note` call or one `note` command; has the type, the text, the
  reason, the project, the tags, the call time and a content hash for duplicate checks. It becomes
  one card.
- **Manual source**: a source of kind `manual` that owns all manual records, so status, counts and
  links work as for other sources.
- **Memory query**: the shared description of a read (`decisions`, `recent`, `card`) and its answer
  data, used by both the MCP tool and the CLI command.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A recorded decision is found by search and by `get_decisions` within 2 seconds after
  the command ends.
- **SC-002**: For 20 fixture argument sets, each CLI read command returns the same card ids, in the
  same order, as its MCP tool: 20 of 20 match.
- **SC-003**: On a database of 10 000 cards, each read command ends in under 1 second from start to
  exit.
- **SC-004**: On the secret fixture set used by feature 003, 0 secrets reach the database, the logs
  or the answers through `record_note` or `note`.
- **SC-005**: Recording one decision costs 0 LLM calls.
- **SC-006**: With the example hook from the docs, a new Claude Code session in a known project
  shows the past decisions of that project without any user action.

## Assumptions

- `record_note` is a new tool, not an extra mode of `record_outcome`. Reason: `record_outcome` needs
  a summary of a whole implementation; a short fact needs only one text. The two tools share the
  daemon channel and the masking.
- Reads go straight to the store in read-only mode, like the existing `search` command and the MCP
  server. Issue #24 suggested the local API, but FR-76 of the PRD is about the tray, TUI and panel;
  read-only store access lets a hook work also when the daemon is stopped, and it reuses the code of
  the MCP tools. Writes go through the daemon.
- The length limit (2000 characters) keeps the feature in scope of intent OOS-4: a short record, not
  a note editor. There is no command to edit or delete a manual record in this feature.
- The panel and the TUI show manual cards like other cards; no new screens are added.
- The PRD lists the MCP tools and the CLI commands (FR-10, FR-50); the PRD gets the new tool and
  commands in the same change.
- `search` keeps its current flags and output.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-5; SC-4, SC-5; OOS-4 (boundary for the record size)
- **PRD**: US-1, US-5; FR-10, FR-20, FR-46, FR-50, FR-53; NFR-05; §3.6
- **Deferred**: vector search (issue #22) → postponed, conflicts with intent OOS-2; edit or delete of
  manual records → not planned; decision contradictions (issue #21) → later feature
