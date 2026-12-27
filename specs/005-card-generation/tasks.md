---

description: "Task list for feature 005 Card Generation"
---

# Tasks: Card Generation

**Input**: Design documents from `specs/005-card-generation/`

**Prerequisites**: plan.md, spec.md, research.md, data-model.md, contracts/ (provider.md,
llm-io.md, store-api.md, status-output.md), quickstart.md

**Tests**: Required. Constitution VI makes queue, budget and validation logic test-first with
fixtures in `testdata/`. Write each test task first and make sure it fails before its implementation
task. When a test task needs exported API that does not exist yet, add a compiling stub in the same
task (bodies return zero values or `errors.New("not implemented")`), so the pre-commit lint passes
with red tests.

**Secret scanner rule**: Never write a synthetic secret as one string literal in a Go, JSON or
Markdown file. Build secrets at run time from parts; copy the builder pattern of
`internal/collector/claudecode/secrets_test.go` (`secretToken`). `betterleaks` runs in the pre-commit
hook and in CI.

**Log rule (FR-009, research R15)**: No log record, error text, `llm_calls.error`,
`segments.last_error` or `carder_state.reason` may contain segment text, card text, answer text or
the API key. Ids, counts, model names, costs and safe error kinds are allowed. Provider and validator
error texts go through `redact.Default()` and are cut to 500 characters before any write.

**No paid calls in tests**: Unit and integration tests use fake providers, a fake `claude` command
and `httptest.Server`. Real calls run only with the build tag `measure` (T050).

**Organization**: Tasks are grouped by user story. Every task ends with `mise run check` green.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies)
- **[Story]**: User story from spec.md (US1…US6)

## Path Conventions

- Queue rules: `internal/queue/` (component `queue`, may depend on `store` only)
- Carder: `internal/carder/`, providers `internal/carder/claudecli/`, `internal/carder/anthropicapi/`
  (component `carder`, may depend on `store`, `queue`, `redact`)
- Store: `internal/store/`; migration `internal/store/migrations/0003_carder.sql`
- Wiring and status: `internal/app/`
- Design sources: `docs/design/card-prompt.md`, `docs/design/card.schema.json`,
  `docs/design/card.example.json`, `docs/design/schema.sql`

---

## Phase 1: Setup

**Purpose**: Dependency, arch rule, package skeletons, embedded prompt and schema

- [x] T001 Add `github.com/anthropics/anthropic-sdk-go/v2` to `go.mod`/`go.sum` with `mise exec -- go get`; add `redact` to `carder.mayDependOn` in `.go-arch-lint.yml` with the comment `# FR-009: carder redacts answers and errors (approved in plan 005)`; create `internal/queue/doc.go` and `internal/carder/doc.go` with package comments (what the package does, "never logs segment, card or answer text", links to `specs/005-card-generation/contracts/`); confirm `mise run check` passes
- [x] T002 [P] Create `internal/carder/prompt/system_v1.txt` with the system prompt text of `docs/design/card-prompt.md` §2 (between the ```text fences, unchanged); create `internal/carder/prompt.go` with `//go:embed prompt/system_v1.txt` as `SystemPrompt` and `const PromptVersion = 1`; copy `docs/design/card.schema.json` to `internal/carder/schema/card.schema.json` and embed it as `CardSchema []byte`
- [x] T003 [P] Write the drift guard test `internal/carder/prompt_test.go`: (a) `CardSchema` is byte-equal to `docs/design/card.schema.json` (normalize CRLF to LF); (b) `SystemPrompt` is equal to the §2 block extracted from `docs/design/card-prompt.md`
- [x] T004 [P] Create answer fixtures in `internal/carder/testdata/answers/`: `example.json` (copy of `docs/design/card.example.json`), `skip.json` (`skip=true`, `skip_reason`, no cards), `empty.json` (`skip=false`, `cards=[]`), `run_ok.json` (1 `run` card + 3 others), `run_two.json` (2 `run` cards), `six_cards.json`, `extra_field.json` (an unknown field in a card), `title_long.json` (title of 91 runes, Cyrillic), `skip_with_cards.json`; and `internal/carder/testdata/input/example.golden` (empty placeholder, filled by T018)

---

## Phase 2: Foundational (blocking prerequisites)

**Purpose**: Schema version 3, store types, queue rules, provider contract, settings reader. All
stories need them.

**⚠️ CRITICAL**: No user story work starts before this phase is complete.

- [x] T005 Write store schema tests (red) in `internal/store/carder_test.go`: `SchemaVersion == 3` and `Version() == 3` (rename `TestSchemaVersionIsTwo` in `internal/store/collector_test.go` to `TestSchemaVersion` with 3); table `llm_calls` with columns and defaults of data-model.md § `llm_calls` (`part` default 0, `cards` default 0, `cost_usd` default 0, `cost_reported` default 0; `outcome` one of `cards` | `skip` | `invalid` | `error` | `limit`); table `carder_state` accepts only `id = 1`; new settings `llm.timeout_s = 300`, `llm.price_in_usd_per_mtok = 0.10`, `llm.price_out_usd_per_mtok = 0.50` exist and an existing value is not overwritten (`INSERT OR IGNORE`); a v2 database with data upgrades to v3 without loss
- [x] T006 Create `internal/store/migrations/0003_carder.sql` per data-model.md (tables `llm_calls` with indexes `idx_llm_calls_day (budget_day)` and `idx_llm_calls_batch (batch_id)`, `item_id` FK `ON DELETE SET NULL`; `carder_state` with `CHECK (id = 1)`; settings via `INSERT OR IGNORE`); set `SchemaVersion = 3` in `internal/store/store.go`; add the same tables and settings rows to `docs/design/schema.sql`; extend `TestMigrationMatchesDesignSchema` in `internal/store/schema_test.go` to apply `0003_carder.sql` and to check the three new default settings; make T005 pass
- [x] T007 [P] Add store types in `internal/store/carder.go` per contracts/store-api.md: `Batch{ID, ItemID int64; Mode string; Segments []Segment}`, `PackFunc`, `BatchContext`, `Reuse`, `CardResult`, `BatchFailure`, `LLMCall` (fields = `llm_calls` columns), `BudgetDay{Cards int; CostUSD float64; Calls int}`, `CarderState`, `CarderStatus`; stub every function of contracts/store-api.md with `errors.New("not implemented")`
- [x] T008 [P] Write queue tests (red) with a compiling stub API in `internal/queue/pack_test.go` + `internal/queue/pack.go`: `Pack(segs []store.Segment, maxChars int) []store.Segment` takes segments of one item in `seq` order; sum of `text_chars` ≤ `maxChars`; a `run` segment is alone (also when first); the first segment is always taken even when it alone is over the limit (oversize case); stops at the first segment that does not fit; empty input → empty output
- [x] T009 [P] Write queue tests (red) with stubs in `internal/queue/split_test.go` + `internal/queue/split.go`: `Split(text string, maxChars int) []string` cuts only before lines that start with `USER:` or `ASSISTANT:`; each part ≤ `maxChars` runes; a single line longer than `maxChars` is cut at `maxChars` runes; text ≤ `maxChars` → one part; parts joined give the input back; CRLF input keeps working
- [x] T010 [P] Write queue tests (red) with stubs in `internal/queue/backoff_test.go` + `internal/queue/backoff.go`: `const MaxAttempts = 4`; `NextAttempt(attempts int, now time.Time) *time.Time` returns the next try time after a failed attempt (data-model.md: "15 min / 1 h / 6 h after attempt 1–3; `NULL` after attempt 4"); test exactly: attempts 1 → now+15 min, 2 → now+1 h, 3 → now+6 h, 4 → nil, 5 → nil; attempts ≤ 0 → now+15 min
- [x] T011 [P] Write queue tests (red) with stubs in `internal/queue/budget_test.go` + `internal/queue/budget.go`: `BudgetDay(t time.Time, loc *time.Location) string` (`YYYY-MM-DD` in `loc`); `NextMidnight(t time.Time, loc) time.Time` (also on a DST change day in `Europe/Warsaw`); `Limits{Cards int; USD float64}`; `Exceeded(day store.BudgetDay, l Limits) (bool, string)` true when `Cards ≥ l.Cards` or `CostUSD ≥ l.USD`, with the safe reason `daily card limit reached (N)` or `daily cost limit reached ($X.XX)`; limit `0` means "no cards today"
- [x] T012 Implement `internal/queue/pack.go`, `split.go`, `backoff.go`, `budget.go`; make T008–T011 pass; coverage of `internal/queue` ≥ 80 %
- [x] T013 [P] Create the provider contract in `internal/carder/provider.go` per contracts/provider.md: `Provider` interface, `Request`, `Response`, `ErrNotReady`, `NotReady(reason string) error`, `LimitError{RetryAt time.Time}`, `CallError{Kind, SafeMsg string}` with `Error()` that returns only `Kind: SafeMsg`; a test `internal/carder/provider_test.go` for `errors.Is`/`errors.As` on each type; and the test helper `internal/carder/fake_test.go`: `fakeProvider` with a queue of scripted results (`Response` or error), a call counter, recorded `Request`s, and an optional blocking channel for slow calls
- [x] T014 [P] Write settings tests (red) with stubs in `internal/carder/settings_test.go` + `internal/carder/settings.go`: `Settings{Provider, Model string; MaxCardChars int; Timeout time.Duration; PriceIn, PriceOut float64; Limits queue.Limits}`; `ReadSettings(ctx, st *store.Store) Settings` reads the keys of research R13 on every call; out-of-range or bad values fall back to the default of R13 with one warning log (no value of a secret in the log); a float parser for `budget.daily_usd` and prices; then implement it and make the tests pass

**Checkpoint**: Schema 3, queue rules, provider contract and settings ready.

---

## Phase 3: User Story 1 - Queued segments become search cards without user action (Priority: P1) 🎯 MVP

**Goal**: Pending segments are packed into batches, sent to the `claude-cli` provider, checked, and
stored as cards in the search index.

**Independent Test**: Queue the redacted segment of the design example (`card-prompt.md` §5), use a
fake provider that returns `testdata/answers/example.json`, run one carder pass, and check one
`error_fix` card with all fields of data-model.md § Card and a search hit for "webhook timeout".

### Tests for User Story 1 ⚠️

- [x] T015 [P] [US1] Write validator tests (red) with a stub `Validate(text string, mode string) (Answer, error)` in `internal/carder/validate_test.go` + `internal/carder/validate.go`: table over `testdata/answers/` — `example.json` valid; `skip.json` valid skip; `empty.json` → skip with reason `empty_answer`; `skip_with_cards.json`, `six_cards.json`, `extra_field.json`, `title_long.json` invalid; `run_ok.json` valid in mode `run`, invalid in mode `dialog`; `run_two.json` invalid; one row per schema limit of contracts/llm-io.md § Answer validation (lengths in runes: "`title` 5–90 runes; `summary` 20–500; `keywords` 5–25 items of 2–40; `questions` 2–6 items of 8–160; `atoms` ≤ 12 … `text` 3–600; `entities` ≤ 15 … `name` 1–60; `importance` 1–3; `project_hint` null or ≤ 60; `skip_reason` null or ≤ 200"); the error text lists all problems and is ≤ 1000 chars; plus a drift test that reads `CardSchema` and compares every enum and min/max with the validator constants
- [x] T016 [P] [US1] Write input builder tests (red) with a stub `BuildInput(bc store.BatchContext, b store.Batch, part string) string` in `internal/carder/input_test.go` + `internal/carder/input.go`: golden file `testdata/input/example.golden` for the design example (§5) with the exact header of contracts/llm-io.md § User input; `project: unknown` and `title: unknown` when missing; `previous_card: none` without cards; `mode: run` when the batch has a `run` segment; `segments: part 2 of 3` for an oversize part; `known_projects` sorted, slugs and aliases; segment texts joined with one empty line; a test flag `-update` rewrites the golden file
- [x] T017 [P] [US1] Write store tests (red) in `internal/store/queue_test.go` and `internal/store/cardresult_test.go`: `NextBatch` packs pending segments of the item with the newest due `ended_at` first, sets `batch_id = first segment id` and `processing` in one transaction, returns `ErrNotFound` on an empty queue, ignores `open` and `skipped`; `BatchContext` returns item, source kind and namespace, project slug, all slugs and aliases, last card title and summary; `ApplyCardResult` inserts cards with the mapping of data-model.md § Card (`seq = max(seq of the item's cards) + 1 + i`; `keywords` joined with `", "`; `questions` joined with `"\n"`; `atoms_text` one line `<type>: <text>`; `occurred_at` = `ended_at` of the last segment; `namespace` from the source; `project_id` from the item, else by `project_hint` matched case-insensitively to `slug` or an alias, else NULL), inserts the `llm_calls` row, sets segments `carded` (or `skipped` with `skip_reason = 'llm:<reason>'`), all in one transaction; a forced failure in the middle rolls everything back; the FTS index finds the new card; read-only store → `ErrReadOnly`
- [x] T018 [US1] Write carder tests (red) with a stub `New(st, provider, opts...) *Carder` and `RunOnce(ctx) (bool, error)` in `internal/carder/carder_test.go`: with `fakeProvider` returning `example.json`, one pass over the design example creates one `error_fix` card and `store.SearchCandidates` finds it for "webhook timeout"; the provider got `Request.System == SystemPrompt`, `Request.Schema == CardSchema`, the golden input and the model and timeout from settings; a skip answer creates no card and marks the segments `skipped`; a `run` segment created with the store API (text = `internal/collector/claudecode/testdata/run_night.digest.golden`, read as a file; never import `internal/collector`) gives a `run` batch alone, and with `run_ok.json` it stores 1 `run` + 3 cards; a second batch of the same item gets `previous_card` = title and summary of the last card; an oversize dialog segment (3× `llm.max_card_chars`) makes 3 calls in order, part k+1 gets the last card of part k, and all cards are written in one transaction; an empty queue makes no call; SC-001: a segment that becomes pending while the carder waits on an empty queue is carded after at most one idle poll (60 s on the fake clock); FR-005: while a blocking fake call runs, no second batch is taken

### Implementation for User Story 1

- [x] T019 [US1] Implement `internal/carder/validate.go` (decode with `DisallowUnknownFields`, rules and constants of contracts/llm-io.md, error text) and make T015 pass
- [x] T020 [US1] Implement `internal/carder/input.go` (redact `title` and `previous_card` once more) and fill `testdata/input/example.golden` with `-update`; review the golden file by hand against `card-prompt.md` §1 and §5; make T016 pass
- [x] T021 [US1] Implement `NextBatch` and `BatchContext` in `internal/store/queue.go` and `ApplyCardResult` (cards and the `llm_calls` row; entities and links come in US4) in `internal/store/cardresult.go`; make T017 pass
- [x] T022 [US1] Implement the answer mapping in `internal/carder/mapping.go`: `Answer` → `store.CardResult`; redact `title`, `summary`, keywords, questions, atom texts and entity names once more; split call tokens and cost equally over the cards, rest of rounding to the last card, so the sums are exact (research R9); estimate cost from tokens and `llm.price_*` when `CostReported` is false
- [x] T023 [US1] Implement `internal/carder/batch.go` (one batch: build input, call, validate, map, apply; oversize parts via `queue.Split`) and `internal/carder/carder.go` (`Carder` with `RunOnce`, `Run(ctx) error` loop: next batch at once after a batch, 60 s wait on an empty queue through the carder's own `Clock` interface in `internal/carder/clock.go` (`Now`, `After`; never import `internal/app/scheduler`), `Wait(timeout) bool`; state `working`/`idle` written with `SetCarderState`); make T018 pass
- [x] T024 [P] [US1] Write tests for the `claude-cli` provider in `internal/carder/claudecli/claudecli_test.go` with recorded outputs in `internal/carder/claudecli/testdata/` (`success.json` with `structured_output`, `result_only.json`, `usage_limit.json` with a reset time, `usage_limit_no_time.json`, `error.json`, `broken.txt`) and a fake command built from `internal/carder/claudecli/testdata/fakeclaude/main.go` (prints the file named by an env var, records its args and stdin, can sleep): args equal contracts/provider.md § `claude-cli` (`-p --output-format json --model … --system-prompt … --json-schema … --tools "" --no-session-persistence --setting-sources "" --strict-mcp-config --disable-slash-commands`), stdin is `Request.Input`, working folder is the LLM working folder, also when its path contains a space (`t.TempDir()` + `llm work`); mapping of `structured_output`/`result`, `total_cost_usd` (`CostReported = true`), tokens and model; usage limit → `LimitError` with the parsed reset time or now+1 h; other `is_error` → `CallError{Kind: "provider"}`; non-zero exit without JSON → `CallError{Kind: "exit"}`; timeout kills the process → `CallError{Kind: "timeout"}`; `Ready` fails with `ErrNotReady` when the command is not found
- [x] T025 [US1] Implement `internal/carder/claudecli/claudecli.go` (`New(command, workDir string) *Provider`, tolerant JSON parse, create the work folder if missing, never put stdin or stdout text in errors); make T024 pass
- [x] T026 [US1] Wire the carder in the daemon: `internal/app/runners.go` with `runnerGroup` (runs several `Runner`s, `Run` returns when all end, `Wait` waits for all) and a test `internal/app/runners_test.go`; `internal/app/carder.go` builds the `claude-cli` provider (`exec.LookPath("claude")`, `config.LLMWorkDir(cfg.DataDir)`) and the carder with the log emitter of research R12 and an adapter from the scheduler clock to `carder.Clock`; change `runDaemonWith` in `internal/app/run.go` to pass `runnerGroup{sched, carder}` to `NewLifecycle`; extend the test registry hooks so a test can inject a fake provider (`runHooks.provider`)
- [x] T027 [US1] Write the end-to-end test `internal/app/carder_e2e_test.go` (`TestCarderEndToEnd`): test daemon with a fixture Claude Code root (`dialog_bugfix.jsonl`), a fake provider returning `example.json`, `MEMORTEX_TEST_TICK`; after the segments close, a card exists and `memortex search` finds it; stop is clean

**Checkpoint**: US1 works: the daemon turns queued segments into cards with `claude-cli`.

---

## Phase 4: User Story 2 - Bad answers and provider errors do not lose work or loop forever (Priority: P1)

**Goal**: One repeat with the validation error, backoff 15 min → 1 h → 6 h, stop after 4
attempts, provider limit pause without attempts, safe stop, safe rebuild.

**Independent Test**: A fake provider returns invalid JSON twice; the segments become `failed` with
next attempt +15 min; with the clock moved, attempts 2–4 follow the steps; after attempt 4 no further
call happens.

### Tests for User Story 2 ⚠️

- [x] T028 [P] [US2] Write store tests (red) in `internal/store/queue_test.go`: `FailBatch` writes the `llm_calls` rows, `attempts+1`, `last_error`, `next_attempt_at` and `failed` for all segments of the batch in one transaction; `NextBatch` takes a `failed` batch when `next_attempt_at ≤ now` and `attempts < 4`, keeps its `batch_id` and segments, and never takes a batch with `attempts = 4`; `ReleaseBatch` sets `pending` without changing `attempts` and writes the `limit` call row; `ApplyCardResult` on a batch that already has cards deletes them and inserts the new ones in the same transaction (FTS integrity check passes)
- [x] T029 [P] [US2] Write carder tests (red) in `internal/carder/retry_test.go`: invalid first answer → a second call whose input ends with the `<validation_error>` block of contracts/llm-io.md and does not contain the invalid answer; valid second answer → cards stored, two `llm_calls` rows (`attempt` 1 `invalid`, 2 `cards`); invalid twice → `failed`, next attempt +15 min; with the fake clock, attempts 2, 3, 4 start at +15 min, +1 h, +6 h after the previous failure; after attempt 4 `next_attempt_at` is NULL, the segment counts as `failed_final`, and no 5th call happens; `CallError` and timeout count as an attempt without a repeat; `LimitError{RetryAt}` → segments `pending`, attempts unchanged, state `paused_limit` with `resume_at = RetryAt` (now+1 h when zero), no call before `RetryAt`, work resumes after it; an error text that holds a secret (built with `secretToken`) is stored redacted and ≤ 500 chars in `last_error`, `llm_calls.error` and the log
- [x] T030 [P] [US2] Write a lifecycle test (red) in `internal/app/carder_stop_test.go`: a fake provider blocks; stop the daemon during the call; no card is written; after the next start the segments of the batch are `pending` and are processed again

### Implementation for User Story 2

- [x] T031 [US2] Implement `FailBatch`, `ReleaseBatch`, the retry selection in `NextBatch` and the replace-old-cards step of `ApplyCardResult` in `internal/store/queue.go` and `internal/store/cardresult.go`; make T028 pass
- [x] T032 [US2] Implement the repeat request, the failure path (`queue.NextAttempt`, redact and cut error texts) and the provider limit pause in `internal/carder/batch.go` and `internal/carder/carder.go`; make T029 and T030 pass

**Checkpoint**: US1 and US2 work: wrong answers and provider problems are safe.

---

## Phase 5: User Story 3 - Spending has a hard daily limit and is visible (Priority: P1)

**Goal**: Cost is recorded per call and per card; daily card and dollar limits pause the carder until
local midnight; `status` shows the carder state, queue and today's spending.

**Independent Test**: `budget.daily_cards = 3`, 10 queued batches, a fake provider with 1 card per
batch: 3 cards, one `budget.exhausted` event, no more calls; work resumes after the fake clock passes
local midnight.

### Tests for User Story 3 ⚠️

- [x] T033 [P] [US3] Write store tests (red) in `internal/store/carder_test.go`: `BudgetUsage(day)` sums `cards`, `cost_usd` and counts calls of `llm_calls` for one `budget_day` (also skip, invalid, error rows); `SetCarderState` upserts the one row; `CarderStatus` returns the state row (`idle` when empty), queue counts per status, `failed_final` (failed with `next_attempt_at IS NULL`) and today's usage, also on a read-only store
- [x] T034 [P] [US3] Write carder tests (red) in `internal/carder/budget_test.go` with the fake clock and `time.Local` set to `Europe/Warsaw`: card limit 3 with 10 batches → 3 cards, then state `paused_budget` with `resume_at` = next local midnight and reason `daily card limit reached (3)`, one emitted `budget.exhausted`, no call until midnight, work resumes after it; dollar limit with a fake cost of $0.40 per call and `budget.daily_usd = 1.00` → the 3rd call starts below the limit, ends above it, is stored, and then the carder pauses; skip and failed calls count their cost; a restart on the same day emits no second `budget.exhausted` (`exhausted_day`); a change of `budget.daily_cards` in settings takes effect at the next batch without restart; `card.created` is emitted once per stored card with the card id only
- [x] T035 [P] [US3] Write status tests (red) in `internal/app/status_test.go`: the JSON report has the `carder` object of contracts/status-output.md (`state`, `reason`, `resume_at` local with offset only for paused states, `provider`, `model`, `queue` with `failed_final`, `today`, `limits`); the text report has the four lines of the contract; no `carder` object when the store is not present; no segment or card text in the output

### Implementation for User Story 3

- [x] T036 [US3] Implement `BudgetUsage`, `SetCarderState` and `CarderStatus` in `internal/store/carder.go`; make T033 pass
- [x] T037 [US3] Implement the budget check before each batch, the pause until `queue.NextMidnight`, the `exhausted_day` guard and the `Emitter` (`func(name string, attrs map[string]any)`, events `card.created` and `budget.exhausted`) in `internal/carder/carder.go`; make T034 pass
- [x] T038 [US3] Add the `carder` block to `StatusReport`, `fillStoreStatus`, `WriteText` and `WriteJSON` in `internal/app/status.go`; make T035 pass

**Checkpoint**: All P1 stories work. This is a releasable increment.

---

## Phase 6: User Story 4 - Cards connect through shared entities (Priority: P2)

**Goal**: Entities of each card are stored once per kind and normalized name; `related` links are
built without an LLM.

**Independent Test**: Two cards of the same project, two days apart, both with `postgresql` and
`migrations`: each entity exists once, both cards link to them, one `related` link of weight 2
exists in each direction.

### Tests for User Story 4 ⚠️

- [x] T039 [P] [US4] Write store tests (red) in `internal/store/cardresult_test.go`: `ApplyCardResult` upserts entities (`Postgres DB` vs `postgres db` → one row per kind and normalized name) and links each card to its entities; links: ≥ 2 shared entities → `related` link with `weight` = shared count, `origin = 'auto'`, both directions; same project within ±7 days and 1 shared entity → link with weight 1; same project 8 days apart with 1 shared entity → no link; no link to the card itself; a rebuild of the batch removes the old links of the old cards (cascade) and builds new ones
- [x] T040 [US4] Implement entities and links in `ApplyCardResult` in `internal/store/cardresult.go` (reuse `UpsertEntity` and `LinkCardEntity` logic inside the transaction; one SQL query for link candidates per research R11); make T039 pass
- [x] T041 [P] [US4] Add a benchmark `BenchmarkApplyCardResultLinks` in `internal/store/cardresult_bench_test.go` with 10 000 cards and 15 entities per card; the store work per batch stays < 50 ms (plan Performance Goals); record the result in the PR description

**Checkpoint**: US4 works without extra LLM calls.

---

## Phase 7: User Story 5 - Unchanged text never costs money twice (Priority: P2)

**Goal**: A batch whose every segment has a done twin with the same content hash and prompt version
gets the old result without a call.

**Independent Test**: Card a batch with a fake provider; rebuild the session so it gives the same
pending segment text; run the carder; the fake provider has 0 new calls and the cards stay.

### Tests for User Story 5 ⚠️

- [x] T042 [P] [US5] Write store tests (red) in `internal/store/queue_test.go` for `FindReuse`: every segment of the batch has a twin in the same item with the same `content_hash`, status `carded` or `skipped` with a `llm:` reason, and an `llm_calls` success row (`cards` or `skip`) with the same `prompt_version` → ok with the twin status and skip reason; one segment without a twin → not ok; a twin skipped by a collector filter (`too_short`) → not ok; another `prompt_version` → not ok
- [x] T043 [P] [US5] Write carder tests (red) in `internal/carder/reuse_test.go`: after a carded batch, a rebuild through the collector store API (`ApplyFileUpdate` with `ReplaceFromSeq`) that creates the same text as pending → the fake provider gets 0 calls, the segments become `carded`, the card count is unchanged; a changed text → one call; a restart with no file change → 0 calls (SC-005)
- [x] T044 [US5] Implement `FindReuse` in `internal/store/queue.go` and the reuse step before the call in `internal/carder/batch.go` (copy status and skip reason in one transaction, no `llm_calls` row); make T042 and T043 pass

**Checkpoint**: US5 works; resync and rebuild are free.

---

## Phase 8: User Story 6 - The user chooses the provider (Priority: P2)

**Goal**: `anthropic-api` works as a second provider; the provider and model come from the settings;
a provider that is not ready stops only the carder.

**Independent Test**: The same batch through `claude-cli` (fake command) and `anthropic-api`
(`httptest.Server`) with recorded answers gives the same stored card, and both report model, tokens
and cost.

### Tests for User Story 6 ⚠️

- [x] T045 [P] [US6] Write tests for the `anthropic-api` provider in `internal/carder/anthropicapi/anthropicapi_test.go` with `httptest.Server` and recorded responses in `internal/carder/anthropicapi/testdata/` (success with structured output, `refusal`, `max_tokens`, 429 with `retry-after: 120`, 429 without it, 529, 400, 500): the request has model `claude-haiku-5-5` for the setting `haiku` and any other value unchanged, the system prompt, the user input, the JSON schema as structured output, `max_tokens` 4096 and effort `low`; the API key comes only from `ANTHROPIC_API_KEY` (a test sets it with `t.Setenv`, value built with `secretToken`) and never appears in an error text or a log record; 429/529 → `LimitError` with now+`retry-after` or now+1 h; other status → `CallError{Kind: "http_<status>"}`; `refusal`/`max_tokens` → `CallError{Kind: <stop_reason>}`; `CostReported = false`; `Ready` fails with `ErrNotReady("ANTHROPIC_API_KEY is not set")` when the variable is empty
- [x] T046 [P] [US6] Write carder and app tests (red) in `internal/carder/select_test.go` and `internal/app/carder_test.go`: `NewProvider(name, deps)` returns `claude-cli` or `anthropic-api`, and an unknown name gives an `ErrNotReady` provider; a not-ready provider → state `not_ready` with the safe reason, one error log record (not one per loop), no batch is taken, the scheduler keeps running; a change of `llm.provider` in settings switches the provider at the next batch without restart; the same batch through both providers gives the same card fields (except model and cost)

### Implementation for User Story 6

- [x] T047 [US6] Implement `internal/carder/anthropicapi/anthropicapi.go` with the SDK per research R6 and contracts/provider.md (`option.WithMaxRetries(1)`, `option.WithBaseURL` for tests, alias map `haiku → claude-haiku-5-5`); make T045 pass
- [x] T048 [US6] Implement `NewProvider` in `internal/carder/select.go`, the per-batch provider switch and the `not_ready` state in `internal/carder/carder.go`, and the wiring in `internal/app/carder.go`; make T046 pass

**Checkpoint**: All user stories work.

---

## Phase 9: Polish & Cross-Cutting Concerns

- [x] T049 [P] Write the secret test `internal/carder/secrets_test.go` (SC-007): segments with every secret type of feature 003 (built with `secretToken`), stored as already redacted by the collector, plus a fake answer that contains a raw secret in a title, an atom and an entity name, plus a fake provider error text with a secret → 0 secrets in the recorded provider input, in `cards`, in `entities`, in `llm_calls.error`, in `segments.last_error` and in the captured log
- [ ] T050 [P] Add the opt-in measurement test `internal/app/measure_test.go` (moved from `internal/carder/`, see research R14) with `//go:build measure` (research R14): reads redacted batches from `internal/carder/testdata/measure/` (add the folder to `.gitignore` except a `README.md`), runs each ready provider, prints cost per card, time per card and validity rate; never runs in CI. After a manual run, record the numbers in `specs/005-card-generation/research.md` (new section "R16 Measurement result") and state whether 300 cards cost at most $1.00 with `anthropic-api` (SC-003)
- [x] T051 [P] Update `docs/design/architecture.md` (carder runner, `llm_calls`, `carder_state`, providers) and `docs/design/card-prompt.md` §3 (the exact `claude -p` flags of research R5 and structured output for the API) without changing the prompt text
- [x] T052 Check coverage: `internal/queue` ≥ 80 % and no drop for `internal/store` (NFR-08); add tests where needed
- [x] T053 Run every check of `specs/005-card-generation/quickstart.md` §1 and §2; fix gaps; run `graphify update .`; confirm `mise run check` passes

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependencies.
- **Foundational (Phase 2)**: depends on Setup; blocks all stories.
- **US1 (Phase 3)**: depends on Foundational. MVP.
- **US2 (Phase 4)**: depends on US1 (batch processing and `ApplyCardResult` exist).
- **US3 (Phase 5)**: depends on US1; can run beside US2 (different functions, but both edit
  `internal/carder/carder.go`, so run them in sequence on one branch).
- **US4 (Phase 6)**: depends on US1 (`ApplyCardResult`); independent of US2, US3.
- **US5 (Phase 7)**: depends on US1; independent of US3, US4.
- **US6 (Phase 8)**: depends on US1 (provider wiring) and US3 (`not_ready` state in `carder_state`).
- **Polish (Phase 9)**: depends on all stories.

### Within Each User Story

- Tests first and red (with compiling stubs), then the implementation task makes them green.
- Store functions before carder logic; carder logic before app wiring.
- One commit per task; commit scopes in lower case (`feat(t021): …`).

### Parallel Opportunities

- Setup: T002, T003, T004 in parallel after T001.
- Foundational: T007, T008, T009, T010, T011, T013, T014 in parallel after T006; T012 after T008–T011.
- US1: T015, T016, T017, T024 in parallel; T019, T020, T021, T025 in parallel after their tests.
- US2: T028, T029, T030 in parallel.
- US3: T033, T034, T035 in parallel.
- US4 (T039–T041) and US5 (T042–T044) can run in parallel after US1.
- US6: T045 and T046 in parallel.

### Parallel Example: User Story 1

```text
Task: "T015 [US1] validator tests in internal/carder/validate_test.go"
Task: "T016 [US1] input builder tests in internal/carder/input_test.go"
Task: "T017 [US1] store tests in internal/store/queue_test.go and cardresult_test.go"
Task: "T024 [US1] claude-cli provider tests in internal/carder/claudecli/claudecli_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1 only)

1. Complete Phase 1 and Phase 2.
2. Complete Phase 3 (US1).
3. Stop and validate with the US1 independent test and `TestCarderEndToEnd`.

> **Caution**: Do not run the MVP daemon against your real Claude Code history before US3 is done.
> Without the daily limit, the first backfill can send many batches to the provider.

### Incremental Delivery

1. Setup + Foundational → schema 3 and queue rules.
2. US1 → cards appear (MVP, tests only).
3. US2 → safe errors and retries.
4. US3 → budget and status (first increment for real use).
5. US4 → entity graph. US5 → reuse. US6 → second provider.
6. Polish → secrets test, measurement, docs, coverage.

---

## Notes

- [P] tasks touch different files and have no open dependencies.
- Verify each task by hand: the commit exists, is not empty, and stays in the task scope.
- Stop at any checkpoint to validate the story alone.
