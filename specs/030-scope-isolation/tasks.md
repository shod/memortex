---

description: "Task list for feature 030: scope isolation (personal and team)"
---

# Tasks: Scope Isolation

**Input**: Design documents from `/specs/030-scope-isolation/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (origin parsing, pattern
rules, recompute rules, the search filter). Red tests come with a compiling API stub (project memory
"test-first stub pattern"): stub bodies return "not implemented", and only the fields that the red
tests use are added.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US4)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
All stored and printed paths, origins and bundle problems pass `internal/redact` (constitution II).

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: the two new components, the new dependency and the fixtures.

- [x] T001 Add the components `gitrepo` (`internal/gitrepo/**`, leaf, standard library only) and `bundle` (`internal/bundle/**`, `mayDependOn: []`, vendor `go.yaml.in/yaml/v3`) to `.go-arch-lint.yml`, and let `app` use them (plan.md, Complexity Tracking). Add `internal/gitrepo/doc.go` and `internal/bundle/doc.go` with package comments, so `go-arch-lint check` passes. These components need a human decision: stop and ask if the check refuses.
- [x] T002 Add the dependency `go.yaml.in/yaml/v3` (latest v3.0.x) to `go.mod` and `go.sum` with `mise exec -- go get`. Record the reason in the commit body: line and column for bundle errors (FR-007), reuse in feature 032, MIT/Apache-2.0, pure Go (research R4).
- [x] T003 [P] Create the git fixtures in `internal/gitrepo/testdata/`. Git does not commit a nested `.git` folder, so store each fixture `.git` as `dot-git` and add a test helper `copyFixture(t, name) string` in `internal/gitrepo/fixture_test.go` that copies the fixture to `t.TempDir()` and renames `dot-git` to `.git`. Fixtures: `plain` (config with `[remote "origin"] url = git@github.com:Acme/KB.git`), `no-origin` (only `[remote "upstream"]`), `multi-remote` (`origin` and `fork`), `token-url` (`url = https://ghp_` + 36 letters + `@github.com/acme/kb.git`), `worktree` (main repo with `.git/worktrees/wt1/commondir` = `../..`, and a worktree folder whose `.git` file is `gitdir: <main>/.git/worktrees/wt1`), `submodule` (parent with `.git/modules/sub/config` holding its own origin `github.com/acme/sub`, and `sub/.git` file `gitdir: ../.git/modules/sub`), `broken-config` (not valid INI). The helper rewrites `gitdir:` paths to absolute paths in the temp folder.
- [x] T004 [P] Create the bundle fixtures in `internal/bundle/testdata/`: `valid/` (`bundle.yaml` with `version: 1`, `id: test-team`; `sources.yaml` with `repos: [github.com/acme/kb, github.com/acme/team-*, gitlab.com/acme/sub/notes]` and `folders: [team-notes]`), `wide-pattern/` (`repos: [github.com/*, github.com/acme/kb, "*/acme/x", github.com/*/kb]`), `bad-yaml/` (a syntax error in `sources.yaml` on line 3), `unknown-key/` (`repo:` instead of `repos:`), `bad-version/` (`version: 2`), `no-sources/` (only `bundle.yaml`), `empty-lists/` (`repos: []`, `folders: []`).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: the schema, the git reader, the allowlist rules, the recompute transaction and the config
keys. Blocks all stories.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T005 Write red tests in `internal/store/scope_schema_test.go` for migration 0008 (pattern of `quality_schema_test.go`): `SchemaVersion` is 8; `items`, `segments`, `cards`, `entities`, `card_links` have `scope TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team'))`; an insert with `scope = 'work'` fails; `items` has `repo_id INTEGER REFERENCES scope_repos(id) ON DELETE SET NULL` and `touched_outside INTEGER NOT NULL DEFAULT 0 CHECK (touched_outside IN (0, 1))`; tables `scope_repos`, `item_repos`, `scope_changes`, `scope_state` exist with the columns of data-model.md; `scope_changes.source_kind` accepts only `'repo'`; `scope_state` has one seed row with `id = 1`, `bundle_state = 'none'`, `problems_json = '[]'`; index `idx_scope_changes_time` exists; a version 7 database with rows migrates without data loss and every existing row is `personal`.
- [x] T006 Add `internal/store/migrations/0008_scope.sql` (header "Forward-only", the columns and tables of data-model.md) and set `SchemaVersion = 8` in `internal/store/store.go` until T005 passes. Update the tests that assert version 7 (`collector_test.go`, `contradiction_test.go`, `quality_schema_test.go`), add 0008 to `TestMigrationMatchesDesignSchema` in `schema_test.go`, and write the same schema to `docs/design/schema.sql` (version 8).
- [x] T007 [P] Write red tests in `internal/gitrepo/gitrepo_test.go` with an API stub in `internal/gitrepo/root.go`, `origin.go`, `normalize.go` (`FindRoot(path string) (root string, ok bool)`, `Origin(root string) (url string, ok bool, err error)`, `NormalizeOrigin(url string) (string, bool)`). Use the fixtures of T003. Cases: a file deep inside `plain` finds the `plain` root; a folder with no `.git` above returns `ok=false`; `worktree` returns the origin of the main repository; `submodule` returns `github.com/acme/sub`, not the parent origin; `no-origin` and `multi-remote` (only `origin` counts) per FR-010, FR-011; `broken-config` returns an error and no panic. Table for `NormalizeOrigin`: `https://github.com/acme/kb.git`, `git@github.com:Acme/KB.git`, `ssh://git@github.com:22/acme/kb`, `https://user@github.com/acme/kb/` and an https URL with a user name and a password (build the fixture string in the test) → `github.com/acme/kb`; `gitlab.com:acme/sub/notes` nested groups keep the whole path; a local path (`C:\repos\kb`, `/srv/kb.git`, `file:///srv/kb`) returns `ok=false`. Windows paths with backslashes and a drive letter in `gitdir:`.
- [x] T008 Implement `internal/gitrepo` until T007 passes: walk up with `filepath.Dir`; `.git` folder or file; `gitdir:` relative or absolute; `commondir` for worktrees; a small INI reader for `[remote "origin"] url` (ignore `include` and `insteadOf`, research R3); remove the user part before anything else; no `exec`, no network. Add `Cache` in `internal/gitrepo/cache.go` (map folder → root, safe for one goroutine) with a test.
- [x] T009 [P] Write red tests in `internal/bundle/bundle_test.go` and `internal/bundle/pattern_test.go` with an API stub in `internal/bundle/bundle.go`, `pattern.go`, `problem.go` (`Load(path string, folders map[string]string) Snapshot`; `Snapshot{State, ID, Root, Patterns, Folders, Problems}`; `State` = `none|ok|invalid`; `Problem{File, Line, Column, Message}`; `(Snapshot) Match(origin string) (pattern string, ok bool)`). Use the fixtures of T004. Cases: `Load("")` gives `none`; `valid` gives `ok` with 3 patterns and folder `team-notes` mapped; a folder name with no mapping gives a problem and is skipped (FR-009); `wide-pattern` gives `ok`, keeps only `github.com/acme/kb`, and has 3 problems with line and column of each rejected item (FR-008); `bad-yaml` gives `invalid` with `sources.yaml` line 3 (column 1 when the parser gives none); `unknown-key`, `bad-version`, `no-sources` and a missing folder give `invalid`; `empty-lists` gives `ok` with no patterns. Match table: `github.com/acme/team-a` matches `github.com/acme/team-*`; `github.com/acme/team-a/x` does not; case does not matter; `gitlab.com/acme/sub/notes` matches only the full pattern.
- [x] T010 Implement `internal/bundle` until T009 passes: decode into `yaml.Node`, then into structs with `KnownFields(true)`; `version` must be 1; `id` matches `[a-z0-9][a-z0-9-]{0,62}`; a pattern needs at least 3 segments and `*` only in the last segment; `*` matches within one segment; problems keep file, line and column from the node (research R4, R5; contracts/bundle-files.md). `Root` is the bundle folder, cleaned and absolute. Delete `internal/bundle/yaml.go` (the temporary blank import from T002) when the real import is in place.
- [x] T011 [P] Write red tests in `internal/config/bundle_test.go` and extend `template_test.go`: `[bundle] path` (empty by default; a relative path resolves against the config folder, like `ResolveProfilePath`) and `[bundle.folders]` (a name → an absolute path; a relative path is an error with the key position). Unknown keys in `[bundle]` are errors in the existing `config error: <file>:<line>:<column>` format.
- [x] T012 Implement the keys in `internal/config/config.go` (`rawBundle`, `Config.BundlePath`, `Config.BundleFolders`) and add the commented block of contracts/bundle-files.md to `internal/config/template.toml` until T011 and `TestTemplateKeysMatchStructs` / `TestTemplateEqualsDefaults` pass.
- [x] T013 Write red tests in `internal/store/scope_test.go` with an API stub in `internal/store/scope.go` (`UpsertScopeRepo(ctx, root, origin string) (int64, error)`, `ListScopeRepos(ctx) ([]ScopeRepo, error)`, `ApplyScope(ctx, ScopeInput) (ScopeResult, error)` where `ScopeInput` has the bundle state, the problems and one target per repository `{ID, Origin, Scope, Reason}`; `ScopeResult` has the number of changed repositories, items, cards, entities, links). Cases from data-model.md "Recompute": an item of the Claude Code source is `team` only if its `repo_id` is team, `touched_outside = 0` and no `item_repos` row is personal; any other item is `personal`; segments and cards copy their item; an entity is `team` only if every card in `card_entities` is team; a link is `team` only if both cards are team; notes, outcomes, profile cards and imported cards stay `personal` (FR-016); a second `ApplyScope` with the same input changes nothing (FR-021); one `scope_changes` row per changed repository (old `personal` for a new repository); `scope_state` gets the state, the problems and `checked_at`, and `last_ok_read_at` only for state `ok`.
- [x] T014 Implement `internal/store/scope.go` until T013 passes: one writer transaction; `UPDATE ... SET scope = <target> WHERE scope <> <target>` per table, so unchanged rows are not written; `root_path` and `origin` are stored as given (the caller redacts). Add `ScopeState(ctx)` and `CardCountsByScope(ctx)` read methods for `status`.

**Checkpoint**: the rules work in pure packages and in one store transaction, without a daemon.

---

## Phase 3: User Story 1 - Only allowlisted repositories become team knowledge (Priority: P1) 🎯 MVP

**Goal**: sessions in allowlisted repositories and everything made from them become `team`; a team
search returns 0 personal items.

**Independent Test**: the control-set test of T025 passes: team queries for shared words return
only team cards (SC-001, NFR-09).

### Tests for User Story 1

- [x] T015 [P] [US1] Write red tests in `internal/collector/claudecode/scope_test.go` with a stub `RepoProbe` interface in `internal/collector/claudecode/scope.go` (`Root(path string) (root, origin string, ok bool)`) and a fake probe. The stub also adds the four new item fields to `store.FileUpdate` in `internal/store/collector.go` (`RepoRoot string`, `Origin string`, `TouchedRoots []TouchedRepo` with `Root` and `Origin`, `TouchedOutside bool`), with no store behavior yet, so this package and `internal/store` compile; T016 and T020 use these fields. Cases: the session `cwd` inside a repository sets `Item.RepoRoot` and `Item.Origin`; `cwd` outside any repository leaves them empty; `file_path` of Read, Edit, Write, MultiEdit, `notebook_path` of NotebookEdit and `path` of Grep and Glob are collected (research R7); a relative path resolves against `cwd`; a touched file outside any repository sets `Item.TouchedOutside`; Bash commands are not parsed; roots and origins pass `internal/redact` (a fixture origin with a token is masked); a second file update of the same session adds roots and never clears `TouchedOutside`.
- [x] T016 [P] [US1] Write red tests in `internal/store/scope_insert_test.go` for the insert-time rules of data-model.md: `ApplyFileUpdate` with `Item.RepoRoot` upserts `scope_repos` and sets `items.repo_id`; `TouchedRoots` fill `item_repos` (insert-or-ignore); `TouchedOutside` is sticky; a new item, segment, card, entity and link start `personal`; a card from `ApplyCardResult` takes the current scope of its item; linking a personal card to a team entity makes the entity personal in the same transaction; a new `related/auto`, `supersedes`, `conflicts` or outcome link is `team` only if both cards are team.
- [x] T017 [P] [US1] Write red tests in `internal/search/scope_filter_test.go`: `Query.Scope` `team` returns only team cards, `personal` only personal cards, `""` and `all` return both; the namespace filter still applies with its default `personal`; the scope filter is applied before the limit, so `limit 8` returns 8 team cards when there are 8 or more.
- [x] T018 [P] [US1] Write red tests in `internal/app/search_scope_test.go` for CLI `search --scope` (contracts/cli-status-search.md): values `personal`, `team`, `all` (default); an unknown value exits with code 2 and `invalid --scope "<v>": want personal, team or all`; `--json` output has a `scope` field on every card.

### Implementation for User Story 1

- [x] T019 [US1] Implement the collector facts until T015 passes: add `RepoProbe` to `claudecode.Options` in `internal/collector/claudecode/collector.go`; in `build.go` resolve the root of the first-event raw `cwd`; in `normalize.go` and `digest.go` collect touched paths from the tool inputs; fill the new `store.FileUpdate` item fields `RepoRoot`, `Origin`, `TouchedRoots`, `TouchedOutside`. A nil probe means "no facts" (all items stay personal).
- [x] T020 [US1] Implement the store side until T016 passes: the new item fields in `internal/store/collector.go` (`upsertItemTx`), the card scope in `internal/store/cardresult.go` (`storeCardsTx`, `linkGraphTx`, `autoLinkCardTx`), and the link scope in `internal/store/graph.go` (`UpsertCardLink`), `contradiction.go` (`insertVerdictLinks`), `outcome.go` (`linkOutcomeDecisionsTx`) and `syncimport.go` (`replaceImportedLinksTx`, `resolvePendingLinksTx`).
- [x] T021 [US1] Implement the search filter until T017 passes: `Scope` in `store.CandidateQuery` (`internal/store/candidates.go`, `AND c.scope = ?` inside the `hits` CTE next to the namespace filter, research R11) and in `search.Query` (`internal/search/search.go`); validate the value (`""`, `all`, `personal`, `team`).
- [x] T022 [US1] Implement CLI `search --scope` until T018 passes, in `internal/app/cli.go` and `internal/app/search.go` (`buildSearchQuery`); add `scope` to the JSON card output.
- [x] T023 [US1] Add `scopeRunner` in `internal/app/scope.go` (pattern of `qualityRunner`: first run 10 s after start, then every 2 min, a buffered `wake` channel): load `bundle.Load(cfg.BundlePath, cfg.BundleFolders)`, find the bundle repository root with `gitrepo.FindRoot`, read the origin of every `ListScopeRepos` row (a missing root gives `root missing`), redact roots, origins and problem texts, compute the target and reason per repository (data-model.md step 1), and call `store.ApplyScope`. Register it in `internal/app/run.go` and expose a `Wake()` method. Tests in `internal/app/scope_test.go` with a fake clock and fixture repositories: a team repository gets `team` with reason `pattern <p>`; the bundle repository gets `team` with reason `bundle repository` without a pattern (FR-012); `no origin` and `no match` give `personal`; `Wake()` starts a cycle before the 2-minute timer.
- [x] T024 [US1] Wire a real `RepoProbe` into the Claude Code collector in `internal/app/collectors.go`: a new type in `internal/app/repoprobe.go` that combines `gitrepo.FindRoot`, `gitrepo.Origin`, `gitrepo.NormalizeOrigin` and `gitrepo.Cache`, and returns the origin with the user part removed. After a file update that adds new repository roots, the collector calls the `Wake()` of T023. Tests in `internal/app/repoprobe_test.go` with the fixtures of T003: the probe returns the root and the normalized origin for `plain`, `ok=false` outside a repository, the main origin for `worktree`, and the own origin for `submodule`.
- [x] T025 [US1] Add the control-set test `internal/app/scope_controlset_test.go` (SC-001, NFR-09): fixture sessions in a team repository and in a personal repository that share the words "invoice", "deploy" and "migration", plus a team session that also reads a file of the personal repository (it must be personal, FR-014); run collection, card storage with fixed card answers (no LLM) and one `scopeRunner` cycle; then `search --scope team` for each shared word returns 0 personal cards and finds the team cards.

**Checkpoint**: US1 works on its own: team sessions are marked, and team search never returns personal cards.

---

## Phase 4: User Story 2 - A personal instance without a bundle works as before (Priority: P1)

**Goal**: the upgrade changes nothing for a user without a bundle, and `status` shows a calm line.

**Independent Test**: T026 passes: the same query set gives the same results before and after the
upgrade, and `status` has no warning.

- [x] T026 [P] [US2] Write a regression test in `internal/app/scope_nobundle_test.go` (SC-002): build a version 7 database fixture with cards, record the results of a fixed query set (default flags), migrate to version 8, run one `scopeRunner` cycle with an empty `BundlePath`, and compare: the same card ids in the same order; every row is `personal`; `scope_state.bundle_state` is `none`; `scope_changes` has no rows (a repository that stays `personal` is not a change).
- [x] T027 [P] [US2] Write red tests in `internal/app/status_scope_test.go` with a stub field `Scope *apiproto.ScopeStatus` in `internal/apiproto/types.go`: with no bundle, `status` text has `Scope:     no bundle · personal N` and no `!` line; `status --json` and `GET /status` have `"scope": {"bundle_state": "none", "problems": [], "cards": {...}}` (contracts/cli-status-search.md).
- [x] T028 [US2] Implement the status block until T027 passes: `apiproto.ScopeStatus` and `ScopeCards`; read `store.ScopeState` and `CardCountsByScope` in `fillStoreStatus` (`internal/app/status.go`); the `Scope:` line in `WriteText`; `apiStatusFromReport` in `internal/app/api.go`. All strings pass `internal/redact`.

**Checkpoint**: US1 and US2 both work: personal users see no change, team users get the split.

---

## Phase 5: User Story 3 - A broken allowlist fails closed (Priority: P2)

**Goal**: a missing or broken bundle makes everything personal, shows a warning and never stops other work.

**Independent Test**: T029 passes for each failure fixture: team search returns 0 items and `status`
shows the error with file, line and column.

- [x] T029 [P] [US3] Write red tests in `internal/app/scope_failclosed_test.go`: start with the `valid` bundle and team cards; replace it with `bad-yaml`, `unknown-key`, `bad-version`, `no-sources`, and a missing folder, one at a time; after one `scopeRunner` cycle every repository has reason `allowlist invalid` and scope `personal`, `search --scope team` returns 0 cards, `scope_state.bundle_state` is `invalid` with the first problem as `file:line:column: text`, and `last_ok_read_at` keeps the time of the last good read (FR-017); collection and personal search keep working (FR-018). Then restore `valid`: after one cycle the team cards are back (US3 scenario 4). With `wide-pattern`, the state is `ok`, the valid pattern works, and the problems are listed.
- [x] T030 [US3] Make T029 pass in `internal/app/scope.go`: never reuse an older snapshot; write the problems to `scope_state` and to the log (`level=WARN msg="bundle error" file=… line=… column=… error=…`), redacted; log one warning per distinct problem set, not one per cycle.
- [x] T031 [P] [US3] Write red tests in `internal/app/status_scope_test.go` for the invalid and warning states of contracts/cli-status-search.md: `bundle INVALID · team 0 · …` with `! bundle error: sources.yaml:3:1: …`; `bundle test-team ok, 3 warnings` with one `!` line per problem; a seeded token in a problem message is masked.
- [x] T032 [US3] Implement the invalid and warning lines in `WriteText` (`internal/app/status.go`) and the `problems` array in the API block until T031 passes.

**Checkpoint**: a bad allowlist never opens personal data to the team level.

---

## Phase 6: User Story 4 - Scope follows changes without re-indexing (Priority: P2)

**Goal**: a change of the allowlist or of an `origin` reaches all items in 5 minutes or less, with
history and no LLM call.

**Independent Test**: T033 passes: after each change one cycle updates the items, `scope_changes` has
one row per changed repository, and the LLM call count does not change.

- [x] T033 [P] [US4] Write red tests in `internal/app/scope_change_test.go`: index two repositories while only one is allowlisted; add the second pattern to `sources.yaml` and run one cycle: its items, segments, cards, entities and links become `team` where the rules allow; change the `origin` in the first fixture `.git/config` to an unlisted URL and run one cycle: its items become `personal`; each change writes exactly one `scope_changes` row with source, old scope, new scope, reason and time (SC-005) and one `level=INFO msg="scope changed"` log line; the `llm_calls` row count and the session file read count do not change (FR-020); an `ApplyScope` that fails in the middle (fake error after the item update) leaves no partial state, and the next cycle reaches the final state (FR-021).
- [x] T034 [US4] Make T033 pass in `internal/app/scope.go` and `internal/store/scope.go`: the log line per change with the fields of contracts/cli-status-search.md; skip parsing when the size, modification time and content hash of both bundle files are unchanged (research R12), but always read the origins.
- [x] T035 [US4] Add a timing test in `internal/store/scope_perf_test.go`: `ApplyScope` on 10,000 cards and 100 repositories that flips one repository finishes in 1 s or less (plan.md Performance Goals). Respect the project rule for performance tests (run with `-p 1` when the parallel run is flaky; see the existing perf tests and `MEMORTEX_PERF_SLACK`).

**Checkpoint**: all four stories work on their own.

---

## Phase 7: Polish & Cross-Cutting Concerns

**Purpose**: speed, docs and the full check.

- [x] T036 [P] Add a scope case to the existing search performance test in `internal/search/` (top 8 with `Scope: team` on 10,000 cards in 100 ms or less; SC-006, NFR-01).
- [x] T037 [P] Add a redaction test in `internal/app/scope_redact_test.go`: a fixture origin `https://ghp_…@github.com/acme/kb.git` and a bundle problem that quotes a token never reach `scope_repos`, `scope_changes`, `scope_state`, the log or `status` unmasked (constitution II).
- [x] T038 [P] Update `docs/design/architecture.md` (scope, `gitrepo`, `bundle`, `scopeRunner`, the fail-closed rule), `docs/prd.md` (FR-01 names schema version 8; changelog line 0.1.15), and `docs/features.md` (a "Scope" row as Ready in the right section; FR-90…FR-93 done; the rest of the team contour stays Planned).
- [x] T039 [P] Add a short user guide `docs/team-scope.md`: the two config keys, the two bundle files with one example each (contracts/bundle-files.md), what `status` shows, and the rule that old sessions stay personal (research R8). Link it from `docs/features.md`.
- [ ] T040 Run the manual checks A–D of `specs/030-scope-isolation/quickstart.md` on Windows and write the results to `specs/030-scope-isolation/checklists/manual-check.md`.
- [x] T041 Run `mise run check`; fix every finding without disabling a rule. Then run `graphify update .`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup. Blocks all user stories.
- **US1 (Phase 3)**: depends on Phase 2.
- **US2 (Phase 4)**: depends on Phase 2 and on T023 (the runner) for T026.
- **US3 (Phase 5)**: depends on Phase 2, T023 and T028 (the status block).
- **US4 (Phase 6)**: depends on Phase 2 and T023.
- **Polish (Phase 7)**: depends on all stories.

### Within Each Phase

- A red test task comes before its implementation task: T005→T006, T007→T008, T009→T010,
  T011→T012, T013→T014, T015→T019, T016→T020, T017→T021, T018→T022, T027→T028, T029→T030,
  T031→T032, T033→T034.
- T015 adds the `store.FileUpdate` fields as a stub; T019 fills them in the collector, and T020
  stores them.
- T023 needs T008, T010, T012 and T014.
- T024 needs T008, T019, T020 and T023.
- T025 needs T021, T022, T023 and T024.

### Parallel Opportunities

- Phase 1: T003 and T004.
- Phase 2: T007, T009 and T011 (different packages) after T005/T006 or in parallel with them.
- Phase 3: T015, T016, T017 and T018.
- Phase 7: T036, T037, T038 and T039.

Note: `phase-runner` runs all tasks of a phase sequentially on one phase branch; [P] marks only show
independence.

---

## Parallel Example: User Story 1

```text
Task: "T015 Red tests for collector facts in internal/collector/claudecode/scope_test.go"
Task: "T016 Red tests for insert-time rules in internal/store/scope_insert_test.go"
Task: "T017 Red tests for the search filter in internal/search/scope_filter_test.go"
Task: "T018 Red tests for CLI search --scope in internal/app/search_scope_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: the control-set test T025 passes.

### Incremental Delivery

1. Setup + Foundational → the rules work without a daemon.
2. US1 → team split and team search (MVP).
3. US2 → no change for personal users, calm `status` line.
4. US3 → fail closed with clear warnings.
5. US4 → changes, history and speed.
6. Polish → docs, redaction test, manual check, `mise run check`.

---

## Notes

- Commit scopes are lower case: `feat(t001): …` (commitlint).
- Use `mise exec -- git commit` (the go-lint hook needs the pinned Go).
- Each task ends with its tests green; `mise run check` runs once per phase (phase-runner).
