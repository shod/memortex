# Feature Specification: Scope in MCP and Client Profiles

**Feature Branch**: `034-scope-mcp-profiles`

**Created**: 2026-11-29

**Status**: Draft

**Input**: User description: "Scope in MCP and client profiles for memortex: every MCP tool that
returns data takes an optional `scope` (`personal` | `team` | `all`) and returns a `scope` field on
every item; the default scope is in the config. A client profile has `max_scope` and
`default_scope`; the effective scope is the intersection of the requested scope and the ceiling,
and a parameter cannot widen it. An instance mode `team-only` indexes only allowlisted sources, so
personal data never enters its database. New tools: `explain_scope` (the scope of a source or an
item, the normalized origin and the matched rule or 'no match') and `list_sources` (a client with
the ceiling `team` does not see personal sources, even by name). The tray shows item counts per
scope, the allowlist state and the time of its last successful read. Out of scope: MCP over HTTP
and tokens (FR-54). Covers FR-94…FR-97, FR-50, FR-70; intent G-6, SC-8."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - An agent asks for team knowledge only (Priority: P1)

A user works in personal projects and in team repositories. Feature 030 already gives each item a
scope. Now the user's agent calls an MCP tool with `scope: team`, for example to prepare an answer
that the user will share with the team. The tool returns only `team` items. Each returned item
shows its scope, so the agent and the user can see where an answer comes from.

**Why this priority**: This is the first time scope reaches the agents. Without it, the split of
feature 030 is visible only in the CLI. It delivers G-6 at the MCP level and gives the control set
for SC-8.

**Independent Test**: Use the control set of feature 030 (personal and team sources with shared
words). Call every data tool with `scope: team` for the shared words. The test passes when 0
personal items come back, the team items are found, and every item has a `scope` field.

**Acceptance Scenarios**:

1. **Given** a control set with shared words, **When** an agent calls `search` with `scope: team`,
   **Then** the result has only `team` cards and each card has `scope: team`.
2. **Given** the same set, **When** an agent calls `search` with no `scope`, **Then** the tool uses
   the default scope from the config, and each card shows its own scope.
3. **Given** a personal card id, **When** an agent calls `get_card` with `scope: team`, **Then** the
   reply is the same "not found" reply as for an id that does not exist.
4. **Given** a team card that links to a personal card (related card or `superseded_by`), **When**
   an agent calls `get_card` with `scope: team`, **Then** the reply does not name the personal card.
5. **Given** an invalid value such as `scope: work`, **When** an agent calls a tool, **Then** the
   tool returns an input error that lists the allowed values and returns no items.

---

### User Story 2 - A client profile sets a ceiling that a call cannot widen (Priority: P1)

The user connects a second agent client that must see only team knowledge, for example an agent
that writes team documentation. The user gives this client a profile with `max_scope: team`. When
this client asks for `scope: all` or `scope: personal`, it still never gets a personal item. A
personal client without a profile works as before.

**Why this priority**: A parameter is a request, not a guarantee. An agent can forget it or ask for
too much. The ceiling makes G-6 a property of the connection, not of each call.

**Independent Test**: Configure a profile with `max_scope: team`. Start an MCP connection with this
profile. Call each data tool with each scope value. The test passes when no reply holds a personal
item, and a connection without a profile returns the same results as before this feature.

**Acceptance Scenarios**:

1. **Given** a connection with `max_scope: team`, **When** the agent calls `search` with
   `scope: all`, **Then** the effective scope is `team` and the reply says so.
2. **Given** a connection with `max_scope: team`, **When** the agent calls `search` with
   `scope: personal`, **Then** the tool returns an error that names the ceiling and returns no
   items.
3. **Given** a profile with `default_scope: team` and `max_scope: all`, **When** the agent calls a
   tool with no `scope`, **Then** the effective scope is `team`.
4. **Given** a connection that names a profile that does not exist, or a profile with an invalid
   value, **When** the MCP server starts, **Then** it does not serve any tool and writes an error
   that names the profile.
5. **Given** no profile and no new config keys, **When** an agent calls the tools, **Then** the
   results are the same as before this feature (intent SC-9).

---

### User Story 3 - A team-only instance never stores personal data (Priority: P1)

A team member runs a separate instance only for team knowledge (US-15). The member sets the
instance mode `team-only`. The daemon collects and indexes only sources that the allowlist names.
A personal session is not stored, not sent to the LLM and not counted as an item. Personal data
never enters the database of this instance.

**Why this priority**: Some team members want a hard wall, not a filter. A filter can have a bug; an
empty database cannot leak. This is the strongest form of G-6.

**Independent Test**: Start a `team-only` instance with a valid allowlist. Give it the control set.
After the sync, check the database directly: it holds 0 personal sessions, segments, cards,
entities and links, and 0 LLM calls were made for personal sessions.

**Acceptance Scenarios**:

1. **Given** a `team-only` instance with a valid allowlist, **When** the daemon collects a session in
   a repository that is not allowlisted, **Then** it skips the session, stores no text of it and
   makes no LLM call for it.
2. **Given** a `team-only` instance, **When** a team session also touched a personal file, **Then**
   the whole session is skipped, because feature 030 makes it `personal`.
3. **Given** a `team-only` instance, **When** an agent calls `record_note` or `record_outcome`,
   **Then** the tool refuses the write with a clear message and stores nothing.
4. **Given** a `team-only` instance with no valid allowlist, **When** the daemon runs, **Then** it
   indexes nothing new, shows a warning in `status` and in the tray, and keeps running.
5. **Given** a database that already holds personal items, **When** the user starts it in
   `team-only` mode, **Then** the daemon refuses to start in this mode and tells the user to use a
   new data folder.
6. **Given** a `team-only` instance with team items, **When** a source stops matching the allowlist
   (the rule is removed or the `origin` changes), **Then** in 5 minutes or less the items of that
   source are deleted from the database, and each deletion is recorded with the source, the reason
   and the time.

---

### User Story 4 - The agent explains why an item has its scope (Priority: P2)

A team member asks the agent: "Why is this repository not in team search?" The agent calls
`explain_scope` with the repository path, the `origin` URL or a card id. The tool answers with the
scope, the normalized origin and the allowlist rule that matched, or "no match". The agent can also
call `list_sources` to see all known sources with their scope.

**Why this priority**: Without an explanation, a wrong allowlist is hard to find. It helps the team
fix rules, but the safety of scope does not depend on it.

**Independent Test**: Index two repositories, one allowlisted. Call `explain_scope` for each by
path, by origin URL and by card id. Call `list_sources` with ceilings `all` and `team`. Check the
replies against the allowlist.

**Acceptance Scenarios**:

1. **Given** an allowlisted repository, **When** an agent calls `explain_scope` with its path,
   **Then** the reply has `scope: team`, the normalized origin and the matched pattern.
2. **Given** a repository that is not allowlisted, **When** a client with the ceiling `all` calls
   `explain_scope`, **Then** the reply has `scope: personal`, the normalized origin and "no match".
3. **Given** a card made from several sources, **When** an agent calls `explain_scope` with the card
   id, **Then** the reply names the scope and the reason (for example "strictest scope of its
   sources").
4. **Given** a client with the ceiling `team`, **When** it calls `explain_scope` for a personal
   source or a personal item, **Then** the reply says only "not in team scope". It shows no path,
   no origin and no item details.
5. **Given** a client with the ceiling `team`, **When** it calls `list_sources`, **Then** the reply
   holds only team sources. Personal sources do not appear, not even by name or by count.
6. **Given** an invalid or missing allowlist, **When** an agent calls `explain_scope` or
   `list_sources`, **Then** the reply shows the allowlist warning and treats every source as
   `personal`.

---

### User Story 5 - The tray shows the scope state (Priority: P3)

The user looks at the tray icon. The tooltip shows the number of cards per scope, the allowlist
state (not configured, valid, or a warning) and the time of the last successful allowlist read. A
broken allowlist turns the icon to the warning state.

**Why this priority**: It is a quick check. The same facts are already in `status` (feature 030),
so this is convenience.

**Independent Test**: Run the tray against a daemon with a valid bundle, then break `sources.yaml`.
Check the tooltip text and the icon state in each case.

**Acceptance Scenarios**:

1. **Given** a valid allowlist, **When** the user opens the tooltip, **Then** it shows the counts of
   `personal` and `team` cards, "allowlist valid" and the time of the last successful read.
2. **Given** an invalid allowlist, **When** the tray updates, **Then** the icon shows the warning
   state and the tooltip names the allowlist problem.
3. **Given** no bundle, **When** the user opens the tooltip, **Then** it shows no allowlist warning
   and the icon state is the same as before this feature.
4. **Given** a `team-only` instance, **When** the user opens the tooltip, **Then** it shows the mode
   `team-only`.

---

### Edge Cases

- A profile has `default_scope` wider than its `max_scope` (for example `all` and `team`): the
  profile is invalid, and the MCP server does not start with it (fail closed).
- A request for `personal` under the ceiling `team` has an empty intersection: the tool returns an
  error, not an empty list, so the agent does not think there is no data.
- `about_me` under the scope `team`: the personal profile is not returned; the active projects come
  only from team items.
- `get_project_summary` for a project that has only personal items, under the scope `team`: the
  same reply as for an unknown project.
- `find_similar_features` and `get_decisions` group or list items from several projects: each item
  is checked; a group with no allowed items is not shown.
- `rate_card` on a card outside the effective scope: the same "not found" reply as for an unknown
  id; no mark is stored.
- `list_due` already takes `scope` (feature 033): it now also obeys the profile ceiling.
- Usage statistics and error replies must not name personal items to a client with the ceiling
  `team`.
- The allowlist changes while a connection is open: the next call uses the new scope of each item;
  the profile ceiling does not change.
- The tray cannot reach the daemon: the tooltip shows the "daemon not available" state as before; it
  does not show old counts as current.
- A `team-only` instance with a manual note command from the CLI: the same refusal as in MCP.
- A `team-only` instance and the profile card (`profile.md`): it is personal, so it is not indexed.

## Requirements *(mandatory)*

### Functional Requirements

#### Scope parameter and scope field

- **FR-001**: Each MCP tool that returns indexed data MUST accept an optional `scope` with the
  values `personal`, `team` or `all`. These tools are `search`, `search_context`, `get_card`,
  `recent`, `about_me`, `get_project_summary`, `find_similar_features`, `get_decisions`,
  `list_due`, `explain_scope` and `list_sources`.
- **FR-002**: Each returned item (card, card in a group, related card, due item, source) MUST have a
  `scope` field with its own scope.
- **FR-003**: Each reply of a data tool MUST state the effective scope that the tool used.
- **FR-004**: A `scope` value outside the three allowed values MUST give an input error that lists
  the allowed values. The tool MUST return no items.
- **FR-005**: The config MUST have an instance default scope for MCP. When the config does not set
  it, the default MUST be `all`, so the results stay the same as before this feature.

#### Client profiles

- **FR-006**: The config MUST allow named client profiles. Each profile has `max_scope` and
  `default_scope`, each with the values `personal`, `team` or `all`.
- **FR-007**: An MCP connection MUST be able to name one profile when the client starts the MCP
  server. A connection that names no profile MUST use the built-in default profile:
  `max_scope: all` and the instance default scope from FR-005.
- **FR-008**: The effective scope MUST be the intersection of the requested scope (or the profile
  `default_scope` when the call has no `scope`) and the profile `max_scope`. `all` means
  `personal` and `team`.
- **FR-009**: No tool parameter MAY widen the effective scope above `max_scope`.
- **FR-010**: When the intersection is empty, the tool MUST return an error that names the ceiling
  and MUST return no items.
- **FR-011**: When a connection names an unknown profile, or a profile is invalid (unknown value,
  or `default_scope` wider than `max_scope`), the MCP server MUST NOT serve any tool. It MUST write
  an error that names the profile and the problem.
- **FR-012**: The profile ceiling MUST apply to every tool, also to the write tools: `rate_card` on
  an item outside the effective scope MUST give the "not found" reply.

#### No leaks outside the effective scope

- **FR-013**: An item outside the effective scope MUST look the same as an item that does not
  exist: the same reply, with no id, title, path, project name or count of hidden items.
- **FR-014**: Links from an allowed item to a hidden item (related cards, `superseded_by`,
  contradictions, sources) MUST be left out of the reply.
- **FR-015**: Under the scope `team`, `about_me` MUST NOT return the personal profile, and its
  active project list MUST come only from team items.
- **FR-016**: Under the scope `team`, a project, a group or a source with no team items MUST NOT
  appear in any reply.
- **FR-017**: When the allowlist is missing or invalid, every item MUST be treated as `personal` in
  all tools (feature 030, FR-017), and each reply under the scope `team` MUST carry the allowlist
  warning.

#### Team-only instance mode

- **FR-018**: The config MUST have an instance mode with the values `normal` (default) and
  `team-only`.
- **FR-019**: In `team-only` mode, the daemon MUST collect, store and send to the LLM only items of
  the scope `team`. A personal session, segment, card, entity or link MUST NOT enter the database.
- **FR-020**: In `team-only` mode, the scope decision MUST happen before any text of the item is
  stored or sent to the LLM.
- **FR-021**: In `team-only` mode, the writes that make personal items (`record_note`,
  `record_outcome`, the CLI note commands, the profile card, the card exchange import) MUST be
  refused with a clear message. Nothing MUST be stored.
- **FR-022**: In `team-only` mode without a valid allowlist, the daemon MUST index nothing new, MUST
  show a warning in `status` and in the tray, and MUST keep running.
- **FR-023**: The daemon MUST refuse to start in `team-only` mode when its database holds any
  personal item. The message MUST tell the user to use a new data folder.
- **FR-024**: In `team-only` mode, when a source stops matching a valid allowlist, the daemon MUST
  delete the items of that source in 5 minutes or less. It MUST record each deletion with the
  source, the reason and the time, in the database and in the log.
- **FR-025**: In `team-only` mode, a missing or invalid allowlist MUST NOT delete items. All items
  MUST be hidden from every query until the allowlist is valid again.

#### New tools

- **FR-026**: The MCP tool `explain_scope` MUST accept one of: a local path, a repository URL, or an
  item id. It MUST return the scope, the normalized origin (for a repository), and the matched
  allowlist rule or "no match". For a derived item, it MUST return the reason (the strictest scope
  of its sources).
- **FR-027**: Under the ceiling `team`, `explain_scope` for a personal source or item MUST reply only
  "not in team scope", with no path, origin or item details.
- **FR-028**: The MCP tool `list_sources` MUST list the known sources (repositories and folders) with
  their scope, the matched rule and the number of items. It MUST list only sources inside the
  effective scope. Under the ceiling `team`, personal sources MUST NOT appear, not even by name or in
  a total count.
- **FR-029**: `list_sources` MUST accept a limit, with a default and a maximum, so the reply stays
  small.
- **FR-030**: The MCP tool list MUST grow from twelve to fourteen tools. The tool descriptions MUST
  explain the `scope` parameter in short words.

#### Tray

- **FR-031**: The tray tooltip MUST show the number of cards per scope (the items that agents
  see), the allowlist state (not configured, valid, or a warning) and the time of the last
  successful allowlist read.
- **FR-032**: An allowlist warning MUST put the tray icon in the warning state.
- **FR-033**: In `team-only` mode, the tooltip MUST show the mode.
- **FR-034**: The tray MUST get these facts only through the local API.

#### Privacy and speed

- **FR-035**: Text from the bundle or from collected files that goes into error replies, warnings or
  the log MUST pass through the secret masking first.
- **FR-036**: Search with the effective scope MUST keep the search speed target (top 8 cards in
  100 ms or less on 10,000 cards).

### Key Entities

- **Scope value**: `personal`, `team` or `all` (both). Items have only `personal` or `team`.
- **Effective scope**: The scope that a call really uses: the requested scope (or the profile
  default) cut by the profile ceiling.
- **Client profile**: A named entry in the config with `max_scope` (the ceiling) and
  `default_scope`. One MCP connection uses one profile. It is not the card prompt profile of
  feature 032.
- **Instance mode**: `normal` or `team-only`. It applies to the whole instance and its database.
- **Source**: A repository (by its normalized origin) or an allowlist folder, with its scope and
  the matched rule.
- **Scope explanation**: The reply of `explain_scope`: scope, normalized origin, matched rule or
  "no match", and the reason for a derived item.
- **Deletion record**: In `team-only` mode, one entry per deleted source: source, reason, time.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On the control set with shared words, every data tool called with the effective scope
  `team` returns 0 personal items (intent SC-8, NFR-09).
- **SC-002**: A connection with the ceiling `team` returns 0 personal items for 100% of the tested
  calls, with every scope value and every data tool.
- **SC-003**: A `team-only` instance that gets the control set holds 0 personal items in its
  database and makes 0 LLM calls for personal sessions.
- **SC-004**: With no profile and no new config keys, a fixed set of MCP calls gives the same
  results as before this feature (intent SC-9).
- **SC-005**: A client with the ceiling `team` cannot find the name, path or count of any personal
  source through `explain_scope`, `list_sources`, errors or "not found" replies.
- **SC-006**: In `team-only` mode, the items of a source that stops matching the allowlist are gone
  in 5 minutes or less, with one deletion record per source.
- **SC-007**: Top-8 search with the effective scope takes 100 ms or less on 10,000 cards.
- **SC-008**: The tray tooltip shows the scope counts and the allowlist state within one tray update
  after a change.

## Assumptions

- Feature 030 gives each item its scope, the allowlist, the recompute and the scope change records.
  This feature only uses them.
- MCP runs over STDIO. Each client starts its own MCP server process, so the profile is chosen when
  the client starts it (for example by an argument in the client's MCP config). MCP over HTTP and
  tokens (FR-54) are out of scope.
- The profile choice is local and trusted: the user writes the client config on their own machine.
  The ceiling protects against agent mistakes, not against the machine owner.
- Client profiles live in the local config. The settings bundle does not define client profiles in
  this feature, because the local config cannot widen scope (FR-88) and a bundle profile is not
  needed yet.
- The local API, the panel, the TUI and the CLI are tools of the machine owner. They keep the scope
  filter of feature 030 and do not get client profiles.
- In `team-only` mode, a source that stops matching a valid allowlist is a decision of the team, so
  its items are deleted. A missing or broken allowlist is a failure, not a decision, so the items
  are only hidden. This keeps "personal data never in the database" without data loss after a
  typo.
- A database with personal items is not converted to `team-only` mode automatically. A mass
  deletion on a mode switch is too risky.
- Manual notes, outcomes and profile cards stay `personal` (feature 030, FR-016). So they are not
  possible in a `team-only` instance until a later feature adds team notes.
- Brain sync, card exchange and the Obsidian export do not change in normal mode. In `team-only`
  mode, the card exchange import is off, because imported cards are `personal` (feature 030,
  FR-016).
- In `team-only` mode, the daemon does not read again a session that it skipped as personal. When a
  source is added to the allowlist later, the instance gets only the sessions that it reads after
  the change.
- The `list_due` scope parameter of feature 033 keeps its meaning; this feature adds the ceiling.

## Traceability *(shod-speckit)*

- **Intent**: G-6; SC-8, SC-9
- **PRD**: US-11, US-15; FR-94, FR-95, FR-96, FR-97; FR-50 (tool list grows to fourteen); FR-70
  (tray tooltip and warning state); NFR-09; NFR-01 (search speed with the scope); FR-20 (masking)
- **Deferred**: FR-54 (MCP over HTTP and tokens) → feature 013; team notes in a `team-only`
  instance, client profiles in the settings bundle, and scope in brain sync and card exchange
  (FR-84) → backlog issue #62
