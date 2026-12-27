# Contract: MCP tool `list_due`

Feature 033 (FR-018…FR-020). Data shapes: [data-model.md](../data-model.md).

## Description (tool metadata)

```text
List the user's due items from markdown notes: notes whose next action date has passed, is today or
comes within N days, and tracked notes with no change for a long time. Use it for questions like
'what is due this week', 'what is overdue', 'what does anna have to do'. Call get_card with card_id
for details.
```

## Input

| Name | Type | Required | Rule |
| --- | --- | --- | --- |
| `scope` | string | no | `personal`, `team` or `all`; default `all` |
| `owner` | string | no | 1–200 characters after trimming; match ignores case |
| `days` | integer | no | 0–365; default `[due].days` (7) |
| `limit` | integer | no | 1–100; default 20 |

Errors (tool result with `isError: true`, same path as `recent`):

- `invalid scope: must be personal, team or all`
- `invalid owner: must be 1–200 characters`
- `invalid days: must be 0–365`
- `invalid limit: must be 1–100`

## Output

Structured content: `DueAnswer` (JSON names in the data model). Example:

```json
{
  "today": "2026-11-28",
  "days": 7,
  "scope": "all",
  "total": 3,
  "counts": { "overdue": 1, "due_today": 1, "upcoming": 0, "stalled": 2, "bad_dates": 1 },
  "items": [
    {
      "title": "Contract renewal", "owner": "anna", "next_action": "send the draft",
      "due_date": "2026-11-25", "marks": ["overdue", "stalled"], "days_late": 3,
      "days_unchanged": 20, "changed": "2026-11-08",
      "path": "contracts/acme.md", "source": "notes", "scope": "team", "card_id": 412
    }
  ]
}
```

Text content, one line per item, then the counts line:

```text
OVERDUE 3d, STALLED 20d | 2026-11-25 | Contract renewal | owner: anna | next: send the draft | contracts/acme.md (notes, team) | card 412
TODAY | 2026-11-28 | Weekly report | owner: oleg | reports/week.md (notes, personal) | card 77
STALLED 31d | no date | Vendor list | owner: anna | lists/vendors.md (notes, team)
Total 3: 1 overdue, 1 due today, 0 upcoming, 2 stalled, 1 bad date.
```

- A missing field is left out of the line (no `owner: -`).
- `UPCOMING 4d` shows the days left.
- With no items: `Nothing is due in the next 7 days.` and the counts line. With `days = 0`:
  `Nothing is due today.`
- More items than the limit: the last line adds `Showing 20 of 32.`

## Guarantees

- Read only; no LLM call; no file read.
- A `team` request returns 0 `personal` items; each item has `scope`.
- The same input gives the same items in the same order as `memortex due`.
