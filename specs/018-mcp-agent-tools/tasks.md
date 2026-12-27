# Tasks: MCP Agent Tools

**Input**: Design documents from `/specs/018-mcp-agent-tools/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. The constitution (VI) requires test-first for redaction, ranking and core logic,
with fixtures in `testdata/`. Write each test task before its implementation task and see it fail
first. A test task may add a compile stub (zero values) of the API it tests, so the package builds.

**Organization**: Tasks are grouped by user story so each story can be built and tested alone.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: The user story of the task (US1, US2, US3, US4)
- Each description names the exact file path

## Path Conventions

- Store: `internal/store/`; search: `internal/search/`; MCP tools: `internal/mcpserver/`
- New package: `internal/outcome/`; API: `internal/api/`, `internal/apiproto/`, `internal/apiclient/`
- Wiring and CLI: `internal/app/`; clients: `internal/tui/`, `internal/tray/`, `internal/panel/`
- Contracts: `specs/018-mcp-agent-tools/contracts/` (`mcp-tools.md`, `http-api.md`, `store-api.md`)

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: The new package, its architecture rule and the shared fixtures.

- [x] T001 Create the package `internal/outcome` with `doc.go` (package comment: validation, masking, hashing and card build of agent outcomes; see `specs/018-mcp-agent-tools/research.md` R2-R5). Add the component `outcome: { in: internal/outcome/** }` to `.go-arch-lint.yml` with `mayDependOn: [store, redact]`, and add `outcome` to nothing else (`app` has `anyProjectDeps`). Run `mise exec -- go-arch-lint check`.
- [x] T002 [P] Create the two-project fixture helper `seedAgentFixture(t, st)` in `internal/mcpserver/agentfixture_test.go`: projects `stargazer` (path `C:\Projects\stargazer`) and `scribe` (path `C:\Projects\scribe`) and `tripbot`; for each, cards of types `task`, `error_fix`, `decision`, `note`, `run` about "login" and other words, dates from 2026-07-01 to 2026-11-10; `tech` entities (`flutter`, `firebase`, `riverpod`, `sqlite`); one pinned card in `stargazer`; decision cards and `note` cards with `decision` atoms that name modules `auth` and `payments` (one with non-ASCII text: `módulo auth`, in a note titled "Decisión sobre autenticación"); a card with a broken `atoms_json`. Use the existing helpers of `internal/mcpserver/helpers_test.go` (`seedCardFrom`) and a fixed clock `2026-11-11T12:00:00Z`.
- [x] T003 [P] Create the outcome fixtures in `internal/outcome/testdata/`: `valid.json` (2 decisions with reasons, 1 rejected option, 1 problem with a fix, tags `module:auth`, `type:feature`), `strings.json` (lists of plain strings), `limits/*.json` (empty summary; summary of 2 001 chars; 21 decisions; a decision text of 501 chars; a tag with a space; a tag of 51 chars; project with `\`), and `secrets.json` (the secret test set of `internal/redact/testdata` placed in every text field of an outcome).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Store and search changes that all stories use.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 [P] Write the failing store tests in `internal/store/cards_test.go`: `CreateCard` accepts type `outcome` and importance 4; it rejects importance 5 and 0 ("importance %d is not in 1..4"). Write the failing test in `internal/store/migrate_test.go` (or the existing schema test) that a new store has `user_version = 4` and the table `mcp_failures` with the columns `id`, `tool`, `error`, `failed_at` and the index `idx_mcp_failures_time`.
- [x] T005 Add `outcome` to `cardTypes` and change the importance rule to 1..4 in `internal/store/cards.go`. Add `internal/store/migrations/0004_mcp_failures.sql`: `CREATE TABLE mcp_failures (id INTEGER PRIMARY KEY, tool TEXT NOT NULL, error TEXT NOT NULL, failed_at TEXT NOT NULL)` and `CREATE INDEX idx_mcp_failures_time ON mcp_failures(failed_at DESC)` (data-model.md "Table `mcp_failures`"). Update every test or golden file that asserts schema version 3. Do not change `internal/carder/validate.go` (LLM cards stay 1..3 and without `outcome`). Make the T004 tests pass.
- [x] T006 [P] Write the failing tests for the new candidate filters in `internal/store/candidates_test.go` (research R13): `Types: []string{"task","decision"}` returns only those types; `ExcludeProject: "Stargazer"` (other case) drops all cards of `stargazer`; an unknown `ExcludeProject` drops nothing; the old `CardType` field still works; `Types` and `CardType` together give their intersection.
- [x] T007 Add `Types []string` and `ExcludeProject string` to `store.CandidateQuery` and the SQL in `internal/store/candidates.go`: `card_type IN (…)` when `Types` is not empty, and `(? = '' OR c.project_id IS NULL OR c.project_id NOT IN (SELECT id FROM projects WHERE slug = ? COLLATE NOCASE))`. Build the `IN` list with placeholders, never with string concatenation of values. Make the T006 tests pass.
- [x] T008 [P] Write the failing tests in `internal/search/search_test.go` and `internal/search/rank_test.go`: `Query.Types` and `Query.ExcludeProject` pass to the store; `importanceFactor(4) == 1.75`, `importanceFactor(5) == 1.75`; with equal BM25 and date, an importance-4 card ranks above an importance-3 card (research R6).
- [x] T009 Add `Types` and `ExcludeProject` to `search.Query` in `internal/search/search.go` and `importanceFactor` level 4 = 1.75 in `internal/search/rank.go`. Make the T008 tests pass.
- [x] T010 Add `outcome` to the card type lists in `internal/mcpserver/input.go`, `internal/api/params.go` and `internal/panel/page_search.go`, and to the `type` description of `searchInput` in `internal/mcpserver/server.go`. Add a test row for `type=outcome` in the existing type-validation tests of each package.

**Checkpoint**: The store accepts outcome cards and failure rows; search can filter by several types and exclude a project.

---

## Phase 3: User Story 1 - The agent gets project context at the specify stage (Priority: P1) 🎯 MVP

**Goal**: `get_project_summary`, `search_context` and `find_similar_features` work from an MCP client.

**Independent Test**: On the T002 fixture, call the three tools from the in-memory MCP test client; each answer is compact, has card ids and dates, and follows `contracts/mcp-tools.md`.

### Tests for User Story 1 ⚠️

- [x] T011 [P] [US1] Write the failing store tests in `internal/store/agentread_test.go` for `ProjectBySlugFold` (`Stargazer` finds `stargazer`; unknown gives `ErrNotFound`) and `ProjectSummary(ctx, ns, projectID, now)` (data-model.md "Project summary"): first and last activity and card count; `technologies` = top 10 `tech` entities by card count, ties by name; `agreements` = pinned cards first, then the newest `decision` cards, max 7; `latest_work` = newest cards of the last 30 days, max 7; a project with no card in 30 days gives `latest_work` empty and `LastKnown` = its newest card.
- [x] T012 [P] [US1] Write the failing tool tests in `internal/mcpserver/projectsummary_test.go` with the T002 fixture: the text and structured answer of `contracts/mcp-tools.md` "`get_project_summary`"; `Stargazer` works; an unknown slug `stargazr` gives `isError` with `unknown project "stargazr"; known projects: stargazer, …` (max 5, closest by Levenshtein, ties by slug); an empty database gives "no projects yet"; the "Latest work (last known):" header for an old project.
- [x] T013 [P] [US1] Write the failing tool tests in `internal/mcpserver/searchcontext_test.go`: for 5 argument sets (query only; project; type `outcome`; limit; a query with no searchable words), `search_context` returns the same text and structured content as `search` (FR-002); a bad limit gives the same error as `search`.
- [x] T014 [P] [US1] Write the failing tool tests in `internal/mcpserver/similar_test.go` with the T002 fixture (FR-030…FR-033): `find_similar_features(query: "login", exclude_project: "stargazer")` returns only `scribe` and `tripbot` cards of types `task`, `error_fix`, `decision`, `run`, `outcome`; groups ordered by best card score; total ≤ 7 by default and ≤ `limit`; `limit` 0 and 21 give errors ("invalid limit: must be 1-20"); a server built with `WithCurrentProject("stargazer")` excludes `stargazer` when `exclude_project` is not given; an explicit `exclude_project` wins over the current project; all matches in the excluded project give `No similar work in other projects for "login".`
- [x] T015 [P] [US1] Write the failing test in `internal/app/mcp_test.go` for `currentProjectSlug(cwd string, cfg config.Config, home string) string` (research R11): `C:\Projects\stargazer` gives `stargazer` and `C:\Projects\stargazer\lib` gives `lib` (the same last-folder rule as the collector); a Claude Code worktree path of `stargazer` gives `stargazer`; the home folder gives `""`; the cwd is masked with `redact` before `store.ProjectFromCwd`.

### Implementation for User Story 1

- [x] T016 [US1] Implement `ProjectBySlugFold` and `ProjectSummary` (returns `ProjectSummaryRow{Project; FirstActivity, LastActivity time.Time; Cards int; Technologies []string; Agreements, LatestWork []ShortCardRow; LastKnown *ShortCardRow}`) in `internal/store/agentread.go`. Use the existing `ShortCardRow` scan helpers of `internal/store/mcpread.go`. Make the T011 tests pass.
- [x] T017 [US1] Implement the closest-slug helper `closestSlugs(input string, slugs []string, n int) []string` (Levenshtein on lower-case runes, ties by slug) in `internal/mcpserver/slugs.go` with a table test in `internal/mcpserver/slugs_test.go`.
- [x] T018 [US1] Implement the `get_project_summary` tool in `internal/mcpserver/agenttools.go`: input `projectSummaryInput{Project string}` (`jsonschema:"project slug, case-insensitive"`), answer type `ProjectSummaryAnswer` in `internal/mcpserver/types.go`, text format in `internal/mcpserver/format.go`, the unknown-project error as a `userError`. Register it in `New` in `internal/mcpserver/server.go` with the description of `contracts/mcp-tools.md`. Make the T012 tests pass.
- [x] T019 [US1] Register `search_context` in `internal/mcpserver/server.go` with the same handler as `search` (`bind(s, searchTool)`) and the description of `contracts/mcp-tools.md`. Make the T013 tests pass.
- [x] T020 [US1] Add `WithCurrentProject(slug string) Option` to `internal/mcpserver/server.go` and implement `find_similar_features` in `internal/mcpserver/agenttools.go`: input `similarInput{Query string; ExcludeProject string; Limit *int}`, `checkQuery`, limit 1-20 default 7, `search.Query{Types: task, error_fix, decision, run, outcome; ExcludeProject; Limit: limit*3}`, group by project in score order, cut to `limit`; answer `SimilarAnswer{Query, Excluded string; Groups []ProjectGroup}`. Make the T014 tests pass.
- [x] T021 [US1] Implement `currentProjectSlug` in `internal/app/mcp.go` (`os.Getwd` → `redact.Default().Redact` → `store.ProjectFromCwd(masked, projectRules(cfg, home))`) and pass `mcpserver.WithCurrentProject` in `newMCPServer`. A `Getwd` error gives no option. Make the T015 tests pass.

**Checkpoint**: The specify-stage tools of the rules file work (MVP).

---

## Phase 4: User Story 2 - The agent checks past decisions at the plan stage (Priority: P2)

**Goal**: `get_decisions(project, module?, limit?)` lists decisions with the reason, the rejected options and the source kind.

**Independent Test**: On the T002 fixture, call `get_decisions` with and without `module` and check the filter, the order and the fields.

### Tests for User Story 2 ⚠️

- [x] T022 [P] [US2] Write the failing store tests in `internal/store/agentread_test.go` for `DecisionRows(ctx, ns, projectID, max)` (research R12, data-model.md "Decision item"): cards of type `decision` give one row with `AtomIndex = -1`; `decision` atoms of other cards give one row each with the atom text; a `decision` card with decision atoms gives one row; `reason` and `rejected` atoms of the card fill `Reason` and `Rejected`; `SourceKind` comes from `sources.kind`; entity names are filled; order is `occurred_at` DESC, card id DESC, atom index; a card with broken `atoms_json` is skipped without an error; at most `max` rows.
- [x] T023 [P] [US2] Write the failing table tests for `matchesModule(module string, fields ...string) bool` in `internal/mcpserver/module_test.go`: `auth` matches `Auth flow`, `module:auth`, `módulo auth`; it does not match `oauth`, `authorize` or `auth-service` (`-` is a word character, so `auth-service` is one word); non-ASCII module `école` matches `École prête`; word chars are letters, digits, `_`, `-`, `.`.
- [x] T024 [P] [US2] Write the failing tool tests in `internal/mcpserver/decisions_test.go` with the T002 fixture: the text and structured answer of `contracts/mcp-tools.md` "`get_decisions`"; `module: "auth"` keeps only items that name `auth` in title, keywords, entities or atom text; source kinds `session`, `git`, `outcome`; `limit` default 7, `limit` 0 and 51 give errors; `module` of 101 chars gives an error; an unknown project gives the error of `get_project_summary`; a project with no decisions gives `no recorded decisions for <project>` with `isError` false; a module with no match gives `no recorded decisions for <project>, module <module>`.

### Implementation for User Story 2

- [x] T025 [US2] Implement `DecisionRows` (returns `[]DecisionRow{ShortCardRow; AtomIndex int; Text, Reason string; Rejected []string; SourceKind string; Keywords string; Entities []string}`) in `internal/store/agentread.go` with one SQL over `cards` + `json_each(atoms_json)` + `items` + `sources`, and the Go merge of `reason`/`rejected` atoms. Make the T022 tests pass.
- [x] T026 [US2] Implement `matchesModule` in `internal/mcpserver/module.go` (split by `unicode.IsLetter || unicode.IsDigit || r == '_' || r == '-' || r == '.'`, compare with `strings.EqualFold`). Make the T023 tests pass.
- [x] T027 [US2] Implement the `get_decisions` tool in `internal/mcpserver/agenttools.go`: input `decisionsInput{Project, Module string; Limit *int}`, read `DecisionRows(…, 2000)`, filter by module, cut to `limit`, map `claude_code` → `session`; answer `DecisionsAnswer{Project, Module string; Items []DecisionItem}` in `internal/mcpserver/types.go`; text in `internal/mcpserver/format.go`. Register it in `New` with the description of the contract. Make the T024 tests pass.

**Checkpoint**: US1 and US2 work; all read tools exist.

---

## Phase 5: User Story 3 - The agent records the outcome of a feature (Priority: P3)

**Goal**: `record_outcome` stores masked, deduplicated outcome cards through the daemon, with no LLM.

**Independent Test**: Call `record_outcome` with the T003 `valid.json` plus a fake token; the outcome is searchable, the token is masked, and the same call again makes no second copy.

### Tests for User Story 3 ⚠️

- [x] T028 [P] [US3] Write the failing table tests for `Validate` in `internal/outcome/validate_test.go` with the T003 `limits/*.json` (data-model.md "Input entity: Outcome"): `project` required, 1-100 chars, no `/`, `\` or control characters; `summary` required, "1-2 000 chars after trim"; `decisions`, `rejected`, `problems` "0-20 items", each main text "1-500 chars", each reason or fix "0-500 chars"; `tags` "0-20 items; 1-50 chars each; no spaces"; one `FieldProblem{Name, Problem}` per bad field with names like `decisions[3].text`, sorted by name; `valid.json` and `strings.json` give no problems.
- [x] T029 [P] [US3] Write the failing tests for `Mask` and `Hash` in `internal/outcome/hash_test.go` (research R4): `secrets.json` gives `[REDACTED:` in every field and 0 secrets (SC-004); the hash is the same for the same content with other spaces around texts, other tag case and other tag order; it differs for a different decision order, a different reason, a different project; the hash runs on the masked input.
- [x] T030 [P] [US3] Write the failing tests for `Build(in, at)` in `internal/outcome/build_test.go` (research R5, R7, data-model.md "Cards of an outcome"): card `seq 0` type `outcome` with title = first summary line (max 120 chars), keywords = tags, atoms `problem` (`<problem> Fix: <fix>`) and `rejected` (`<option> Reason: <reason>`); one `decision` card per decision with atoms `decision`, `reason` (when given) and all `rejected`; all cards `importance 4`, `occurred_at = at`, `model ""`, `prompt_version 0`; tag `module:auth` gives a `topic` entity `auth`; the item has `kind outcome`, `external_id outcome:<hash>`, masked `meta_json`.
- [x] T031 [P] [US3] Write the failing store tests in `internal/store/outcome_test.go` for `RecordOutcome(ctx, OutcomeRecord) (OutcomeIDs, error)`: the first call creates the source `kind outcome, name Agent outcomes`, the project when unknown (`EnsureProject`, name = slug), the item and the cards, and returns their ids with `Duplicate false`; a second call with the same `external_id` returns the same ids with `Duplicate true` and 0 new cards (SC-005); two calls in parallel goroutines with different content both store, and with the same content store once; outcome cards get the entities of `OutcomeRecord` plus the existing `tech`/`topic` entities of the project whose name is a whole word of the outcome text; links outcome ↔ decision cards and auto links to a session card of the same project 2 days earlier with one shared entity (FR-045); session cards are not changed; a failure in the middle rolls back all rows.
- [x] T032 [P] [US3] Write the failing API tests in `internal/api/outcomes_test.go` with `apitest` and a fake `OutcomeRecorder` (contracts/http-api.md "`POST /outcomes`"): 201 with the answer for a new outcome; 200 with `duplicate: true`; 400 `bad_request` with `fields`; 413 for a body over 256 KiB and 201 for a valid body of 100 KiB (research R14); 503 when `Deps.Outcomes` is nil; 401 without the token; the route works while the pause is on; the request log has no outcome text.
- [x] T033 [P] [US3] Write the failing client tests in `internal/apiclient/outcomes_test.go`: `RecordOutcome` sends the bearer token and the JSON body, decodes 200/201, and returns `*apiproto.APIError` with `Fields` on 400.
- [x] T034 [P] [US3] Write the failing tool tests in `internal/mcpserver/outcome_test.go` with a fake `Daemon`: the new and duplicate texts and structured content of `contracts/mcp-tools.md` "`record_outcome`"; `ErrDaemonNotRunning` gives exactly `the brain daemon does not run; start it. The outcome was not saved`; a `*DaemonError` with field problems gives `outcome not saved: <field>: <problem>; …`; other daemon errors give the texts of the contract table; list items as plain strings are accepted; the server never opens the store read-write.
- [x] T035 [P] [US3] Write the failing ranking test in `internal/search/outcome_rank_test.go`: an outcome card (importance 4) and a session card (importance 3) with the same title and summary and the same date; the outcome card is first for a query of their words (US3 scenario 4).

### Implementation for User Story 3

- [x] T036 [US3] Implement `Input`, `Decision{Text, Reason}`, `Rejected{Option, Reason}`, `Problem{Problem, Fix}` (each with `UnmarshalJSON` that also accepts a plain string), `FieldProblem` and `Validate` in `internal/outcome/validate.go`. Make the T028 tests pass.
- [x] T037 [US3] Implement `Mask(in, *redact.Redactor) Input` and `Hash(in) string` (canonical JSON, `sha256` hex) in `internal/outcome/hash.go`. Make the T029 tests pass.
- [x] T038 [US3] Add `OutcomeRecord{Project string; Item Item; Cards []CardInput; Entities [][]EntityInput}` and `OutcomeIDs{OutcomeCardID int64; DecisionCardIDs []int64; Duplicate bool}` and implement `RecordOutcome` in `internal/store/outcome.go` in one transaction: upsert source, `ensureProjectTx`, `INSERT … ON CONFLICT (source_id, external_id) DO NOTHING`, on conflict read the card ids by `seq`; else `insertCardTx`, project entity match, `linkGraphTx`, outcome ↔ decision links. Reuse the helpers of `internal/store/cardresult.go`. Make the T031 tests pass.
- [x] T039 [US3] Implement `Build(in, at) store.OutcomeRecord` in `internal/outcome/build.go` and `Recorder{Store; Redactor; Now}` with `Record(ctx, in) (store.OutcomeIDs, []FieldProblem, error)` = Validate → Mask → Hash → Build → `Store.RecordOutcome` in `internal/outcome/recorder.go`. Make the T030 tests pass. Add a recorder test that `secrets.json` stores 0 secrets in `cards`, `items` and `entities` (SC-004).
- [x] T040 [US3] Add `OutcomeRequest`, `OutcomeDecision`, `OutcomeRejected`, `OutcomeProblem`, `OutcomeAnswer{OutcomeCardID int64; DecisionCardIDs []int64; Duplicate bool}` to `internal/apiproto/types.go` with a JSON round-trip test in `internal/apiproto/types_test.go`.
- [x] T041 [US3] Add `OutcomeRecorder` and `Deps.Outcomes` to `internal/api/deps.go`; implement `POST /outcomes` in `internal/api/handlers_agent.go` and register it in `routes()` in `internal/api/server.go`; add the 256 KiB body limit for this route only in `internal/api/middleware.go`. Make the T032 tests pass.
- [x] T042 [US3] Implement `RecordOutcome` in `internal/apiclient/client.go`. Make the T033 tests pass.
- [x] T043 [US3] Add the `Daemon` interface, `OutcomeInput`, `OutcomeResult`, `ErrDaemonNotRunning`, `DaemonError{Code string; Fields []FieldProblem}` and `WithDaemon` to `internal/mcpserver/daemon.go`; implement the `record_outcome` tool in `internal/mcpserver/outcome.go` (it does not need the store: register it without `bind`, so a missing database does not block it). Register it in `New` with the description of the contract. Make the T034 tests pass.
- [x] T044 [US3] Implement the `Daemon` adapter in `internal/app/mcpdaemon.go`: on each call run `apiclient.Discover` (a daemon started later is found); `apiclient.ErrNotRunning` and a connection-refused error map to `mcpserver.ErrDaemonNotRunning`; `ErrUnauthorized` and other API errors map to `*mcpserver.DaemonError`. Pass it with `mcpserver.WithDaemon` in `newMCPServer` in `internal/app/mcp.go`. Add unit tests in `internal/app/mcpdaemon_test.go` with an `httptest` server.
- [x] T045 [US3] Wire `outcome.Recorder` (read-write store, `redact.Default()`, daemon clock) into `api.Deps.Outcomes` in `internal/app/api.go`; publish `card.created` on the hub for each new card id; a duplicate publishes nothing. Add a test in `internal/app/api_test.go` for the wiring and the events.
- [x] T046 [US3] Write the e2e test in `internal/app/outcome_e2e_test.go`: start the daemon runtime with a free `api_port` (see memory note: never the default port 47821) and a temp data folder, connect an in-memory MCP client to `newMCPServer`, call `record_outcome` with the T003 `valid.json` plus a fake `ghp_` token, then `search_context` with a summary word: the outcome card is found within 5 s (SC-003) and `get_card` shows `[REDACTED:`; a second call gives the duplicate text; `llm_calls` has 0 new rows (SC-007); after the daemon stops, `record_outcome` gives the not-running error and the card count does not change.

**Checkpoint**: The full rules-file loop works: read tools + `record_outcome`.

---

## Phase 6: User Story 4 - A failed brain call is noticed (Priority: P4)

**Goal**: Unknown tools list the available tools; every failed call is counted and visible in `status`, the TUI, the tray and the panel.

**Independent Test**: Call an unknown tool, a tool with a bad argument and a tool with the database missing; check each error text, then check `memortex status`.

### Tests for User Story 4 ⚠️

- [x] T047 [P] [US4] Write the failing middleware tests in `internal/mcpserver/middleware_test.go` with a fake `Daemon`: `tools/call` of `get_context` gives `isError` with `unknown tool "get_context"; available tools: about_me, find_similar_features, get_card, get_decisions, get_project_summary, recent, record_outcome, search, search_context` (FR-050); a bad `limit` and a missing database each send one `Failure{Tool, At, Error}` with the error text and no arguments; a successful call sends nothing; a slow `ReportFailure` (3 s) does not delay the answer more than 50 ms; a report error writes one stderr line `mcp tool failed tool=<name> error=<text>`; without a `Daemon` only the stderr line is written; the `record_outcome` not-running error goes to stderr only.
- [x] T048 [P] [US4] Write the failing tool-list test in `internal/mcpserver/server_test.go` (FR-001, SC-001): `tools/list` returns exactly the nine names; each has a non-empty description that names a work stage (except the four tools of 006) and an input schema; the list matches the tool names in `specs/018-mcp-agent-tools/contracts/mcp-tools.md` "Tool list".
- [x] T049 [P] [US4] Write the failing store tests in `internal/store/mcpfailures_test.go`: `AddMCPFailure` inserts one row and deletes rows older than 7 days; `MCPFailureSummary(now)` returns the count of the last 24 hours and the newest row; an empty table gives count 0 and no last row.
- [x] T050 [P] [US4] Write the failing API tests in `internal/api/mcpfailures_test.go`: `POST /mcp/failures` gives 204 and calls the fake recorder; empty `tool`, empty `error` or a bad `at` give 400; 503 when `Deps.MCPFailures` is nil; `GET /status` has `mcp_failures {count_24h, last}` from the status source (contracts/http-api.md).
- [x] T051 [P] [US4] Write the failing status tests in `internal/app/status_test.go`: with two failure rows (one 2 h old, one 30 h old) `memortex status` prints `MCP failures (24 h): 1 · last: <tool> at <local time> — <error>` and `--json` has the same `mcp_failures` object; with no rows it prints `MCP failures (24 h): 0`; it works when the daemon does not run.

### Implementation for User Story 4

- [x] T052 [US4] Implement `AddMCPFailure(ctx, MCPFailure{Tool, Error string; FailedAt time.Time}, now)` and `MCPFailureSummary(ctx, now)` in `internal/store/mcpfailures.go`. Make the T049 tests pass.
- [x] T053 [US4] Add `MCPFailureReport{Tool string; At Time; Error string}` and `MCPFailures{Count24h int; Last *MCPFailureReport}` and `Status.MCPFailures` (`json:"mcp_failures"`) to `internal/apiproto/types.go`; add `MCPFailureRecorder` and `Deps.MCPFailures` to `internal/api/deps.go`; implement `POST /mcp/failures` in `internal/api/handlers_agent.go` and register it. Make the T050 tests pass.
- [x] T054 [US4] Implement the failure recorder in `internal/app/api.go`: mask `tool` and `error` with `redact.Default()`, cut them to 100 and 300 chars, call `AddMCPFailure` on the read-write store; fill `Status.MCPFailures` in the status source; add `MCPFailures` to `StatusReport` and its text line in `internal/app/status.go`. Make the T051 tests pass.
- [x] T055 [US4] Implement the receiving middleware in `internal/mcpserver/middleware.go` (`s.mcp.AddReceivingMiddleware` for method `tools/call`, research R9, R10) and add `ReportMCPFailure` to `internal/apiclient/client.go` and to the `Daemon` adapter in `internal/app/mcpdaemon.go` (2 s timeout, background goroutine). Make the T047 and T048 tests pass.
- [x] T056 [P] [US4] Show the line `MCP failures (24 h): N` and, when N > 0, the last error (tool, local time, text) in the TUI status view in `internal/tui/` with a golden test in `internal/tui/testdata/`.
- [x] T057 [P] [US4] Show the same line as a disabled menu item in the tray menu in `internal/tray/` with a test that uses `internal/tray/testdata/api/` status fixtures.
- [x] T058 [P] [US4] Show the same line on the panel overview in `internal/panel/` (template in `internal/panel/web/templates/`) with a test that uses `internal/panel/testdata/api/` status fixtures.

**Checkpoint**: All four stories work; no brain call fails in silence.

---

## Phase 7: Polish & Cross-Cutting Concerns

- [x] T059 [P] Add the benchmark `BenchmarkAgentReadTools` in `internal/mcpserver/bench_test.go` with 10 000 cards over 20 projects; add a test that each of `get_project_summary`, `get_decisions`, `find_similar_features` answers in < 200 ms and `search_context` answers in < 100 ms (FR-003, SC-002), skipped with `-short`.
- [x] T060 [P] Update `docs/mcp-setup.md` (nine tools, the stage of each, `record_outcome` needs the running daemon, where failures show) and `docs/design/architecture.md` (outcome write path through the local API, `internal/outcome`, table `mcp_failures`).
- [x] T061 [P] Update `docs/prd.md`: FR-50 tool list (nine tools), and add row 018 `018-mcp-agent-tools` to the §5 table with FR-50, FR-53, FR-60, FR-20 and dependencies 001, 006, 007. Do not copy text from the spec; reference IDs only. Add the line "*Superseded by feature 018 FR-001 (nine tools). FR-003 stays.*" under FR-002 in `specs/006-mcp-server/spec.md` (if it is not there yet).
- [x] T062 [P] Update `docs/design/schema.sql` comments: card type `outcome`, importance 1..4 (4 = agent outcome), atom types `reason`, `rejected`, `problem`, source kind `outcome`, table `mcp_failures`. Keep `docs/design/card.schema.json` unchanged: it is the LLM answer schema, and outcome cards do not go through the LLM.
- [x] T063 Check the coverage of `internal/search`, `internal/redact` and `internal/outcome` with `go test -cover`; keep `search` at or above 80% of lines. Result (2026-11-11): search 95.6%, redact 96.6%, outcome 96.9%.
- [ ] T064 Run the manual checks of `specs/018-mcp-agent-tools/quickstart.md` §B and §C with a test data folder and record the result in `specs/018-mcp-agent-tools/checklists/manual-check.md`.
- [x] T065 Run `mise run check` and make sure that it passes; then run `graphify update .`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup; blocks all user stories.
- **US1 (Phase 3)**: depends on Phase 2.
- **US2 (Phase 4)**: depends on Phase 2 and on T016-T018 (project lookup and the unknown-project error).
- **US3 (Phase 5)**: depends on Phase 2; its e2e test (T046) uses `search_context` (T019).
- **US4 (Phase 6)**: depends on Phase 2 and on the `Daemon` adapter of US3 (T043, T044); T048 needs all nine tools.
- **Polish (Phase 7)**: depends on all stories.

### Within Each Phase

- Tests first (they must fail), then the implementation that makes them pass.
- Phase 2: T004 → T005; T006 → T007; T008 → T009 (needs T007); T010 needs T005.
- US1: T011 → T016; T017 → T018; T012 → T018; T013 → T019; T014 → T020 (needs T009); T015 → T021.
- US2: T022 → T025; T023 → T026; T024 → T027 (needs T025, T026).
- US3: T028 → T036; T029 → T037; T031 → T038; T030 → T039 (needs T036-T038); T040 → T041 (with T032); T033 → T042; T034 → T043; T044 needs T042, T043; T045 needs T039, T041; T046 needs T044, T045.
- US4: T049 → T052; T050 → T053; T051 → T054 (needs T052, T053); T047, T048 → T055; T056-T058 need T053.

### Parallel Opportunities

- Phase 1: T002, T003.
- Phase 2: T004, T006, T008 (three test files).
- US1: T011-T015. US2: T022-T024. US3: T028-T035. US4: T047-T051, then T056-T058.
- Polish: T059-T062.
- Note: `phase-runner` runs all tasks in sequence today; `[P]` marks only show independence.

### Parallel Example: User Story 3

```text
Task: "T028 Validate tests in internal/outcome/validate_test.go"
Task: "T029 Mask and Hash tests in internal/outcome/hash_test.go"
Task: "T031 RecordOutcome tests in internal/store/outcome_test.go"
Task: "T032 POST /outcomes tests in internal/api/outcomes_test.go"
```

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: the specify-stage calls of `stargazer/memortex.md` work.

### Incremental Delivery

1. Setup + Foundational → store, search and types ready.
2. US1 → project context at specify (MVP).
3. US2 → decisions at plan.
4. US3 → `record_outcome`, the first write path.
5. US4 → no silent failures.
6. Polish → benchmark, docs, PRD row, manual check, `mise run check`.
