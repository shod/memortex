# Contract: Local API Additions

Extends [007 http-api](../../007-local-api/contracts/http-api.md). Auth (bearer token), Host and
Origin checks, error format (`{code, message, fields?}`) and timeouts stay.

## `POST /outcomes` (FR-041…FR-046, R1, R4)

Stores one outcome. Body limit 256 KiB (R14). Works while the user pause is on.

Request (`apiproto.OutcomeRequest`):

```json
{
  "project": "stargazer",
  "summary": "Feature 031: daily card screen done.",
  "decisions": [{"text": "Use Firebase Auth emulator in tests", "reason": "no network in CI"}],
  "rejected": [{"option": "mock the SDK by hand", "reason": "too much code"}],
  "problems": [{"problem": "flaky golden test", "fix": "fixed font in test"}],
  "tags": ["module:auth", "type:feature"]
}
```

A list item may also be a plain string (read as `text`, `option` or `problem`).

Answers:

| Status | Body | When |
|---|---|---|
| 201 | `{"outcome_card_id": 402, "decision_card_ids": [403, 404], "duplicate": false}` | stored |
| 200 | same shape, `"duplicate": true`, ids of the existing cards | same masked content stored before |
| 400 `bad_request` | `fields: [{name, problem}]`, one per bad field | validation failed; nothing stored |
| 413 `too_large` | — | body over 256 KiB |
| 503 `unavailable` | — | the daemon has no outcome recorder (store not ready) |
| 500 `internal` | — | store error; nothing stored (one transaction) |

Field names in `fields`: `project`, `summary`, `decisions`, `decisions[3].text`, `tags[0]`, …

The answer and the daemon log never contain outcome text.

## `POST /mcp/failures` (FR-052, R8, R10)

Records one failed MCP tool call.

Request (`apiproto.MCPFailureReport`):

```json
{"tool": "search_context", "at": "2026-11-11T10:15:00Z", "error": "invalid limit: must be 1-50"}
```

Answers: `204` stored; `400 bad_request` when `tool` or `error` is empty or `at` is not RFC 3339.
The daemon masks `tool` and `error` with `redact`, cuts them to 100 / 300 chars, and deletes rows
older than 7 days.

## `GET /status` addition

`apiproto.Status` gets one field:

```json
"mcp_failures": {
  "count_24h": 2,
  "last": {"tool": "search_context", "at": "2026-11-11T10:15:00Z", "error": "invalid limit: must be 1-50"}
}
```

`last` is left out when the table has no row. `count_24h` is 0 then.

## `memortex status` addition

Text: one line `MCP failures (24 h): 2 · last: search_context at 2026-11-11 13:15 — invalid limit:
must be 1-50`, or `MCP failures (24 h): 0`. JSON (`--json`): the same `mcp_failures` object as
`GET /status`. It works when the daemon does not run (reads the store).

## Clients

- TUI status screen and tray menu: the line `MCP failures (24 h): N` and, when N > 0, the last error
  (tool, local time, text).
- Panel overview: the same line.
