# Feature Specification: Storage and Search

**Feature Branch**: `001-storage-search`

**Created**: 2026-11-04

**Status**: Draft

**Input**: User description: "docs/prd.md" — feature 001 from PRD §5: local storage for memortex
(schema from docs/design/schema.sql with versioned migrations), repository layer, ranked search per
docs/design/search.sql (column weights, importance, freshness decay), conversion of RU/EN user text
into a safe search expression, search filters. Covers FR-01…FR-06, NFR-01, NFR-05.

## Clarifications

### Session 2026-11-04

- Q: Which version number does the first store structure from `docs/design/schema.sql` get (the
  file header said "v1, draft", PRD FR-01 said "v2")? → A: Version 1. "v2" was the design
  revision; the schema header and PRD FR-01 are corrected.
- Q: Does the daemon back up the store file before a structure upgrade? → A: Yes. Before each
  upgrade of an existing store it saves a copy next to the store with the old version number in the
  file name and keeps the 3 newest copies. A new empty store gets no copy.

## User Scenarios & Testing *(mandatory)*

The direct users of this feature are the other parts of the daemon (collector, card generator, MCP
server, local API) and, through them, the AI agent that asks for context. The human user sees the
result only as "the agent found the right card fast".

### User Story 1 - Find the right cards for a natural-language question (Priority: P1)

An AI agent asks a question in Russian or English, for example "ошибки клубного бота" (Russian: "club bot errors") or "sqlite
migration decision". The system returns the most relevant cards in a ranked list. Each result has
the card title, summary, type, project, date and an identifier to open the full card.

**Why this priority**: Search is the core value of the product (G-1). Without it, stored cards are
useless to the agent.

**Independent Test**: Load a fixed set of fixture cards into an empty store. Run a list of control
queries. Check that the expected card is in the top results for each query.

**Acceptance Scenarios**:

1. **Given** a store with a card titled "Fix login timeout in club bot", **When** the agent searches
   "club bot errors", **Then** this card is in the top 8 results.
2. **Given** a store with a Russian card that contains the word "авторизация" (Russian: "authorization"), **When** the agent
   searches "авториз" (a Russian word prefix), **Then** the card is found by word prefix.
3. **Given** two cards that match the query equally, one with a match in the title and one with a
   match only in the atoms text, **When** the agent searches, **Then** the card with the title match
   ranks higher.
4. **Given** two equal cards, one 10 days old and one 400 days old, **When** the agent searches,
   **Then** the newer card ranks higher.
5. **Given** an old pinned card and a new unpinned card with equal text relevance, **When** the agent
   searches, **Then** the pinned card does not lose rank because of its age.
6. **Given** two equal cards with importance 1 and importance 3, **When** the agent searches, **Then**
   the card with importance 3 ranks higher.
7. **Given** any query, **When** the agent searches without a limit, **Then** the system returns at
   most the configured default number of results (8).

---

### User Story 2 - Search never fails because of the query text (Priority: P1)

An agent or a person sends any text as a query: quotes, brackets, operators, a single letter,
emoji, mixed RU/EN, or only punctuation. The system never returns a syntax error. It returns
matching cards, or an empty list.

**Why this priority**: Agents generate queries freely. One error on a strange character breaks the
agent flow and makes the memory look unreliable.

**Independent Test**: Run a table of unusual inputs against a fixture store. Check that every call
returns a result list (possibly empty) and no error.

**Acceptance Scenarios**:

1. **Given** the query `"unclosed quote AND (`, **When** the agent searches, **Then** the system
   returns results for the plain words and no error.
2. **Given** a query with only punctuation or only whitespace, **When** the agent searches, **Then**
   the system returns an empty list and no error.
3. **Given** a query with words of 1–3 characters, **When** the agent searches, **Then** these words
   match only as whole words, not as prefixes.
4. **Given** a query with words of 4 or more characters, **When** the agent searches, **Then** these
   words also match longer words that start with them.

---

### User Story 3 - Narrow search with filters (Priority: P2)

The agent limits a search to one project, one card type, one namespace or one period. For example:
"decisions in project memortex last month".

**Why this priority**: Filters make results precise when the store grows. Search without filters
already gives value, so this is P2.

**Independent Test**: Load fixture cards from two projects, several types and several dates. Run the
same query with each filter. Check that every result matches the filter.

**Acceptance Scenarios**:

1. **Given** cards in projects A and B, **When** the agent searches with the project filter A,
   **Then** all results belong to project A.
2. **Given** cards of types "decision" and "error_fix", **When** the agent searches with the type
   filter "decision", **Then** all results have type "decision".
3. **Given** cards from January and March, **When** the agent searches with a period that covers
   only March, **Then** all results are from March.
4. **Given** no namespace filter, **When** the agent searches, **Then** the system uses the default
   namespace "personal".
5. **Given** a filter value that matches no card (unknown project), **When** the agent searches,
   **Then** the system returns an empty list and no error.

---

### User Story 4 - The store upgrades itself without data loss (Priority: P1)

The user installs a new version of the daemon. On start, the daemon brings the store to the current
version. All existing cards, sources and settings stay in place. A new, empty store gets the full
current structure on the first start.

**Why this priority**: The history belongs to the user and must not get lost (G-2). A failed upgrade
that deletes data breaks the main promise of the product.

**Independent Test**: Create a store at an older version with fixture data. Start the upgrade.
Check the version number and check that all fixture data is still there.

**Acceptance Scenarios**:

1. **Given** no store file, **When** the daemon starts, **Then** it creates a store at the current
   version with default settings.
2. **Given** a store at an older version with data, **When** the daemon starts, **Then** it applies
   each missing upgrade step in order and all old data is still readable.
3. **Given** a store at the current version, **When** the daemon starts, **Then** it changes nothing.
4. **Given** a store at a version newer than the daemon knows, **When** the daemon starts, **Then**
   it refuses to open the store for writing and reports a clear error. It does not downgrade.
5. **Given** an upgrade step that fails in the middle, **When** the daemon starts, **Then** the store
   stays at the previous version with all data intact, and the daemon reports the error.
6. **Given** a store at an older version, **When** the daemon upgrades it, **Then** a backup copy
   with the old version number in its name exists next to the store before the first upgrade step
   starts.
7. **Given** 3 backup copies already exist, **When** the daemon makes a new backup, **Then** the
   oldest copy is removed and 3 copies remain.

---

### User Story 5 - Change search and daemon settings without restart (Priority: P2)

The user (through a later panel or the local API) changes a setting, for example the freshness
half-life from 120 to 60 days. The next search uses the new value. The daemon does not restart.

**Why this priority**: Tuning is needed, but defaults already work. So this is P2.

**Independent Test**: Run a query, change the half-life setting, run the same query again. Check
that the ranking changes as expected without a restart.

**Acceptance Scenarios**:

1. **Given** the default settings, **When** the store is new, **Then** all default settings from the
   design document exist with their default values.
2. **Given** a running daemon, **When** a setting changes, **Then** the next read of that setting
   returns the new value.
3. **Given** a setting with an invalid value (for example, half-life "abc" or 0), **When** search
   reads it, **Then** search uses the default value and records a warning.

---

### User Story 6 - Readers work while the daemon writes (Priority: P2)

The daemon writes new cards. At the same time, one or more readers (MCP server, local API, debug
search) run searches. Readers do not wait for the writer and do not see half-written cards.

**Why this priority**: Search during indexing is the normal state of the system. But a single user
rarely runs heavy parallel load, so this is P2.

**Independent Test**: Run a writer that adds cards in a loop and several readers that search in a
loop. Check that no reader gets an error or a partial card, and that search time stays in budget.

**Acceptance Scenarios**:

1. **Given** a writer adds cards, **When** readers search at the same time, **Then** all searches
   succeed without "store is busy" errors.
2. **Given** a reader process, **When** it tries to change data, **Then** the system does not allow
   it. Only the daemon writes.

---

### Edge Cases

- The query has no searchable words (empty, punctuation, emoji only): return an empty list.
- The query has words in both Russian and English: match both; no language setting is needed.
- The query uses letters with diacritics or the Russian letter "ё": match the same words without diacritics.
- The query contains search operator words or symbols (AND, OR, NOT, NEAR, `*`, `"`, `:`, `^`,
  brackets): treat them as plain text, never as operators.
- The limit is 0, negative or very large: use the default for 0 or negative; cap a large value at
  a fixed maximum (50).
- The period filter has the start after the end: return an empty list and no error.
- A card has a date in the future: treat its age as 0 (no bonus above a fresh card).
- A card is updated (new title or keywords): the next search uses the new text, not the old text.
- A card is deleted: it never appears in search results again.
- The store file is locked or read-only: report a clear error; do not corrupt the file.
- The store is on a path with spaces or non-Latin characters (Windows profile names): it works.
- The disk has no space for the backup copy before an upgrade: do not upgrade; report the error;
  the store stays at its old version.

## Requirements *(mandatory)*

### Functional Requirements

#### Store structure and upgrades

- **FR-001**: The system MUST keep all data described in `docs/design/schema.sql`: sources, sync
  runs, projects, source files with read position, items, segments (queue), cards, search index,
  entities, card links, settings and status views.
- **FR-002**: The system MUST record the store version inside the store and apply upgrade steps in
  order, forward only, on daemon start.
- **FR-003**: Each upgrade step MUST be all-or-nothing: on failure the store stays at the previous
  version with all data intact.
- **FR-004**: The system MUST NOT open a store with a newer version than it knows for writing, and
  MUST report this as a clear error.
- **FR-005**: A new store MUST contain the default settings from the design document.
- **FR-005a**: The first store structure (the content of `docs/design/schema.sql`) MUST have
  version number 1. Each later upgrade step adds 1.
- **FR-005b**: Before it upgrades an existing store, the system MUST save a full copy of the store
  next to it, with the old version number in the file name, and MUST keep only the 3 newest copies.
  If the copy fails, the system MUST NOT start the upgrade and MUST report the error. A new empty
  store gets no copy.

#### Data access

- **FR-006**: The system MUST give other daemon parts one access layer to create, read, update and
  delete cards, items, segments, sources, projects, entities, card links and settings. Other parts
  MUST NOT build raw store queries themselves.
- **FR-007**: When a card is created, changed or deleted, the search index MUST reflect the change
  in the same write, so search never shows stale or deleted cards.
- **FR-008**: Only the daemon process MUST write to the store. Readers MUST be able to read in
  parallel with the writer without blocking it and without seeing partial writes.

#### Search

- **FR-009**: Search MUST return cards ranked by text relevance with column weights: title 5,
  keywords 4, questions 3, summary 2, atoms text 1.
- **FR-010**: The final score MUST multiply text relevance by an importance factor (importance 1 →
  ×1.0, 2 → ×1.25, 3 → ×1.5) and by a freshness factor that halves every half-life period (default
  120 days). Pinned cards MUST get freshness factor 1 at any age.
- **FR-011**: Search MUST first take a fixed number of best text matches (default 50 candidates),
  then re-rank them by the final score and return the top K (default 8).
- **FR-012**: Each search result MUST contain: card id, title, summary, card type, project, date of
  the event, and the score.
- **FR-013**: The system MUST convert free user text into a safe search expression: split into
  words for Russian and English, lowercase, remove diacritics, match words of 4+ characters also as
  prefixes, match shorter words as whole words, join words with OR, and treat all operator symbols
  and words as plain text.
- **FR-014**: Search MUST never return an error because of the query text. Input with no searchable
  words MUST return an empty list.
- **FR-015**: Search MUST support optional filters: namespace (default "personal"), project, card
  type and period (from, to). Filters combine with AND.
- **FR-016**: Search MUST accept an optional result limit. Zero or negative uses the default;
  values above 50 are capped at 50.
- **FR-017**: Search MUST NOT call an LLM or the network.

#### Settings

- **FR-018**: Settings (search half-life, top K, candidates and the other keys in the design
  document) MUST be stored in the store and read at use time, so a change takes effect without a
  restart.
- **FR-019**: An invalid or missing setting value MUST fall back to the documented default and
  produce a warning, not an error.

### Key Entities

- **Source**: A place the history comes from (for example, Claude Code sessions). Has sync state
  and sync runs.
- **Project**: A work project that cards and items belong to.
- **Source file**: One input file of a source with its read position, so reading continues from
  the last position.
- **Item**: One unit of history (a session, an e-mail, a page). Holds metadata only.
- **Segment**: A piece of an item's text that waits in a queue to become cards.
- **Card**: The searchable result: type, title, summary, keywords, questions, atoms (exact facts,
  decisions, errors, commands), importance 1–3, pinned flag, event date, namespace, project, and
  cost data (model, prompt version, tokens, cost).
- **Entity**: A named thing (technology, person, topic, organization, file) linked to cards.
- **Card link**: A relation between two cards (related, supersedes, fixes, continues).
- **Setting**: A named value that tunes the daemon; changes take effect without restart.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: A search for the top 8 cards in a store of 10,000 cards completes in 100 ms or less
  for 95% of control queries, on the user's normal Windows machine.
- **SC-002**: On a control set of at least 20 RU/EN queries with known target cards, the target card
  is in the top 8 results for at least 90% of the queries.
- **SC-003**: On a table of at least 50 unusual query inputs (operators, quotes, brackets, emoji,
  empty text, mixed scripts), 100% of searches complete without an error.
- **SC-004**: Upgrading a store with fixture data from every older version to the current version
  keeps 100% of the fixture records readable and unchanged.
- **SC-005**: A settings change takes effect on the next search, with 0 restarts.
- **SC-006**: With one writer adding cards and 4 parallel readers searching for 1 minute, 0 searches
  fail and the search-time target in SC-001 still holds.

## Assumptions

- `docs/design/schema.sql` is the target structure for version 1 (see Clarifications). The first
  upgrade step creates this structure; later steps add changes.
- The full ranking rules are in `docs/design/search.sql`; this spec states the behavior, the plan
  chooses how to compute it.
- Russian words are not reduced to a stem. Word forms come from the card keywords that the card
  generator (feature 005) writes. Prefix match for words of 4+ characters covers the rest.
- Search joins query words with OR, as in `docs/design/search.sql`. Ranking puts cards with more
  matching words higher.
- The maximum result limit (50) equals the default candidate count.
- The "work" namespace is out of scope for now (OOS-3); the filter exists so it can be used later.
- Secret redaction happens before data reaches the store (feature 003). This feature does not
  redact; it only stores what it gets.
- Daemon start, paths and lifecycle belong to feature 002. This feature gives an "open and
  upgrade the store" action that feature 002 calls.
- Test coverage of the search part is at least 80% of lines (NFR-08, constitution VI).

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-2; SC-1
- **PRD**: US-1; FR-01…FR-06; NFR-01, NFR-05, NFR-08 (search coverage); §5 feature 001
- **Deferred**: FR-10…FR-15 (daemon runtime) → feature 002; FR-20, FR-21 (redaction) → feature
  003; FR-45 (entities and links filled from cards) → feature 005; FR-50…FR-53 (MCP tools on top of
  search) → feature 006; FR-60 (`/search`, `/settings` over local API) → feature 007
