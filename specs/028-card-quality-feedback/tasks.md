---

description: "Task list for feature 028: card quality and card feedback"
---

# Tasks: Card Quality and Card Feedback

**Input**: Design documents from `/specs/028-card-quality-feedback/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/, quickstart.md

**Tests**: Included. Constitution VI requires test-first for core logic (thin rule, duplicate
grouping, mark validation, rank). SC-001 needs a labeled fixture test; SC-005 a search benchmark.

**Organization**: Tasks are grouped by user story so each story can be built and tested on its own.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: Which user story this task belongs to (US1…US5)

## Path Conventions

Single Go module. Packages in `internal/`, the binary in `cmd/memortex`, docs in `docs/`.

---

## Phase 1: Setup (Shared Infrastructure)

**Purpose**: the new component and the fixtures.

- [x] T001 Add the component `quality` (`internal/quality/**`) to `.go-arch-lint.yml` with `mayDependOn: [store, redact]`, and allow `app` to use it (research R1). Add `internal/quality/doc.go` with the package comment, so `go-arch-lint check` passes.
- [x] T002 [P] Create the fixtures in `internal/quality/testdata/`: `cards_labeled.json` (≥ 120 cards of 3 projects: id, project, namespace, title, summary, atoms, pinned, and the expected labels `thin` / `dup_of` / `normal`; at least 20 thin cards, 15 duplicate pairs written with small word changes, 2 pinned short `person` cards, RU and EN text), and `reasons_secrets.json` (reasons that hold each secret type of `internal/redact/testdata`) (research R2, SC-001, SC-004).

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: schema 7, settings and shared answer types. Blocks all stories.

- [x] T003 Write failing store tests in `internal/store/quality_schema_test.go`: migration 0007 gives `SchemaVersion` 7 and creates `card_feedback`, `card_feedback_counts`, `card_usage`, `card_quality`, `quality_state` (one row `id = 1`, `status = 'never'`) with the columns, CHECK constraints and indexes of data-model.md (`verdict` "CHECK IN (`useful`, `wrong`)", `source` "CHECK IN (`agent`, `user`)"); the seven settings exist with their defaults (`quality.thin_chars` 40, `quality.dup_threshold_pct` 80, `quality.unused_days` 30, `quality.worst_limit` 20, `search.feedback_wrong_pct` 30, `search.feedback_useful_pct` 120, `feedback.reason_max` 500); `card_feedback`, `card_feedback_counts` and `card_usage` are keyed on `card_uid` with no foreign key, `card_quality` on `card_id` with `ON DELETE CASCADE`; deleting a card through `Store.DeleteCard` and through a tombstone in `ApplyImport` removes its `card_quality` row; a batch re-process through `ApplyCardResult` (new card ids, same uids) keeps the marks, counters and usage of the cards (FR-029, analyze C1); the Obsidian export snapshot and the exchange notes of a card with marks have no feedback or usage fields (FR-030).
- [x] T004 Implement `internal/store/migrations/0007_card_quality.sql` (tables keyed as in data-model.md "Card key", `ON DELETE CASCADE` on `cards(id)` for `card_quality` only, indexes `(card_uid, created_at DESC)`, `(card_uid, verdict, source, client, created_at)`, `(dup_group)`, settings with `INSERT OR IGNORE`) and bump `SchemaVersion` to 7 in `internal/store/store.go`. Make T003 pass.
- [x] T005 [P] Update `docs/design/schema.sql` to schema 7: add the missing 0006 tables (`contradiction_scans`, `contradiction_pairs`, `contradiction_calls`) and the 0007 tables; fix the header to `user_version = 7` (research R3). Keep the existing schema-match test (if any) green.
- [x] T006 [P] Add the seven settings of data-model.md to `settingsRegistry` in `internal/api/settings.go` (types, defaults, ranges: `quality.thin_chars` 0…500, `quality.dup_threshold_pct` 50…100, `quality.unused_days` 1…3650, `quality.worst_limit` 1…200, `search.feedback_wrong_pct` 0…100, `search.feedback_useful_pct` 100…300, `feedback.reason_max` 50…2000) with labels; put them in a "Quality" group in `internal/panel/page_settings.go`; keep `internal/app/settings_drift_test.go` green.
- [x] T007 [P] Add the shared types to `internal/apiproto/types.go`: `Feedback{Useful, Wrong int; MarkedWrong bool}` (`json:"feedback,omitempty"` as a pointer on `SearchHit`, card summaries and `FullCard`), `FeedbackRequest`, `FeedbackAnswer`, `UsageRequest`, `QualityReport` (and nested types), `QualityStatus` (field `quality` on `Status`); add the events `feedback.recorded` and `quality.built` to `internal/apiproto/events.go`. Extend `internal/apiproto/types_test.go` (JSON names of contracts/http-api.md; `feedback` is omitted when nil).
- [x] T008 Write failing tests in `internal/store/feedback_marks_test.go` and implement `FeedbackMarks{Useful, Wrong int; MarkedWrong bool}` and `FeedbackMarksFor(ctx, ids) (map[int64]FeedbackMarks, error)` in `internal/store/feedback.go`: one query that joins `cards.uid` to `card_feedback_counts.card_uid` for the `IN (...)` ids; cards with both counts 0 or no row are absent; `MarkedWrong = wrong > useful`.

**Checkpoint**: schema 7, settings and types exist; stories can start.

---

## Phase 3: User Story 1 - See how healthy the brain is (Priority: P1) 🎯 MVP

**Goal**: the daemon builds the quality classification and serves the report through the API and
`memortex status`.

**Independent Test**: seed normal, thin and near-duplicate cards; run one build; `GET /quality` and
`status` show the counts of the seed.

### Tests for User Story 1

- [x] T009 [P] [US1] Write failing tests in `internal/quality/thin_test.go`: a summary shorter than `thin_chars` runes with 0 atoms is thin (`short`); a summary whose word set is a subset of the title word set is thin (`repeats_title`); a pinned card is never thin; `thin_chars` 0 turns the `short` rule off (FR-001).
- [x] T010 [P] [US1] Write failing tests in `internal/quality/tokens_test.go`: lower case, split on non-letters and non-digits, words of 3+ runes, RU and EN stop words dropped, duplicates removed; CRLF and punctuation do not change the set.
- [x] T011 [P] [US1] Write failing tests in `internal/quality/dups_test.go`: Jaccard of two sets; pairs only inside the same project and namespace; a pair at or above `dup_threshold_pct` joins a group; union-find puts a chain A~B, B~C in one group; one card is in at most one group; the group id is the smallest card id; the group score is the minimum edge score; words held by more than 50 cards of a project are not index keys; 3 000 cards of one project finish in under 2 s (research R2).
- [x] T012 [US1] Write a failing fixture test in `internal/quality/fixture_test.go` with `testdata/cards_labeled.json`: `Build` finds ≥ 90% of the labeled thin cards and duplicate pairs and flags ≤ 5% of the `normal` cards (SC-001). If the defaults miss the target, change the default in data-model.md, the migration and the registry, not the rule.
- [x] T013 [P] [US1] Write failing store tests in `internal/store/quality_test.go`: `QualityInput` pages all cards (id, project slug, namespace, title, summary, atom count, pinned); `SaveQuality` replaces all `card_quality` rows, deletes orphan rows of `card_feedback`, `card_feedback_counts` and `card_usage` (uid with no card), and updates `quality_state` in one transaction; `SaveQualityFailure` keeps the old rows and sets `status = 'failed'` with the error class; `QualityReport(filter)` returns total, `not_checked` (no `card_quality` row), thin, dup groups and cards, unused (older than `quality.unused_days` and no usage), useful and wrong card counts, `by_origin` (`imported` when `sync_hash` is not null, `own` for source kinds `manual` and `outcome`, else `llm`), the worst list (wrong first, then thin, then unused; ties newest first; at most `quality.worst_limit`), the groups with their cards and a `supersedes` link id when one exists; project and namespace filters; an unknown project gives zero counts; `QualitySummary()` gives the status line data (research R8). All writes fail with `ErrReadOnly` on a read-only store.
- [x] T014 [P] [US1] Write failing tests in `internal/api/quality_test.go`: `GET /quality` with and without filters (JSON of contracts/http-api.md), `status: "never"` before a build; `POST /quality/rebuild` gives 202 and calls the `QualityRebuilder` dependency; `GET /status` has the `quality` object.

### Implementation for User Story 1

- [x] T015 [US1] Implement `internal/quality/thin.go` and `internal/quality/tokens.go`. Make T009 and T010 pass.
- [x] T016 [US1] Implement `internal/quality/dups.go` (inverted index, Jaccard, union-find) and `internal/quality/build.go` (`Build(cards []CardInput, cfg Config) ([]CardResult, Stats)`). Make T011 and T012 pass. Add `internal/quality/build_bench_test.go`: 10 000 cards in 100 projects (largest 3 000) build in ≤ 5 s; record time and allocated memory in the task log (SC-006).
- [x] T017 [US1] Implement `internal/store/quality.go` (`QualityInput`, `SaveQuality`, `SaveQualityFailure`, `QualityReport`, `QualitySummary`, types of data-model.md). Make T013 pass.
- [x] T018 [US1] Write failing tests in `internal/app/quality_test.go` and implement `internal/app/quality.go`: `qualityRunner` builds 1 minute after start, then every 60 minutes, and on `Wake()`; one build at a time, a wake during a build queues one more; a failed build calls `SaveQualityFailure`; after a build it publishes `quality.built`; clean stop on context cancel; fake clock (pattern of `exchangeRunner` in `internal/app/exchange.go`, research R7).
- [x] T019 [US1] Add `GET /quality` and `POST /quality/rebuild` to `internal/api/server.go` (routes) and a new `internal/api/handlers_quality.go`, with the `QualityRebuilder` dependency in `internal/api/deps.go`; fill `Status.Quality` in `internal/app/api.go` (`apiStatusFromReport`). Make T014 pass.
- [x] T020 [US1] Wire the runner in `internal/app/run.go` (append to the runner group; the API rebuild calls `Wake`). Add `StatusReport.Quality` in `internal/app/status.go` (`fillStoreStatus` reads `QualitySummary`) and the line `Quality:` after `MCP failures (24 h)` in `WriteText` with the texts of contracts/cli.md (`not built yet`, `last build failed (<class>)`, counts with the relative build time). Add tests in `internal/app/status_test.go` and an e2e test in `internal/app/quality_e2e_test.go` (seed cards, wake, `GET /quality` shows the counts).
- [x] T021 [P] [US1] Add `Quality(ctx, filter)` and `RebuildQuality(ctx)` to `internal/apiclient/client.go` with tests in `internal/apiclient/client_test.go`.

**Checkpoint**: US1 works from the CLI and the API.

---

## Phase 4: User Story 2 - An agent marks a card as useful or wrong (Priority: P1)

**Goal**: agents (MCP `rate_card`) and the user (`memortex rate`) save marks through the daemon.

**Independent Test**: start the daemon with a seeded card; call `rate_card` with `wrong` and a reason
with a secret; `GET /cards/{id}` shows one wrong mark; the stored reason is masked.

### Tests for User Story 2

- [x] T022 [P] [US2] Write failing tests in `internal/quality/feedback_test.go`: `ValidateFeedback` accepts `useful` and `wrong`, rejects other verdicts with a problem that lists the allowed values, rejects a reason over `reason_max` runes, rejects a client over 64 runes, rejects a source other than `agent`/`user`, rejects a card id ≤ 0; `MaskFeedback` masks every reason of `testdata/reasons_secrets.json` (0 secrets left, SC-004).
- [x] T023 [P] [US2] Write failing tests in `internal/store/feedback_test.go`: `AddFeedback` inserts a mark and adds 1 to the right counter in one transaction; the same `(card, verdict, source, client)` within 10 minutes returns `Duplicate: true` and writes nothing (FR-020); a different client or verdict is not a duplicate; after the 21st mark the card keeps 20 rows and the counters keep the totals; an unknown card returns `ErrCardNotFound`; read-only store returns `ErrReadOnly`.
- [x] T024 [P] [US2] Write failing tests in `internal/api/feedback_test.go`: `POST /feedback` gives 200 with counts, 200 with `duplicate: true`, 400 with problems, 404 `card_not_found`; the stored reason is masked; the event `feedback.recorded` is published once per stored mark (contracts/http-api.md).
- [x] T025 [P] [US2] Write failing tests in `internal/mcpserver/ratecard_test.go`: `rate_card` sends `source=agent` and the client name from `initialize`; it returns the structured answer and text of contracts/mcp-tools.md; invalid input, a missing card and a down daemon give `isError: true` with the texts of the contract and save nothing.
- [x] T026 [P] [US2] Write failing tests in `internal/app/rate_cli_test.go`: `rate <id> useful|wrong [--reason]` prints the texts of contracts/cli.md and exits 0; bad arguments exit 2 with usage; not found and daemon down exit 1 with a message on stderr.

### Implementation for User Story 2

- [x] T027 [US2] Implement `internal/quality/feedback.go` (`Mark`, `FieldProblem`, `ValidateFeedback`, `MaskFeedback` with `redact.Default()`). Make T022 pass.
- [x] T028 [US2] Implement `AddFeedback` in `internal/store/feedback.go` (insert, dedup, counters, prune to 20). Make T023 pass.
- [x] T029 [US2] Add `POST /feedback` to `internal/api/server.go` and `internal/api/handlers_agent.go` with a `FeedbackRecorder` dependency in `internal/api/deps.go`; implement `feedbackRecorder` in a new `internal/app/feedbackapi.go` (validate → mask → `AddFeedback` → publish `feedback.recorded`) and wire it in `internal/app/api.go` from the daemon's writer store. Make T024 pass.
- [x] T030 [US2] Add `RateCard` to `internal/apiclient/client.go` (with a test) and to the `Daemon` interface in `internal/mcpserver/daemon.go`; implement it in `internal/app/mcpdaemon.go`.
- [x] T031 [US2] Add the tool `rate_card` in a new `internal/mcpserver/ratecard.go`, register it in `New` in `internal/mcpserver/server.go` (like `record_note`), with the input of contracts/mcp-tools.md in `internal/mcpserver/input.go` and the description text of the contract. Make T025 pass.
- [x] T032 [US2] Implement the command `rate` in a new `internal/app/rate_cli.go`, register it in `commands()` in `internal/app/cli.go`, map errors with `mapDaemonError`. Make T026 pass.

**Checkpoint**: marks are saved from agents and from the CLI.

---

## Phase 5: User Story 3 - Search trusts good cards more and wrong cards less (Priority: P2)

**Goal**: the rank uses the counters; answers show the `feedback` object and the text line.

**Independent Test**: two cards with the same base score; mark one `wrong`; search ranks it lower
and flags it.

### Tests for User Story 3

- [x] T033 [P] [US3] Write failing tests in `internal/search/rank_test.go`: `feedbackFactor` gives `wrong_pct/100` when wrong > useful, `useful_pct/100` when useful > wrong, 1 when equal; `Score` multiplies it; pinned cards get the factor too; settings are read from `search.feedback_wrong_pct` and `search.feedback_useful_pct` with defaults 30 and 120 (research R5).
- [x] T034 [P] [US3] Write failing tests in `internal/search/search_test.go` and `internal/store/candidates_test.go`: `SearchCandidates` fills `Useful` and `Wrong` from `card_feedback_counts` (0 without a row); `Search` puts the net-wrong card below and the net-useful card above an equal card; `Result` carries the counts (US3 scenarios 1–2).
- [x] T035 [P] [US3] Write failing tests in `internal/mcpserver/feedback_marks_test.go`, `internal/api/feedback_marks_test.go` and `internal/app/search_test.go`: `search`, `search_context`, `recent`, `get_decisions`, `find_similar_features`, `get_project_summary`, `get_card`, `GET /search`, `GET /cards/{id}` and the CLI `search`, `recent`, `decisions`, `card` show the `feedback` object and the line `Marked wrong by feedback (useful N, wrong M).` for a marked card; cards without marks give byte-equal answers to the pre-feature golden output.

### Implementation for User Story 3

- [x] T036 [US3] Add `Useful`, `Wrong` to `store.Candidate` in `internal/store/candidates.go` (LEFT JOIN `card_feedback_counts` in `candidatesSQL`); add `feedbackFactor`, the settings readers in `internal/search/settings.go` and the fields on `search.Result` in `internal/search/rank.go` and `internal/search/search.go`. Make T033 and T034 pass.
- [x] T037 [US3] Add `Feedback *FeedbackMarks` (`json:"feedback,omitempty"`) to `ShortCard`, `DecisionItem` and `FullCard` in `internal/mcpserver/types.go`; fill it with one `store.FeedbackMarksFor` call per answer next to `addMarks`/`setMarksOf` (`internal/mcpserver/tools.go`, `internal/mcpserver/agenttools.go`, `internal/mcpserver/memory.go`); print the line in `internal/mcpserver/format.go`. Fill `apiproto.Feedback` in `internal/api/handlers_read.go`; print the line in the CLI writers in `internal/app/search.go` and the memory CLI commands. Make T035 pass.
- [x] T038 [P] [US3] Add a benchmark in `internal/search/feedback_bench_test.go`: top 8 on 10 000 cards with 5 000 marks and full usage rows; assert ≤ 100 ms p95 when run with `-p 1`; record the result in the task log (SC-005, FR-024).

**Checkpoint**: feedback changes what agents receive.

---

## Phase 6: User Story 4 - Find cards that nobody uses (Priority: P2)

**Goal**: the MCP server reports returned and opened card ids; the report counts unused cards.

**Independent Test**: seed old cards; run MCP searches that return some; the report counts only the
others as unused.

### Tests for User Story 4

- [x] T039 [P] [US4] Write failing tests in `internal/store/usage_test.go`: `AddUsage(returned, opened)` maps card ids to uids, upserts `card_usage` (+returns, +opens, `last_used_at`), skips unknown ids, writes in one transaction; `QualityReport` stops counting a card as unused after one return; a card younger than `quality.unused_days` is never unused (US4 scenarios 3–4).
- [x] T040 [P] [US4] Write failing tests in `internal/api/usage_test.go`: `POST /usage` gives 204, 400 for a bad body or more than 50 ids; the body has no text field (FR-005).
- [x] T041 [P] [US4] Write failing tests in `internal/mcpserver/usage_test.go`: after a successful `search` the middleware posts the returned ids once; `get_card` posts `opened`; a failed tool call posts nothing; a daemon that fails or hangs past 2 s does not change or delay the answer and writes nothing to stderr; at most 50 ids per post (research R6, FR-025).

### Implementation for User Story 4

- [x] T042 [US4] Implement `AddUsage` in a new `internal/store/usage.go`. Make T039 pass.
- [x] T043 [US4] Add `POST /usage` to `internal/api/server.go` and `internal/api/handlers_agent.go` with a `UsageRecorder` dependency; implement it in `internal/app/feedbackapi.go` and wire it in `internal/app/api.go`. Make T040 pass.
- [x] T044 [US4] Add `ReportUsage` to `internal/apiclient/client.go`, to the `Daemon` interface in `internal/mcpserver/daemon.go` and to `internal/app/mcpdaemon.go`; add a usage middleware in `internal/mcpserver/middleware.go` (goroutine, `context.WithoutCancel`, 2 s timeout, silent failure) that reads card ids from the structured results of the tools of research R6 (a tool whose result has no card ids posts nothing). Make T041 pass. Confirm that the CLI, panel and TUI reads never call it (FR-026).

**Checkpoint**: unused cards appear in the report after real agent use.

---

## Phase 7: User Story 5 - Review and act on the report in the panel and the TUI (Priority: P3)

**Goal**: panel page `/quality`, feedback form on the card page, TUI status row.

**Independent Test**: panel against a fake backend with quality data: the page shows the counts; a
"Wrong" press calls the backend and the counts change.

- [x] T045 [P] [US5] Write failing golden tests in `internal/panel/page_quality_test.go` (`quality.golden`, `quality-empty.golden`, `quality-never.golden`, `quality-filtered.golden`): tiles, by-origin table, worst list with reason chips, duplicate groups with the `supersedes` note, filters in the URL, the "Rebuild now" form, `hx-trigger` on `brain:quality.built`, `brain:feedback.recorded`, `brain:reload` (contracts/ui.md).
- [x] T046 [US5] Implement `internal/panel/page_quality.go`, `internal/panel/web/templates/quality.html`, the route in `internal/panel/handler.go`, the nav item "Quality" after "Feed" in `internal/panel/web/templates/layout.html`, the backend methods in `internal/panel/backend.go`, and styles in `internal/panel/web/static/panel.css` that follow `docs/design/panel-visual.md`. Make T045 pass; keep `nojs_test.go`, `contrast_test.go` and `markup_test.go` green.
- [x] T047 [P] [US5] Write failing tests in `internal/panel/page_card_test.go` (golden `card-feedback.golden`) and implement the feedback block on the card page: counts, "Marked wrong" chip, a form with a reason field and "Useful"/"Wrong" buttons posting to `POST /cards/{id}/feedback`; the panel handler calls `RateCard` with `source=user`, `client=panel`, re-renders the block, and shows validation problems inline (`internal/panel/page_card.go`, `internal/panel/web/templates/card.html`).
- [x] T048 [P] [US5] Add the "wrong" chip to card rows in search, feed and summary when `feedback.marked_wrong` is true (`internal/panel/web/templates/*.html` card-row template); update the affected golden files.
- [x] T049 [P] [US5] Pass `feedback.recorded` and `quality.built` through `mapEvent` in `internal/panel/hub.go` with a test in `internal/panel/hub_test.go`.
- [x] T050 [P] [US5] Add the `quality` row after `mcp` on the TUI status screen in `internal/tui/status.go` and the `Marked wrong by feedback …` line in `internal/tui/card.go`; update `internal/tui/testdata/status*.golden` and card goldens with tests in `internal/tui/status_test.go` and `internal/tui/card_test.go`.

**Checkpoint**: the user reviews and marks cards in the panel; the TUI shows the line.

---

## Phase 8: Polish & Cross-Cutting Concerns

- [x] T051 [P] Update `docs/prd.md`: FR-03 (feedback factor), FR-10 (`rate` command), FR-50 (eleven tools with `rate_card`), FR-60 (`/feedback`, `/usage`, `/quality`, `/quality/rebuild`), FR-61 (two events), FR-73 (quality page), §5 table row `028-card-quality-feedback` with its IDs; add a changelog line.
- [x] T052 [P] Update `docs/design/architecture.md` (component `quality`, the runner, the write paths, the state list) and `docs/mcp-setup.md` (the `rate_card` tool and a short note asking agents to mark cards they used).
- [x] T053 Run `mise run check` and `mise exec -- go test -p 2 ./...`; fix all failures (re-check p95 tests with `-p 1`). Run `graphify update .`.
- [x] T054 Manual check: walk through `specs/028-card-quality-feedback/quickstart.md` on Windows with the real daemon and Claude Code; record the result in this task (manual; leave open until done by a human). Done 2026-11-18 by the owner: quickstart walked through on Windows with the real daemon, panel, TUI and tray.

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: after Setup; blocks all stories.
- **US1 (Phase 3)** and **US2 (Phase 4)**: after Phase 2; independent of each other.
- **US3 (Phase 5)**: after Phase 2; its tests seed counters by hand, its e2e use of marks needs US2.
- **US4 (Phase 6)**: after Phase 2; the unused count in the report needs `QualityReport` from US1 (T017).
- **US5 (Phase 7)**: after US1 (report API), US2 (`RateCard`) and US3 (`feedback` in answers).
- **Polish (Phase 8)**: after all stories.

### Within Each User Story

- Tests first, and they fail before the implementation.
- `quality` logic before the store, the store before the API, the API before the clients.

### Parallel Opportunities

- T002 next to T001; T005, T006, T007 next to each other after T004.
- T009, T010, T011, T013, T014 together; T022–T026 together; T033–T035 together; T039–T041
  together; T047–T050 together.

---

## Parallel Example: User Story 1

```text
T009 thin_test.go   T010 tokens_test.go   T011 dups_test.go   T013 store quality_test.go   T014 api quality_test.go
```

---

## Implementation Strategy

### MVP First (User Story 1 + User Story 2)

1. Phase 1 and Phase 2.
2. Phase 3: the report shows the junk.
3. Phase 4: agents and the user mark cards. Both stories are P1: this is the first useful release.

### Incremental Delivery

1. Add US3 (rank) so marks change results.
2. Add US4 (usage) for the unused count.
3. Add US5 (panel and TUI).
4. Polish and the manual check.
