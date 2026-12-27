# Feature Specification: MCP Server

**Feature Branch**: `006-mcp-server`

**Created**: 2026-11-06

**Status**: Draft

**Input**: User description: "MCP server over STDIO on the official Go SDK: tools search, get_card,
recent, about_me; profile from profile.md as pinned cards. Covers FR-50…FR-53."

## User Scenarios & Testing *(mandatory)*

The user of this feature is the owner of the machine (one person). Features 001–005 already collect
Claude Code sessions, turn them into search cards and keep them in the local database. This feature
gives these cards to any AI agent: the agent starts `memortex mcp` as a local tool server and
asks for cards with four tools. The feature also adds a hand-written profile file, so that a new
agent learns "who I am" with one call.

Terms used in this spec:

- **Agent**: an AI tool that the user connects to the brain, for example Claude Code, Claude
  Desktop, Codex or Cursor.
- **MCP host**: the program of the agent that starts the MCP server and talks to it.
- **MCP server**: the `memortex mcp` process. It talks to one MCP host over its standard input
  and output (STDIO) and only reads the database.
- **Tool**: one named operation that the agent can call: `search`, `get_card`, `recent`, `about_me`.
- **Card**: one search entry with a title, a summary, a type, a project, a date, exact facts
  ("atoms") and an id (from features 001 and 005).
- **Short card**: the compact form of a card in a tool answer: id, title, summary, type, project
  and date.
- **Full card**: the long form of one card: the short card plus atoms, keywords, importance,
  entities, related cards and the source reference.
- **Source reference**: the place a card came from: the source name, the record (for example the
  session id), the record title and the file path or URL of the original.
- **Profile file**: `profile.md`, a Markdown file that the user writes by hand about themself.
- **Profile card**: a pinned card of type `person` that the daemon builds from one section of the
  profile file. Pinned cards do not get older in search ranking.
- **Active project**: a project with at least one card in the last 30 days.

### User Story 1 - An agent finds past work with a natural-language query (Priority: P1)

As the user, I connect the brain to an agent once. Then the agent calls `search` with words in
Russian or English and gets a short list of my past decisions, fixed errors and project context.

**Why this priority**: This is the core value of the product (PRD US-1, intent G-1). Without the
`search` tool, agents cannot use the cards at all.

**Independent Test**: Fill a test database with known cards. Start the MCP server, call `search`
from a test MCP client and check the order, the fields and the size of the answer.

**Acceptance Scenarios**:

1. **Given** a database with cards about SQLite and Postgres, **When** the agent calls `search`
   with the query "why SQLite", **Then** the answer lists at most 8 short cards, best first,
   and the SQLite decision card is in it.
2. **Given** cards in two projects, **When** the agent calls `search` with `project` set to one
   project slug, **Then** the answer contains only cards of that project.
3. **Given** cards of several types, **When** the agent calls `search` with `type` set to
   `error_fix`, **Then** the answer contains only cards of that type.
4. **Given** 30 matching cards, **When** the agent calls `search` with `limit` 3, **Then** the
   answer contains exactly 3 short cards.
5. **Given** any database, **When** the agent calls `search` with a query of only special
   characters (for example `"(*`), **Then** the answer is an empty list with no error.
6. **Given** no matching cards, **When** the agent calls `search`, **Then** the answer says in
   plain words that nothing was found, so the agent does not invent results.

---

### User Story 2 - A new agent learns who I am with one call (Priority: P1)

As the user, in a new account or a new agent, I get "who I am and what I work on" with one call to
`about_me`. I do not explain my context again.

**Why this priority**: This is PRD US-2 and intent SC-4. It is the shortest path from "new agent"
to "agent knows me".

**Independent Test**: Write a test profile file with three sections and add cards in two projects
in the last 30 days. Run one sync of the daemon, then call `about_me` and check the answer.

**Acceptance Scenarios**:

1. **Given** a profile file with three `##` sections, **When** the daemon runs a sync, **Then**
   the database has three pinned profile cards of type `person`, one for each section.
2. **Given** these profile cards and cards in projects A and B in the last 30 days, **When** the
   agent calls `about_me`, **Then** the answer has the three profile cards first, then a summary
   of projects A and B.
3. **Given** the project summary in the `about_me` answer, **Then** each active project shows its
   slug, its name, the number of cards in the last 30 days, the date of the last card and the
   titles of up to 3 newest cards.
4. **Given** a project with its last card 40 days ago, **When** the agent calls `about_me`,
   **Then** that project is not in the summary.
5. **Given** no profile file, **When** the agent calls `about_me`, **Then** the answer still has
   the project summary and says in plain words that no profile exists and where to create it.

---

### User Story 3 - The agent opens one card in full (Priority: P1)

As the user, when a short card looks useful, the agent calls `get_card` with its id and gets the
exact facts and the place the card came from.

**Why this priority**: Short cards save context, but the agent often needs the exact command,
error text or decision. Without `get_card`, the `search` answer is a dead end.

**Independent Test**: Insert one card with atoms, entities, a related card and a session source.
Call `get_card` with its id and check every field of the full card.

**Acceptance Scenarios**:

1. **Given** a card with 4 atoms from a Claude Code session, **When** the agent calls
   `get_card` with its id, **Then** the answer has the short-card fields, all 4 atoms with their
   types, the keywords, the importance, the entities and the source reference.
2. **Given** a card with related cards, **When** the agent calls `get_card`, **Then** the answer
   lists up to 5 related cards as short cards with their ids.
3. **Given** an id that does not exist, **When** the agent calls `get_card`, **Then** the tool
   returns a clear "card not found: <id>" error, not an empty card.
4. **Given** an id that is not a positive whole number, **When** the agent calls `get_card`,
   **Then** the tool returns a clear input error.

---

### User Story 4 - The agent sees what I did recently (Priority: P2)

As the user, I ask the agent "what did I do last week in project Y". The agent calls `recent` and
gets the newest cards, without a search query.

**Why this priority**: It is the second type of control question in intent SC-4. Search needs
words; `recent` works when the user only knows the time and the project.

**Independent Test**: Insert cards with known dates in two projects. Call `recent` with and without
`project` and `days`, and check the order and the filter.

**Acceptance Scenarios**:

1. **Given** cards from the last 20 days, **When** the agent calls `recent` with no arguments,
   **Then** the answer lists short cards from the last 7 days, newest first, at most 8 cards.
2. **Given** cards in projects A and B, **When** the agent calls `recent` with `project` A and
   `days` 14, **Then** the answer lists only cards of project A from the last 14 days.
3. **Given** no cards in the period, **When** the agent calls `recent`, **Then** the answer says
   in plain words that there are no cards in the period.
4. **Given** `days` out of range (0, negative or more than 365), **When** the agent calls
   `recent`, **Then** the tool returns a clear input error with the allowed range.

---

### User Story 5 - I keep my profile in one file and edits arrive by themselves (Priority: P2)

As the user, I edit `profile.md` in any text editor. The daemon notices the change and updates the
profile cards. I never run a command for this.

**Why this priority**: The profile changes rarely, but stale profile cards give wrong answers to
every new agent. Intent G-3 says the system lives by itself.

**Independent Test**: Start with a profile of two sections and sync. Change one section, add one
section and remove one section, sync again, and check the profile cards.

**Acceptance Scenarios**:

1. **Given** profile cards from an earlier sync, **When** the user changes the text of one section
   and the daemon syncs, **Then** that profile card has the new text and the other cards stay the
   same, with the same ids.
2. **Given** profile cards from an earlier sync, **When** the user removes a section and the daemon
   syncs, **Then** the profile card of that section is gone.
3. **Given** a profile section that contains an API token, **When** the daemon syncs, **Then** the
   profile card contains `[REDACTED:<type>]` and not the token.
4. **Given** an unchanged profile file, **When** the daemon syncs, **Then** the profile cards and
   their dates do not change.
5. **Given** a profile file that is deleted, **When** the daemon syncs, **Then** the profile cards
   stay in the database and the daemon status shows a warning that the profile file is missing.

---

### User Story 6 - The server is safe and quiet next to the agent (Priority: P2)

As the user, I want the MCP server to start fast, never change my data, never break the protocol
and never show secrets.

**Why this priority**: The agent starts the server many times a day. A slow start, a noisy output
or a write conflict with the daemon breaks the agent session.

**Independent Test**: Start the MCP server while the daemon writes cards. Call every tool many
times and check that stdout carries only protocol messages and that the daemon writes do not fail.

**Acceptance Scenarios**:

1. **Given** a running daemon that writes cards, **When** the MCP server answers tool calls at the
   same time, **Then** neither process gets a "database is locked" error.
2. **Given** any tool call, **Then** the MCP server writes nothing to the database.
3. **Given** the MCP server runs, **Then** its standard output carries only protocol messages and
   its logs go to standard error.
4. **Given** no database yet (the daemon never ran), **When** the agent calls any tool, **Then**
   the tool returns a clear error that tells the user to start the daemon, and the server keeps
   running.
5. **Given** the MCP host closes the connection, **When** the input stream ends, **Then** the MCP
   server exits with code 0 within 2 seconds.

---

### Edge Cases

- A tool gets an unknown argument, a wrong type or a too long query (more than 1000 characters):
  the tool returns a clear input error and the server keeps running.
- `limit` is 0, negative or above the maximum (50): the tool returns an input error with the
  allowed range.
- `project` names a slug that does not exist: the answer is an empty list with a plain-words note,
  not an error.
- `type` is not one of the card types (note, decision, task, error_fix, howto, person, idea, run):
  the tool returns an input error that lists the allowed types.
- The database schema version is older or newer than the server expects: every tool returns a
  clear error that names both versions; the server never runs migrations.
- The daemon replaces a card while an agent reads it: the agent gets either the old or the new card,
  never a mix.
- The profile file is empty or has no `##` sections: the whole file (if not empty) becomes one
  profile card with the title "Profile"; an empty file gives no profile cards.
- The profile file has text before the first `##` heading: that text becomes a profile card with the
  title "Profile".
- Two profile sections have the same heading: each becomes its own card; the order in the file
  decides which card is which.
- The profile file is larger than 64 KB or is not valid UTF-8: the daemon keeps the old profile
  cards and shows a warning in the daemon status.
- A profile section is longer than the card limits: the daemon cuts the text at the limit and adds
  "…" at the end.
- Two agents run two MCP servers at the same time: both work; they share only the read-only
  database.
- The agent sends calls faster than the server answers: the server answers each call; slow calls do
  not block the protocol.
- A profile card appears in `search` like any other card, and the search filter `type=person` finds
  it.

## Requirements *(mandatory)*

### Functional Requirements

#### Server and protocol

- **FR-001**: The `memortex mcp` command MUST start an MCP server that talks over standard input
  and output (STDIO) and follows the MCP protocol of the official MCP Go SDK.
- **FR-002**: The server MUST offer exactly four tools: `search`, `get_card`, `recent` and
  `about_me`. Each tool MUST have a description and an input schema that tell the agent when and
  how to use it.
  *Superseded by feature 018 FR-001 (nine tools). FR-003 stays.*
- **FR-003**: The server MUST only read the database. It MUST open the database in read-only mode,
  MUST NOT run migrations and MUST NOT write any row.
- **FR-004**: Standard output MUST carry only protocol messages. Logs MUST go to standard error only.
  The server MUST NOT create or write the daemon log file.
- **FR-005**: The server MUST start and answer the protocol handshake even when the database is
  missing or has a wrong schema version. In these cases each tool call MUST return a clear error:
  for a missing database, the error MUST name the path and tell the user to start the daemon; for
  a wrong version, the error MUST name the found and the expected version.
- **FR-006**: A tool error (bad input, card not found, database problem) MUST come back as a tool
  error result with a plain-words message. It MUST NOT stop the server.
- **FR-007**: The server MUST exit with code 0 within 2 seconds after the input stream closes or the
  process gets a stop signal.
- **FR-008**: Every tool MUST work only on the `personal` namespace. The tools MUST NOT offer a
  namespace argument in this feature.
- **FR-009**: Text in tool answers comes from cards that were already redacted before storage. The
  server MUST NOT add collected text from any other place to an answer.

#### `search`

- **FR-010**: `search` MUST accept `query` (required text, 1–1000 characters), `project` (optional
  project slug), `type` (optional card type) and `limit` (optional whole number 1–50).
- **FR-011**: `search` MUST use the ranked search of feature 001 (BM25 with column weights,
  importance and freshness decay; pinned cards do not decay) with the given filters. It MUST NOT call
  an LLM or the network.
- **FR-012**: When `limit` is not given, `search` MUST return the number of cards in the
  `search.top_k` store setting (default 8).
- **FR-013**: `search` MUST return short cards in rank order. A query that has no searchable words
  MUST return an empty list without an error.

#### `get_card`

- **FR-020**: `get_card` MUST accept `id` (required positive whole number).
- **FR-021**: `get_card` MUST return the full card: the short-card fields, all atoms with their
  type and text, the keywords, the importance, the pinned flag, the entities (kind and display
  name), up to 5 related cards as short cards, and the source reference.
- **FR-022**: The source reference MUST contain the source name, the record kind and external id
  (for example the session id), the record title, and the file path or URL of the original when the
  database has one.
- **FR-023**: An unknown id MUST give the tool error "card not found: <id>".

#### `recent`

- **FR-030**: `recent` MUST accept `project` (optional project slug), `days` (optional whole number
  1–365, default 7) and `limit` (optional whole number 1–50, default 8).
- **FR-031**: `recent` MUST return short cards whose date is inside the last `days` days, newest
  first, filtered by `project` when given.

#### `about_me`

- **FR-040**: `about_me` MUST take no arguments.
- **FR-041**: `about_me` MUST return all profile cards first, in the order of the sections in the
  profile file, each with its title and full summary text.
- **FR-042**: `about_me` MUST then return a summary of active projects: projects with at least one
  card in the last 30 days, sorted by the date of the newest card, newest first. Each project MUST
  show its slug, name, the number of cards in the last 30 days, the date of the newest card and the
  titles and ids of up to 3 newest cards.
- **FR-043**: `about_me` MUST show at most 10 active projects.
- **FR-044**: When there are no profile cards, `about_me` MUST say so in plain words and name the
  profile file path that the daemon reads.

#### Answer format

- **FR-050**: Every short card in an answer MUST contain exactly: id, title, summary, type, project
  slug (empty when the card has no project) and date (calendar day of the card).
- **FR-051**: Each tool answer MUST give the agent both a compact text form, for reading, and a
  structured form with the same data, for programs.
- **FR-052**: A `search` answer with 8 short cards MUST stay under 2,000 tokens of text in typical
  use. Atoms, keywords and questions MUST NOT appear in `search`, `recent` or `about_me` answers.
- **FR-053**: Dates in answers MUST use the `YYYY-MM-DD` form.

#### Profile

- **FR-060**: The daemon (the `run` command) MUST read the profile file on each sync of the profile
  source and keep the profile cards in step with it. The MCP server MUST NOT read the profile file.
- **FR-061**: The profile file path MUST come from the `profile.path` store setting. When the
  setting is not set, the default path MUST be `profile.md` in the configuration folder (Windows:
  `%APPDATA%\memortex\profile.md`).
- **FR-062**: Each `##` section of the profile file MUST become one profile card: the heading is the
  title, the section text is the summary, the type is `person`, the card is pinned and the importance
  is the highest (3). Text before the first `##` heading MUST become a card with the title "Profile".
  Profile cards MUST NOT have a project.
- **FR-063**: The profile text MUST pass through the secret redaction of feature 003 before it goes
  into the database.
- **FR-064**: Building profile cards MUST NOT call an LLM. The section text also fills the card
  keywords, so `search` finds profile cards by their words.
- **FR-065**: When the profile file does not change (same content hash), the daemon MUST NOT change
  the profile cards. When one section changes, only its card MUST change; the card of the section at
  the same position MUST keep its id.
- **FR-066**: When a section disappears, its profile card MUST be removed. When the file disappears,
  the daemon MUST keep the existing profile cards and raise a `profile_missing` warning in the
  daemon status. The warning MUST go away when the file comes back.
- **FR-067**: When the file is larger than 64 KB or is not valid UTF-8, the daemon MUST keep the old
  profile cards and raise a `profile_invalid` warning in the daemon status.
- **FR-068**: The daemon MUST NOT create, change or delete the profile file.

### Key Entities

- **Tool call**: a request from the agent: the tool name and its arguments. It has no state; the
  server keeps nothing between calls.
- **Short card**: id, title, summary, type, project slug, date. The unit of every list answer.
- **Full card**: a short card plus atoms, keywords, importance, pinned flag, entities, related
  short cards and the source reference.
- **Source reference**: source name, record kind, external id, record title, path or URL.
- **Profile source**: the source of kind `manual` that stands for the profile file. It has one
  record; the record has one profile card per section.
- **Profile card**: a pinned `person` card, one per profile section, ordered by its position in the
  file.
- **Active project summary**: slug, name, card count in 30 days, newest card date, up to 3 newest
  card titles and ids.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: With 10,000 cards in the database, a `search` call returns its answer to the agent in
  100 ms or less in 95% of calls, without any network or LLM call.
- **SC-002**: An agent that the user connects for the first time gets the profile and the active
  projects with one `about_me` call; on a set of 5 control questions about the user's work, the
  agent answers at least 4 correctly from the first tool calls.
- **SC-003**: The MCP server is ready for the first tool call in 1 second or less after the MCP host
  starts it.
- **SC-004**: A `search` answer with 8 cards fits in 2,000 tokens or less of agent context.
- **SC-005**: In a test where the daemon writes 1,000 cards while an agent makes 1,000 tool calls,
  0 calls and 0 daemon writes fail because of the other process.
- **SC-006**: On the secret test set, 0 secrets from the profile file appear in the database or in
  any tool answer.
- **SC-007**: A change in the profile file shows in `about_me` after the next profile sync, at most
  one sync interval (15 minutes by default) later, without user action.

## Assumptions

- The user connects the agent by hand once, with the agent's own MCP settings (command
  `memortex mcp`). This feature documents the setting for Claude Code and Claude Desktop but does
  not edit agent settings.
- MCP over HTTP (PRD FR-54) is not part of this feature; it goes to feature 013.
- Only the `personal` namespace exists now (intent OOS-3), so the tools have no namespace argument.
- The default location of the profile file is the configuration folder, not a project repository.
  This answers the PRD §7 open question with a default; the user can change the path with the
  `profile.path` store setting.
- The profile sync runs inside the existing daemon scheduler as one more source with the default
  interval of 15 minutes.
- Related cards come from the links that feature 005 builds; this feature does not build new links.
- The "date" of a card is the date of its last source event (`occurred_at`), the same date that
  search freshness uses.
- The token budget in FR-052 and SC-004 is checked with a typical card (title up to 80 characters,
  summary up to 400 characters).
- One MCP server serves one MCP host. Many servers can run at the same time.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-5; SC-1, SC-4, SC-5; OOS-2, OOS-3
- **PRD**: US-1, US-2; FR-50, FR-51, FR-52, FR-53; FR-03, FR-05, FR-10, FR-20; NFR-01, NFR-05;
  §7 open question "where to keep profile.md"
- **Deferred**: FR-54 (MCP over HTTP) → feature 013; namespace `work` → after M2 (§6)
