# Data Model: Local API

No schema migration. The schema version stays as features 004–006 left it. New data lives in
files (`api.token`, the `api_addr` field of `run.json`), in one settings key (`daemon.paused`) and
in JSON wire types (`internal/apiproto`). Endpoint shapes: [contracts/http-api.md](contracts/http-api.md).

## Files

| File | Folder | Owner | Content | Rules |
|---|---|---|---|---|
| `api.token` | config folder (next to `config.toml`) | daemon writes once, clients read | one line: 43 base64url characters (32 random bytes) | created when missing or empty; atomic replace; mode 0600 on Linux; never logged |
| `run.json` | data folder | daemon | existing fields + `api_addr` (string, optional) | `api_addr` present only when the API listens |
| `config.toml` | config folder | user | new key `api_port` (int, default 47821, `0` = API off, range 0 or 1024–65535) | unknown keys still fail (existing rule) |

## Settings

| Key | Type | Default | Range / values | Read by |
|---|---|---|---|---|
| `daemon.paused` | `"0"`/`"1"` | absent (= off) | 0, 1 | `app` pause cache → scheduler, carder |

`daemon.paused` is not in the user settings registry; only `/sync/pause` and `/sync/resume`
change it. The second internal key `daemon.paused_since` (RFC 3339, UTC; blank after a resume)
holds the pause start time for the `Paused: yes (since <time>)` line. Both keys are written in
one transaction.

### User settings registry (R10)

| Key | Type | Default | Range / values |
|---|---|---|---|
| `llm.provider` | enum | `claude-cli` | `claude-cli`, `anthropic-api` |
| `llm.model` | text | `haiku` | 1–100 characters, no control characters |
| `llm.timeout_s` | int | 300 | 30–1800 |
| `llm.max_card_chars` | int | 12000 | 2000–100000 |
| `llm.price_in_usd_per_mtok` | float | 0.10 | 0–100 |
| `llm.price_out_usd_per_mtok` | float | 0.50 | 0–500 |
| `budget.daily_cards` | int | 300 | 0–100000 |
| `budget.daily_usd` | float | 1.00 | 0–1000 |
| `search.top_k` | int | 8 | 1–50 |
| `search.half_life_days` | int | 120 | 1–3650 |
| `cc.idle_minutes` | int | 30 | 1–10080 |
| `cc.min_user_turns` | int | 2 | 0–1000 |
| `cc.min_chars` | int | 500 | 0–1000000 |
| `cc.run_min_tool_calls` | int | 40 | 1–100000 |
| `cc.run_min_minutes` | int | 30 | 1–10080 |

Validation rules: all fields of one `PATCH` are checked before any write; unknown keys, wrong
types and out-of-range values give `invalid_settings` with one entry per wrong field; writes go in
one transaction. Value text is never echoed in errors or logs.

## Wire types (`internal/apiproto`)

- **Status**: `state` (`running`), `version`, `started_at`, `pid`, `cards_total`, `queue`
  (`pending`, `processing`, `failed`), `carder` (`state`: one of `idle`, `working`, `paused_budget`,
  `paused_limit`, `paused_user`, `not_ready`; `resume_at?`, `today_cards`, `today_usd`),
  `paused` (bool), `api` (`state`: `on`, `addr`), `last_sync_at?`, `warnings[]` (WarningDTO).
- **WarningDTO**: `source`, `kind`, `message`, `raised_at`.
- **ShortCard**: `id`, `title`, `summary`, `type`, `project` (slug or empty), `date` (`occurred_at`).
- **SearchHit**: ShortCard + `score` (float), `bm25`, `age_days`.
- **SearchAnswer**: `query`, `hits[]`.
- **CardPage**: `cards[]` (ShortCard), `next_cursor` (string, empty on the last page).
- **FullCard**: ShortCard + `atoms[]`, `keywords[]`, `importance`, `pinned`, `entities[]`
  (`kind`, `name`), `related[]` (ShortCard), `source` (`name`, `record_kind`, `external_id`,
  `record_title`, `path_or_url`). Same fields as the feature 006 `get_card` structured answer.
- **Graph**: `nodes[]` (`id` string `card:<n>` or `entity:<n>`, `kind` `card` | `entity`,
  `label`, `type`), `edges[]` (`from`, `to`, `kind`: `mentions` for card–entity, the link kind of
  `card_links` for card–card).
- **SourceDTO**: `id`, `name`, `kind`, `enabled`, `interval_s`, `last_sync` (`started_at`,
  `finished_at`, `status`, `items_new`, `segments_new`, `cards_created`, `parse_errors`, `error?`),
  `warnings[]`.
- **QueueSummary**: `counts` (`open`, `pending`, `processing`, `carded`, `skipped`, `failed`),
  `failed[]` (`segment_id`, `source`, `item_title`, `attempts`, `last_error`, `updated_at`).
- **CostSummary**: `today` (`day`, `usd`, `cards`), `month` (`from_day`, `usd`, `cards`),
  `limits` (`daily_usd`, `daily_cards`), `days[]` (`day`, `usd`, `cards`; 30 entries, zero days
  included, oldest first).
- **SettingDTO**: `key`, `type`, `value`, `default`, `min?`, `max?`, `values?`, `label`.
- **SyncAnswer**: `started[]` (source names), `busy[]`, `paused` (bool).
- **Error**: `code`, `message`, `fields[]` (`name`, `problem`).
- **Event**: `id` (uint64, increasing per daemon run), `name`, `time`, `data` (object, by name; see
  [contracts/events.md](contracts/events.md)).

All times: RFC 3339 with offset (UTC in the JSON, `Z`). Day strings: local `YYYY-MM-DD`, the same
as `llm_calls.budget_day`.

## State: user pause

```text
off ──POST /sync/pause──▶ on ──POST /sync/resume──▶ off
 ▲                         │
 └──── daemon restart keeps the stored value ───────┘
```

While `on`: the scheduler starts no new runs (timer, watcher and manual triggers are dropped with a
debug log); the carder takes no new batch and reports `paused_user`; running jobs and batches end
normally; MCP, search and all API reads work.

## State: API

| `api.state` in status | When | `api.reason` |
|---|---|---|
| `on` | listening | — |
| `off` | `api_port = 0` | — |
| `failed` | listen or token error | `port_in_use`, `listen_error`, `token_error` |

## Event hub

- **Subscriber**: buffered channel (256), drop counter, created time. Cap 16.
- **Publish**: assigns the next `id`, sends to each subscriber without blocking; a full channel
  increments that subscriber's drop counter.
- **Stream**: on the next write after drops, sends `dropped` with the count, then resets it.
