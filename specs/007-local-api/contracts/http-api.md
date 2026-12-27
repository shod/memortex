# Contract: HTTP endpoints

Base: `http://127.0.0.1:<port>` (address from `run.json` → `api_addr`). Every request needs
`Authorization: Bearer <token>` and passes the checks of [access.md](access.md). Answers are
`application/json; charset=utf-8` (except `/events`). Types: [../data-model.md](../data-model.md).
Errors: one body shape `{"error":{"code","message","fields"}}` (research R4).

| Method | Path | Inputs | Answer | Errors |
|---|---|---|---|---|
| GET | `/status` | — | Status (adds `log_dir`, omitted when empty; see [feature 008](../../008-tray-app/contracts/status-delta.md)) | 503 `unavailable` |
| GET | `/search` | `q` (required, ≤ 1 000 chars), `project`, `type`, `from`, `to` (`YYYY-MM-DD`, local), `limit` (1–50, default setting `search.top_k`) | SearchAnswer | 400 `bad_request` (bad type, date or limit), 413 `too_large` |
| GET | `/cards` | `project`, `type`, `from`, `to`, `limit` (1–100, default 20), `cursor` | CardPage, newest first | 400 `bad_request` (bad cursor, type, date) |
| GET | `/cards/{id}` | `id` > 0 | FullCard | 400 bad id, 404 `not_found` |
| GET | `/graph` | `card` (id, required) | Graph | 400, 404 `not_found` |
| GET | `/sources` | — | `{"sources":[SourceDTO]}` | — |
| GET | `/queue` | — | QueueSummary | — |
| GET | `/costs` | — | CostSummary | — |
| GET | `/settings` | — | `{"settings":[SettingDTO]}` | — |
| PATCH | `/settings` | JSON object `{"<key>": <value>, ...}` (1–20 keys) | `{"settings":[SettingDTO]}` after the change | 400 bad JSON, 413, 422 `invalid_settings` with `fields` |
| POST | `/sync` | JSON `{"source": "<name>"}` or `{}` for all | 202 SyncAnswer | 404 unknown source, 409 `paused` when the pause is on |
| POST | `/sync/pause` | — | 200 SyncAnswer (`paused: true`) | — |
| POST | `/sync/resume` | — | 200 SyncAnswer (`paused: false`) | — |
| GET | `/events` | — | `text/event-stream`, see [events.md](events.md) | 503 `too_many_streams` |
| POST | `/shutdown` | — (body ignored) | 202 `{"stopping":true}`, see [feature 008](../../008-tray-app/contracts/shutdown-api.md) | 503 `unavailable` (no stopper) |

## Rules

- Any other method on a known path → 405 `method_not_allowed` with an `Allow` header.
- Unknown path → 404 `not_found`.
- Unknown query parameters are ignored. A known parameter with a bad value → 400 with the parameter
  name in `fields`.
- `limit` above the maximum is clamped to the maximum (spec Edge Cases), not an error.
- `/search`: a `q` with no searchable words → `{"query":"…","hits":[]}`, status 200 (FR-012).
  `q` is not echoed in errors.
- `type` must be one of `note`, `decision`, `task`, `error_fix`, `howto`, `person`, `idea`, `run`.
- `from` after `to` → empty list, status 200 (same as `internal/search`).
- `/sync` answers before the sync ends. `busy` lists sources that were already running; they do
  not get a second run (FR-020).
- `/sync` while paused → 409 `paused` (the pause blocks manual syncs too, FR-021).
- `PATCH /settings` with any wrong field → nothing changes (FR-023).
- `/status` `cards_total`, `queue` and `warnings` come from the same store data as
  `memortex status --json` (FR-010).

## Examples

```http
GET /search?q=why%20SQLite&limit=3 HTTP/1.1
Host: 127.0.0.1:47821
Authorization: Bearer 3q2-…

200 OK
{"query":"why SQLite","hits":[{"id":412,"title":"SQLite instead of Postgres","summary":"…",
 "type":"decision","project":"memortex","date":"2026-11-03T10:12:00Z","score":7.91,
 "bm25":-8.2,"age_days":4.1}]}
```

```http
PATCH /settings HTTP/1.1
{"budget.daily_usd": 5000}

422 Unprocessable Entity
{"error":{"code":"invalid_settings","message":"some settings are not valid",
 "fields":[{"name":"budget.daily_usd","problem":"out of range 0..1000"}]}}
```
