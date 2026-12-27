# Contract: Event stream `/events`

`GET /events` with the bearer token. Answer: `200`, `Content-Type: text/event-stream`,
`Cache-Control: no-store`. The stream stays open until the client closes it or the daemon stops.

## Frame format (Server-Sent Events)

```text
id: 17
event: card.created
data: {"time":"2026-11-07T09:30:12Z","card_id":512,"title":"Fix WAL busy error","project":"memortex"}

```

- One JSON object per `data:` line; no multi-line data.
- `id` increases by one per event in one daemon run; it starts at 1 after a restart. The daemon
  ignores `Last-Event-ID`: there is no replay (FR-035). After a reconnect, read `/status`.
- Keep-alive: the comment line `: ping` every 15 seconds (FR-032).
- The first frame after connect is `event: hello` with `{"time":…,"version":"…"}`, so the client
  knows the stream is live.

## Events

| Name | Source | `data` fields (plus `time`) |
|---|---|---|
| `hello` | stream | `version` |
| `sync.started` | scheduler | `source`, `trigger` (`timer`, `watcher`, `manual`) |
| `sync.finished` | scheduler | `source`, `status` (`ok`, `partial`, `failed`), `items_new`, `items_updated`, `segments_new`, `segments_skipped`, `parse_errors`, `duration_ms` |
| `segment.queued` | scheduler (after `sync.finished` when `segments_new` > 0) | `source`, `count` |
| `card.created` | carder | `card_id`, `title`, `project`, `type` |
| `budget.exhausted` | carder | `limit` (`cards` or `usd`), `resume_at` |
| `format.warning` | store warning hook (kind `format`) | `source`, `message` |
| `retention.warning` | store warning hook (kind `retention`) | `source`, `message` |
| Event types of an Enterprise module | an Enterprise module | fields per event; see the module documentation |
| `dropped` | stream | `count` (events lost for this client since the last frame) |

The trigger values are the existing `scheduler.Trigger` strings; the table lists the ones that
exist now. Clients must ignore unknown event names and unknown fields.

## Rules

- Publishing never blocks the daemon. Each stream has a buffer of 256 events. When it is full,
  events for that stream are dropped and counted; the next frame is `dropped` (FR-033).
- At most 16 streams at the same time; more → `503` with code `too_many_streams` (FR-034).
- Text fields (`title`, `message`) come from the database, already masked by `internal/redact`.
- On daemon shutdown every stream ends (the server closes the connection) within
  `shutdown_timeout` (FR-044).
