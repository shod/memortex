# Contract: MCP tools

## New tool `rate_card`

Description (shown to agents): "Mark a card from this brain as useful or wrong after you used it.
Use `wrong` when the card states an old or false fact; add a short reason. Marks change the search
rank. Requires the running daemon."

Input:

| Field | Type | Required | Rule |
|---|---|---|---|
| `id` | integer | yes | card id from a search or `get_card` |
| `verdict` | string | yes | `useful` or `wrong` |
| `reason` | string | no | ≤ 500 runes; secrets are masked |

Output (structured + text):

```json
{"card_id": 42, "verdict": "wrong", "duplicate": false, "useful": 1, "wrong": 3}
```

Text: `Saved: card 42 marked wrong (useful 1, wrong 3).` or `Already saved in the last 10 minutes.`

Errors (`isError: true`): invalid input (list of problems), `card 42 not found`,
`the brain daemon is not running; nothing was saved`.

The server sends `source: "agent"` and `client`: the MCP client name from `initialize`
(empty when unknown).

## Changed tools

`search`, `search_context`, `recent`, `get_decisions`, `find_similar_features`,
`get_project_summary`, `get_card`: each card may carry `feedback: {useful, wrong, marked_wrong}`
(omitted when both counts are 0). The text form adds one line for a marked-wrong card:
`Marked wrong by feedback (useful 1, wrong 3).`

## Usage reporting (no tool change)

After a successful call of the tools above, the server posts card ids to `POST /usage` in the
background (2 s timeout). The answer to the agent never waits for it and never fails because of it.
`get_card` reports `opened`; the others report `returned`.
