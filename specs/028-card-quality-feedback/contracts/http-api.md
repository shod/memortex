# Contract: Local API changes

Same access rules as all endpoints: `127.0.0.1`, `Authorization: Bearer <token>`, JSON bodies.

## `POST /feedback`

Request:

```json
{"card_id": 42, "verdict": "wrong", "reason": "the cache moved to Redis", "source": "agent", "client": "claude-code"}
```

- `verdict`: `useful` | `wrong` (required). `source`: `agent` | `user` (required).
- `reason`: optional, ≤ `feedback.reason_max` runes. `client`: optional, ≤ 64 runes.

Answers:

- `200` `{"card_id": 42, "duplicate": false, "useful": 1, "wrong": 3}` — stored or a repeat within
  10 minutes (`duplicate: true`, nothing written).
- `400` `{"error": {"code": "bad_request", "message": "...", "fields": [{"name": "verdict", "problem": "must be useful or wrong"}]}}`
  (the common error envelope of the API).
- `404` `{"error": {"code": "card_not_found", "message": "..."}}`
- After a stored mark the daemon publishes `feedback.recorded`.

## `POST /usage`

Request: `{"tool": "search", "returned": [1, 2, 3], "opened": []}` — at most 50 ids in total.

Answers: `204` (unknown ids skipped silently); `400` when the body is invalid or has too many ids.

## `GET /quality?project=<slug>&namespace=<ns>`

`200`:

```json
{
  "built_at": "2026-11-17T10:00:00Z", "status": "ok", "filter": {"project": "", "namespace": ""},
  "total": 100, "not_checked": 2, "thin": 7, "dup_groups": 3, "dup_cards": 6, "unused": 12,
  "useful": 9, "wrong": 2, "unused_days": 30,
  "by_origin": {"llm": {"total": 90, "thin": 7, "dup_cards": 6, "unused": 12, "wrong": 2},
                "own": {"total": 8}, "imported": {"total": 2}},
  "worst": [{"id": 17, "title": "…", "project": "memortex", "type": "note", "date": "2026-10-01",
             "origin": "llm", "reasons": ["wrong", "thin"], "useful": 0, "wrong": 2}],
  "groups": [{"group": 5, "score": 86, "cards": [{"id": 5, "title": "…", "project": "…", "type": "decision", "date": "…", "supersedes": 9}]}]
}
```

- Before the first build: `status: "never"`, all build counts 0, marks and usage still counted.
- Unknown project: `200` with zero counts.

## `POST /quality/rebuild`

`202` `{"queued": true}` — the runner builds as soon as possible; `409 {"error":"busy"}` is never
returned (a request during a build queues one more build).

## `GET /status` (delta)

New field:

```json
"quality": {"status": "ok", "built_at": "…", "thin_pct": 7, "dup_groups": 3, "unused": 12, "wrong": 2}
```

## Read answers (delta)

`SearchHit`, `CardSummary` and `FullCard` get an optional `feedback` object:
`{"useful": 1, "wrong": 3, "marked_wrong": true}`. It is omitted when both counts are 0.

## Events (SSE `/events`)

- `feedback.recorded` — `{"card_id": 42, "verdict": "wrong"}`
- `quality.built` — `{"built_at": "…", "status": "ok"}`
