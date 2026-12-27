# Feature Specification: Scope Isolation

**Feature Branch**: `030-scope-isolation`

**Created**: 2026-11-27

**Status**: Draft

**Input**: User description: "Scope isolation for memortex. Every indexed item (session, segment, card,
entity, link) gets a scope `personal` or `team`; the default is `personal`. `team` is set only when
the source matches the allowlist `sources.yaml` of the settings bundle, a folder whose path is in the
local config; the core does not depend on where the bundle lives. This feature loads only
`bundle.yaml` and `sources.yaml` from the bundle. Allowlist: `repos` patterns `host/owner/name` with
`*` only in the last segment, patterns wider than `host/owner/*` are rejected with a warning;
`folders` logical names mapped to local paths in the local config. A repository matches by its
normalized `origin` URL (no scheme, no `.git`, ssh and https as `host/owner/name`, ignoring case);
only `origin` counts; a repository without a remote is `personal`; a git submodule is judged by its
own origin. A git repository that holds the bundle is always `team`. Derived data takes the
strictest scope of its sources; a session that touched files of another scope, or that runs outside
a git repository, is `personal`. A missing or invalid `sources.yaml` makes every item `personal` for
team queries and shows a warning in status and logs; the last valid list is not used. A change of
`sources.yaml` or of a repository `origin` recomputes scope without re-indexing, in 5 minutes or
less; each change is logged (source, from, to, reason, time). The next schema version. An instance
without a bundle behaves as before (intent SC-9). Decide in clarify: a separate `scope` column next
to `namespace` (recommended: namespace is about the topic, scope is about access) or an extension of
namespace. Out of scope: the MCP scope parameter and client profiles (feature 034), profiles and card
types of the bundle (feature 032), MCP over HTTP. Covers FR-88 (loading only), FR-90…FR-93, NFR-09;
intent G-6, SC-8, SC-9."

## Clarifications

### Session 2026-11-27

- Q: Is scope a separate property next to `namespace`, or an extension of `namespace`? → A: A
  separate property. `namespace` is the topic, scope is access (FR-002).

## User Scenarios & Testing *(mandatory)*

### User Story 1 - Only allowlisted repositories become team knowledge (Priority: P1)

A user works in personal projects and in a team knowledge repository. The user points the local
config at a settings bundle. The bundle allowlist names the team repositories. After the next sync,
the sessions in the team repositories and everything made from them (segments, cards, entities,
links) have the scope `team`. Everything else stays `personal`. A search of the team level returns
only `team` items, even when a personal card contains the same words.

**Why this priority**: This is the core promise of the team contour (G-6). Without a reliable split,
no team feature can be safe. It also gives the control set for SC-8 / NFR-09.

**Independent Test**: Build a control set with personal and team sources that share words. Configure
a bundle with an allowlist for the team repository. Sync, then run team-level searches for the shared
words. The test passes when 0 personal items come back and the team items are found.

**Acceptance Scenarios**:

1. **Given** a bundle whose allowlist has `github.com/acme/kb`, **When** the daemon collects a
   session whose working folder is a clone with `origin` `git@github.com:Acme/KB.git`, **Then** the
   session, its segments and its cards have the scope `team`.
2. **Given** the same bundle, **When** the daemon collects a session in a repository with `origin`
   `github.com/acme/private-notes`, **Then** the session and all items made from it are `personal`.
3. **Given** a team session that also read or changed a file in a personal repository, **When** the
   daemon collects it, **Then** the session and all items made from it are `personal`.
4. **Given** an entity or a link that comes from one `team` card and one `personal` card, **When**
   the daemon stores it, **Then** it is `personal`.
5. **Given** a control set of personal and team items with shared words, **When** the user runs a
   team-level search for those words, **Then** the result has 0 personal items.

---

### User Story 2 - A personal instance without a bundle works as before (Priority: P1)

A user who has no team does not configure a bundle. After the upgrade, the daemon migrates the
database to the next schema version. Every existing and new item is `personal`. Search results,
commands and the setup steps are the same as before the upgrade.

**Why this priority**: Personal mode is first-class (intent constraint, SC-9). Most users have no
team. The upgrade must not change their results or ask them for a new setup step.

**Independent Test**: Take a database of the previous schema version and a fixed query set. Record
the results. Upgrade, run the same queries with the default settings and compare. The test passes
when the results are equal and no new config key is required.

**Acceptance Scenarios**:

1. **Given** a database of the previous schema version, **When** the new daemon starts, **Then** the
   migration finishes without data loss and every existing item is `personal`.
2. **Given** no bundle in the local config, **When** the user runs searches with the default
   settings, **Then** the results are the same as before the upgrade.
3. **Given** no bundle in the local config, **When** the user runs `status`, **Then** it shows no
   bundle warning.

---

### User Story 3 - A broken allowlist fails closed (Priority: P2)

A team member edits `sources.yaml` and makes a mistake, or the bundle folder is moved. The daemon
does not guess and does not keep an old list. It treats every item as `personal` for team queries,
shows a warning in `status` and in the log, and keeps all other work running.

**Why this priority**: A wrong allowlist must never open personal data to the team level. The safe
failure is important, but it builds on User Story 1.

**Independent Test**: Start with a valid bundle and team items. Break `sources.yaml` (bad YAML),
then delete it, then point the config at a missing folder. In each case, check that team queries
return nothing, that `status` and the log show a warning, and that personal search still works.

**Acceptance Scenarios**:

1. **Given** a valid allowlist and team items, **When** `sources.yaml` becomes invalid YAML, **Then**
   in 5 minutes or less every item is `personal`, team queries return 0 items, and `status` shows a
   warning with the file, line and column of the error.
2. **Given** a configured bundle path, **When** the folder or `sources.yaml` is missing, **Then**
   every item is `personal` and `status` shows a warning that names the missing path.
3. **Given** an allowlist with one pattern wider than `host/owner/*` (for example `github.com/*`)
   and one valid pattern, **When** the daemon loads it, **Then** it rejects the wide pattern with a
   warning, and the valid pattern still works.
4. **Given** an invalid allowlist, **When** the user fixes it, **Then** in 5 minutes or less the
   matching items are `team` again.

---

### User Story 4 - Scope follows changes without re-indexing (Priority: P2)

The team adds a repository to the allowlist, or a user changes the `origin` of a clone. The daemon
notices the change and recomputes the scope of the affected items. It makes no LLM call and does not
read the sessions again. Each change of scope of a source is recorded with the source, the old scope,
the new scope, the reason and the time.

**Why this priority**: Allowlists change. Without a recompute, a user must rebuild the database or
lives with a wrong scope. It is less urgent than the initial split.

**Independent Test**: Index sessions in two repositories while only one is allowlisted. Add the
second repository to the allowlist, wait, and check its items. Then change the `origin` of the first
clone to an unlisted URL and check again. Check that the LLM cost did not grow and that the change
history has one entry per source change.

**Acceptance Scenarios**:

1. **Given** indexed sessions in a repository that is not allowlisted, **When** the team adds the
   repository to `sources.yaml`, **Then** in 5 minutes or less its items become `team` and no LLM
   call is made.
2. **Given** a team repository, **When** the user changes its `origin` to a URL outside the
   allowlist, **Then** in 5 minutes or less its items become `personal`.
3. **Given** any scope change of a source, **When** it happens, **Then** the daemon records the
   source, the old scope, the new scope, the reason (for example the matched rule or "allowlist
   invalid") and the time, and writes the same facts to the log.

---

### Edge Cases

- A session runs in a folder that is not inside a git repository: it is `personal`.
- A repository has no `origin` remote, or only other remotes (`upstream`, `fork`): it is `personal`.
- A session runs inside a git submodule: the submodule's own `origin` decides, not the parent's.
- The git repository that holds the bundle has no allowlist entry for itself: it is still `team`.
- A worktree folder (feature 016) belongs to its main repository: its `origin` is the one of the
  main repository.
- `origin` forms: `https://github.com/acme/kb.git`, `git@github.com:acme/kb.git`,
  `ssh://git@github.com:22/acme/kb`, `https://user@github.com/acme/kb` all normalize to
  `github.com/acme/kb`. Case does not matter.
- A host with nested groups (for example `gitlab.com/group/sub/repo`): the pattern must match the
  whole path after the host; `*` matches exactly one path segment, only in the last position.
- A pattern with `*` in the host or owner segment (`*/acme/kb`, `github.com/*/kb`) is rejected with a
  warning.
- An allowlisted `folders` name has no local path in the local config: it is skipped with a warning.
- A card is made from segments of several sessions with different scopes: it is `personal`.
- The daemon stops during a recompute: after the restart, the recompute runs again and ends in the
  same state; no item stays `team` without a matching rule.
- Manual notes (`note`, `record_note`), outcomes (`record_outcome`) and profile cards are `personal`.
- Cards imported from the user's other machines (card exchange, FR-84) are `personal`.

## Requirements *(mandatory)*

### Functional Requirements

#### Scope model

- **FR-001**: The system MUST store a scope (`personal` or `team`) on every session, segment, card,
  entity and link. The default MUST be `personal`.
- **FR-002**: The scope MUST be a separate property next to the existing `namespace`. The
  `namespace` keeps its meaning (the topic: `personal` or `work`); the scope is about access. A card
  of any namespace can have any scope, and the existing `namespace` filters MUST keep working.
- **FR-003**: The system MUST migrate the database to the next schema version, forward only and
  without data loss. Every existing item MUST become `personal`.
- **FR-004**: Derived data MUST take the strictest scope of its sources: if any source of a segment,
  card, entity or link is `personal`, the item is `personal`.

#### Settings bundle (loading only)

- **FR-005**: The local config MUST have an optional setting with the path of the settings bundle
  folder. The system MUST NOT depend on where the folder is (a git repository, a plain folder or any
  other place on disk).
- **FR-006**: In this feature, the system MUST read only `bundle.yaml` and `sources.yaml` from the
  bundle. Other bundle folders (`card-types/`, `profiles/`, `packs/`) MUST be ignored.
- **FR-007**: The system MUST report bundle errors with the file, the line and the column, in
  `status` and in the log, in the same way as errors in `config.toml`.

#### Allowlist

- **FR-008**: The `repos` list of `sources.yaml` MUST accept patterns `host/owner/name`. A `*` MAY
  appear only in the last segment and matches one segment. A pattern wider than `host/owner/*`, or
  with `*` in another segment, MUST be rejected with a warning; the other patterns MUST keep working.
- **FR-009**: The `folders` list of `sources.yaml` MUST accept logical names. The local config MUST
  map each name to a local path. A name without a mapping MUST be skipped with a warning.
- **FR-010**: The system MUST match a repository only by its normalized `origin` URL: without the
  scheme, the user part, the port and the `.git` suffix, ssh and https forms as `host/owner/name`,
  ignoring case. Other remotes MUST NOT count.
- **FR-011**: A repository without an `origin` remote MUST be `personal`. A git submodule MUST be
  judged by its own `origin`.
- **FR-012**: A git repository that holds the bundle MUST be `team`, with or without an allowlist
  entry.
- **FR-013**: Only the allowlist MAY set the scope `team`. No other setting, path name or card
  content MAY set it.

#### Sessions

- **FR-014**: A session MUST be `team` only if its working folder is inside a repository that the
  allowlist matches (or the bundle repository), and every file that the session read or changed is
  in a source of the scope `team`. Otherwise the session MUST be `personal`.
- **FR-015**: A session whose working folder is outside any git repository MUST be `personal`.
- **FR-016**: Manual notes, outcomes, profile cards and cards imported from other machines MUST be
  `personal` in this feature.

#### Failure handling

- **FR-017**: If the bundle path is set and the folder, `bundle.yaml` or `sources.yaml` is missing or
  invalid, the system MUST treat every item as `personal`, show a warning in `status` and write it
  to the log. It MUST NOT use the last valid allowlist.
- **FR-018**: A bundle error MUST NOT stop collection, card generation or personal search.

#### Recompute and history

- **FR-019**: When `sources.yaml` changes, or the `origin` of a known repository changes, the system
  MUST recompute the scope of the affected items in 5 minutes or less.
- **FR-020**: The recompute MUST NOT make LLM calls and MUST NOT read the source files again.
- **FR-021**: The recompute MUST be safe to repeat: after an interrupted recompute, the next run MUST
  reach the same final state.
- **FR-022**: Each scope change of a source MUST be recorded with the source, the old scope, the new
  scope, the reason and the time. The record MUST be kept in the database and written to the log.

#### Search and status

- **FR-023**: Search MUST accept a scope filter (`personal`, `team` or `all`). A `team` search MUST
  return only `team` items. The default MUST be `all`, so the results without a bundle stay the same
  as before.
- **FR-024**: The CLI `search` command MUST accept the scope filter, so a user can run a team-level
  query before the MCP scope parameter (feature 034) exists.
- **FR-025**: `status` MUST show the bundle state (not configured, valid, or a warning with its
  reason), the time of the last successful allowlist read, and the number of cards per scope.
- **FR-026**: Search with the scope filter MUST keep the existing search speed target (top 8 cards in
  100 ms or less on 10,000 cards).

#### Privacy

- **FR-027**: Text from the bundle files that goes to the log or to `status` MUST pass through the
  secret masking first.

### Key Entities

- **Scope**: The access level of an indexed item: `personal` (default) or `team`. It is separate
  from the topic (`namespace`) and from the project.
- **Settings bundle**: A folder with a fixed layout. In this feature, only `bundle.yaml` (marks the
  folder as a bundle) and `sources.yaml` (the allowlist) are read. Its path is in the local config.
- **Allowlist**: The `repos` patterns and `folders` names in `sources.yaml`. It is the only way to
  make an item `team`.
- **Folder mapping**: A local config entry that maps a logical folder name of the allowlist to a
  path on this machine.
- **Repository identity**: The normalized `origin` URL of a git repository (`host/owner/name`).
- **Scope change record**: One entry per scope change of a source: source, old scope, new scope,
  reason, time.

## Success Criteria *(mandatory)*

### Measurable Outcomes

- **SC-001**: On a control set of personal and team sources with shared words, team-level queries
  return 0 personal items (intent SC-8, NFR-09).
- **SC-002**: With no bundle configured, a fixed query set gives the same results before and after
  the upgrade, and the upgrade needs no new setup step (intent SC-9).
- **SC-003**: After a change of the allowlist or of a repository `origin`, the affected items have
  the new scope in 5 minutes or less, with 0 LLM calls.
- **SC-004**: In 100% of the tested failure cases (invalid YAML, missing file, missing folder, a too
  wide pattern), no item is returned by a team-level query unless a valid rule matches it, and the
  user sees a warning in `status`.
- **SC-005**: Every scope change of a source has exactly one history record with all five fields.
- **SC-006**: Top-8 search with a scope filter takes 100 ms or less on 10,000 cards.

## Assumptions

- The MCP `scope` parameter, client profiles, the `team-only` mode, `explain_scope` and
  `list_sources` come in feature 034. Until then, team-level queries are available through the
  search layer and the CLI.
- Card prompt profiles, custom card types and packs come in feature 032. The markdown source that
  uses the `folders` mapping comes in feature 031. In this feature, `folders` are loaded, validated
  and mapped, but no collector uses them yet.
- A session in an allowlisted folder that is not a git repository is `personal`, as the input says
  ("outside a git repository"). Feature 031 decides the scope of files from folder sources.
- The files that a session "touched" are the files named in the tool calls that the session record
  holds (reads and changes). Files that the record does not name are not known and do not count.
- Manual notes, outcomes and profile cards stay `personal`, because a wrong `team` mark is worse than
  a missed one (G-6). A way to record team notes can come in feature 034.
- The card exchange between the user's own machines (FR-84) does not carry scope in this feature;
  imported cards are `personal`.
- The Obsidian export does not change in this feature.
- The daemon checks the allowlist file and the `origin` of known repositories at least every
  5 minutes, so a change is found without a restart.
- `bundle.yaml` needs only an identity of the bundle in this feature; its other keys belong to
  feature 032.

## Traceability *(shod-speckit)*

- **Intent**: G-6, G-7 (bundle location only); SC-8, SC-9
- **PRD**: US-11; FR-88 (loading `bundle.yaml` and `sources.yaml` only), FR-90, FR-91, FR-92, FR-93;
  NFR-09; NFR-01 (search speed with the filter); FR-01, FR-02 (next schema version); FR-20 (masking)
- **Deferred**: FR-94…FR-97 and US-15 → feature 034; FR-86 and the rest of FR-88 (layers, packs,
  profiles, card types) → feature 032; FR-85, US-12 → feature 031; FR-87, US-14 → feature 033;
  FR-54 (MCP over HTTP) → feature 013; scope in the card exchange (FR-84) → later feature
