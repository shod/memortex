# Contract: Local API Addition `POST /notes`

Extends [018 http-api](../../018-mcp-agent-tools/contracts/http-api.md). Auth, Host and Origin
checks, the error format (`{code, message, fields?}`) and timeouts stay.

## `POST /notes` (FR-004…FR-011, R3, R4)

Stores one manual record. Body limit 64 KiB. Works while the user pause is on.

Request (`apiproto.NoteRequest`):

```json
{
  "text": "We keep FTS5 only",
  "type": "decision",
  "reason": "vector search is out of scope (intent OOS-2)",
  "project": "memortex",
  "tags": ["module:search"]
}
```

`type` is optional (default `note`). `project` is optional; the client sends the project of its
working folder when the user gives none. The daemon does not guess a project.

Answers:

| Status | Body | When |
|---|---|---|
| 201 | `{"card_id": 512, "type": "decision", "project": "memortex", "duplicate": false}` | stored |
| 200 | same shape, `"duplicate": true`, id of the existing card | same type, project and masked text stored before |
| 400 `bad_request` | `fields: [{name, problem}]` | validation failed; nothing stored |
| 413 `too_large` | — | body over 64 KiB |
| 503 `unavailable` | — | the daemon has no note recorder (store not ready) |
| 500 `internal` | — | store error; nothing stored (one transaction) |

The daemon publishes `card.created` (SSE) for a new card, like for outcome cards. The answer and the
daemon log never contain record text.
