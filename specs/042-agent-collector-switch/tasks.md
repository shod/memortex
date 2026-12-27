---

description: "Task list for feature 042 Config Switch for Agent Session Collectors"
---

# Tasks: Config Switch for Agent Session Collectors

**Input**: Design documents from `specs/042-agent-collector-switch/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (config.md,
outputs.md), quickstart.md

**Tests**: Required. Constitution VI makes config, queue and scheduler logic test-first. Write each
test task first and make sure that it fails before its implementation task. When a test task needs
exported API that does not exist yet, add a compiling stub in the same task (bodies return zero
values), so the pre-commit lint passes with red tests.

**No-switch guard (SC-005)**: The zero value of the new config field keeps all collectors on. No
task may change an expectation of an existing test. New JSON fields use `omitempty`.

**Database guard**: No migration. No task changes or deletes a stored row because of a switch.

**SQL rule**: Queries are constant strings. Pass the list of kinds as a JSON argument and read it
with `json_each(?)` (gosec G202).

**Test safety**: No real external program or LLM. Daemon tests set `MEMORTEX_TEST_CLAUDE_COMMAND`
to a missing command or use the fake provider. Never use a fixed port: take a free port with
`loopbackPort(t)`.

**Organization**: Tasks are grouped by user story (spec.md US1…US3). Every task ends with
`mise run check` green, except a red test task, which ends with a clean lint.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US3)

## Phase 1: Setup

**Purpose**: Shared test helper

- [x] T001 Add the test helper file `internal/app/collectorswitch_helpers_test.go`: write a config file with a given `[collectors]` table, seed a Claude Code and a Codex session folder under a short temp dir (`os.MkdirTemp("", "kb")`), and start `runDaemonWith` with a fake carder provider; give the helper a switch for the API: off (`APIPort: 0`), or on with `APIPort: loopbackPort(t)`, because a test that calls `POST /sync`, `GET /status` or `GET /sources` needs the API; reuse `apiTestConfig`, `loopbackPort` and the ready wait of `startAPIRun` in `internal/app/api_test.go`, and the helpers of `internal/app/collectors_test.go` and `internal/app/run_codex_test.go`

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: The config switches (FR-001, FR-010, FR-011). All stories need them.

- [x] T002 Write table tests in `internal/config/collectors_test.go` (with stubs in `internal/config/collectors.go`) for `[collectors]`: no table gives all on; `claude_code`, `codex`, `cursor` = false each turns off only that kind; `cursor` gives no warning; `codex = "off"`, `codex = 0`, a sub-table and `collectors = true` give a `*config.Error` that names the key and holds no value text; an unknown key gives one entry in `Config.CollectorProblems` per key and no error; `Collectors.OffKinds()` keeps the order `claude_code`, `codex`, `cursor`; `Off("markdown")` is false (contracts/config.md, data-model.md)
- [x] T003 Implement `internal/config/collectors.go`: the type `Collectors{ClaudeCodeOff, CodexOff, CursorOff bool}` (zero value = all on, research R3), `Off(kind)`, `OffKinds()`, the raw field `Collectors map[string]any` without a `toml` tag in `rawFile` (research R2), the checks with key positions from `tableKeyPosition`, and the fields `Config.Collectors` and `Config.CollectorProblems []*Error`; wire them in `validate` and `Resolve` in `internal/config/config.go`; the error text is `collectors.<key>: must be true or false`
- [x] T004 Add the commented `[collectors]` block of `specs/042-agent-collector-switch/contracts/config.md` to `internal/config/template.toml`, and add a test in `internal/config/template_test.go` that fails when one of the three keys is missing or when the uncommented block does not load with all switches on

**Checkpoint**: The config loads the switches. Nothing uses them yet.

---

## Phase 3: User Story 1 - Turn off one agent collector in the config file (Priority: P1) 🎯 MVP

**Goal**: An off collector reads no session files, creates nothing and causes no LLM call
(FR-002, FR-003, FR-004, FR-007, FR-008, FR-010, FR-012).

**Independent Test**: Start the daemon with Claude Code off over new session files and one Markdown
source. No Claude Code watcher, run, item or segment appears. The Markdown source syncs.

### Tests for User Story 1

- [x] T005 [P] [US1] Write store tests in `internal/store/queue_skip_test.go` (stub `SkipSourceKinds` and the variadic parameter of `NextBatch` in `internal/store/queue.go`): a requeued batch, a due retry batch and a new batch of a skipped kind are not taken; batches of other kinds are taken in the usual order; `status`, `attempts`, `batch_id`, `next_attempt_at` and `seq` of the skipped rows do not change; without the option the old behavior stays (FR-004, research R5)
- [x] T006 [P] [US1] Write scheduler tests in `internal/app/scheduler/offkinds_test.go` (stub `WithOffKinds` and `TriggerReport.Off`): the timer pass, `Trigger`, `TriggerAll` and `TriggerSources` start no job, build no job and write no `sync_runs` row for an off kind; other kinds run; `TriggerSources` lists an off enabled source in `Off`, also while paused; a disabled source row of a kind that is on stays in no list (FR-002, FR-008, FR-012)

### Implementation for User Story 1

- [x] T007 [US1] Implement `SkipSourceKinds` in `internal/store/queue.go` for `requeuedBatchTx`, `retryBatchTx` and `newBatchTx` (join segments → items → sources, constant SQL with `json_each(?)`); keep the signature source-compatible for existing callers
- [x] T008 [US1] Add the option `WithSkipSourceKinds` to `internal/carder/carder.go` and pass it to `NextBatch`; test first in `internal/carder/skipkinds_test.go` that the fake provider gets zero calls for pending segments of a skipped kind and gets them without the option (SC-002)
- [x] T009 [US1] Implement `WithOffKinds` and `TriggerReport.Off` in `internal/app/scheduler/scheduler.go` (one helper for `plan`, `handleTrigger` and `handleSources`)
- [x] T010 [US1] Wire the switches in `internal/app/run.go`: log one warning for each `cfg.CollectorProblems` entry (key name masked and cut as in `logMarkdownProblems`), log one info record with the off kinds, call `ensureClaudeCodeSource` and `ensureCodexSource` only for a kind that is on (FR-007), and pass `scheduler.WithOffKinds`; skip sources of off kinds in `startClaudeCodeWatchers` in `internal/app/collectors.go`
- [x] T011 [US1] Pass `cfg.Collectors.OffKinds()` to `carder.WithSkipSourceKinds` in `buildCarderRunner` in `internal/app/carder.go`; add a wiring test in `internal/app/carder_skip_test.go` that fails when the caller does not use the config
- [x] T012 [US1] Add the field `Off []string` (`json:"off,omitempty"`) to `apiproto.SyncAnswer` in `internal/apiproto/types.go`; change `api.Syncer` in `internal/api/deps.go`, `handleSync` in `internal/api/handlers_control.go` and `schedulerSyncer.Sync` in `internal/app/pause.go` to return the sorted names of the off sources; tests first in `internal/api/control_off_test.go`: one off source gives `202` with `started: []` and `off: ["<name>"]`; a sync of all lists it and starts the others; paused stays `409` (FR-008)
- [x] T013 [P] [US1] Show the off answer in the panel: add the notice key `off` with the text "The collector is off in the config. It did not sync." to `internal/panel/page_sources.go` and use it in `syncHandler` when `off` is not empty; test first in `internal/panel/page_sources_off_test.go`
- [x] T014 [P] [US1] Show the off answer in the tray: in `doSync` in `internal/tray/controller.go`, show one message "Not synced, off in the config: <names>." when `off` is not empty; pass the names through the same text cleaning as other daemon text; test first in `internal/tray/controller_off_test.go`
- [x] T015 [US1] Write the end-to-end test of US1 in `internal/app/collectorswitch_us1_e2e_test.go` through config file → daemon → store → API: with `claude_code = false` over new session files there is no `claude_code` source row on a fresh database, no item, segment or sync run of that kind, while a Markdown source syncs; with `codex = false` Claude Code is collected and Codex is not; waiting Codex segments get no provider call; `POST /sync` answers with `off`; with all three off the daemon starts and serves the API; an unknown key gives one warning in the log (spec US1 scenarios 1–5, SC-001, SC-002)

**Checkpoint**: The test-daemon case of issue #71 is fixed.

---

## Phase 4: User Story 2 - Collected data stays when a collector is off (Priority: P1)

**Goal**: A switch deletes and hides nothing, and a collector that is on again continues from the
saved positions (FR-005, FR-006, FR-012).

**Independent Test**: Sync with the collector on, turn it off and restart, search; add a session
file, turn it on and restart; only the new session is added.

### Tests and implementation for User Story 2

- [x] T016 [US2] Write the end-to-end test of US2 in `internal/app/collectorswitch_us2_e2e_test.go`: run 1 collects fixtures and makes cards; run 2 with the switch off keeps the counts of sources, items, segments, cards, sync runs and warnings equal, also after the session files are deleted from a copy of the folder; search, the MCP `search` tool and the Obsidian export still return the cards (SC-003); run 3 with the switch on and one new plus one changed session file adds only the new data, with no duplicate item or segment, and sends the waiting segments to the fake provider (SC-004); a source row with `enabled = 0` stays off with the switch on (FR-012); in a second case on a fresh database, a run with `codex = false` creates no `codex` source row, and the next run with the switch on creates the default row and collects the Codex sessions (spec Edge Cases, FR-007)
- [x] T017 [US2] Fix each defect that T016 finds in `internal/app/` or `internal/store/`; when T016 passes with no change, record this in the commit body and change no production code

**Checkpoint**: User Stories 1 and 2 work.

---

## Phase 5: User Story 3 - The user sees that a collector is off (Priority: P2)

**Goal**: All views show `disabled (config)` with the stored counts and raise no warning
(FR-009, FR-005; research R7, R9).

**Independent Test**: Turn Codex off. `memortex status` and `GET /sources` show it as off by the
config with its counts.

### Tests for User Story 3

- [x] T018 [P] [US3] Write store tests in `internal/store/collectorsoff_test.go` (stub in `internal/store/collectorsoff.go`) for the counts per source kind: `sources`, `sessions`, `segments`, `cards` and `waiting`, where `waiting` counts `pending` segments and `failed` segments that still have a next attempt; a kind with no source gives zeros; the read-only store works (data-model.md)

### Implementation for User Story 3

- [x] T019 [US3] Implement the counts query in `internal/store/collectorsoff.go`
- [x] T020 [US3] Add the type `CollectorOff` (`kind`, `sources`, `sessions`, `segments`, `cards`, `waiting`) and the fields `Source.DisabledByConfig` (`json:"disabled_by_config,omitempty"`), `SourceList.CollectorsOff` and `Status.CollectorsOff` (`json:"collectors_off,omitempty"`) to `internal/apiproto/types.go`
- [x] T021 [US3] Apply the switches in the status report in `internal/app/status.go`: set `disabled_by_config`; for a source of an off kind leave out warnings, backfill and last status; add `collectors_off` with one entry per off kind (also with no source row, and with no store: counts zero); render the text form of `specs/042-agent-collector-switch/contracts/outputs.md`; copy the block to `GET /status` in `statusSource.Status` in `internal/app/api.go` and keep warnings of off sources out of `Status.Warnings`; tests first in `internal/app/status_collectorsoff_test.go`, including a case with no switch whose JSON and text equal the old form (SC-005, SC-006)
- [x] T022 [US3] Apply the same rule to `GET /sources` in `internal/api/handlers_read.go`: add the off kinds to the API dependencies in `internal/api/deps.go`, set them in `startAPI` in `internal/app/api.go`, set `disabled_by_config`, return `warnings: []`, empty `last_sync.status` and `last_sync.error`, and `collectors_off`; tests first in `internal/api/sources_off_test.go`, plus a wiring test in `internal/app/api_collectorsoff_test.go`
- [x] T023 [P] [US3] Render one row per `collectors_off` entry on the TUI status screen in `internal/tui/status.go`: `<kind>  disabled (config) · <sessions> sessions · <cards> cards · <waiting> waiting`; sanitize the text; test first in `internal/tui/status_off_test.go`, also that no row appears without the field
- [x] T024 [P] [US3] Show off collectors in the panel: in `internal/panel/page_sources.go`, `internal/panel/web/templates/sources.html` and the source list of `internal/panel/page_summary.go` with its template, show the badge `disabled (config)` (neutral kind in `internal/panel/state.go`), the stored counts, no "Sync now" button, no failed or syncing state, and one row for each off kind with no source; test first in `internal/panel/sources_off_test.go`
- [x] T025 [P] [US3] Change the doctor: in `internal/doctor/checks.go` and `internal/app/doctor_deps.go`, give SKIP "the collector is off in the config" for the Claude Code retention check when `claude_code` is off, and SKIP "the agent collectors are off in the config" for the collector check when `claude_code` and `codex` are off; tests first in `internal/doctor/checks_off_test.go` and a wiring test in `internal/app/doctor_collectorsoff_test.go`
- [x] T026 [US3] Write the end-to-end test of US3 in `internal/app/collectorswitch_us3_e2e_test.go`: seed a Codex source with cards, an old format warning, a failed last run and an unfinished backfill; start the daemon with `codex = false` and a missing Codex folder; `memortex status` (text and JSON), `GET /status` and `GET /sources` show `disabled (config)` with the counts, no warning, no failed or backfill state; the stored warning and run rows are still in the database; no new warning row appears (spec US3 scenarios 1–2)

**Checkpoint**: All three user stories work.

---

## Phase 6: Polish & Cross-Cutting Concerns

- [x] T027 [P] Document the switches in section "11. Config file" of `docs/setup.md`: the three keys, the defaults, one example, "restart the daemon after a change", what stays stored, and what `status` shows; add one line to `docs/design/architecture.md` where it describes the collectors; run `mise run md docs/setup.md` and `mise run md docs/design/architecture.md` (FR-011)
- [x] T028 Compare `docs/setup.md` and `specs/042-agent-collector-switch/quickstart.md` with the tests; add a test in `internal/app/` for each described behavior that has none
- [x] T029 Run the manual check of `specs/042-agent-collector-switch/quickstart.md` with a temporary data folder and `api_port = 0` (never the live data folder), run `mise run check` and `graphify update .`

---

## Dependencies & Execution Order

### Phase Dependencies

- Phase 1 → Phase 2 → Phase 3. Phase 4 and Phase 5 need Phase 3. Phase 6 needs Phases 3–5.

### Task Dependencies

- T003 needs T002. T004 needs T003.
- T007 needs T005. T008 needs T007. T009 needs T006.
- T010 needs T003 and T009. T011 needs T003 and T008.
- T012 needs T009. T013 and T014 need T012.
- T015 needs T001 and T010–T012.
- T016 needs T015. T017 needs T016.
- T019 needs T018. T021 and T022 need T019 and T020. T022 comes after T021 (shared file
  `internal/app/api.go`).
- T023, T024 need T020. T025 needs T003. T026 needs T021 and T022.

### User Story Dependencies

- **US1 (P1)**: needs only the foundation. It is the MVP.
- **US2 (P1)**: needs US1, because it tests the off and on cycle.
- **US3 (P2)**: needs the foundation; its end-to-end test uses the daemon path of US1.

### Parallel Opportunities

- US1 tests: T005 and T006.
- US1 clients: T013 and T014.
- US3 views: T023, T024 and T025.

---

## Parallel Example: User Story 1

```text
Task: "T005 store tests for SkipSourceKinds in internal/store/queue_skip_test.go"
Task: "T006 scheduler tests for WithOffKinds in internal/app/scheduler/offkinds_test.go"
```

---

## Implementation Strategy

### MVP First

1. Do Phase 1 and Phase 2.
2. Do Phase 3.
3. Stop and check the independent test of US1.

### Incremental Delivery

1. Add US2: prove that no data is lost.
2. Add US3: show the state in all views.
3. Do the polish phase.

---

## Notes

- Commit scopes are lower case, for example `feat(t007): ...`.
- Write all text in English.
- Run `mise exec -- golangci-lint run ./<changed packages>/...` before you hand a task over.
