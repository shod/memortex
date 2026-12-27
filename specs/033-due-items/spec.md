# Feature Specification: Due Items

**Feature Branch**: `033-due-items`

**Created**: 2026-11-28

**Status**: Draft

**Input**: User description: "Due items for memortex: an MCP tool `list_due(scope?, owner?, days?)` and
a CLI command `memortex due` list cards from markdown sources (feature 031) whose frontmatter date
field (`next_action_date` by default, the field name is in the config) is on or before today plus N
days, and items with no change for more than a configured number of days, sorted by date; each item
has title, owner, next action, date and file path. No LLM. `status` shows one line with the count of
overdue items. The tool respects scope (feature 030). Covers FR-87, FR-10, FR-50, FR-53."

## User Scenarios & Testing *(mandatory)*

### User Story 1 - The agent answers "what is due" (Priority: P1)

The user keeps notes in a markdown source (feature 031). Some notes have a frontmatter date for the
next action, an owner and a short next action. The user asks the agent "what is due this week?". The
agent calls one MCP tool and gets a short list of the notes whose date has come, has passed, or comes
within the next N days. Each item names the title, the owner, the next action, the date and the file
path, so the agent can answer without reading the files.

**Why this priority**: This is the main value of the feature (US-14). Without it, the dates in the
notes are only text, and nobody sees a missed date until it is too late.

**Independent Test**: Index a folder with notes that have past, today, near-future and far-future
dates and notes without a date. Call the MCP tool with different `days` values. Check the list, the
order and the fields of each item.

**Acceptance Scenarios**:

1. **Given** notes with the dates yesterday, today, today plus 3 days and today plus 30 days, **When**
   the agent calls the tool with `days` = 7, **Then** the answer lists the first three notes, ordered
   by date from the oldest, and does not list the fourth.
2. **Given** a note with a date before today, **When** the agent calls the tool, **Then** the item is
   marked overdue, and the answer shows how many days it is late.
3. **Given** a note with frontmatter `title`, `owner`, `next_action` and the date field, **When** the
   agent calls the tool, **Then** the item has the title, the owner, the next action, the date, the
   file path and the id of a card that the agent can open with `get_card`.
4. **Given** notes of two owners, **When** the agent calls the tool with one `owner`, **Then** the
   answer has only the items of that owner, and the owner match ignores case.
5. **Given** no note with a date in the window, **When** the agent calls the tool, **Then** the answer
   is an empty list with a clear "nothing is due" message, not an error.

---

### User Story 2 - The user sees due items in the terminal (Priority: P1)

The user runs `memortex due` in a terminal. The command prints the same list as the MCP tool, one
line per item, with the same filters. The `status` command shows one line with the number of overdue
items, so the user sees a missed date without asking.

**Why this priority**: The user needs the list also without an agent. The `status` line is the
cheapest reminder, because the user already runs `status` to check the daemon.

**Independent Test**: Run `memortex due` with and without `--days`, `--owner` and `--scope` on the
same fixture folder as User Story 1. Compare the output with the MCP answer. Run `memortex status` and
check the overdue line.

**Acceptance Scenarios**:

1. **Given** the fixture notes, **When** the user runs `memortex due`, **Then** the output lists the
   same items in the same order as the MCP tool with the same filters.
2. **Given** two overdue notes, **When** the user runs `memortex status`, **Then** the output has one
   line that says 2 items are overdue.
3. **Given** no markdown source in the config, **When** the user runs `memortex status`, **Then** the
   output has no due line and is the same as before this feature.
4. **Given** the user asks for machine-readable output, **When** the user runs `memortex due` with the
   JSON option, **Then** the output is a JSON list with the same fields as the MCP answer.

---

### User Story 3 - Notes that nobody touches (Priority: P2)

A tracked note (a note with an owner, a next action or a due date) is not changed for a long time.
Its work is probably stuck, even when its date is far away or missing. The list of due items also
shows such notes as stalled, after the configured number of days without a change.

**Why this priority**: A stuck item is as important as a missed date, but it is less exact. A note
without a date can still be forgotten.

**Independent Test**: Index tracked notes whose last change is 3, 20 and 40 days old, and an
untracked note that is 40 days old. Set the stall limit to 14 days. Check that the 20-day and 40-day
tracked notes are stalled and the other two notes are not.

**Acceptance Scenarios**:

1. **Given** a tracked note whose text did not change for more than the stall limit, **When** the
   agent calls the tool, **Then** the item is in the answer and is marked stalled with the number of
   days since its last change.
2. **Given** a note without an owner, a next action and a date, **When** it does not change for a
   long time, **Then** it is never in the due list.
3. **Given** a note that is overdue and also stalled, **When** the agent calls the tool, **Then** the
   note appears once, with both marks.
4. **Given** the stall limit is set to 0, **When** the agent calls the tool, **Then** no item is
   marked stalled, and only date rules apply.

---

### User Story 4 - Team questions return only team items (Priority: P2)

A team member asks the agent for the team's due items. Team notes come from a team folder or a team
repository (feature 030). Personal notes have the same owner names and dates. The answer of a team
question must not show a personal note.

**Why this priority**: G-6 says personal knowledge never appears in team answers. A due list is a
direct view of notes, so a leak here shows titles, owners and paths of personal work.

**Independent Test**: Index a team folder and a personal folder with matching owners and dates. Call
the tool and the CLI with scope `team`, `personal` and `all`. Check that each answer has only items of
the asked scope and that each item names its scope.

**Acceptance Scenarios**:

1. **Given** team and personal notes that are due, **When** the agent calls the tool with scope
   `team`, **Then** the answer has 0 personal items.
2. **Given** the same notes, **When** the agent calls the tool without a scope, **Then** the answer
   uses the default scope `all` and each item has a `scope` field.
3. **Given** a missing or broken allowlist, **When** the agent calls the tool with scope `team`,
   **Then** the answer is empty, because every item is `personal` (feature 030).

---

### Edge Cases

- The date field holds a value that is not a date (for example `soon` or `2026-13-40`): the note is
  not in the date list, a warning counter grows, and `memortex due` shows how many notes have a bad
  date. The tracked note can still be stalled.
- The date field holds a date with a time (for example `2026-11-30T10:00`): only the calendar date
  counts.
- The date field holds a list or a map: it counts as a bad date.
- "Today" is the calendar day in the local time zone of the machine that runs the daemon.
- A note is split into several cards (feature 031, `##` headings): the note appears once, and the
  item gives the id of its first card.
- A note is deleted or its source is removed, so its cards are stale (feature 031): the note is not in
  the due list and not in the `status` count.
- A note has a status field with a closed value (for example `done`): the note is not in the due list
  and not in the overdue count.
- The owner value was masked as a secret (feature 031): the item shows the masked value, and an
  `owner` filter compares with the masked value.
- `days` is negative, too large or not a number: the tool returns a clear error and lists the allowed
  range.
- The date field name in the config is changed: after the daemon restart, the next call uses the new
  name. The stored frontmatter does not need a new read, because all fields are already stored.
- More items are due than the answer limit: the answer has the first items by order and the total
  count, so the agent can say "and 12 more".
- A note's frontmatter changes (for example the date moves): the next call shows the new date, as soon
  as the markdown source has read the change (feature 031, 5 minutes or less).

## Requirements *(mandatory)*

### Functional Requirements

#### Selection

- **FR-001**: The system MUST build the due list only from items of markdown sources (feature 031)
  that are not stale.
- **FR-002**: The system MUST read the due date from a frontmatter field. The field name MUST be a
  config value with the default `next_action_date`.
- **FR-003**: The system MUST read the owner and the next action from frontmatter fields whose names
  are config values, with the defaults `owner` and `next_action`.
- **FR-004**: A note MUST be in the date list when its due date is on or before today plus N days.
  N comes from the request; the default MUST be a config value with the default 7.
- **FR-005**: A note MUST be marked overdue when its due date is before today, and due today when its
  due date is today.
- **FR-006**: A note is tracked when it has at least one of the due date, owner or next action fields.
  A tracked note MUST be marked stalled when its text did not change for more than the stall limit.
  The stall limit MUST be a config value in days with the default 14; the value 0 MUST turn the
  stalled rule off.
- **FR-007**: A note whose status field (default name `status`) holds a closed value MUST NOT be in
  the due list. The closed values MUST be a config list with the defaults `done`, `closed` and
  `cancelled`, compared without case.
- **FR-008**: A note MUST appear at most once in a due list, also when it has several cards or several
  marks.
- **FR-009**: The selection MUST NOT call an LLM.

#### Order and fields

- **FR-010**: The list MUST be ordered by date from the oldest: notes with a due date first, by due
  date, then stalled notes without a due date, by the date of their last change. Equal dates MUST be
  ordered by file path, so the order is stable.
- **FR-011**: Each item MUST have: the title (frontmatter `title`, or the file name), the owner, the
  next action, the due date, the marks (overdue, due today, upcoming, stalled), the number of days
  late or the number of days without a change, the file path, the source name, the scope and the id
  of a card for `get_card`. A field without a value MUST be left out, not filled with a placeholder.
- **FR-012**: All text in an item (title, owner, next action, path) MUST be the masked text that is
  already stored (FR-20). The feature MUST NOT read the original file again to build an item.

#### Filters and scope

- **FR-013**: The list MUST accept an optional owner filter. It MUST match the owner value without
  case and after trimming spaces.
- **FR-014**: The list MUST accept an optional scope filter: `personal`, `team` or `all`. The default
  MUST be `all`, the same as search (feature 030), until feature 034 adds a default scope in the
  config.
- **FR-015**: A `team` request MUST return only `team` items. A `personal` request MUST return only
  `personal` items. Each item MUST carry its scope.
- **FR-016**: The list MUST accept an optional limit. The default MUST be 20 and the maximum 100. The
  answer MUST give the total number of matching items next to the items it returns.
- **FR-017**: A request with a bad `days` (below 0 or above 365), a bad scope or a bad limit MUST
  return a clear error that names the allowed values.

#### MCP tool

- **FR-018**: The MCP server MUST have a new tool `list_due` with the optional parameters `scope`,
  `owner`, `days` and `limit`. The tool description MUST say when an agent uses it (questions about
  deadlines, next actions, what is due or stuck).
- **FR-019**: The tool answer MUST be compact (FR-53): one short line of facts per item and no note
  text.
- **FR-020**: The tool MUST read data only. It MUST NOT change any item, card or file.

#### CLI and status

- **FR-021**: A CLI command `memortex due` MUST print the same list as the tool, with the options
  `--days`, `--owner`, `--scope`, `--limit` and `--json`.
- **FR-022**: The default output MUST print one line per item with the marks, the date, the title,
  the owner, the next action and the path, and a last line with the counts (overdue, due today,
  upcoming, stalled, bad dates).
- **FR-023**: `memortex status` MUST print one line with the number of overdue items over all scopes
  when at least one markdown source is configured. Without a markdown source, the `status` output
  MUST stay as before this feature.
- **FR-024**: The CLI and the tool MUST get the list from one shared selection, so their results are
  always the same for the same filters.

#### Errors and counters

- **FR-025**: A due date that is not a valid date MUST NOT stop the list. The note MUST be left out of
  the date list, and the bad date count MUST be part of the `memortex due` summary and the tool answer.
- **FR-026**: When the daemon is not running, `memortex due` MUST give the same clear message as the
  other read commands.

### Key Entities

- **Due item**: One note of a markdown source in the due list. It has a title, an owner, a next
  action, a due date, marks, a count of days, a file path, a source name, a scope and a card id. It is
  computed on each request and is not stored.
- **Due settings**: The config values for the feature: the names of the date, owner, next action and
  status fields, the closed status values, the default window in days and the stall limit in days.
- **Tracked note**: A note of a markdown source with at least one of the due date, owner or next
  action fields.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a fixture of 50 notes with known dates, owners and statuses, 100% of the expected
  items are listed and 0 unexpected items are listed, for each tested `days`, `owner` and `scope`
  value.
- **SC-002**: On a control set of team and personal notes with the same owners and dates, a `team`
  request returns 0 personal items (intent SC-8).
- **SC-003**: The due list for 10,000 markdown notes is ready in 1 second or less.
- **SC-004**: The tool and the CLI give the same items in the same order for 100% of the tested
  filter combinations.
- **SC-005**: A user who sees the `status` line knows the number of overdue items without another
  command; on an instance without markdown sources, the `status` output is byte-for-byte the same as
  before (intent SC-9).
- **SC-006**: A frontmatter date change in a note shows in the due list in 5 minutes or less, the same
  time as the markdown source needs to read the change.
- **SC-007**: Building the due list spends 0 LLM calls.

## Assumptions

- The markdown source (feature 031) already stores the frontmatter of each note as it is, after
  masking. This feature only reads these stored values and the stored time of the last text change.
- "Last change" means the last time the markdown source saw a new text of the note (a new content
  hash). A change of the file time without a text change does not count.
- Dates in the ISO form `YYYY-MM-DD`, with or without a time, are valid. Other date forms (for example
  `30.11.2026`) are bad dates in this feature.
- The default window of 7 days matches a "this week" question. The agent sets another `days` value
  when the user asks about another period.
- Only markdown notes give due items in this feature. Session cards, manual notes and cases (features
  036–039) are out of scope.
- The scope rules come from feature 030 without change. The scope parameter of other MCP tools, client
  profiles and the default scope in the config come in feature 034; this tool adopts them then.
- The due list is computed on each request. No reminder is sent and no event is published; a push
  reminder or an SSE event can come in a later feature.
- The tray, the TUI and the panel do not show due items in this feature.
- Config changes of the due settings need a daemon restart, the same as other `config.toml` changes.

## Traceability *(shod-speckit)*

- **Intent**: G-1, G-3; G-6 (team answers have no personal items); SC-8 (team queries), SC-9 (no
  change without a source)
- **PRD**: US-14; FR-87 (due items); FR-10 (CLI `due` and the `status` line); FR-50 (the new MCP tool
  `list_due`); FR-53 (compact answers); FR-20 (masked text); FR-85 (markdown source data, feature
  031); FR-90, FR-91 (scope rules, feature 030)
- **Deferred**: FR-94, FR-95 (the scope parameter and client profiles for all tools) → feature 034;
  deadlines of cases (FR-108) → feature 039
