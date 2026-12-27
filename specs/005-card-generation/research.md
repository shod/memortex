# Research: Card Generation

**Feature**: `005-card-generation` | **Date**: 2026-11-06 | **Spec**: [spec.md](spec.md)

Every decision below closes an open point of the Technical Context in [plan.md](plan.md). The design
sources are `docs/design/card-prompt.md` (below: "prompt design"), `docs/design/card.schema.json`
(below: "schema") and `docs/design/spec-collector-claude-code.md` §7.4 and §8 (below: "collector
design").

## R1. Package split: `queue` and `carder`

- **Decision**: Two new packages, both already declared in `.go-arch-lint.yml`:
  - `internal/queue` — pure queue rules: batch packing (FR-002), split of an oversize dialog
    segment, backoff steps (FR-012), budget-day arithmetic and the limit check (FR-019). It has no
    I/O except calls to `store`.
  - `internal/carder` — the worker loop, the LLM input builder, the answer validator, the mapping
    to the store, entity and link building, and the provider contract. Providers live in
    `internal/carder/claudecli` and `internal/carder/anthropicapi` (same arch component).
- **Rationale**: The arch rules already say `queue → store` and `carder → store, queue`. The queue
  rules are the core logic that NFR-08 asks to cover at ≥ 80 %; a small package keeps them easy to
  test without a provider.
- **Alternatives considered**: One `carder` package for all (simpler, but mixes pure rules with
  process and network code, and the `queue` component stays empty). A scheduler job per batch
  (rejected: the scheduler is per source, and a batch is not a source).
- **Arch rule change**: `carder` must call `internal/redact` (FR-009, constitution II). The plan adds
  `redact` to `carder.mayDependOn`. This is a new allowed edge, not an exception or a disabled rule.

## R2. How the carder runs in the daemon

- **Decision**: The carder is a long-running worker with `Run(ctx) error` and `Wait(timeout) bool`,
  so it is an `app.Runner`. `internal/app` gets a small `runnerGroup` that runs the scheduler and
  the carder together and implements `Runner` for the `Lifecycle`. The existing start recovery and
  stop requeue of `processing` segments (PRD FR-14) stay as they are and also cover the carder.
- **Loop**: one batch at a time (FR-005). After a batch, the loop takes the next batch at once.
  When the queue is empty, when the budget is reached or during a provider limit pause, the loop
  waits on a timer: 60 s for an empty queue, until the resume time for a pause. The wait uses an
  injected `carder.Clock` (`Now() time.Time`, `After(d) <-chan time.Time`), so tests do not sleep.
  `carder` must not import `internal/app/scheduler` (arch rule: `carder` may depend only on `store`,
  `queue`, `redact`); `app` passes an adapter of the scheduler clock.
- **Rationale**: 60 s polling with one indexed query meets SC-001 (15 min) and NFR-03 (idle CPU).
  The `Lifecycle` already owns cancel, wait and requeue; a group runner reuses all of it.
- **Alternatives considered**: A trigger from the collector after each new pending segment (faster,
  but adds a cross-component call for no measurable gain at a 15-minute target). Several parallel
  workers (rejected: FR-005, budget checks become racy, and subscription limits are per user).

## R3. Batch identity and packing

- **Decision**:
  - The carder packs only `pending` segments with `batch_id IS NULL`. At packing, it writes
    `batch_id = id of the first segment of the batch` to every segment of the batch and sets
    `processing`, in one transaction.
  - A retried batch keeps its `batch_id` and its segments: the carder takes all segments with that
    `batch_id` again. Packing never changes an existing batch.
  - Order of packing (collector design §7.4): by `seq` inside one session record; sum of
    `text_chars` ≤ `llm.max_card_chars`; a `run` segment is alone.
  - Order of selection (FR-003): the carder picks the session record whose newest due segment has
    the latest `ended_at`, then packs from the lowest `seq` of that record. New work goes first, also
    in backfill (Clarifications Q5).
  - An oversize `dialog` segment (text > `llm.max_card_chars`) is one batch with several parts. The
    carder cuts the text at lines that start with `USER:` or `ASSISTANT:`; a single line longer than
    the limit is cut at the limit. It makes one call per part in order; part k+1 gets the last card of
    part k as `previous_card`. All cards of all parts are written in one transaction. A failure in
    any part fails the whole batch.
- **Rationale**: The first segment id is unique, stable and needs no new sequence or table.
  "Replace the cards of this `batch_id`" (prompt design §4) then works for retries.
- **Alternatives considered**: A `batches` table (more schema for no new information). Parts as
  separate batches with separate ids (rejected: one segment row cannot carry several `batch_id`
  values).

## R4. Provider contract

- **Decision**: One Go interface in `internal/carder`:

  ```go
  type Provider interface {
      Name() string
      Ready(ctx context.Context) error          // ErrNotReady with a safe reason
      Call(ctx context.Context, req Request) (Response, error)
  }
  ```

  `Request` holds the system prompt, the user input, the JSON schema bytes, the model and the
  timeout. `Response` holds the answer text, the model that answered, tokens in and out, the cost in
  USD and `CostReported bool`. Errors are typed: `*LimitError{RetryAt time.Time}` for a usage or rate
  limit (FR-013a), `*CallError{Kind, SafeMsg}` for everything else. Full contract:
  [contracts/provider.md](contracts/provider.md).
- **Rationale**: FR-014 asks that a third provider needs no change in queue, budget or storage code.
  The contract is the minimum both real providers share.

## R5. Provider `claude-cli`

- **Decision**: Run the `claude` command found on `PATH` with:
  `claude -p --output-format json --model <llm.model> --system-prompt <prompt> --json-schema <schema>
  --tools "" --no-session-persistence --setting-sources "" --strict-mcp-config
  --disable-slash-commands`, the user input on stdin, the working folder `config.LLMWorkDir(dataDir)`,
  and a time limit of `llm.timeout_s`.
  - The JSON result gives `result` (or `structured_output` when `--json-schema` is set),
    `total_cost_usd`, `usage.input_tokens`, `usage.output_tokens`, `is_error` and `subtype`.
  - A usage limit result (`is_error: true` with a "usage limit" text and an optional reset time) maps
    to `LimitError`. Without a parsable reset time, `RetryAt = now + 1 h` (Clarifications Q3).
  - `Ready`: `exec.LookPath("claude")` succeeds.
- **Rationale**: These flags remove all tools, MCP servers, user settings, hooks, slash commands and
  the session file. With `--no-session-persistence`, Claude Code writes no transcript, so feature 004
  has nothing to index; the LLM working folder stays in `exclude_cwd` as a second guard (PRD FR-32).
  `--json-schema` makes the CLI validate the answer too; the carder still validates (R7).
- **Risk**: The CLI output format and the limit text are not a stable contract (constitution IX). The
  provider parses tolerantly, keeps fixtures of real outputs in `testdata/`, and a parse failure is a
  normal failed attempt, never a crash.
- **Alternatives considered**: `--append-system-prompt` (keeps the large default Claude Code system
  prompt: more tokens and more cost). No `--json-schema` (the model then wraps JSON in prose more
  often).

## R6. Provider `anthropic-api`

- **Decision**: Use the official Go SDK `github.com/anthropics/anthropic-sdk-go/v2` with
  `client.Messages.New` and structured output (`OutputConfig.Format` with the schema as JSON schema),
  `MaxTokens: 4096`, `OutputConfig.Effort: low`.
  - Model: `llm.model`. The alias `haiku` maps to `claude-haiku-5-5`; any other value goes to the API
    as is.
  - Key: only the environment variable `ANTHROPIC_API_KEY` (Clarifications Q4). The provider creates
    the client with `option.WithAPIKey(os.Getenv(...))` and never logs the key.
  - Errors: `errors.As(err, &*anthropic.Error)`; status 429 and 529 → `LimitError` with
    `RetryAt = now + retry-after` (1 h if the header is missing); other status codes and network
    errors → `CallError`. SDK retries: `option.WithMaxRetries(1)`, so a limit is not hidden by long
    internal retries.
  - Cost: `usage.input_tokens × price_in + usage.output_tokens × price_out`, from the settings
    `llm.price_in_usd_per_mtok` (default 0.10) and `llm.price_out_usd_per_mtok` (default 0.50) — the
    list price of Claude Haiku 5.5 (prompts under 100K tokens; a batch is at most ~12 000 characters).
  - `Ready`: the key is set and not empty.
- **Rationale**: Constitution VIII asks to justify a new module. The SDK is the vendor's official,
  maintained client (MIT license, pure Go, `CGO_ENABLED=0`). It gives typed errors, `retry-after`
  handling and the structured output types; raw `net/http` would copy that code and drift when the
  API changes.
- **Alternatives considered**: Raw `net/http` (no new module, but our own request and error types for
  a changing API). Tool use with a forced tool (rejected: structured output is the current way to get
  JSON; forced `tool_choice` is not accepted by some current models).

## R7. Answer validation without a JSON-schema library

- **Decision**: Decode the answer into Go structs with `json.Decoder.DisallowUnknownFields()`, then
  check every rule of the schema in code: required fields, enums, string lengths in runes, array
  sizes, `importance` 1–3. Add the extra rules of the spec: `skip=true` with cards is invalid;
  `skip=false` with no cards becomes a skip with reason `empty_answer`; a `run` batch needs exactly one
  `run` card and at most 3 other cards; a `dialog` batch has no `run` card. The validator returns all
  errors as one short English text for the repeat request (FR-008).
- **Drift guard**: a test loads `docs/design/card.schema.json` and compares its enums and limits with
  the constants of the validator, so a schema change without a code change fails CI.
- **Rationale**: The schema is small and fixed (version 1). A JSON-schema library is a new module
  for ~150 lines of checks (constitution VIII). The drift guard keeps the schema file the source.
- **Alternatives considered**: `santhosh-tekuri/jsonschema/v6` (full validator, Apache-2.0; rejected
  as a dependency for one fixed schema).

## R8. Prompt text and prompt version

- **Decision**: The system prompt of prompt design §2 is an embedded file
  `internal/carder/prompt/system_v1.txt`; `PromptVersion = 1` is a constant beside it. The input
  builder writes the `<meta>` header and `<content>` body of prompt design §1 with the batch fields
  (`mode`, `segments`, `previous_card`). `known_projects` lists project slugs and aliases from the
  `projects` table. A golden-file test fixes the exact input for the design example (§5).
- **Rationale**: Embedded text keeps the prompt reviewable as a file; the version goes to
  `cards.prompt_version` (FR-006) and to the reuse key (R10).

## R9. Budget day, cost and the `llm_calls` table

- **Decision**: Migration `0003_carder.sql` adds the table `llm_calls`: one row per provider call
  (also skip, invalid, error and limit outcomes), with `budget_day` (local date `YYYY-MM-DD` of the
  call end), tokens, cost and the number of cards. The budget check (FR-019) sums `cards` and
  `cost_usd` of the current `budget_day`. Cards keep their own tokens and cost (FR-018): the call cost
  is split equally over the cards of the call, and the rest of the rounding goes to the last card, so
  the sum is exact.
- **Limit**: before a batch, the carder stops when `cards_today ≥ budget.daily_cards` or
  `cost_today ≥ budget.daily_usd`. A call that starts below the limit always finishes and is stored
  (spec US3 scenario 5). The dollar limit counts the reported or estimated cost of both providers
  (Clarifications Q1).
- **Midnight**: the pause ends at the next local midnight (`time.Local`). A clock jump is safe: the
  check runs again on every wake-up.
- **Rationale**: Cards alone cannot hold the cost of skip and failed calls, but FR-018 counts them.
  One row per call is also the source for `/costs` in feature 007.
- **Alternatives considered**: Counters in `settings` (lose history; race-prone). Only `cards`
  (misses skip and error costs).

## R10. Reuse of unchanged text (FR-023)

- **Decision**: Before a call, the carder checks each segment of the batch. A segment is "already
  done" when another segment of the same session record has the same `content_hash`, the status
  `carded` or `skipped` (skipped by the LLM, not by a collector filter), and its batch has an
  `llm_calls` row with the same `prompt_version` and a success outcome. When every segment of the
  batch is already done, the carder copies the status (and the skip reason) and makes no call.
- **Rationale**: Feature 004 deletes only `open` and `pending` segments on a rebuild, so carded
  segments and their cards stay. The rule covers a pending copy of carded text after a rebuild or a
  resync, with no new column.
- **Alternatives considered**: A global hash table of results (more schema; the same text in two
  different sessions is rare and still worth its own card with its own project and time).

## R11. Entities and links

- **Decision**: In the same transaction as the cards: `UpsertEntity` (existing, normalizes the name)
  and `LinkCardEntity` per entity; then one SQL query finds other cards with ≥ 2 shared entities, or
  same project, `occurred_at` within ±7 days and ≥ 1 shared entity, and upserts `card_links` rows
  `relation='related'`, `origin='auto'`, `weight = shared count`, in both directions.
- **Rationale**: Prompt design §4. The existing graph store code already enforces uniqueness.
- **Performance**: the query uses `idx_card_entities_entity`; at 10 000 cards and ≤ 15 entities per
  card, it reads a few hundred rows per new card.

## R12. Carder state, events and the status command

- **Decision**:
  - Migration 0003 adds the one-row table `carder_state` (`state`, `reason`, `resume_at`,
    `provider`, `model`, `exhausted_day`, `updated_at`). States: `working`, `idle`,
    `paused_budget`, `paused_limit`, `not_ready`. The carder writes the row when the state changes.
  - `memortex status` reads `carder_state`, the queue counts per status and today's sums from
    `llm_calls` ([contracts/status-output.md](contracts/status-output.md)). The status command is a
    separate read-only process, so the state must be in the database.
  - Events: the carder gets an `Emitter` func (`func(name string, attrs map[string]any)`). The app
    passes an emitter that writes an `info` log record now; feature 007 replaces it with the SSE hub.
    `budget.exhausted` is emitted once per budget day (`exhausted_day` guards it across restarts).
- **Rationale**: FR-024, FR-025 and the existing pattern of feature 004 (`source_warnings` in the
  database, SSE later).

## R13. Settings

- **Decision**: The carder reads these settings before every batch (FR-020), with
  `store.SettingInt` style fallbacks and a warning on a bad value:

  | Key | Default | Range | Source |
  |---|---|---|---|
  | `llm.provider` | `claude-cli` | `claude-cli`, `anthropic-api` | existing; Clarifications Q2 |
  | `llm.model` | `haiku` | text | existing |
  | `llm.max_card_chars` | 12000 | 2000–100000 | existing |
  | `llm.timeout_s` | 300 | 30–1800 | new (spec assumption: 5 min) |
  | `llm.price_in_usd_per_mtok` | 0.10 | 0–100 | new (R6) |
  | `llm.price_out_usd_per_mtok` | 0.50 | 0–500 | new (R6) |
  | `budget.daily_cards` | 300 | 0–100000 | existing |
  | `budget.daily_usd` | 1.00 | 0–1000 | existing |

  New keys are added by migration 0003 with `INSERT OR IGNORE`. `0` for a budget means "no cards
  today" (a stop switch), not "no limit".
- **Rationale**: FR-020; spec assumptions.

## R14. Measurement of the two providers (PRD §7 open question)

- **Decision**: A manual, opt-in test command `go test ./internal/app/ -tags measure -run Measure
  -v` sends a fixed set of ~20 real, redacted batches (local, not committed) through each ready
  provider and prints cost per card, time per card and the validity rate. The result goes to
  `research.md` of a later change and can change the default provider (Clarifications Q2).
- **Rationale**: The open question needs real numbers; a build tag keeps paid calls out of CI.
- **Location**: The test is in `internal/app/measure_test.go`, because the `carder` component must
  not import the provider packages (`.go-arch-lint.yml`). The batches stay in
  `internal/carder/testdata/measure/`.

## R15. Logging and secrets

- **Decision**: Log lines of the carder hold ids, counts, model, cost and safe error kinds only. An
  error text from a provider or a validator goes through `redact.Default()` and is cut to 500
  characters before it reaches `segments.last_error`, `llm_calls.error` or a log (FR-009). The stored
  card fields go through redaction once more before the write.
- **Rationale**: Constitution II; the logging guard test of feature 002 already checks the logger.
