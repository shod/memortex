---

description: "Task list for feature 032: settings bundles, layers, card prompt profiles and custom card types"
---

# Tasks: Settings Bundles, Layers, Card Prompt Profiles and Custom Card Types

**Input**: Design documents from `/specs/032-bundles-and-profiles/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (the glob matcher, layer
resolution, validation, queue and re-queue). Red tests come with a compiling API stub (project
memory "test-first stub pattern"): stub bodies return "not implemented", and only the fields that
the red tests use are added.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US5)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.
All bundle text (instructions, descriptions, problem messages) passes `internal/redact` before the
LLM, the log or `status` (constitution II, research R10). `internal/carder` must not import
`internal/bundle`; `internal/app` connects them (research R1). No new Go module (research R3).

**Prerequisite**: features 030 and 031 are merged into the base branch. Feature 031 owns migration
`0009_markdown.sql`; this feature uses the next free number (research R7). The tasks say `0010`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: check the base, and create the fixtures.

- [x] T001 Check the base branch: `internal/store/migrations/` has `0009_markdown.sql` as the highest migration, `store.ApplyDocUpdate` (`internal/store/docs.go`) is implemented (not a stub), and `internal/queue/pack.go` makes one batch per `doc` segment. If a higher migration exists, use the next free number instead of `0010` in all tasks below. If 031 is not merged, stop and ask the user.
- [x] T002 [P] Create the fixture bundles in `internal/bundle/testdata/` per contracts/bundle-files.md: `profiles-valid/` (`bundle.yaml` with `packs: [base]`, `sources.yaml` as in `testdata/valid/`, `profiles/rules.yaml` with two rules `notes/meetings/**/*.md → meeting-notes` and `runbooks/*.md → runbook`, `profiles/meeting-notes.yaml` with `profile_version: 3` and `card_types: [decision, task, incident]`, `card-types/incident.yaml`, `packs/base/profiles/runbook.yaml` with `card_types: [howto, note]`, `packs/base/profiles/meeting-notes.yaml` with `profile_version: 1` (the bundle overrides it), `packs/base/card-types/postmortem.yaml`); `profiles-nopacks/` (profiles and rules only, built-in types only); `profiles-custom/` (as `profiles-nopacks/`, plus `card-types/incident.yaml` and a profile that allows `incident`, no packs); one folder per problem type: `profiles-bad-yaml/`, `profiles-unknown-key/` (key `instruction`), `profiles-reserved-id/` (id `default`), `profiles-undeclared-type/` (type `outage`), `profiles-empty-types/`, `profiles-missing-pack/` (`packs: [meetings]` without a folder), `profiles-rule-missing/` (a rule to profile `x`), `profiles-rule-source/` (a rule with `source: email` before a valid rule), `profiles-bad-type/` (a broken `card-types/` file used by a profile), `profiles-secret/` (instructions with a token-like string).
- [x] T003 [P] Create carder answer fixtures in `internal/carder/testdata/profiles/`: `allowed.json` (cards of types `decision` and `task`), `custom.json` (a card of type `incident`), `not-allowed.json` (a card of type `note`), `undeclared.json` (a card of type `outage`), `run-mode.json` (one `run` card and one `decision` card).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: the schema, the card records, the carder profile seam and the default profile. Every
user story needs them.

**⚠️ CRITICAL**: No user story work can begin until this phase is complete.

- [x] T004 Write red tests in `internal/store/profiles_schema_test.go` (pattern of `scope_schema_test.go`): `SchemaVersion` is 10; `cards` has `profile_id TEXT NOT NULL DEFAULT 'default'` and `profile_version INTEGER NOT NULL DEFAULT 1`; `llm_calls` has the same two columns; table `prompt_profiles` has `id TEXT PRIMARY KEY`, `version INTEGER NOT NULL`, `content_hash TEXT NOT NULL`, `layer TEXT NOT NULL`, `state TEXT NOT NULL` with `CHECK (state IN ('active','disabled'))`, `drift INTEGER NOT NULL DEFAULT 0`, `updated_at TEXT NOT NULL`; a profile state row holds `problems_json`, `checked_at`, `bundle_state` and `requeued_total INTEGER NOT NULL DEFAULT 0`; index `idx_cards_profile` on `cards(profile_id, profile_version)` exists; a version 9 database with cards and `llm_calls` rows migrates without data loss, and every old card reads `profile_id = 'default'`, `profile_version = 1`.
- [x] T005 Add `internal/store/migrations/0010_card_profiles.sql` (header "Forward-only") and set `SchemaVersion = 10` in `internal/store/store.go` until T004 passes. Update the tests that assert version 9, add 0010 to `TestMigrationMatchesDesignSchema` in `internal/store/schema_test.go`, and write the same schema to `docs/design/schema.sql` (version 10).
- [x] T006 [P] Write red tests in `internal/store/cardresult_profile_test.go` with stub fields: `store.Card` gets `ProfileID string` and `ProfileVersion int`; `store.LLMCall` gets the same fields; a saved card result writes both on every card and every call; an empty `ProfileID` is saved as `default` with version 1; `FindReuse(ctx, b, promptVersion, profileID, profileVersion)` finds a twin only when the profile id and version of its `llm_calls` row match, and with `default`/1 on both sides it returns the same result as before (existing reuse tests still pass).
- [x] T007 Implement T006 in `internal/store/cards.go`, `internal/store/carder.go`, `internal/store/cardresult.go` and `internal/store/queue.go` until T006 passes. Update all `FindReuse` callers (`internal/carder/batch.go`).
- [x] T008 [P] Write a red test in `internal/store/queue_test.go`: `BatchContext` has `ItemPath string` with the relative slash path of a markdown item (`items.url`) and an empty value for items of other source kinds; `SourceKind` stays as it is.
- [x] T009 Implement `BatchContext.ItemPath` in `internal/store/queue.go` (`BatchContext` query at `queue.go:297`) until T008 passes.
- [x] T010 [P] Write red tests in `internal/carder/profile_test.go` with a stub in `internal/carder/profile.go`: `type Profile struct{ID string; Version int; Block string; Types []string}`, `DefaultProfile() Profile` (id `default`, version 1, empty block, the 8 built-in types of `validate.go:47`), `type ProfileFunc func(store.BatchContext) Profile`, `ComposeSystem(p Profile) string` and `ComposeSchema(p Profile, mode string) ([]byte, error)`. Cases: for `DefaultProfile()` the system prompt equals `SystemPrompt` and the schema equals `CardSchema` byte for byte (SC-001); for a profile with a block, the prompt is `SystemPrompt + "\n\n" + Block`; the schema has `$defs.card.properties.card_type.enum` equal to `Types` and all other parts equal to `CardSchema`; in mode `run` the enum also has `run` when `Types` does not list it (FR-013); the order of the enum follows `Types`.
- [x] T011 Implement `internal/carder/profile.go` until T010 passes.
- [x] T012 [P] Write red tests in `internal/carder/validate_test.go`: `Validate(text, mode string, allowed []string)` rejects a card whose `card_type` is not in `allowed`, with an error text that names the type and the allowed list (FR-012); `allowed` = the built-in list gives the same results as the old `Validate` for all existing cases; fixtures from `internal/carder/testdata/profiles/` (T003).
- [x] T013 Implement the allowed list in `internal/carder/validate.go` until T012 passes; update the callers.
- [x] T014 Write red tests in `internal/carder/batch_profile_test.go`: the carder calls its `ProfileFunc` once per batch with the `BatchContext`; with no `ProfileFunc` it uses `DefaultProfile()`; the provider `Request.System` and `Request.Schema` come from `ComposeSystem` and `ComposeSchema`; `MapAnswer` writes the profile id and version on each card, and each `LLMCall` row records them next to `PromptVersion`; `FindReuse` gets the profile id and version; `PromptVersion` stays 1.
- [x] T015 Implement T014 in `internal/carder/batch.go`, `internal/carder/mapping.go` and `internal/carder/carder.go` (a `ProfileFunc` option or setter) until T014 passes.

**Checkpoint**: cards record a profile, the carder can take a profile per batch, and with no profile
function the prompt, schema and cards are the same as before.

---

## Phase 3: User Story 1 - A profile shapes the cards of matching sources (Priority: P1) 🎯 MVP

**Goal**: a profile in the bundle `profiles/` folder, chosen by a `path glob` rule, adds
instructions and narrows the allowed types for matching markdown segments.

**Independent Test**: with `internal/bundle/testdata/profiles-nopacks/`, a matching markdown batch
gets the profile block and enum and its cards record the profile; a non-matching batch and a
session batch get `default`; scope does not change.

### Tests for User Story 1 ⚠️

> Write these tests FIRST and make sure they FAIL before the implementation.

- [x] T016 [P] [US1] Write red tests in `internal/bundle/glob_test.go` with a stub `Match(glob, path string) bool` in `internal/bundle/glob.go`: `*` matches inside one segment only; `?` matches one character but not `/`; `**` matches zero or more segments (`notes/**/*.md` matches `notes/a.md` and `notes/x/y/a.md`); the match ignores case; a leading `/`, a `..` segment or a `\` in the glob is an invalid glob (`ValidGlob` returns an error); an empty path never matches.
- [x] T017 [P] [US1] Write red tests in `internal/bundle/catalog_test.go` with a stub in `internal/bundle/catalog.go` (`Catalog`, `Profile`, `CardType`, `Rule`, `Layer` per data-model.md; `LoadCatalog(root string) *Catalog`; `(*Catalog).Resolve(path string) (Profile, bool)`): on `profiles-nopacks/` the catalog has the built-in types and profile `default`, the bundle profiles with `Layer = bundle`, the rules in file order; profile files map `profile_version` to `Version`; a rule without `source` gets `Source = markdown`, and a rule with `source: markdown` loads the same way; `Resolve` returns the first rule with an active profile, and `default` with `false` when no rule matches; instructions are redacted (fixture `profiles-secret/`); an empty root gives the built-in catalog only; profile keys per contracts/bundle-files.md: `id` matches `^[a-z0-9][a-z0-9-]{0,62}$`, `profile_version` "Integer ≥ 1", `title` "≤ 90 characters", `instructions` "1…4000 characters", `card_types` "1…20 ids".
- [x] T018 [P] [US1] Write red tests in `internal/app/profiles_test.go` with a stub in `internal/app/profiles.go`: the profile function for the carder gives the catalog profile for a markdown `BatchContext` whose `ItemPath` matches a rule; it gives `carder.DefaultProfile()` for a markdown path with no match, for `SourceKind` `claude-code`, for manual notes and for an empty path (FR-010); the `carder.Profile.Block` follows contracts/prompt-and-validation.md (header `PROFILE <id> v<version> ...`, the instructions, the `ALLOWED card_type VALUES` list with the base prompt descriptions for built-in types); the card scope after carding equals the scope of the segment (FR-014, check with a team and a personal fixture source); reload (FR-030, SC-006): with a fake clock, a change of a profile file is applied to the profile function within one `scopeInterval` (2 minutes) after the change and at once after `Wake()`, with no daemon restart; an unchanged fingerprint skips the parse.

### Implementation for User Story 1

- [x] T019 [US1] Implement `Match` and `ValidGlob` in `internal/bundle/glob.go` until T016 passes (research R3).
- [x] T020 [US1] Implement `LoadCatalog` and `Resolve` for `profiles/*.yaml` and `profiles/rules.yaml` of the bundle layer in `internal/bundle/catalog.go` and `internal/bundle/catalog_load.go` until T017 passes. Reuse `readNode`, `checkKeys` and `yamlProblem` of `internal/bundle/bundle.go`; extend `checkKeys` to check the keys of mapping nodes inside lists (rule entries). Read files through `os.Root` as feature 030 does.
- [x] T021 [US1] Implement the profile loop in `internal/app/profiles.go` until T018 passes: first load after `scopeFirstDelay`, then every `scopeInterval` and on `Wake()` (`internal/app/scope.go`); a fingerprint (size, mtime, sha256) of all `.yaml` files of the bundle except `sources.yaml` skips the parse when nothing changed; the catalog lives in an atomic pointer; the block text is built here from the catalog.
- [x] T022 [US1] Wire the profile function into the carder in `internal/app/run.go`. With no bundle path, do not set it (the carder uses `default`).
- [x] T023 [US1] Write a red test, then add the status block in `internal/apiproto/types.go` (`ProfilesStatus{Packs, CustomTypes, Items []ProfileItem{ID, Version, Layer, State, Drift}, Problems, RequeuedTotal, CheckedAt}`), `internal/store/profiles_state.go` (write and read `prompt_profiles` rows and the state row) and `internal/app/status.go` per contracts/status-output.md. The block and the `profiles:` line appear only when a bundle path is set (intent SC-9); test in `internal/app/status_profiles_test.go`.

**Checkpoint**: User Story 1 works on its own: a bundle profile shapes the cards of matching
markdown files, and everything else stays as before.

---

## Phase 4: User Story 2 - Custom card types from the bundle (Priority: P1)

**Goal**: the bundle `card-types/` folder declares types that a profile can allow; cards of these
types are stored, searched and filtered like built-in types.

**Independent Test**: with `profiles-custom/` (no packs), a card of type `incident`
passes, a card of type `outage` fails, and search with the type filter `incident` finds the card.

### Tests for User Story 2 ⚠️

- [x] T024 [P] [US2] Extend `internal/bundle/catalog_test.go` with red cases: `card-types/*.yaml` declares a type (`id` "`^[a-z][a-z0-9-]{1,39}$`, or a built-in id", `description` "1…300 characters", redacted); a profile that lists a declared custom type is active; a profile that lists an undeclared type (`profiles-undeclared-type/`) is disabled with the problem `card type "outage" is not declared` at the position of the list entry (FR-021); a declared type with a built-in id replaces only its description.
- [x] T025 [P] [US2] Write red tests in `internal/store/cards_test.go`: `ValidCardType` is true for the built-in types, `outcome`, and any id that matches `^[a-z][a-z0-9-]{1,39}$`; false for an empty value, upper case, a value with `_` that is not built-in, and a 41-character id; a saved card of type `incident` is found by FTS search and by the type filter (FR-017).
- [x] T026 [P] [US2] Write red tests in `internal/api/params_test.go` and `internal/mcpserver/input_test.go`: the type filter accepts `incident` and rejects `Bad_Type`; the built-in values work as before.
- [x] T027 [P] [US2] Extend `internal/app/profiles_test.go`: the block lists a custom type with the description from `card-types/`; a batch with the custom type in the answer (`internal/carder/testdata/profiles/custom.json`) saves a card of that type; `undeclared.json` fails validation and follows the retry rules.

### Implementation for User Story 2

- [x] T028 [US2] Implement the `card-types/` loading and the type checks of profiles in `internal/bundle/catalog_load.go` and `internal/bundle/catalog.go` until T024 passes.
- [x] T029 [US2] Implement the custom id rule in `internal/store/cards.go` (`ValidCardType`, `validateCard`) until T025 passes; keep `internal/brainsync/note.go` working with imported custom types.
- [x] T030 [US2] Implement the custom id rule in `internal/api/params.go`, `internal/mcpserver/input.go` and the type text of the jsonschema tag in `internal/mcpserver/server.go` until T026 passes.
- [x] T031 [US2] Make T027 pass in `internal/app/profiles.go` (type descriptions in the block). Check that `internal/panel/cardtype.go` and `internal/tui/theme.go` show a custom type with the default glyph; add a test for each if none exists.

**Checkpoint**: User Stories 1 and 2 work: a team has its own types and profiles.

---

## Phase 5: User Story 3 - Layers: packs, the bundle and the local config (Priority: P2)

**Goal**: packs enabled in `bundle.yaml` give profiles, types and rules; a higher layer replaces
an item with the same id; `status` shows the layer of each profile.

**Independent Test**: with `profiles-valid/`, profile `runbook` comes from `pack:base`, profile
`meeting-notes` comes from `bundle` with version 3, and `status` shows both layers.

### Tests for User Story 3 ⚠️

- [x] T032 [P] [US3] Write red tests in `internal/bundle/bundle_test.go`: `bundle.yaml` accepts `packs` (a list of ids `^[a-z0-9][a-z0-9-]{0,62}$`); a repeated id is a problem at the entry; the 030 snapshot (`Load`) state and allowlist do not change because of the new key or a pack problem.
- [x] T033 [P] [US3] Extend `internal/bundle/catalog_test.go`: on `profiles-valid/` the layers are `builtin`, `pack:base`, `bundle` in this order; `meeting-notes` comes from `bundle` (version 3) and replaces the pack item as a whole; `runbook` and type `postmortem` come from `pack:base`; with two packs that declare the same id, the pack listed later wins; a pack folder that `bundle.yaml` does not list gives nothing; `profiles-missing-pack/` gives the problem `pack "meetings" not found` at the entry position and the bundle profiles still load; rules of the bundle are checked before pack rules; problem `File` values are relative to the bundle root (for example `packs/base/profiles/runbook.yaml`).
- [x] T034 [P] [US3] Write a red test in `internal/config/bundle_test.go`: `[bundle.profiles]`, `[bundle.card_types]` and `[[bundle.rules]]` in `config.toml` give `config error: <path>:<line>:<column>: ...` (FR-005, research R10).
- [x] T035 [P] [US3] Extend `internal/app/status_profiles_test.go`: the text `status` prints one line per profile sorted by id with its version and layer (`builtin`, `pack:<id>`, `bundle`), and the head line `profiles: N (A active, D disabled) · packs: ... · custom types: N` (FR-023).

### Implementation for User Story 3

- [x] T036 [US3] Add the `packs` key to `bundleDoc` and its checks in `internal/bundle/bundle.go` until T032 passes.
- [x] T037 [US3] Implement pack loading and layer resolution in `internal/bundle/catalog_load.go` and `internal/bundle/catalog.go` until T033 passes (data-model.md "Resolution steps").
- [x] T038 [US3] Make T034 pass; if the strict decoder already rejects the keys, the task is the test only (`internal/config/config.go` needs no change).
- [x] T039 [US3] Implement the layer lines in `internal/app/status.go` until T035 passes.

**Checkpoint**: a team can start from a pack and change only what is different.

---

## Phase 6: User Story 4 - A broken part of a bundle does not stop the rest (Priority: P2)

**Goal**: each bundle error names the file, the line and the column; only the broken item is
disabled; card generation and other profiles keep working.

**Independent Test**: run the catalog on each `profiles-*` problem fixture; check the problem text,
the disabled item, the active rest, and that the carder still makes cards.

### Tests for User Story 4 ⚠️

- [x] T040 [P] [US4] Write a table test in `internal/bundle/catalog_problems_test.go` over all problem fixtures of T002 and the messages of contracts/bundle-files.md "Problems": each row checks `File`, `Line`, `Column`, the message, which item is disabled, and that the other items stay active; `profiles-reserved-id/` disables the profile with `profile id "default" is reserved`; `profiles-empty-types/` gives `card_types must not be empty`; `profiles-rule-missing/` skips the rule with `rule profile "x" is not active` and the next rule still matches; `profiles-rule-source/` skips the rule with `rule source "email" is not supported` and the next rule still matches; `profiles-bad-type/` leaves the type undeclared and disables the profiles that list it; files that are not `.yaml` are ignored; a nested folder inside `profiles/` gives a warning.
- [x] T041 [P] [US4] Extend `internal/app/profiles_test.go`: a bundle with a broken profile still gives a profile function; a markdown path that matches the rule of the disabled profile gets the next rule or `default` and a warning names the rule; the 030 scope state does not change when a profile file is broken; problem messages in the log and in `status` are redacted (FR-022); a broken `bundle.yaml` still loads `profiles/` and `card-types/` of the bundle itself.

### Implementation for User Story 4

- [x] T042 [US4] Make T040 pass in `internal/bundle/catalog_load.go` and `internal/bundle/catalog.go`.
- [x] T043 [US4] Make T041 pass in `internal/app/profiles.go`; log each new problem once per change with the format `file:line:col: msg`; write the problems to the profile state row (`internal/store/profiles_state.go`) and print them in `internal/app/status.go` as `! profile error: ...`.

**Checkpoint**: one mistake in a shared bundle does not stop the team.

---

## Phase 7: User Story 5 - A profile change re-queues only its own cards (Priority: P3)

**Goal**: a higher `profile_version` or a rule change re-queues only the affected markdown
segments, inside the daily budget; old cards stay searchable until their new cards exist.

**Independent Test**: make cards with two profiles; raise one version; only its segments go to
`pending`; the budget stops the queue; an edit without a version bump re-queues nothing and shows a
warning.

### Tests for User Story 5 ⚠️

- [x] T044 [P] [US5] Write red tests in `internal/store/profiles_state_test.go` with stubs in `internal/store/profiles_state.go`: `ProfileCardSegments(ctx)` lists carded markdown segments with their item path, the card `profile_id` and `profile_version` (uses `idx_cards_profile`); `RequeueSegments(ctx, ids []int64) (int, error)` moves `carded` segments to `pending` and keeps their cards; segments in other states do not change; the count of re-queued segments is added to the state row (`requeued_total`).
- [x] T045 [P] [US5] Write red tests in `internal/store/cardresult_profile_test.go`: when the result of a new batch is saved for re-queued segments, the old cards of these segments (from an older batch) are deleted in the same transaction, with their FTS rows; between the re-queue and the save, search still finds the old cards (FR-027).
- [x] T046 [P] [US5] Write red tests in `internal/app/profiles_drift_test.go` per research R8: a higher `profile_version` re-queues only the segments whose cards have that profile id and an older version (FR-025); a rule change that moves a path to another profile re-queues that segment (FR-028); the same version with another content hash re-queues nothing and sets `drift = 1`, and `status` shows `! content changed, profile_version is the same` (FR-026); a lower version gives the problem `profile_version went down from 3 to 2` and re-queues nothing; guard: when the catalog has any problem in a profile, rule, type or pack file, no segment moves to another profile id, and version bumps of healthy profiles still re-queue; with no bundle, the pass re-queues nothing (FR-029, SC-001); segments of other source kinds never move.
- [x] T047 [P] [US5] Write a red test in `internal/carder/budget_profile_test.go`: re-queued segments go through the normal queue, and the daily card and cost limits stop them (FR-027, SC-005); the rest waits for the next budget day.

### Implementation for User Story 5

- [x] T048 [US5] Implement T044 in `internal/store/profiles_state.go` until T044 passes.
- [x] T049 [US5] Implement the delete of old segment cards on save in `internal/store/cardresult.go` (`cardresult.go:83` deletes by `batch_id` today) until T045 passes.
- [x] T050 [US5] Implement the drift pass in `internal/app/profiles.go` after each catalog reload until T046 passes; update the `prompt_profiles` rows (data-model.md "Profile row" table).
- [x] T051 [US5] Make T047 pass; if the existing queue already enforces the limits, the task is the test only.

**Checkpoint**: all user stories work on their own.

---

## Phase 8: Polish & Cross-Cutting Concerns

**Purpose**: docs, the no-bundle regression and the final checks.

- [x] T052 [P] Write `docs/design/settings-bundle.md`: the bundle layout, the layer order, and one short example (one pack, one profile, one custom type, one rule), per contracts/bundle-files.md. No industry pack (FR-007).
- [x] T053 [P] Add a section "Profile block" to `docs/design/card-prompt.md` per contracts/prompt-and-validation.md. Do not change section 2 (the drift test `TestSystemPromptMatchesDesign` guards it).
- [x] T054 [P] Add a link to `docs/design/settings-bundle.md` in `docs/design/architecture.md` next to the bundle text of feature 030.
- [x] T055 Write a regression test in `internal/app/profiles_nobundle_test.go` (pattern of `scope_nobundle_test.go`): with no bundle, a fixed query set gives the same results before and after the upgrade, the provider gets the same prompt and schema bytes, 0 segments are re-queued, and `status` has no `profiles:` line (SC-001, intent SC-9).
- [x] T056 Extend `internal/app/scope_controlset_test.go` (feature 030) with active profiles on the control set: team-level queries still return 0 personal items (SC-007, NFR-09).
- [x] T057 Run `mise run check` and fix all findings without disabling a linter or an architecture rule.
- [x] T058 Run the manual steps of `specs/032-bundles-and-profiles/quickstart.md` sections 2–5 and write the results to `specs/032-bundles-and-profiles/checklists/manual-check.md`.
- [x] T059 Run `graphify update .` to refresh the knowledge graph.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies; T001 needs features 030 and 031 on the base branch.
- **Foundational (Phase 2)**: needs Setup; blocks all user stories.
- **US1 (Phase 3)**: needs Foundational. This is the MVP.
- **US2 (Phase 4)**: needs Foundational; uses the catalog loader of US1 (T020), so start it after T020.
- **US3 (Phase 5)**: needs US1 (T020) for the catalog; independent of US2, but its fixture uses custom types, so run it after US2.
- **US4 (Phase 6)**: needs US1–US3 loaders, because it checks problems of all file kinds.
- **US5 (Phase 7)**: needs Foundational and US1 (the profile loop and the state rows of T023).
- **Polish (Phase 8)**: needs all user stories.

### Within Each User Story

- Red tests first, with a compiling stub; then the implementation until the tests pass.
- `internal/bundle` before `internal/app`; `internal/store` before `internal/app`.

### Parallel Opportunities

- T002 and T003 (fixtures).
- In Phase 2: T006, T008, T010, T012 (red tests in different files).
- In US1: T016, T017, T018. In US2: T024–T027. In US3: T032–T035. In US4: T040, T041.
  In US5: T044–T047.
- T052, T053, T054 (docs).

Note: `phase-runner` runs all tasks of a phase one after another on one phase branch; `[P]` only
marks tasks with no file overlap.

---

## Parallel Example: User Story 1

```text
Task: "T016 [US1] red tests for Match and ValidGlob in internal/bundle/glob_test.go"
Task: "T017 [US1] red tests for LoadCatalog and Resolve in internal/bundle/catalog_test.go"
Task: "T018 [US1] red tests for the profile function in internal/app/profiles_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate: run quickstart.md sections 2 and 3 with `profiles-nopacks/`.

### Incremental Delivery

1. Setup + Foundational: cards record `default`; nothing else changes.
2. US1: bundle profiles and rules (MVP).
3. US2: custom card types.
4. US3: packs and layers.
5. US4: problem isolation for all file kinds.
6. US5: re-queue on a version bump or a rule change.
7. Polish: docs, regressions, `mise run check`, manual checks.
