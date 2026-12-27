# Data Model: Card Generation

**Feature**: `005-card-generation` | **Date**: 2026-11-06 | **Spec**: [spec.md](spec.md)

This feature uses the tables of schema version 2 (`docs/design/schema.sql` plus
`0002_collector.sql`) and adds migration `internal/store/migrations/0003_carder.sql` (schema
version 3). The migration is forward-only and keeps all data (constitution IV).

## Existing tables used

| Table | Use in this feature |
|---|---|
| `segments` | Queue. The carder reads `pending` and due `failed` rows, writes `batch_id`, `status`, `skip_reason`, `attempts`, `next_attempt_at`, `last_error`. |
| `items` | Session record: `project_id`, `kind`, `title`, `occurred_at`; source through `source_id`. |
| `sources` | `kind` and `namespace` for the LLM input and the card. |
| `projects` | `slug` and `aliases` for `known_projects` and for `project_hint`. |
| `cards` | Output. All columns of prompt design §4. |
| `entities`, `card_entities`, `card_links` | Graph without LLM (FR-021, FR-022). |
| `settings` | `llm.*` and `budget.*` (research R13). |

## Segment states (queue)

```text
            collector (004)                       carder (005)
  open ──► pending ──────────────► processing ──┬─► carded
              ▲                        │        ├─► skipped   (LLM skip, empty_answer, reuse)
              │   start / stop requeue │        └─► failed ──(due, attempts < 4)──► processing
              └────────────────────────┘                  │
              └──── provider limit (no attempt) ◄─────────┘ (from processing)
```

| From | To | When | Fields written |
|---|---|---|---|
| `pending` | `processing` | the carder takes the batch | `batch_id` (first time only) |
| `failed` | `processing` | due: `next_attempt_at ≤ now`, `attempts < 4` | — |
| `processing` | `carded` | valid answer with cards | — |
| `processing` | `skipped` | valid skip answer, empty answer, or reuse of a skip | `skip_reason` (`llm:<reason>`, `llm:empty_answer`) |
| `processing` | `failed` | failed attempt (FR-013) | `attempts+1`, `last_error` (redacted, ≤ 500 chars), `next_attempt_at` (15 min / 1 h / 6 h after attempt 1–3; `NULL` after attempt 4) |
| `processing` | `pending` | provider limit (FR-013a), daemon start or stop | — (attempts unchanged) |

Rules:

- A batch is the set of segments with the same `batch_id`. All segments of a batch always have the
  same status.
- `batch_id` = `id` of the first segment of the batch (research R3). It never changes.
- A segment with `attempts = 4` and status `failed` has `next_attempt_at = NULL` and is never taken
  again by the carder.
- The prefix `llm:` in `skip_reason` marks a skip decided by the LLM, so reuse (R10) can tell it from
  a collector filter (`too_short`, `excluded`, `commands_only`).

## Card (written by this feature)

Mapping of one answer card (prompt design §4):

| Column | Value |
|---|---|
| `item_id` | session record of the batch |
| `segment_id` | first segment of the batch (= `batch_id`) |
| `batch_id` | `batch_id` |
| `seq` | `max(seq of the item's cards) + 1 + i` |
| `project_id` | `items.project_id`; else the project whose `slug` or alias equals `project_hint` (case-insensitive); else `NULL` |
| `namespace` | `sources.namespace` |
| `card_type`, `title`, `summary`, `importance` | from the answer (redacted again) |
| `keywords` | answer `keywords` joined with `", "` |
| `questions` | answer `questions` joined with `"\n"` |
| `atoms_json` | answer `atoms` as JSON |
| `atoms_text` | one line per atom: `<type>: <text>` |
| `pinned` | `0` |
| `occurred_at` | `ended_at` of the last segment of the batch |
| `model`, `prompt_version` | from the call; `prompt_version = 1` |
| `tokens_in`, `tokens_out`, `cost_usd` | the call values split over the cards of the call (research R9) |

Rules:

- A rebuild of a batch deletes the cards with this `batch_id` and inserts the new ones in the same
  transaction (FR-011). The FTS triggers keep `cards_fts` in step.
- `UNIQUE (item_id, seq)`: sequence numbers are computed inside the write transaction.

## New table: `llm_calls`

One row per provider call, also for skip, invalid, error and limit outcomes.

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK | |
| `batch_id` | INTEGER NOT NULL | the batch of the call (no FK: segments of a batch can be deleted later) |
| `item_id` | INTEGER | session record, `ON DELETE SET NULL` |
| `part` | INTEGER NOT NULL DEFAULT 0 | part number of an oversize segment (R3); `0` otherwise |
| `attempt` | INTEGER NOT NULL | `1` = first request, `2` = the repeat with the validation error (FR-008) |
| `provider` | TEXT NOT NULL | `claude-cli` \| `anthropic-api` |
| `model` | TEXT NOT NULL | model that answered (or the requested model on error) |
| `prompt_version` | INTEGER NOT NULL | |
| `outcome` | TEXT NOT NULL | `cards` \| `skip` \| `invalid` \| `error` \| `limit` |
| `cards` | INTEGER NOT NULL DEFAULT 0 | cards stored from this call |
| `tokens_in`, `tokens_out` | INTEGER NOT NULL DEFAULT 0 | |
| `cost_usd` | REAL NOT NULL DEFAULT 0 | reported or estimated |
| `cost_reported` | INTEGER NOT NULL DEFAULT 0 | `1` when the provider reported the cost |
| `error` | TEXT | safe, redacted, ≤ 500 chars |
| `started_at`, `ended_at` | TEXT NOT NULL | UTC, ISO 8601 |
| `budget_day` | TEXT NOT NULL | local date `YYYY-MM-DD` of `ended_at` |

Indexes: `idx_llm_calls_day (budget_day)`, `idx_llm_calls_batch (batch_id)`.

Budget of a day: `SELECT SUM(cards), SUM(cost_usd) FROM llm_calls WHERE budget_day = ?`.

## New table: `carder_state`

One row (`id = 1`), written only by the carder, read by `status`.

| Column | Type | Rule |
|---|---|---|
| `id` | INTEGER PK CHECK (id = 1) | |
| `state` | TEXT NOT NULL | `idle` \| `working` \| `paused_budget` \| `paused_limit` \| `not_ready` |
| `reason` | TEXT | safe text, for example `ANTHROPIC_API_KEY is not set` |
| `resume_at` | TEXT | UTC; set for the two paused states |
| `provider`, `model` | TEXT | active settings at the last change |
| `exhausted_day` | TEXT | last budget day with a `budget.exhausted` event |
| `updated_at` | TEXT NOT NULL | |

## New settings (migration 0003, `INSERT OR IGNORE`)

`llm.timeout_s = 300`, `llm.price_in_usd_per_mtok = 0.10`, `llm.price_out_usd_per_mtok = 0.50`
(research R13).

## View `v_status`

No change. The status command reads the new tables with its own queries
([contracts/status-output.md](contracts/status-output.md)).

## Go types (store layer)

- `store.Batch` — `ID`, `ItemID`, `Mode` (`dialog` | `run`), `Segments []Segment`.
- `store.CardResult` — the cards, entities and the call row of one batch result, written by
  `store.ApplyCardResult(ctx, CardResult)` in one transaction.
- `store.LLMCall`, `store.CarderState`, `store.BudgetDay{Cards int; CostUSD float64}`.

Names are a guide for `/speckit-tasks`; the exact signatures are in
[contracts/store-api.md](contracts/store-api.md).
