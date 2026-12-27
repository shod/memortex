# Dashboard API: project state, cards and due items

This document describes the data that a project dashboard can get from the memortex daemon.

It has two parts:

- **Part 1** describes the endpoints that exist now.
- **Part 2** describes proposed endpoints. **The daemon does not have them yet.**

The file [`openapi.yaml`](openapi.yaml) describes all existing `GET` endpoints in the OpenAPI 3.1
format. The Go types in `pkg/apiproto` are the source of truth for Part 1.

## 1. What a dashboard can get

| Dashboard block | Endpoint | State |
| --- | --- | --- |
| Daemon health, queue, spend today | `GET /status` | Ready |
| List of projects (names only) | `GET /projects` | Ready |
| Cards of a project | `GET /cards?project=` | Ready |
| One card with all details | `GET /cards/{id}` | Ready |
| Card links and entities | `GET /graph?card=` | Ready |
| Search in cards | `GET /search` | Ready |
| Card quality, also per project | `GET /quality?project=` | Ready |
| Card queue and errors | `GET /queue` | Ready |
| LLM cost for 30 days | `GET /costs` | Ready |
| Sources and last sync | `GET /sources` | Ready |
| Number of overdue due items | `GET /status` → `due` | Ready, count only |
| Live updates | `GET /events` | Ready |
| Counters per project | `GET /projects/summary` | **Proposed** |
| Counts by card type and by day | `GET /stats/cards` | **Proposed** |
| List of due items | `GET /due` | **Proposed** |

## 2. Access

### Address and token

- The daemon listens only on `127.0.0.1`. The default port is `47821`.
- The file `run.json` in the data folder has the address in the field `api_addr`.
- The token is in the file `api.token` in the config folder.
- On Windows the token path is `%APPDATA%\memortex\api.token`.
- On Windows the `run.json` path is `%LOCALAPPDATA%\memortex\run.json`.
- Send the token in each request: `Authorization: Bearer <token>`.

### Important limit for a web dashboard

> **Warning:** a web page cannot call this API directly from the browser.

The daemon rejects each request with an `Origin` header. It also sends no CORS headers.
The dashboard needs a server part. The server part reads the token and calls the API.
The `memortex-panel` program already works this way.

Do not put the token in browser code.

### Example

```powershell
$token = (Get-Content "$env:APPDATA\memortex\api.token").Trim()
curl.exe -H "Authorization: Bearer $token" http://127.0.0.1:47821/projects
```

### Common rules

- All answers are JSON. The event stream is the only exception.
- All times are RFC 3339 in UTC.
- The query parameters `from` and `to` are local days `YYYY-MM-DD`. Both days are included.
- A client must ignore unknown fields.
- The maximum URL length is 4 KB. The maximum length of the search text is 1000 characters.
- The read endpoints for cards use the namespace `personal`.
- In `team-only` mode without a valid allowlist, several read endpoints return empty data.

### Errors

```json
{"error": {"code": "bad_request", "message": "...", "fields": [{"name": "from", "problem": "must be a date YYYY-MM-DD"}]}}
```

| HTTP | `code` | Meaning |
| --- | --- | --- |
| 400 | `bad_request` | A parameter is wrong |
| 401 | `unauthorized` | The token is missing or wrong |
| 403 | `forbidden_origin` | The request has an `Origin` header |
| 404 | `not_found` | The item does not exist |
| 413 | `too_large` | The request is too large |
| 421 | `misdirected_host` | The `Host` header is wrong |
| 500 | `internal` | An internal error |
| 503 | `unavailable` | The function is not ready |

## Part 1. Existing endpoints

### 3. `GET /status`

This is the main answer for the top of the dashboard.

```json
{
  "state": "running",
  "version": "1.0.0",
  "edition": "community",
  "started_at": "2026-12-02T08:00:00Z",
  "pid": 1234,
  "cards_total": 5120,
  "queue": {"pending": 4, "processing": 1, "failed": 0},
  "carder": {"state": "working", "today_cards": 37, "today_usd": 0.12},
  "paused": false,
  "api": {"state": "on", "addr": "127.0.0.1:47821"},
  "last_sync_at": "2026-12-02T09:15:00Z",
  "warnings": [],
  "due": {"overdue": 3}
}
```

Notes:

- `edition` is `community` (build without modules, the Community Edition, CE) or `enterprise` (build with modules, the Enterprise Edition, EE). An old daemon leaves it out.
- `carder.state` is `idle`, `working`, `paused_budget`, `paused_limit`, `paused_user`, `not_ready` or `stopped`.
- `modules` has one status block for each module of the build, by module name. It is absent in the open-source build.
- `due` is absent when no markdown source is enabled.
- Other optional blocks: `scope`, `profiles`, `quality`, `markdown`, `exchange`, `mcp_failures`, `info`.

### 4. `GET /projects`

It returns the slugs of the projects that have cards. It returns no counters.

```json
{"projects": ["lumen", "memortex"]}
```

### 5. Cards

#### `GET /cards`

It returns one page of cards. The newest card is first.

| Parameter | Meaning |
| --- | --- |
| `project` | Project slug |
| `type` | Card type |
| `from`, `to` | Period, local days |
| `limit` | 1–100, default 20 |
| `cursor` | The `next_cursor` of the previous page |

Card types: `note`, `decision`, `task`, `error_fix`, `howto`, `person`, `idea`, `run`,
`outcome`, and the custom types of the settings bundle.

```json
{
  "cards": [
    {"id": 512, "title": "Fix WAL busy error", "summary": "...", "type": "error_fix",
     "project": "memortex", "date": "2026-12-01T14:00:00Z",
     "feedback": {"useful": 2, "wrong": 0, "marked_wrong": false}}
  ],
  "next_cursor": ""
}
```

An empty `next_cursor` means the last page. `feedback` is absent when the card has no marks.
Markdown cards can also have `path`, `section` and `stale_since`.

#### `GET /cards/{id}`

It returns the full card. It has all fields of the short card and these fields:

| Field | Meaning |
| --- | --- |
| `atoms` | Exact facts: `[{"type": "decision", "text": "..."}]` |
| `keywords` | List of keywords |
| `importance` | 1–4 |
| `pinned` | A pinned card does not age |
| `entities` | `[{"kind": "tech", "name": "SQLite"}]` |
| `related` | Up to 5 related short cards |
| `source` | `name`, `record_kind`, `external_id`, `record_title`, `path_or_url` |
| `origin` | `id`, `name`, `own` (`false` for a card of another instance) |
| `superseded_by`, `conflicts_with` | Card ids of contradiction marks |
| `frontmatter` | Frontmatter of a markdown card |

#### `GET /search`

Parameters: `q` (required), `project`, `type`, `from`, `to`, `limit` (maximum 50).

The answer is `{"query": "...", "hits": [...]}`. A hit is a short card with `score`, `bm25`,
`age_days`, `superseded_by`, `conflicts_with` and `source`.

#### `GET /graph?card={id}`

```json
{
  "nodes": [{"id": "card:512", "kind": "card", "label": "Fix WAL busy error", "type": "error_fix"},
            {"id": "entity:7", "kind": "entity", "label": "SQLite", "type": "tech"}],
  "edges": [{"from": "card:512", "to": "entity:7", "kind": "mentions"}]
}
```

#### `GET /quality`

Parameters: `project`, `namespace`. An unknown project gives zero counts.

Main fields: `status` (`never`, `ok`, `failed`), `built_at`, `total`, `not_checked`, `thin`,
`dup_groups`, `dup_cards`, `unused`, `useful`, `wrong`, `unused_days`, `by_origin`, `worst`,
`groups`.

`POST /quality/rebuild` queues a new report. The answer is `202` with `{"queued": true}`.

### 6. Operations

#### `GET /queue`

```json
{
  "counts": {"open": 1, "pending": 4, "processing": 1, "carded": 900, "skipped": 120, "failed": 1},
  "failed": [{"segment_id": 88, "source": "claude_code", "item_title": "...", "attempts": 3,
              "last_error": "...", "updated_at": "2026-12-02T09:00:00Z"}]
}
```

`failed` has up to 20 newest failed segments. A segment is a piece of text that waits for a card.

#### `GET /costs`

```json
{
  "today": {"day": "2026-12-02", "usd": 0.12, "cards": 37},
  "month": {"from_day": "2026-12-01", "usd": 0.30, "cards": 90},
  "limits": {"daily_usd": 1.0, "daily_cards": 300},
  "days": [{"day": "2026-11-03", "usd": 0, "cards": 0}]
}
```

`days` has 30 entries. The oldest day is first.

#### `GET /sources`

Each source has `id`, `name`, `kind`, `enabled`, `interval_s`, `warnings` and `last_sync`.
`last_sync` has `started_at`, `finished_at`, `status`, `items_new`, `segments_new`,
`cards_created`, `parse_errors` and `error`.

memortex writes an internal source on demand, and the scheduler never syncs it. The internal
sources are kind `manual` (except the source `profile`), kinds `outcome` and `brain_sync`, and the
source kinds that the modules register. `interval_s` has no meaning for them. An internal source
can have these fields:

- `internal`: `true` for an internal source. It is left out for other sources.
- `cards`: the number of cards. It is left out when it is zero.
- `last_write_at`: the time of the newest item write. It is left out when the source has no item.

In team-only mode, when the allowlist state is not `ok`, the counts are hidden. The answer then
leaves out `cards` and `last_write_at`. `internal` stays.

### 7. Live updates: `GET /events`

The stream uses Server-Sent Events (SSE: the server sends messages on one open connection).

| Event | Data fields (plus `time`) |
| --- | --- |
| `hello` | `version` |
| `sync.started` | `source`, `trigger` |
| `sync.finished` | `source`, `status`, `items_new`, `items_updated`, `segments_new`, `segments_skipped`, `parse_errors`, `duration_ms` |
| `segment.queued` | `source`, `count` |
| `card.created` | `card_id`, `title`, `project`, `type` |
| `budget.exhausted` | `limit`, `resume_at` |
| `format.warning`, `retention.warning` | `source`, `message` |
| `feedback.recorded` | `card_id`, `verdict` |
| `quality.built` | `built_at`, `status` |
| `dropped` | `count` |

Rules:

- The stream does not replay old events. After a reconnect, read `GET /status` again.
- The daemon allows 16 streams at the same time.
- The daemon sends a ping comment every 15 seconds.

## Part 2. Proposed endpoints (not implemented)

> **Warning:** do not build a dashboard against Part 2 before the daemon has these endpoints.
> The names and fields can change during the Spec Kit work.

All proposed endpoints are `GET` and read-only. They use the access rules of section 2.
Each of them must apply the scope rules and hide data when the scope is unclear.
Each of them accepts `scope` (`personal`, `team`, `all`).

### 8. `GET /projects/summary`

It returns one row per project for the main dashboard page.

```json
{
  "projects": [
    {
      "slug": "memortex",
      "name": "memortex",
      "cards_total": 2100,
      "cards_7d": 140,
      "by_type": {"decision": 210, "task": 95, "error_fix": 180},
      "last_activity_at": "2026-12-02T09:00:00Z",
      "due": {"overdue": 1, "due_today": 0, "upcoming": 4, "stalled": 2}
    }
  ]
}
```

`GET /projects/{slug}` returns one such row. It also returns the 10 newest decisions and tasks.
The existing `GET /projects` does not change.

### 9. `GET /stats/cards`

Parameters: `project`, `from`, `to`.

```json
{
  "total": 5120,
  "by_type": {"note": 900, "decision": 600},
  "by_project": [{"project": "memortex", "total": 2100, "by_type": {"decision": 210}}],
  "by_day": [{"day": "2026-12-01", "cards": 34}]
}
```

The backlog issue #19 already asks for this data.

### 10. `GET /due`

Parameters: `scope`, `owner`, `days` (default 7), `limit` (default 20), `project`.

The answer uses the format of the MCP tool `list_due` and of `memortex due --json`:

```json
{
  "today": "2026-12-02",
  "days": 7,
  "scope": "all",
  "total": 1,
  "counts": {"overdue": 1, "due_today": 0, "upcoming": 0, "stalled": 0, "bad_dates": 0},
  "items": [
    {"title": "Call the client", "owner": "alex", "next_action": "Send the offer",
     "due_date": "2026-11-30", "marks": ["overdue"], "days_late": 2, "changed": "2026-11-20",
     "path": "leads/acme.md", "source": "notes", "scope": "personal", "card_id": 900}
  ]
}
```

The `project` parameter and a `project` field per item are new. `list_due` does not have them.

## 11. Dashboard recipes with the current API

### All projects

1. Call `GET /status`. Show health, the queue, spend today and overdue due items.
2. Call `GET /projects`. Show the list of projects.
3. Call `GET /costs`. Draw the cost chart.
4. Open `GET /events`. Update the blocks when an event arrives.

### One project

1. Call `GET /cards?project={slug}&limit=100`. Show the newest cards.
2. Call `GET /cards?project={slug}&type=decision`. Show the decisions.
3. Call `GET /cards?project={slug}&type=task`. Show the tasks.
4. Call `GET /quality?project={slug}`. Show the card quality.
5. To count cards, follow `next_cursor` to the last page.

### Other data sources (not HTTP)

- `memortex due --json` gives the due items now.
- The MCP tool `get_project_summary` gives a text summary of one project for an agent.

## 12. Suggested order of work

1. Add `GET /due`.
2. Add `GET /projects/summary` and `GET /stats/cards`.

Start each step with the Spec Kit flow. Update FR-60 and FR-61 in the PRD.
