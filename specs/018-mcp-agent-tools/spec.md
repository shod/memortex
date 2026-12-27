# Feature Specification: MCP Agent Tools

**Feature Branch**: `018-mcp-agent-tools`

**Created**: 2026-11-11

**Status**: Draft

**Input**: User description: "Add MCP tools that the stargazer project rules (stargazer/memortex.md)
expect but the server does not have. Today spec 006 allows exactly four tools (search, get_card,
recent, about_me); this feature changes FR-002. New tools: 1. get_project_summary(project) — stack,
current state, agreements and latest work of one project (about_me covers all projects and the
profile, not one project in depth). 2. get_decisions(project, module?) — decision cards for a project
or module, with reasons and rejected options. 3. find_similar_features(query, exclude_project?) —
similar features or fixes in OTHER projects. 4. search_context — decide: a new tool, or an
alias/extension of search (same FTS/BM25). 5. record_outcome(project, summary, decisions, rejected,
problems, tags) — the agent writes a feature outcome into the brain. Today the brain only ingests
sessions; this is the first write path. Decide how a written outcome relates to auto-ingested session
cards (duplicates, type, source). Context: in stargazer feature 031 the agent could not follow
memortex.md because these tool names do not exist; one search failed and nobody noticed."

## Clarifications

### Session 2026-11-11

- Q: What happens to `record_outcome` when the daemon does not run? → A: A clear tool error; nothing
  is stored; no inbox file.
- Q: Where does the user see failed MCP tool calls? → A: The MCP server reports them to the daemon;
  `status`, the TUI and the tray show the 24-hour count and the last error; stderr only when the
  daemon does not run.

## User Scenarios & Testing *(mandatory)*

The user is the owner of the machine (one person). Their projects carry a rules file for agents
(example: `stargazer/memortex.md`). The rules tell the agent to call five brain tools in the Spec
Kit flow: at specify (`get_project_summary`, `search_context`, `find_similar_features`), at plan
(`get_decisions`) and after implementation (`record_outcome`). The MCP server of feature 006 has only
`search`, `get_card`, `recent` and `about_me`. In stargazer feature 031 the agent could not follow the
rules, one search failed, and nobody saw it.

This feature adds the five tools. Four of them only read. `record_outcome` is the first path where an
agent writes knowledge into the brain on purpose. The daemon stays the only writer of the database
(constitution IV), and the written text goes through secret masking (constitution II).

### User Story 1 - The agent gets project context at the specify stage (Priority: P1)

At the start of a new feature, the agent calls `get_project_summary` for the current project, then
`search_context` with 2-3 queries, then `find_similar_features`. It gets a short, sourced context and
puts it in the spec section "Context from memortex".

**Why this priority**: This is the first step of the rules file and the step that failed in
stargazer 031. Read tools carry no risk to the data.

**Independent Test**: On a fixture database with two projects, call the three tools from an MCP test
client. Check that each answer is compact, has card ids and dates, and that the summary and the
similar features follow the rules below.

**Acceptance Scenarios**:

1. **Given** project `stargazer` has cards, **When** the agent calls `get_project_summary(project:
   "stargazer")`, **Then** it gets one answer with: the project name and path, the active period, the
   main technologies, the pinned and decision cards that act as agreements, and the latest work
   (newest cards and recorded outcomes), each item with a card id.
2. **Given** an unknown project slug, **When** the agent calls `get_project_summary`, **Then** it gets
   a tool error that lists the known project slugs closest to the input.
3. **Given** cards exist, **When** the agent calls `search_context(query, project?, type?, limit?)`,
   **Then** it gets the same result as `search` with the same arguments.
4. **Given** project `stargazer` and other projects have cards about "login", **When** the agent calls
   `find_similar_features(query: "login", exclude_project: "stargazer")`, **Then** it gets only cards
   of other projects, grouped by project, at most 7 cards in total.
5. **Given** the agent calls `find_similar_features` without `exclude_project` from a session in
   `C:\Projects\stargazer`, **When** the server knows its working folder, **Then** the project of that
   folder is excluded by default.

---

### User Story 2 - The agent checks past decisions at the plan stage (Priority: P2)

At plan time the agent calls `get_decisions(project, module?)`. It gets the decisions of the project
(or of one module) with the reason and the rejected options, newest first, so it does not propose a
rejected option again without a new reason.

**Why this priority**: Decisions with reasons are the highest-value cards for planning; the rules
file depends on them. It needs story 1's project lookup but no write path.

**Independent Test**: On a fixture database with decision cards and decision atoms in two modules,
call `get_decisions` with and without `module`, and check the filter, the order and the fields.

**Acceptance Scenarios**:

1. **Given** project `stargazer` has decision cards and cards with decision atoms, **When** the agent
   calls `get_decisions(project: "stargazer")`, **Then** it gets the decisions newest first; each item
   has the card id, the date, the decision text, the reason and the rejected options when the card has
   them, and the source (session, git, or recorded outcome).
2. **Given** decisions about modules `auth` and `payments`, **When** the agent calls
   `get_decisions(project: "stargazer", module: "auth")`, **Then** it gets only the decisions that
   name `auth` in the title, keywords, entities or atoms.
3. **Given** a project with no decisions, **When** the agent calls `get_decisions`, **Then** it gets
   an empty list and the plain text "no recorded decisions for <project>", not an error.

---

### User Story 3 - The agent records the outcome of a feature (Priority: P3)

After implementation the agent calls `record_outcome(project, summary, decisions, rejected,
problems, tags)`. The outcome becomes searchable cards in the brain, and later
`get_project_summary`, `get_decisions` and `search_context` return it.

**Why this priority**: It closes the loop of the rules file, but it is the first write path and needs
the most care (single writer, masking, duplicates with session cards).

**Independent Test**: Call `record_outcome` with a fixture outcome that has two decisions, one
rejected option, one problem and a fake token. Check that the outcome becomes searchable, that the
token is masked, and that the same call again does not make a second copy.

**Acceptance Scenarios**:

1. **Given** the daemon runs, **When** the agent calls `record_outcome` with valid fields, **Then** the
   tool answers with the id of the new outcome card and the ids of its decision cards, and
   `search_context` finds them.
2. **Given** the outcome text contains a token, **When** the outcome is stored, **Then** the stored
   text has `[REDACTED:<type>]` and no token.
3. **Given** the same project and the same summary were recorded before, **When** the agent calls
   `record_outcome` again with the same content, **Then** no new card appears and the answer names the
   existing card.
4. **Given** the session that called `record_outcome` is later collected by the Claude Code
   collector, **When** its cards are made, **Then** the recorded outcome cards stay, are linked to the
   session cards of the same project and time, and rank above the session cards for the same query.
5. **Given** the daemon does not run, **When** the agent calls `record_outcome`, **Then** the tool
   returns the error "the brain daemon does not run; start it. The outcome was not saved", and
   nothing is stored.

---

### User Story 4 - A failed brain call is noticed (Priority: P4)

When a tool call fails (unknown tool name, bad argument, database problem), the agent gets a clear
error with the next step, and the user can see later that calls failed.

**Why this priority**: In stargazer 031 a search failed and nobody noticed. The new tools must not
fail in silence.

**Independent Test**: Call an unknown tool, a tool with a bad argument and a tool with the database
missing; check each error text, then check where the user sees the failures.

**Acceptance Scenarios**:

1. **Given** the agent calls a tool name that does not exist (for example an old name from a rules
   file), **When** the server answers, **Then** the error names the available tools.
2. **Given** a tool call fails while the daemon runs, **When** the user runs `memortex status` or
   opens the TUI or the tray, **Then** they see the number of failed MCP calls in the last 24 hours
   and the last error (tool name, time, error text).
3. **Given** a tool call fails while the daemon does not run, **When** the server answers, **Then**
   the error goes to the MCP server log on standard error only.

---

### Edge Cases

- `get_project_summary` for a project with no cards in the last 30 days: the summary still shows the
  agreements and the last known work with its date.
- A project slug in a different case (`Stargazer`): the lookup is case-insensitive.
- `module` matches nothing: an empty list with the plain text, not an error.
- `find_similar_features` where all matches are in the excluded project: an empty list with the text
  "no similar work in other projects".
- `record_outcome` with an empty `summary`, more than 20 decisions, or a field over the length limit:
  a tool error that names the field and the limit; nothing is stored.
- `record_outcome` for a project slug the brain does not know yet: the project is created, as the
  collector does for a new working folder.
- `record_outcome` while the daemon is paused: the outcome is still stored (pause stops collection and
  card runs, not direct writes).
- Two agents call `record_outcome` at the same time: both are stored, in order.
- A recorded outcome that later turns out wrong: a new outcome for the same project supersedes it in
  `get_project_summary` (newest first); nothing is deleted.

## Requirements *(mandatory)*

### Functional Requirements

#### Tool set (changes feature 006 FR-002)

- **FR-001**: The MCP server MUST offer nine tools: the four of feature 006 (`search`, `get_card`,
  `recent`, `about_me`) and `get_project_summary`, `get_decisions`, `find_similar_features`,
  `search_context` and `record_outcome`. Each tool MUST have a description and an input schema that
  tell the agent when to use it (stage of the work) and how.
- **FR-002**: `search_context` MUST be an alias of `search`: the same arguments (`query`, `project`,
  `type`, `limit`), the same ranked search of feature 001, the same answer. It exists so rules files
  that use this name work.
- **FR-003**: The four read tools of this feature MUST NOT call an LLM or the network, and MUST answer
  in under 200 ms on a database of 10 000 cards. `search_context` is `search`, so it keeps the
  limit of intent SC-1 (100 ms). The other three tools read more data than one search (summary,
  decision atoms, project groups), so they get 200 ms.
- **FR-004**: Every answer MUST be compact: each item has a card id, title, short text, project,
  date and type, so the agent can fetch details with `get_card`. The new tools return at most 7
  items by default; `search_context` keeps the default of `search` (setting `search.top_k`, PRD FR-53).

#### `get_project_summary`

- **FR-010**: `get_project_summary` MUST accept `project` (required slug, case-insensitive).
- **FR-011**: The answer MUST contain, built from stored data only: the project name, slug and local
  path; the first and last activity dates and the number of cards; the main technologies (the most
  frequent technology entities of the project's cards, at most 10); the agreements (pinned cards and
  the newest decision cards of the project, at most 7); the latest work (the newest cards and
  recorded outcomes of the last 30 days, at most 7).
- **FR-012**: An unknown project MUST give a tool error that lists up to 5 known slugs closest to the
  input.

#### `get_decisions`

- **FR-020**: `get_decisions` MUST accept `project` (required slug) and `module` (optional text,
  1-100 characters), and `limit` (optional, 1-50, default 7).
- **FR-021**: The answer MUST list decisions of the project newest first: cards of type `decision`,
  decision atoms of other cards, and the decisions of recorded outcomes. Each item MUST have the card
  id, date, decision text, the reason and the rejected options when the source has them, and the
  source kind (session, git, outcome).
- **FR-022**: With `module`, the answer MUST keep only decisions whose card title, keywords, entities
  or atom text contain the module name (whole word, case-insensitive).

#### `find_similar_features`

- **FR-030**: `find_similar_features` MUST accept `query` (required, 1-1000 characters),
  `exclude_project` (optional slug) and `limit` (optional, 1-20, default 7).
- **FR-031**: It MUST use the ranked search of feature 001 restricted to the card types `task`,
  `error_fix`, `decision`, `run` and `outcome`, and MUST NOT return cards of the excluded project.
- **FR-032**: When `exclude_project` is not given, the server MUST exclude the project of its own
  working folder, found by the project rule of features 015-016; if that folder has no project,
  nothing is excluded.
- **FR-033**: The answer MUST group the cards by project, best project first.

#### `record_outcome`

- **FR-040**: `record_outcome` MUST accept `project` (required slug), `summary` (required, 1-2000
  characters), `decisions` (optional list of up to 20 items, each a text with an optional reason),
  `rejected` (optional list of up to 20 items, each an option with an optional reason), `problems`
  (optional list of up to 20 items, each a problem with an optional fix) and `tags` (optional list of
  up to 20 short words, for example `module:auth`, `type:feature`).
- **FR-041**: The MCP server MUST NOT write the database (feature 006 FR-003 stays). It MUST hand the
  outcome to the daemon, and the daemon MUST store it (constitution IV).
- **FR-042**: All outcome text MUST go through secret masking before it is stored, logged or sent
  anywhere (constitution II).
- **FR-043**: The daemon MUST store an outcome as cards right away, without an LLM call: one card of
  the new type `outcome` (summary, problems, rejected options, tags as keywords) and one card of type
  `decision` per decision (text, reason, and the rejected options of the same call). The cards MUST
  have the source kind `outcome`, the project, the time of the call, and a higher importance than
  automatic cards.
- **FR-044**: A call with the same project and the same masked content as an earlier outcome MUST NOT
  make new cards; the answer MUST return the ids of the existing cards.
- **FR-045**: Outcome cards MUST be linked to the cards of the same project near in time (the link
  rule of feature 005); they MUST NOT replace or delete session cards.
- **FR-046**: The answer MUST return the ids of the new or existing cards.
- **FR-047**: When the daemon does not run, `record_outcome` MUST return a tool error that says the
  daemon does not run and the outcome was not saved. The server MUST NOT store the outcome in any
  other place.

#### Errors and visibility

- **FR-050**: A call of an unknown tool name MUST return an error that lists the available tools.
- **FR-051**: Each tool error MUST say in plain words what failed and what the agent can do next
  (for example "start the daemon" or "use one of these project slugs").
- **FR-052**: The MCP server MUST report each failed tool call (tool name, time, masked error text,
  no tool arguments) to the daemon by the same channel as `record_outcome`. The daemon MUST keep the
  count of the last 24 hours and the last error, and `memortex status`, the local API status and
  the clients MUST show them. When the daemon does not run, the error goes to standard error only.

### Key Entities *(include if feature involves data)*

- **Project summary**: a read-only view of one project built from the project row, its cards and
  their entities; not stored.
- **Decision item**: one decision taken from a decision card, a decision atom or an outcome; has the
  text, the reason, the rejected options, the date, the card id and the source kind.
- **Outcome**: one `record_outcome` call; has the project, the summary, the decisions, the rejected
  options, the problems, the tags, the call time and a content hash for duplicate checks. It becomes
  one `outcome` card plus one `decision` card per decision.
- **Outcome source**: a source of kind `outcome` that owns all recorded outcomes, so status, counts
  and links work as for other sources.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: An agent that follows `stargazer/memortex.md` from start to end makes 0 calls to a
  tool name the server does not have.
- **SC-002**: On a database of 10 000 cards, `search_context` answers in under 100 ms and each of
  the other three read tools answers in under 200 ms.
- **SC-003**: A recorded outcome is found by `search_context` within 5 seconds after the call.
- **SC-004**: On the secret test set placed in outcome fields, 0 secrets reach the database.
- **SC-005**: Recording the same outcome twice gives 0 new cards the second time.
- **SC-006**: In a re-run of the stargazer 031 flow, every failed brain call is visible to the user
  as defined in FR-052.
- **SC-007**: A recorded outcome costs 0 LLM calls.

## Assumptions

- The tool names and argument names follow `stargazer/memortex.md`, so existing rules files work
  without edits.
- "Module" is free text matched against card text; the brain has no module registry.
- Session cards may hold the same decision as a recorded outcome. Both stay: the outcome card is the
  short authoritative record (higher importance), the session cards keep the history. No automatic
  merge in this feature.
- Automatic cards have no separate "rejected options" field today; `get_decisions` shows them only
  when the card text or a recorded outcome has them.
- The `outcome` card type is new; the card model (feature 005) gets the type without other changes.
- Outcome cards are created directly by the daemon from structured input; this does not conflict
  with intent OOS-4, because the agent writes them, not the user by hand.
- Vector search (mentioned in the rules file) stays out of scope (intent OOS-2).

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3, G-4, G-5; SC-1, SC-4, SC-5
- **PRD**: US-1; FR-50 (tool set extended), FR-53; FR-20 (masking); FR-60 (local API as the write
  channel); §5 — row 018 is added by this feature
- **Deferred**: vector or semantic search (intent OOS-2) — none planned; merge of outcome and session
  cards — none planned yet; MCP over HTTP (FR-54) → feature 013
