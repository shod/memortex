# Research: MCP Agent Tools

**Feature**: `018-mcp-agent-tools` | **Date**: 2026-11-11 | **Spec**: [spec.md](spec.md)

Each item gives the decision, the reason and the rejected options. The plan, the data model and the
contracts reference these items as R1…R14.

## R1. Write channel from the MCP process to the daemon

- **Decision**: The MCP process sends outcomes and failure reports to the running daemon over the
  local API (feature 007): two new routes `POST /outcomes` and `POST /mcp/failures`. The MCP process
  finds the address and the token with `apiclient.Discover` (run.json + api.token), as the TUI, the
  tray and the panel do.
- **Rationale**: The local API is the only existing channel into the daemon, it already has the token,
  the Host/Origin checks and the body limit. PRD FR-60 names it as the write channel. Constitution IV
  stays: only the daemon writes.
- **Alternatives considered**:
  - The MCP process opens the database read-write → breaks constitution IV and feature 006 FR-003.
  - An inbox folder of JSON files that the daemon picks up → the clarify session rejected it
    ("no inbox file"); it also hides the "daemon not running" case.
  - A named pipe or a second socket → new transport, new auth, no second use.

## R2. Package layout and architecture rules

- **Decision**:
  - `internal/mcpserver` gets the five tools. It does not import `apiclient` or `apiproto`. It gets a
    small interface `Daemon` (`RecordOutcome`, `ReportFailure`) through an option. `internal/app`
    implements it with `apiclient`. `mcpserver` keeps `mayDependOn: [search, store]`.
  - New package `internal/outcome` (component `outcome`, `mayDependOn: [store, redact]`): validation of
    an outcome, masking, the content hash, and the build of the card rows. The daemon calls it from the
    API handler through the `api.OutcomeRecorder` interface.
  - `internal/api` gets two routes and two interfaces in `Deps` (`OutcomeRecorder`,
    `MCPFailureRecorder`). It does not import `outcome` or `redact`.
  - `internal/apiproto` gets the JSON types; `internal/apiclient` gets two methods.
- **Rationale**: Each layer keeps its current allowed imports. The outcome logic is core logic with
  table tests (constitution VI), so it gets its own small package instead of growing `app`.
- **Alternatives considered**: put the logic in `internal/store` (then `store` needs `redact`, which
  breaks the leaf rule); put it in `internal/app` (no arch rule, but `app` is already the largest
  package and the logic needs focused tests).

## R3. Validation lives in one place

- **Decision**: `internal/outcome.Validate` is the only validation of `record_outcome` fields. The API
  answers a failed check with `400 bad_request` and one `FieldProblem` per field ("decisions: 21
  items, the limit is 20"). The MCP tool shows these problems as the tool error text.
- **Rationale**: One set of limits, one test table. The MCP tool cannot store anything when the daemon
  does not run, so an early check in the MCP process gives no value.
- **Alternatives considered**: duplicate checks in `mcpserver` → two lists of limits that can drift.

## R4. Duplicate check (FR-044)

- **Decision**: The content hash is `sha256` of a canonical JSON of the masked outcome: lower-case
  project slug, trimmed summary, and the lists in input order with trimmed texts, tags lower-case and
  sorted. The outcome is one `items` row with `kind = 'outcome'` and
  `external_id = 'outcome:' + hex(hash)`. The existing `UNIQUE (source_id, external_id)` makes the
  insert and the duplicate check one atomic step: on conflict the daemon reads the cards of the
  existing item and returns their ids with `duplicate: true`.
- **Rationale**: No new column, no migration for this part, and two parallel equal calls cannot make
  two copies.
- **Alternatives considered**: a `content_hash` column on `cards` → migration and a second unique
  index; a hash of the summary only → the spec says "same content", not "same summary".

## R5. Outcome cards (FR-043)

- **Decision**: One outcome call gives one item and these cards, in one transaction:
  - `seq 0`, type `outcome`: title = first line of the summary (max 120 chars), summary = the summary,
    keywords = the tags, atoms = one `problem` atom per problem (text + " Fix: " + fix), one
    `rejected` atom per rejected option (option + " Reason: " + reason).
  - `seq 1..n`, type `decision`, one per decision: title = the decision text (max 120 chars),
    summary = the decision text + " Reason: " + reason, atoms = one `decision` atom, one `reason`
    atom when given, and one `rejected` atom per rejected option of the same call.
  - All cards: project = the outcome project, `occurred_at` = the call time, `importance = 4` (R6),
    `model = ''`, `cost_usd = 0`, `prompt_version = 0`.
- **Rationale**: Cards are made with no LLM (SC-007). The atom types `reason`, `rejected`, `problem`
  are new values in the free-form `atoms_json`; `get_card` already shows any atom type.
- **Alternatives considered**: one card per outcome with all decisions in atoms → `get_decisions`
  then cannot return one card id per decision, and search ranks a long card lower.

## R6. Outcome cards rank above session cards (US3 scenario 4)

- **Decision**: Allow `importance = 4` in the store (`validateCard`: 1..4). Only the outcome path
  writes 4. `search.importanceFactor(4) = 1.75` (3 gives 1.5). The carder validation stays 1..3.
- **Rationale**: Ranking is `BM25 × importance × freshness` (feature 001). A higher importance factor
  is the existing lever and needs no join to the source table in the hot search query.
- **Alternatives considered**: pin outcome cards (they then never age, and pinned means "profile");
  a source-kind factor in the score (needs a join in `candidatesSQL` for every search).

## R7. Links to session cards (FR-045)

- **Decision**: Outcome cards get entities, then the existing auto-link rule of feature 005 runs:
  - each tag `key:value` gives a `topic` entity `value`; a tag without a colon gives a `topic` entity;
  - each existing entity of the project's cards (kinds `tech` and `topic`) whose name occurs as a
    whole word in the outcome text is added to the card.
  - The outcome card and its decision cards are also linked to each other (`related`, `auto`).
  Then `autoLinkCardTx` links them to the session cards of the same project within 7 days.
- **Rationale**: Same link rule as the carder, no LLM, deterministic.
- **Alternatives considered**: link by time only (no shared entity) → a new link rule with no second use.

## R8. Failure log storage (FR-052)

- **Decision**: New migration `0004_mcp_failures.sql` with the table `mcp_failures`
  (`id`, `tool`, `error`, `failed_at`). The daemon inserts one row per report and deletes rows older
  than 7 days in the same transaction. `memortex status` and `GET /status` read the count of the
  last 24 hours and the newest row.
- **Rationale**: `memortex status` is another process: it reads the store, not the daemon memory.
  The count survives a daemon restart. The table is small and pruned.
- **Alternatives considered**: keep the count in daemon memory → `status` (separate process) cannot
  see it, and a restart loses it; reuse `source_warnings` → it is keyed by source and kind and keeps
  only one row, so it cannot count.

## R9. Unknown tool names and argument errors (FR-050, FR-051)

- **Decision**: Add a receiving middleware on the SDK server (`AddReceivingMiddleware`, go-sdk
  v1.8.0) for the method `tools/call`:
  - unknown name → a `CallToolResult` with `isError: true` and the text "unknown tool "<name>";
    available tools: about_me, find_similar_features, …" (sorted list);
  - any result with `isError: true` and any JSON-RPC error of a known tool (for example a schema
    error) → one failure report (R10).
- **Rationale**: The SDK answers an unknown tool with a JSON-RPC error "unknown tool" and no list.
  A middleware is the documented hook and keeps the tool bodies unchanged.
- **Alternatives considered**: a catch-all tool → the SDK has none; wrapping each tool → misses
  unknown names and schema errors.

## R10. Failure reports from the MCP process

- **Decision**: The middleware calls `Daemon.ReportFailure(tool, time, errorText)` in a goroutine with
  a 2 s timeout. It never sends tool arguments. The daemon masks the text with `redact` and cuts it to
  300 chars. When the daemon does not run, or the report fails, the MCP process writes one line to
  stderr (existing logger). A failure of `record_outcome` with "daemon does not run" goes to stderr
  only.
- **Rationale**: A report must not slow the answer to the agent. Masking happens in the daemon
  because `mcpserver` must not import `redact` (R2); the error texts of `mcpserver` are fixed safe
  texts already (feature 006).

## R11. Default project exclusion (FR-032)

- **Decision**: At start, the `mcp` command reads its working folder (`os.Getwd`), masks it with
  `redact`, and runs `store.ProjectFromCwd` with the project rules of the config (features 015-016).
  The slug goes to the server with `mcpserver.WithCurrentProject(slug)`. No match → no exclusion.
- **Rationale**: Claude Code starts the MCP server in the project folder of the session. It is the
  same rule as the collector, so the slug matches the stored project.
- **Alternatives considered**: ask the agent to always pass `exclude_project` → rules files that omit
  it get their own project back.

## R12. Module filter (FR-022)

- **Decision**: SQL selects all decision rows of the project (cards of type `decision`, and
  `json_each(atoms_json)` rows with `type = 'decision'`), newest first, at most 2 000 rows. Go filters
  them by module: split the title, keywords, entity names and atom text into words with
  `unicode.IsLetter || unicode.IsDigit` (plus `_`, `-`, `.`), compare with `strings.EqualFold`.
  Before the compare, `.` and `-` are trimmed from both ends of each word and of the module, so
  `auth.` at the end of a sentence matches `auth`, while `auth.v2` and `auth-service` stay one word.
- **Rationale**: Go `regexp` `\b` is ASCII-only, so it fails on Cyrillic. 2 000 rows filter in well
  under 10 ms.
- **Alternatives considered**: FTS `MATCH` on the module → it also matches prefixes and word forms,
  not "whole word"; SQL `LIKE` → matches inside words.

## R13. Search with several types and an excluded project (FR-031)

- **Decision**: `store.CandidateQuery` and `search.Query` get `Types []string` and
  `ExcludeProject string`. The candidate SQL adds `card_type IN (…)` and
  `project_id NOT IN (SELECT id FROM projects WHERE slug = ? COLLATE NOCASE)`. The existing `Type`
  field stays for old callers. `find_similar_features` asks for `limit × 3` candidates, groups by
  project, orders the projects by their best score, and cuts the total to `limit`.
- **Rationale**: Filtering inside the FTS query keeps the BM25 candidate window for the other
  projects; filtering after the search would leave too few results.

## R14. Request body size for `POST /outcomes`

- **Decision**: The API middleware keeps 64 KiB for all routes, except `POST /outcomes`: 256 KiB.
- **Rationale**: The largest valid outcome (summary 2 000 chars, 60 list items of up to 500 + 500
  chars, Cyrillic = 2 bytes per char) is about 125 KiB of JSON.
- **Alternatives considered**: smaller field limits → too short for real decisions with reasons.

## Small decisions

- **Project lookup**: `slug = ? COLLATE NOCASE`. Unknown slug → up to 5 closest known slugs by
  Levenshtein distance, ties by slug order. Pure Go, no new module.
- **Unknown project in `record_outcome`**: the daemon lower-cases the slug like `ProjectFromCwd`
  (feature 015), checks it (1-100 chars, no `/`, `\` or control characters) and calls
  `store.EnsureProject` (name = slug, no path).
- **Outcome source**: one `sources` row, kind `outcome`, name `Agent outcomes`, created on the first
  outcome. It has no sync runs; status lists it like other sources with its item and card counts.
- **Pause**: `POST /outcomes` works while the user pause is on (spec edge case).
- **Events**: after a stored outcome the daemon publishes the existing `card.created` event on the
  hub for each new card, so open clients refresh. A duplicate call publishes nothing.
- **Source kind in answers**: `claude_code` → `session`, `git` → `git`, `outcome` → `outcome`,
  other kinds → the kind as it is.
