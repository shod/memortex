---

description: "Task list for feature 023: card contradiction detection"
---

# Tasks: Card Contradiction Detection

**Input**: Design documents from `/specs/023-card-contradictions/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (candidate choice, answer
validation, verdicts, budget, retry). SC-005 needs a read benchmark; SC-001 an evaluation test.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1, US2, US3, US4)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: The new arch component and the shared fixtures

- [x] T001 Add the component `contradict` (`internal/contradict/**`) to `.go-arch-lint.yml` with `mayDependOn: [store, search, redact, carder, queue]`, and allow `app` to use it (research R1). Add an empty `internal/contradict/doc.go` with the package comment, so `go-arch-lint check` passes.
- [x] T002 [P] Create the fixtures in `internal/contradict/testdata/`: `pairs/supersedes.json`, `pairs/conflicts.json`, `pairs/none.json` (older and newer card: id, uid, date, type, title, summary, atoms), `answers/*.txt` (valid answers for the three verdicts; invalid: not JSON, unknown verdict, missing reason, text around the JSON, reason of 300 characters), `secrets.json` (the secret test set of `internal/redact/testdata` in title, summary and atoms), and `eval_pairs.json` (20 pairs: 10 contradictions, 10 not, with the expected verdict) (research R13).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Schema, store writes and reads that every story needs

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [x] T003 Write failing store tests in `internal/store/contradiction_test.go`: migration 0006 creates `contradiction_scans`, `contradiction_pairs`, `contradiction_calls` and the settings `contradict.max_pairs` = 3 and `contradict.daily_usd` = 0.20 (`SchemaVersion` 6); `ScanQueue` returns cards with a project and no scan row, a changed `text_hash`, or a due `retry`, newest first (`occurred_at DESC, id DESC`), never cards without a project or with `failed` and the same hash; `RecordScan` writes pair rows, `card_links` rows (`supersedes` newer→older; `conflicts` both ways; `origin='auto'`), the scan row and call rows in one transaction; a pair verdict `rejected` is never overwritten; `RecordScanFailure` sets `retry` with `next_attempt_at`, or `failed` when next is nil; `RejectContradiction` deletes only `auto` `supersedes`/`conflicts` links between the two cards (both directions), sets the verdict `rejected` and returns the count, and with 0 links changes nothing; after a batch re-process (new card ids, same uids) a stored verdict with equal hashes is re-applied by `ReapplyVerdicts` (data-model).
- [x] T004 Implement `internal/store/migrations/0006_contradictions.sql` and bump `SchemaVersion` to 6 in `internal/store/store.go`, with the columns, CHECKKs, PKs and the `budget_day` index of data-model.md, and the two settings with `INSERT OR IGNORE`.
- [x] T005 Implement `internal/store/contradiction.go`: types `ScanCard`, `PairVerdict`, `ContradictionCall`, `ScanResult`; `ScanQueue`, `StoredVerdicts(ctx, newerUID)`, `RecordScan`, `RecordScanFailure`, `ReapplyVerdicts`, `RejectContradiction`; add `conflicts` to `cardLinkRelations` in `internal/store/graph.go`. Make T003 pass. All writes fail with `ErrReadOnly` on a read-only store.
- [x] T006 [P] Write failing tests in `internal/store/linkmarks_test.go` and implement `internal/store/linkmarks.go`: `Marks{SupersededBy, ConflictsWith []int64}` and `LinkMarks(ctx, ids)` with one `IN (...)` query; ids sorted ascending; cards without marks are absent; `related` links are ignored (data-model "Read model").
- [x] T007 [P] Write a failing test in `internal/store/carder_test.go` and change `Store.BudgetUsage` in `internal/store/carder.go` (and `CostSummary` in `internal/store/apiread.go`) so the day cost includes `SUM(cost_usd)` of `contradiction_calls` for the budget day; the card count stays the same (research R7). Add `ContradictionCostForDay(ctx, day)` for the own cap.
- [x] T008 [P] Add `contradict.max_pairs` (int, default 3, 0–10) and `contradict.daily_usd` (float, default 0.20, 0–100) to `settingsRegistry` in `internal/api/settings.go`, with labels; keep `internal/app/settings_drift_test.go` green.

**Checkpoint**: Schema 6, store reads and writes ready.

---

## Phase 3: User Story 1 - The brain finds a stale decision (Priority: P1) 🎯 MVP

**Goal**: The daemon scans cards and records `supersedes` and `conflicts` links.

**Independent Test**: Seed an old decision and a newer opposite card, run one scan with a fake
provider, check the link; unrelated cards and other projects get no link.

### Tests for User Story 1

- [x] T009 [P] [US1] Write failing tests in `internal/contradict/candidates_test.go`: candidates are decisions of the same project only, older than the scanned card (same time → lower id), never the card itself, never a pair with a stored verdict and equal hashes, never a `rejected` pair; at most `max_pairs` by BM25 order; `max_pairs` 0 gives none; a card without a project gives none (research R5).
- [x] T010 [P] [US1] Write failing tests in `internal/contradict/validate_test.go` with the `testdata/answers` fixtures: the three valid verdicts parse; every invalid answer gives an error with a clear text; the reason is trimmed and cut to 200 characters (contracts/llm-io.md).
- [x] T011 [P] [US1] Write failing tests in `internal/contradict/prompt_test.go`: the input has the older card first, the fields of contracts/llm-io.md, at most 10 atoms; with `testdata/secrets.json` the input has 0 secrets (SC-006); the repeat input adds `<validation_error>`.
- [x] T012 [US1] Write failing tests in `internal/contradict/detector_test.go` with a fake provider: `ScanOne` turns each verdict into the right `ScanResult`; an invalid first answer is repeated once, a second invalid answer is a failure; a provider error is a failure with the next attempt from `queue.NextAttempt`; a `*carder.LimitError` stops the scan and returns the reset time; the own cap `contradict.daily_usd` or the total `budget.daily_usd` stops the scan before a call; each call gives a `ContradictionCall` with model, tokens and cost; the stored reason is masked.

### Implementation for User Story 1

- [x] T013 [US1] Implement `internal/contradict/candidates.go` (`search.BuildMatch(title + " " + keywords)`, `store.SearchCandidates` with `ProjectSlug`, `CardType="decision"`, `To`, `Limit=10`, then the filters of T009). Make T009 pass.
- [x] T014 [US1] Implement `internal/contradict/prompt.go` with the embedded `prompt/system_v1.txt` (meaning of contracts/llm-io.md, `PromptVersion = 1`) and `schema/verdict.schema.json`; mask all text with `redact.Default()`. Make T011 pass.
- [x] T015 [US1] Implement `internal/contradict/validate.go`. Make T010 pass.
- [x] T016 [US1] Implement `internal/contradict/budget.go` and `internal/contradict/detector.go` (`Detector{Store, Provider carder.Provider, Clock}`, `ScanOne(ctx, store.ScanCard) (store.ScanResult, error)`, `Tick(ctx, limit)` that takes `ScanQueue`, calls `ReapplyVerdicts`, scans each card and records the result or the failure). Make T012 pass.
- [x] T017 [US1] Write failing tests in `internal/app/contradict_test.go` and implement `internal/app/contradict.go`: `contradictRunner` with `Wake()`, a 5-second debounce, a 15-minute timer, a pause until the limit reset time, and a clean stop on context cancel (pattern of `exchangeRunner` in `internal/app/exchange.go`).
- [x] T018 [US1] Wire the runner in `internal/app/run.go` (`runDaemonWith`), share the provider of `newProvider` in `internal/app/carder.go`, and call `wakeContradict()` from `carderEmitter` (`internal/app/carder.go`) and `outcomeRecorder.publishCreated` (`internal/app/outcomeapi.go`). Add an e2e test in `internal/app/contradict_e2e_test.go`: a note decision, then an opposite note, a fake provider that answers `supersedes`, and the link appears after a wake.
- [x] T019 [P] [US1] Add `internal/app/contradict_eval_test.go` (moved from `internal/contradict`: the component may not import provider packages) behind the build tag `llmeval`: run the real provider on `testdata/eval_pairs.json` and print recall and false positives; fail when fewer than 8 of 10 contradictions or more than 1 of 10 other pairs (SC-001).

**Checkpoint**: Contradictions are detected and stored. Story 1 works on its own.

---

## Phase 4: User Story 2 - An agent sees that a decision is stale (Priority: P1)

**Goal**: Reads show `superseded_by` and `conflicts_with` marks.

**Independent Test**: Seed links by hand, check the marks in the MCP tools, the CLI and the API.

### Tests for User Story 2

- [x] T020 [P] [US2] Write failing tests in `internal/mcpserver/marks_test.go`: `get_decisions`, `search`, `recent` and `get_card` show the marks in the structured answer (`superseded_by`, `conflicts_with`, ids ascending) and the text lines of contracts/mcp-tools.md; cards without marks give byte-equal answers to the pre-feature golden output (FR-010); `FullCard.Related` drops the cards that appear in the marks or in a `supersedes` link where this card is newer; the `search` order of a fixture is the same with and without marks (FR-014).
- [x] T021 [P] [US2] Write failing tests in `internal/api/marks_test.go` (`GET /search`, `GET /cards/{id}` with the new `apiproto` fields) and in `internal/app/search_test.go` (CLI `search` text and `--json` show the marks).

### Implementation for User Story 2

- [x] T022 [US2] Add `SupersededBy`, `ConflictsWith []int64` (`json:"superseded_by,omitempty"`, `json:"conflicts_with,omitempty"`) to `DecisionItem`, `ShortCard` and `FullCard` in `internal/mcpserver/types.go`; fill them with one `store.LinkMarks` call per answer in `internal/mcpserver/memory.go` and `internal/mcpserver/tools.go`; print the mark lines in `internal/mcpserver/format.go`; filter `Related`; add the sentence of contracts/mcp-tools.md to the tool descriptions. Make T020 pass.
- [x] T023 [US2] Add the same fields to `apiproto.SearchHit` and `apiproto.FullCard` in `internal/apiproto/types.go`; fill them in `internal/api/handlers_read.go`; print them in `writeSearchText` and `writeSearchJSON` in `internal/app/search.go`. Make T021 pass.
- [x] T024 [P] [US2] Add a benchmark in `internal/mcpserver/marks_bench_test.go`: `get_card` and `get_decisions` on 10 000 cards with 500 marks, compared with no marks; record the result in the task log (SC-005: ≤ 10% slower).

**Checkpoint**: Agents and the CLI see the marks. Stories 1 and 2 work.

---

## Phase 5: User Story 3 - I correct a wrong detection (Priority: P2)

**Goal**: `reject-link` removes an automatic link for good.

**Independent Test**: Create an automatic link, reject it, run a scan, the link stays gone.

- [x] T025 [P] [US3] Write failing tests and implement `POST /links/reject` in `internal/api/server.go`, `internal/api/handlers_agent.go` and `internal/api/deps.go` (`LinkRejecter` dependency), with `apiproto.RejectLinkRequest`/`RejectLinkAnswer` in `internal/apiproto/types.go`: 200 with the count, 404 with no automatic link, 400 for a missing, non-positive or equal id (contracts/http-api.md); tests in `internal/api/reject_test.go`.
- [x] T026 [US3] Implement `apiclient.Client.RejectLink` in `internal/apiclient/client.go` with tests; the daemon adapter in `internal/app/outcomeapi.go` (calls `store.RejectContradiction`) wired in `internal/app/api.go`.
- [x] T027 [US3] Write failing tests in `internal/app/reject_cli_test.go` and implement `internal/app/reject_cli.go`: `reject-link <id> <id>` with `--json`, the outputs and exit codes of contracts/cli.md (2 for bad arguments, 1 for no link or no daemon); register it in `internal/app/cli.go`. Add an e2e test: an automatic link, `reject-link`, a scan with a fake provider that answers `supersedes`, and no link comes back.

**Checkpoint**: The user can fix wrong links.

---

## Phase 6: User Story 4 - I see conflicts in the panel and the TUI (Priority: P3)

**Goal**: The panel and the TUI show the marks with a way to open the other card.

**Independent Test**: Open a marked card in each client and follow the mark.

- [x] T028 [P] [US4] Show "Superseded by #N" and "Conflicts with #N" with links to `/cards/N` in `internal/panel/web/templates/card.html` and `internal/panel/page_card.go`; add a test in `internal/panel/page_card_test.go`.
- [x] T029 [P] [US4] Show the same lines in `Model.cardText()` in `internal/tui/card.go` and add the marked cards to the list that `openRelated` opens; add tests in `internal/tui/card_test.go`.

**Checkpoint**: All stories work.

---

## Phase 7: Polish & Cross-Cutting Concerns

**Purpose**: Docs and the final checks

- [x] T030 [P] Update `docs/prd.md`: FR-10 adds `reject-link`; FR-45 says that the daemon also links contradicting cards with the cheap LLM (`supersedes`, `conflicts`) within the budget; FR-60 adds `/links/reject`; §5 row 023 `023-card-contradictions` (M2, FR-10, FR-43, FR-45, FR-50, FR-60, FR-73, FR-75; depends on 005, 006, 022); Changelog 0.1.7.
- [x] T031 [P] Update `docs/mcp-setup.md` (the marks in the tool answers, what an agent does with a superseded card) and `docs/setup.md` (the detection, its cost cap `contradict.daily_usd`, `reject-link`).
- [x] T032 Run `mise run check` and fix every failure.
- [ ] T033 Run the steps of `specs/023-card-contradictions/quickstart.md` by hand on Windows, including the `llmeval` test, and record the result in `specs/023-card-contradictions/checklists/manual-check.md`.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Setup; blocks all stories.
- **US1 (Phase 3)** and **US2 (Phase 4)**: after Phase 2; independent of each other (US2 tests seed
  links by hand).
- **US3 (Phase 5)**: after Phase 2; its e2e test uses the US1 detector.
- **US4 (Phase 6)**: after US2 (uses the `apiproto` fields of T023).
- **Polish (Phase 7)**: after all stories.

### Within Each User Story

- Tests first, and they fail before the implementation.
- Store before the detector, the detector before the runner, the runner before the wiring.

### Parallel Opportunities

- T002 next to T001; T006, T007, T008 next to each other after T004.
- T009, T010, T011 together; T020 and T021 together; T028 and T029 together; T030 and T031 together.

---

## Parallel Example: User Story 1

```text
T009 candidates_test.go   T010 validate_test.go   T011 prompt_test.go
```

---

## Implementation Strategy

### MVP First (User Story 1 + User Story 2)

1. Phase 1 and Phase 2.
2. Phase 3: the links exist.
3. Phase 4: agents see them. This is the first useful release (both stories are P1).

### Incremental Delivery

1. Add US3 (reject) for wrong links.
2. Add US4 (panel and TUI).
3. Polish and the manual check.
