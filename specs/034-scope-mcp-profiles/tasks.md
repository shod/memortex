---

description: "Task list for feature 034: scope in MCP and client profiles"
---

# Tasks: Scope in MCP and Client Profiles

**Input**: Design documents from `/specs/034-scope-mcp-profiles/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (the effective scope, the
profile rules, the team-only gate, the purge). Red tests come with a compiling API stub (project
memory "test-first stub pattern"): stub bodies return "not implemented", and only the fields that
the red tests use are added. `AGENTS.md` requires one end-to-end test per User Story.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US5)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
All stored, compared and printed paths and origins pass `internal/redact` (constitution II).
SQL stays constant: filter with `AND (? = '' OR <table>.scope = ?)` (gosec G202, research R4).

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: the migration and the shared fixtures.

- [x] T001 Add the migration `internal/store/migrations/0011_scope_mcp.sql`: the table `scope_deletions` with the columns of data-model.md (`id` INTEGER PK; `source_kind` TEXT `CHECK (source_kind IN ('repo', 'folder'))`; `source_key` TEXT NOT NULL, redacted; `reason` TEXT NOT NULL; `items` INTEGER NOT NULL; `cards` INTEGER NOT NULL; `deleted_at` TEXT NOT NULL, UTC RFC 3339) and the index `idx_scope_deletions_time` on `deleted_at DESC`. Add the migration test case to `internal/store/migrate_test.go` (schema version 11, forward-only, no row changes).
- [x] T002 [P] Add a shared MCP control-set helper `internal/mcpserver/scopefixture_test.go`: it seeds, with the existing store helpers, one team repository (`github.com/acme/kb`) and one personal repository (`github.com/acme/private-notes`) with cards that share the words `deploy` and `retry`, a team card with a related card and `superseded_by` link to a personal card, one personal profile card, one team and one personal due note, and returns the ids. All scope tests of this feature use it (AGENTS.md "shared helpers").

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: config keys, the effective scope rule and the scope argument on every store read.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T003 [P] Write red tests in `internal/config/scope_test.go` for the new keys (contracts/config-cli-api.md): `[instance] mode` with `normal` (default) and `team-only`; `[mcp] default_scope` with `personal`, `team`, `all` (default `all`); `[mcp.profiles.<name>]` with required `max_scope` and `default_scope`; the name rule `[a-z0-9_-]{1,40}`, not `default`; an unknown key, a bad value and a missing key give an error with file, line and column; `default_scope` that is not a subset of `max_scope` ("`personal` and `team` are not ordered; `all` is wider than both", research R3) marks only that profile invalid.
- [x] T004 Implement the keys in `internal/config/config.go` (the file that parses `[instance]` today): fields `InstanceMode string`, `MCPDefaultScope string`, `MCPProfiles map[string]MCPProfile` with `MaxScope`, `DefaultScope` and `Problem string` (empty when valid). An invalid `mode` or `default_scope` fails the load; an invalid profile only sets `Problem`. Make T003 pass.
- [x] T005 [P] Write red table tests in `internal/mcpserver/scope_test.go` for `effectiveScope(requested string, p Profile, allowlistOK bool, teamOnly bool) (scopeResult, error)`, where `scopeResult` has `Effective string`, `Warning string` and `HideAll bool` (data-model.md, "Effective scope"): every pair of requested (`""`, `personal`, `team`, `all`) × `max_scope`; the empty request uses `default_scope`; an empty intersection gives `ErrScopeOutsideCeiling` whose text is `scope <requested> is outside the ceiling <max> of this client`; an invalid value gives `ErrInvalidScope` with `scope must be personal, team or all`; `allowlistOK = false` keeps the effective scope, sets the warning when the scope includes `team`, and sets "hide all" only in team-only mode (data-model.md).
- [x] T006 Implement `internal/mcpserver/scope.go`: the type `Profile{Name, MaxScope, DefaultScope}`, the built-in profile `default` (`max_scope = all`, `default_scope` = the instance default), `effectiveScope`, and the reply helpers `scopeFields{EffectiveScope string; ScopeWarning string}` with the fixed warning text `allowlist not valid: team items are hidden` (research R11). Make T005 pass.
- [x] T007 Write red store tests in `internal/store/mcpread_scope_test.go`: `RecentCards`, `ShortCardsByID`, `CardDetail` (related cards, `superseded_by` and contradictions to cards outside the scope are left out), `ActiveProjects`, `ProjectBySlugFold`/`ProjectSummary` (a project with no card in the scope is "not found"), `DecisionRows` each take a `scope` argument (`find_similar_features` reads through `search.Query.Scope`, which exists) (`""`/`all`, `personal`, `team`) and return only rows of that scope; limits count only rows of the scope (research R4).
- [x] T008 Add the `scope` argument to the reads in `internal/store/mcpread.go` and `internal/store/agentread.go`, with constant SQL `AND (? = '' OR c.scope = ?)`; filter the joined link rows by the scope of the linked card. Update all callers in `internal/mcpserver`, `internal/api` and `internal/app` to pass `""` for now. Make T007 pass.
- [x] T009 Add the `scope` field to every item type in `internal/mcpserver/types.go` (`ShortCard`, `FullCard`, related cards, `LatestCard`, `DecisionItem`, group members) and fill it from the store rows in `internal/mcpserver/format.go`.

**Checkpoint**: Foundation ready. Every read can filter by scope; the rule exists as one function.

---

## Phase 3: User Story 1 - An agent asks for team knowledge only (Priority: P1) 🎯 MVP

**Goal**: every MCP data tool takes `scope`, uses the effective scope and marks each item.

**Independent Test**: on the control set, every data tool with `scope: team` returns 0 personal
items, and every item has `scope` (quickstart Scenario 1).

### Tests for User Story 1

- [x] T010 [P] [US1] Write red tests in `internal/mcpserver/scope_tools_test.go` with the T002 helper: `search`, `search_context`, `get_card`, `recent`, `about_me`, `get_project_summary`, `find_similar_features`, `get_decisions` and `list_due` with `scope: team` return only team items, each item has `scope`, and the structured result has `effective_scope`; the text first line ends with `(scope: team)`; a call with no scope uses `[mcp] default_scope`; `scope: work` gives the `invalid_scope` error and no items.
- [x] T011 [P] [US1] Write a red leak test in `internal/mcpserver/scope_notfound_test.go`: `get_card` and `rate_card` with a personal card id under `scope: team` give a reply that is byte-equal to the reply for a missing id (FR-013, research R5); `about_me` under `team` holds no profile entry (FR-015); `get_project_summary` for a project with only personal cards gives the "unknown project" reply (FR-016); a team card's related list does not name the personal card (FR-014); `find_similar_features` under `team` shows no group of a project with only personal cards, and `get_decisions` under `team` lists no personal decision card (FR-016).

### Implementation for User Story 1

- [x] T012 [US1] Add `Scope string` with `jsonschema:"personal, team or all"` to every data tool input in `internal/mcpserver/tools.go` and `internal/mcpserver/agenttools.go`; each tool body calls `effectiveScope` first and passes the result to the store and `search.Query.Scope`. `list_due` keeps its argument and now also goes through `effectiveScope` (contracts/mcp-tools.md).
- [x] T013 [US1] Add `scopeFields` to every answer type in `internal/mcpserver/types.go` and the `(scope: <s>)` text suffix in `internal/mcpserver/format.go` when the effective scope is not `all`; add `scope_warning` when the allowlist state (`store.ScopeState`) is not `ok` and the effective scope includes `team` (FR-017).
- [x] T014 [US1] Make the "not found" path equal for hidden and missing ids in `internal/mcpserver/tools.go` and `internal/mcpserver/ratecard.go`: `rate_card` reads the card with the effective scope before it calls the daemon; no mark is sent for a hidden card (FR-012). Make T010 and T011 pass.
- [x] T015 [US1] Update the tool descriptions in `internal/mcpserver/server.go` with one short sentence about `scope` (FR-030).
- [x] T016 [US1] Write the US1 end-to-end test `internal/app/mcp_scope_e2e_test.go`: config with a bundle → daemon collects the control set fixtures → scope recompute → `memortex mcp` over an in-memory transport → `search` with `scope: team` returns 0 personal items (SC-001).

**Checkpoint**: User Story 1 works alone (MVP).

---

## Phase 4: User Story 2 - A client profile sets a ceiling (Priority: P1)

**Goal**: `memortex mcp --profile <name>` applies `max_scope` and `default_scope` to every call.

**Independent Test**: with `max_scope: team`, no reply of any data tool with any scope value holds a
personal item; no profile gives the old results (quickstart Scenarios 2 and 3).

### Tests for User Story 2

- [x] T017 [P] [US2] Write red tests in `internal/mcpserver/profile_test.go`: a server built with `WithProfile(Profile{MaxScope: "team", DefaultScope: "team"})` returns 0 personal items for every data tool × every scope value (SC-002); `scope: all` gives `effective_scope: team`; `scope: personal` gives `scope_outside_ceiling` with the ceiling named and no items.
- [x] T018 [P] [US2] Write red CLI tests in `internal/app/mcp_profile_test.go`: `mcp --profile missing` and `mcp --profile bad` (an invalid profile) exit with code 2, print `mcp: profile "<name>": <problem>` on stderr and serve no tool (FR-011); `mcp` with no flag uses the built-in `default` profile with `[mcp] default_scope`; a test fails when the command ignores `--profile` (AGENTS.md "config key test").

### Implementation for User Story 2

- [x] T019 [US2] Add the option `WithProfile(Profile)` in `internal/mcpserver/server.go`; every tool, also `rate_card`, uses it (FR-012). Make T017 pass.
- [x] T020 [US2] Add the flag `--profile <name>` to the `mcp` command in `internal/app/cli.go` and `internal/app/mcp.go`: resolve the profile from `config.MCPProfiles`, exit 2 on an unknown or invalid profile before the server starts, and write the profile name (not call arguments) to the MCP usage log (contracts/config-cli-api.md). Make T018 pass.
- [x] T021 [US2] Write the golden test `internal/mcpserver/scope_compat_test.go`: with no `[mcp]` keys and no profile, the fixed call set of features 006 and 018 gives the same replies as before, except the new `scope` and `effective_scope: all` fields (SC-004).
- [x] T022 [US2] Write the US2 end-to-end test in `internal/app/mcp_profile_e2e_test.go`: `config.toml` with `[mcp.profiles.docs-writer]` → `mcpCommand` with `--profile docs-writer` over an in-memory transport → `search` with `scope: all` returns only team cards.

**Checkpoint**: User Stories 1 and 2 work alone.

---

## Phase 5: User Story 3 - A team-only instance never stores personal data (Priority: P1)

**Goal**: the gate before storage, the purge after a demotion, the start check and the refused
writes.

**Independent Test**: a `team-only` instance on the control set holds 0 personal rows and makes
0 LLM calls for personal sessions (quickstart Scenario 4).

### Tests for User Story 3

- [x] T023 [P] [US3] Write red table tests in `internal/app/scope_gate_test.go` for the gate `Decide(facts) (decision, scope, rule)` (research R6): no valid snapshot → `defer`; valid allowlist and a matched origin with all touched repositories team → `admit` with the rule; a non-matching origin, a touched personal repository, or a cwd outside a repository → `skip`; the bundle repository → `admit` with `bundle repository`.
- [x] T024 [P] [US3] Write red collector tests in `internal/collector/claudecode/gate_test.go` and `internal/collector/markdown/gate_test.go`: `defer` keeps the read position and stores nothing; `skip` advances the position and stores nothing; a `skip` after an earlier `admit` of the same session drops the stored item and its rows (`DropItem`); `admit` stores the item with scope `team`; a test fails when a collector writes without asking the gate.
- [x] T025 [P] [US3] Write red store tests in `internal/store/scope_purge_test.go`: `PurgePersonal(ctx)` deletes every `personal` row of `items`, `segments`, `cards`, `entities`, `card_links` and their search rows in one transaction, removes queued segments by `batch_id` (AGENTS.md), writes one `scope_deletions` row per source with `items` and `cards` counts, and a second run changes nothing; `CountPersonal(ctx)` counts personal rows; `DropItem(ctx, itemID, reason)` removes one item and its derived rows.
- [x] T026 [P] [US3] Write red tests in `internal/app/scope_teamonly_test.go`: in `team-only` mode with an invalid or missing allowlist the recompute writes no scope and nothing is deleted (FR-025); with a valid allowlist a source that stops matching is purged within one recompute and logged with a fixed message (FR-024); the daemon start with `CountPersonal > 0` exits 2 with `team-only mode needs a database with team items only; set a new data folder (--data-dir)` (FR-023).
- [x] T027 [P] [US3] Write red API tests in `internal/api/teamonly_test.go`: in `team-only` mode `POST /notes`, `POST /outcomes` and the card exchange import return HTTP 403 with `{"error": {"code": "team_only", ...}}` and store nothing (research R8); the MCP `record_note` and `record_outcome` show the same message; add a CLI case in `internal/app/note_teamonly_test.go`: the CLI note command against a `team-only` daemon prints the same message, exits with a non-zero code and stores nothing (spec Edge Cases).

### Implementation for User Story 3

- [x] T028 [US3] Add `PurgePersonal`, `CountPersonal`, `DropItem` and `RecordScopeDeletion` to `internal/store/scope.go`, and a write variant in `internal/store/docs.go` that stores an item, its repository or folder row and the reason with a decided scope `team` in one transaction (research R6). Make T025 pass.
- [x] T029 [US3] Add the `ScopeGate` interface (`Decide`) next to `RepoProbe` in `internal/collector/claudecode/scope.go` and in `internal/collector/markdown/walk.go`; call it before any store write; a nil gate keeps the 030 behavior (normal mode). Make T024 pass.
- [x] T030 [US3] Implement the gate in `internal/app/scope.go` from the scope runner's last valid snapshot (`cached`), with the bundle matcher of `internal/bundle`; after each recompute in `team-only` mode with a valid allowlist, call `PurgePersonal`; with an invalid allowlist, skip `ApplyScope` scope writes. Log each deletion with a fixed message and the redacted source key. Make T023 and T026 pass.
- [x] T031 [US3] Wire `team-only` in `internal/app/run.go`: the start check with `CountPersonal`; the gate into both collectors; no profile cards from `profile.md`; the card exchange import off; pass the mode to the API server. Return 403 `team_only` from `handleNotes`, `handleOutcomes` and the import endpoint in `internal/api/server.go`, and map it to the MCP error text in `internal/mcpserver/note.go` and `internal/mcpserver/outcome.go`. Make T027 pass.
- [x] T032 [US3] Make the read path hide all items in `team-only` mode while the allowlist state is not `ok`: pass `teamOnly` and the state to `effectiveScope` in `internal/mcpserver/scope.go` and to the CLI search in `internal/app/search.go`.
- [x] T033 [US3] Write the US3 end-to-end test `internal/app/teamonly_e2e_test.go`: config with `[instance] mode = "team-only"` and a new data folder → daemon collects the control set → open the database read-only → 0 personal rows in each table and 0 carder calls for personal sessions (fake provider counter) → remove the team rule → after one recompute the source is gone and one `scope_deletions` row exists (SC-003, SC-006).

**Checkpoint**: User Stories 1–3 work alone.

---

## Phase 6: User Story 4 - The agent explains why an item has its scope (Priority: P2)

**Goal**: the tools `explain_scope` and `list_sources` without leaks to a team-ceiling client.

**Independent Test**: explain two repositories by path, URL and card id; list sources with the
ceilings `all` and `team` (quickstart Scenario 5).

### Tests for User Story 4

- [x] T034 [P] [US4] Write red store tests in `internal/store/scope_sources_test.go`: `ListSources(ctx, scope, kind, limit)` returns source rows (`kind`, `name`, `scope`, `rule`, `items`, `cards`, `checked_at`) only inside the scope, team first then by name, with `total` counting only those sources; `ExplainSource(ctx, root, origin)` returns the stored scope, origin, reason and `checked_at`, or `indexed = false`; `CardSources(ctx, cardID, scope)` lists the sources of a card inside the scope.
- [x] T035 [P] [US4] Write red tests in `internal/mcpserver/explain_test.go` and `internal/mcpserver/sources_test.go`: exactly one of `path` (1-1024 chars), `url` (1-1024 chars) or `card_id` (> 0); a team path gives `scope: team`, the origin and `pattern <p>`; a personal path under the ceiling `all` gives `personal` and `no match`; a card gives `strictest scope of its sources`; under the ceiling `team`, every personal source, personal card and missing card gives only `kind: hidden` and `message: not in team scope` (FR-027); `list_sources` `limit` is 1-200 with default 50; under the ceiling `team` personal sources do not appear in `sources` or in `total` (FR-028); with an invalid allowlist every source is `personal` and the reply has the warning.
- [x] T036 [P] [US4] Write the leak test `internal/mcpserver/scope_leak_test.go`: under the ceiling `team`, collect every reply and error of all fourteen tools with the T002 helper data and assert that no reply holds the personal origin, root path, card title or count (SC-005); also read the MCP usage log of the session and assert that it holds no personal card id, title or path (spec Edge Cases, usage statistics).

### Implementation for User Story 4

- [x] T037 [US4] Implement `ListSources`, `ExplainSource` and `CardSources` in `internal/store/scope.go` over `scope_repos`, `scope_folders` and `item_repos`, with constant SQL. Make T034 pass.
- [x] T038 [US4] Add the options `WithSourceResolver(func(path string) (root, origin string, ok bool))` and `WithOriginNormalizer(func(url string) string)` and `WithAllowlistMatcher(func(origin string) (scope, rule string))` in `internal/mcpserver/server.go`; wire them in `internal/app/mcp.go` from `internal/gitrepo`, `internal/redact` and `internal/bundle` (research R9). No arch-lint change.
- [x] T039 [US4] Implement `explain_scope` in `internal/mcpserver/explain.go` and `list_sources` in `internal/mcpserver/sources.go` with the reply fields of data-model.md; register both in `internal/mcpserver/server.go`, so the tool list has fourteen tools (FR-030). Update the tool list tests and the `doctor` tool count check. Make T035 and T036 pass.
- [x] T040 [US4] Write the US4 end-to-end test in `internal/app/mcp_explain_e2e_test.go`: config with a bundle → daemon collects two fixture repositories → recompute → `memortex mcp --profile docs-writer` → `list_sources` shows only the team repository and `explain_scope` for the personal path gives `hidden`.

**Checkpoint**: User Stories 1–4 work alone.

---

## Phase 7: User Story 5 - The tray shows the scope state (Priority: P3)

**Goal**: the tooltip scope line and the warning state from `GET /status`.

**Independent Test**: tooltip text and icon state for a valid, an invalid and no bundle
(quickstart Scenario 6).

### Tests for User Story 5

- [x] T041 [P] [US5] Write red tests in `internal/app/status_scope_test.go` and `internal/api/status_test.go`: `GET /status` and `status --json` have `scope.mode` (`normal` | `team-only`) and `scope.items` (`{personal, team}`); `status` text shows `mode: team-only` and the `scope_deletions` count of the last 7 days in `team-only` mode.
- [x] T042 [P] [US5] Write red table tests in `internal/tray/view_test.go`: with `scope.state = ok` the tooltip has `Scope: team N · personal M · allowlist ok (read HH:MM)`; `invalid` gives `allowlist invalid` and the warning icon state (FR-032); a missing file gives `allowlist missing`; `none` gives no scope line and the old icon state; `team-only` starts the line with `Team-only.` (FR-033); the daemon not available shows no old counts.

### Implementation for User Story 5

- [x] T043 [US5] Add `Mode string` and `Items ScopeCards` to `ScopeStatus` in `internal/apiproto/types.go`; add `ItemCountsByScope` to `internal/store/scope.go`; fill both in `internal/app/status.go` and the status handler of `internal/api`. Make T041 pass.
- [x] T044 [US5] Add the scope line and the warning state to `View` in `internal/tray/view.go` (state from `internal/tray/state.go`). Make T042 pass.
- [x] T045 [US5] Write the US5 integration test in `internal/tray/integration_test.go` with the API test server (`api.New`): a valid bundle, then an invalid `sources.yaml`, and check the tooltip and the icon state after one update (SC-008).

**Checkpoint**: all user stories work alone.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T046 [P] Add the scope benchmark case `scope: team` on 10,000 cards to `internal/mcpserver/bench_test.go`, scaled by `MEMORTEX_PERF_SLACK`; add an index on `cards(scope)` in a new migration only if the benchmark fails NFR-01 (research R12, SC-007).
- [x] T047 [P] Write the masking test `internal/mcpserver/scope_redact_test.go`: an `explain_scope` path with a token-like segment and a bundle problem with a secret never appear unmasked in replies, warnings or the log (FR-035).
- [x] T048 [P] Update the user docs: `docs/prd.md` FR-50 tool list (fourteen tools, add `explain_scope` and `list_sources`), the config reference for `[instance] mode`, `[mcp] default_scope` and `[mcp.profiles.*]`, and the MCP setup guide with `memortex mcp --profile`.
- [x] T049 Compare `quickstart.md` and the user docs with the tests: each described behavior has a test (AGENTS.md); add the missing tests.
- [x] T050 Run `mise exec -- golangci-lint run ./internal/...`, `mise run check` and `graphify update .`; all must pass.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup. Blocks all user stories.
- **US1 (Phase 3)**: depends on Phase 2.
- **US2 (Phase 4)**: depends on Phase 2; uses `effectiveScope` and the tool wiring of US1 (T012).
- **US3 (Phase 5)**: depends on Phase 2; T032 depends on T006.
- **US4 (Phase 6)**: depends on Phase 2 and T012 (the scope argument on tools).
- **US5 (Phase 7)**: depends on Phase 2 only (status and tray).
- **Polish (Phase 8)**: depends on all stories.

### Within Each User Story

- Red tests first, with a compiling stub; then the implementation; then the end-to-end test.
- Store before mcpserver; mcpserver before app wiring.

### Parallel Opportunities

- T002 with T001; T003, T005, T007 in Phase 2.
- In each story, the test tasks marked [P].
- US3 and US5 can run next to US1/US2 after Phase 2, because they touch other files.

---

## Parallel Example: User Story 3

```text
Task: "T023 gate table tests in internal/app/scope_gate_test.go"
Task: "T024 collector gate tests in internal/collector/claudecode/gate_test.go and internal/collector/markdown/gate_test.go"
Task: "T025 purge tests in internal/store/scope_purge_test.go"
Task: "T027 API team_only tests in internal/api/teamonly_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate with quickstart Scenario 1.

### Incremental Delivery

1. US1 → agents can ask for team scope (MVP).
2. US2 → the ceiling per client.
3. US3 → the hard wall of a `team-only` instance.
4. US4 → explanations for the team.
5. US5 → the tray line.
