# Data Model: Panel (memortex-panel)

**Feature**: `specs/009-panel/spec.md` · **Plan**: [plan.md](plan.md)

All entities live in memory in `internal/panel`. Wire types come from `internal/apiproto`.

## LoginCode — spec Key Entities, FR-007

| Field | Type | Rule |
|-------|------|------|
| Value | string | 32 random bytes, base64url (43 chars); compared in constant time |
| CreatedAt | time | valid while `now - CreatedAt ≤ 60 s` |
| Used | bool | true after the first successful `/login`; then deleted |

At most 16 open codes; the oldest is dropped when a 17th is made. Expired codes are swept on each
new code and every minute.

## Session — spec Key Entities, FR-008, FR-011

| Field | Type | Rule |
|-------|------|------|
| ID | string | 32 random bytes, base64url; cookie `brain_panel`, `HttpOnly`, `SameSite=Strict`, `Path=/` |
| CreatedAt | time | |
| ExpiresAt | time | `CreatedAt + 12 h`; no sliding renewal |

At most 32 sessions; the oldest is dropped. All sessions end when the server stops.

## ServerInfo (`panel.json`) — research R6

| Field | JSON | Type |
|-------|------|------|
| Addr | `addr` | `127.0.0.1:<port>` |
| PID | `pid` | int |
| StartedAt | `started_at` | RFC 3339 |

Written atomically after listen; removed on clean stop. `panel.secret`: one line, 43 base64url
characters, mode 0600 on Linux, removed on clean stop.

## PageView (per page) — spec Key Entities, FR-072, R10

| Field | Type | Rule |
|-------|------|------|
| Data | page-specific view model (below) | |
| ReadAt | time | time of the API answer |
| Stale | bool | true when this render uses the cache because the daemon is not available |
| Banner | enum `none`, `daemon_down`, `refused` | |

Cache: the last good view model per page key (route + normalized query), at most 64 entries, LRU.

### Page view models

| Page | Fields (from API) |
|------|-------------------|
| Summary | sources (name, last sync time, status, items_new, cards_created); newest 10 `ShortCard`; today USD/cards; month USD/cards; limits daily USD/cards; paused |
| Search | query, project, type, from, to, limit; projects list; hits (`SearchHit`: title, project, type, date, score); `more` allowed (limit < 50) |
| Card | `FullCard` (title, summary, atoms with types, keywords, type, project, date, importance, pinned, entities, related ids+titles, source reference) |
| Feed | project filter; projects list; days: [{day (local `YYYY-MM-DD`, weekday), cards}]; next cursor |
| Sources | sources (all `Source` fields, warnings); paused; per-source `running` (`last_sync.finished_at` empty) |
| Queue & cost | queue counts per status; 20 failed segments (id, source, error, time); `CostSummary` (today, month, limits, 30 days) |
| Settings | settings (`SettingDTO`); entered values; field messages; result `saved` / `no_changes` / `invalid` |

Validation (search): `q` ≤ 1 000 chars (longer → "query too long" message, no API call);
`type` ∈ {`note`, `decision`, `task`, `error_fix`, `howto`, `person`, `idea`, `run`} or empty;
`from`/`to` `YYYY-MM-DD` or empty; `limit` ∈ {8, 20, 50}.

## Hub (live updates) — FR-070, FR-071, R2

| Field | Type | Rule |
|-------|------|------|
| Subscribers | set of browser channels | buffer 16 events; a full buffer drops the event and queues one `reload` |
| Upstream | `*apiclient.Stream` or nil | open while subscribers > 0; closed 30 s after the last one leaves |
| Retry | backoff 1, 2, 4, 8, 15 s | after reconnect send `reload` to all |

Outgoing browser event = `{name, id?, project?, source?}` (contracts/live.md); never card text.

## SettingsDiff — FR-061, R11

`diff(shown []SettingDTO, form url.Values) map[string]any`: only keys whose parsed form value differs
from the shown value; type parse errors become field messages before any API call; empty map → "No
changes".
