# Contract: Local API Changes

Extends the local API (feature 007). Token check and CORS rules stay (PRD FR-62).

## `POST /links/reject` (new)

Request (limit: default body size):

```json
{"card_a": 812, "card_b": 1290}
```

| Status | When | Body |
|---|---|---|
| 200 | at least one automatic link removed | `{"removed": 1, "card_a": 812, "card_b": 1290}` |
| 404 | no automatic `supersedes` or `conflicts` link between the cards | error `no automatic link between #812 and #1290` |
| 400 | an id is missing, not positive, or both ids are equal | error with the field name |

- The handler calls `store.RejectContradiction` (data-model "Write operations").
- 200 also sets the pair verdict to `rejected`. 404 changes nothing.

## Changed answers

| Route | Type | New fields |
|---|---|---|
| `GET /search` | `apiproto.SearchHit` | `superseded_by`, `conflicts_with` (`omitempty`) |
| `GET /cards/{id}` | `apiproto.FullCard` | `superseded_by`, `conflicts_with` (`omitempty`) |

## Settings

`GET /settings` and `PUT /settings` list `contradict.max_pairs` and `contradict.daily_usd`
(data-model "New settings").

## Costs

`GET /costs` includes the detection cost in the day and month totals.
