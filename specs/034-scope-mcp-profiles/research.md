# Research: Scope in MCP and Client Profiles

**Feature**: `034-scope-mcp-profiles` | **Date**: 2026-11-29 | **Spec**: [spec.md](spec.md)

The Technical Context of [plan.md](plan.md) has no open `NEEDS CLARIFICATION` items. This file
records the design decisions that the plan depends on.

## R1. Where the effective scope is computed

- **Decision**: A small pure function in `internal/mcpserver` (`effectiveScope(requested, profile)`)
  computes the effective scope once per call. Every data tool calls it first. The result goes down
  to the store and search reads as a scope value (`personal`, `team` or `all`).
- **Rationale**: One function gives one rule for all tools (FR-008…FR-010). It is easy to test as a
  table. The MCP server already resolves its own input (`input.go`).
- **Alternatives considered**: A receiving middleware that rewrites the `scope` argument. It cannot
  add the reply field `effective_scope` and it hides the rule from the tool code. Rejected.

## R2. How a connection names its profile

- **Decision**: `memortex mcp --profile <name>`. The client writes the argument in its MCP config.
  No argument means the built-in profile `default` (`max_scope = "all"`, `default_scope` from
  `[mcp] default_scope`).
- **Rationale**: MCP runs over STDIO, so each client starts its own process (spec Assumptions). An
  argument is visible in the client config and in `doctor`. An environment variable is easy to
  inherit by mistake.
- **Alternatives considered**: The MCP `clientInfo.name` of the initialize request. A client can
  send any name, and a name change would silently change the ceiling. Rejected.

## R3. Config keys

- **Decision**: New keys in `config.toml`:
  - `[instance] mode = "normal" | "team-only"` (default `normal`). `[instance]` already holds
    `name`.
  - `[mcp] default_scope = "personal" | "team" | "all"` (default `all`).
  - `[mcp.profiles.<name>] max_scope = ...`, `default_scope = ...`. Both keys are required in a
    profile. The name `default` is reserved.
- **Rationale**: The config parser already reports errors with file, line and column and rejects
  unknown keys. Required keys in a profile avoid a silent `all`.
- **Validation**: An unknown value, a missing key or `default_scope` wider than `max_scope` makes
  the profile invalid. `memortex mcp --profile` with an invalid or unknown profile exits with code 2
  and an error on stderr before it serves any tool (FR-011). Other commands only warn about an
  invalid profile, so a bad profile does not stop the daemon.
- **Order of scopes**: `personal` and `team` are not ordered; "wider" means "a set that is not a
  subset". `all` is wider than both. `default_scope = "personal"` with `max_scope = "team"` is
  invalid.

## R4. Scope filter in the store reads

- **Decision**: Each read that the data tools use gets a `scope` argument, in the same form as the
  existing `ns` argument: `RecentCards`, `CardDetail` (also its related cards, `superseded_by` and
  contradictions), `ActiveProjects`, `ProjectBySlugFold`/`ProjectSummary`, `DecisionRows`, the
  similar-features read, `DueNotes` (exists) and the search candidates (exists). The SQL stays a
  constant: `AND (? = '' OR c.scope = ?)`, as in `candidates.go`.
- **Rationale**: Filtering after the read breaks limits (a `recent` with limit 8 can return 0
  cards) and can leak counts. The filter in SQL keeps limits and speed (FR-036). It also follows the
  gosec G202 rule of `AGENTS.md`.
- **Alternatives considered**: A SQL view per scope. It needs a migration for each view and does
  not cover joins of links. Rejected.

## R5. "Not found" for hidden items

- **Decision**: A hidden item returns the same reply text and error code as a missing id. Tests
  compare the two replies byte by byte (FR-013, SC-005). Links to hidden items are dropped in the
  store read, not in the formatter (FR-014).
- **Rationale**: The same reply is the only way not to leak existence.

## R6. Team-only mode: the gate before storage

- **Decision**: In `team-only` mode, `internal/app` wires a scope gate into the Claude Code and the
  markdown collectors. The gate has one method: `Decide(facts) (decision, scope, rule)` with three
  results:
  - `admit`: the source is `team` by the current valid allowlist. The collector writes the item
    with scope `team`, and the repository or folder row gets scope `team` and the rule in the same
    transaction.
  - `skip`: the allowlist is valid and the source is `personal`. The collector advances its read
    position and stores nothing of the item. When an earlier pass of the same session was already
    stored, the store drops that item and its derived rows in the same write (`DropItem`).
  - `defer`: there is no valid allowlist yet (first start, invalid or missing file). The collector
    keeps its read position and stores nothing. It tries again on the next pass.
- **Rationale**: FR-019 and FR-020 need the decision before any text is stored or sent to the LLM.
  The current flow of feature 030 stores items as `personal` and raises them later; that flow would
  put personal rows in the database for minutes. `defer` keeps the read position (constitution IX),
  so a fixed allowlist does not lose sessions.
- **Interfaces**: The collectors know only a small interface, like `RepoProbe`. `internal/app`
  builds it from the scope runner's last valid snapshot. No new arch-lint edge.
- **Limit**: A source that is added to the allowlist later gets only sessions that the collector
  reads after the change. Skipped sessions are not read again. `quickstart.md` states this.

## R7. Team-only mode: demotion, invalid allowlist and start check

- **Decision**:
  - After each scope recompute in `team-only` mode with a valid allowlist, the daemon runs
    `PurgePersonal`: it deletes every `personal` item, segment, card, entity and link (and their
    search rows) in one transaction, and writes one `scope_deletions` row per source (FR-024).
  - In `team-only` mode with a missing or invalid allowlist, the recompute does not write scopes
    (no demotion in the database). The read path hides all items while the allowlist state is not
    `ok` (FR-025).
  - At start in `team-only` mode, the daemon counts `personal` rows. More than 0 gives an error that
    names the data folder and asks for a new one; the daemon exits with code 2 (FR-023).
- **Rationale**: Hiding on a broken allowlist keeps the team database after a typo. Not writing
  `personal` on a broken allowlist also keeps the start check true after a restart. A purge after
  the recompute reuses the 030 logic of "strictest scope" for derived rows.
- **Alternatives considered**: Delete on every demotion, also on an invalid allowlist. One typo
  would wipe the team database. Rejected (spec Assumptions).

## R8. Writes and imports in team-only mode

- **Decision**: In `team-only` mode, the daemon refuses `record_note`, `record_outcome`, the CLI
  note commands, the profile cards of `profile.md` and the card exchange import. The local API
  returns `403` with the code `team_only` and a fixed message. The MCP tools show the same message.
- **Rationale**: All of these make `personal` items (feature 030, FR-016). FR-019 forbids any
  personal item in the database, so the card exchange import is blocked too, even though the spec
  does not change brain sync in normal mode.

## R9. `explain_scope` and `list_sources` data

- **Decision**:
  - Indexed sources: the values come from `scope_repos` and `scope_folders` (scope, origin, reason,
    `checked_at`). The reason already holds the matched rule (`pattern <p>`, `folder <n>`,
    `bundle repository`, `no match`, `no origin`).
  - A path input: `internal/app` injects a resolver (the `gitrepo` root and origin, then `redact`)
    into the MCP server, because `mcpserver` may depend only on `search` and `store`. The stored
    roots are redacted, so the input is redacted before the compare.
  - A URL input: `internal/app` injects the origin normalizer of `internal/bundle`.
  - A source that is not indexed: the reply says `indexed: false` and shows the live match of the
    current allowlist file (the same `bundle.Load` as the daemon), with a note that the daemon has
    not seen it.
  - An item id: the scope of the item, and the reason `strictest scope of its sources` with the
    list of its sources inside the effective scope.
- **Rationale**: No new arch-lint edge. Indexed values match what the daemon applied.

## R10. Tray facts

- **Decision**: `GET /status` gets `scope.mode` (`normal` | `team-only`) and `scope.items` (counts
  of items per scope) next to the existing `scope.cards`. The tray tooltip shows cards per scope
  (the items that agents see), the allowlist state and `last_ok_read_at`. A bundle state `invalid`
  sets the warning state of the icon. With no bundle (`state = none`), the tooltip has no scope
  line, so a personal user sees no change (SC-9).
- **Rationale**: The status block already has most facts (feature 030, FR-025). The tray uses only
  the local API (FR-034).

## R11. Reply shape

- **Decision**: Every data tool reply has `effective_scope` in the structured result, and the first
  text line ends with `(scope: team)` when the effective scope is not `all`. Every item has
  `scope`. With an allowlist warning and the effective scope `team`, the reply also has
  `scope_warning` with a fixed text (no file content).
- **Rationale**: FR-002, FR-003, FR-017. The fixed text follows the `AGENTS.md` rule: no collected
  text in warnings.

## R12. Speed

- **Decision**: The scope filter uses the existing `scope` columns. The plan adds an index on
  `cards(scope)` only if the search benchmark with the filter fails NFR-01. The benchmark runs with
  `MEMORTEX_PERF_SLACK`.
- **Rationale**: The 030 benchmark already passes with the filter on 10,000 cards.
