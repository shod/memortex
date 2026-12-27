# Contract: MCP Tool Answers

No new tool. Three answers get the marks (FR-009). Tool descriptions get one sentence: "A card
marked superseded_by is replaced by a newer card; check that card first."

## Structured answer

| Type | Tools | New fields |
|---|---|---|
| `DecisionItem` | `get_decisions` | `superseded_by []int`, `conflicts_with []int` |
| `ShortCard` | `search`, `recent`, `search_context`, `find_similar_features`, `get_project_summary` | same |
| `FullCard` | `get_card` | same |

- Both fields are `omitempty`: a card without marks gives the same JSON as before (FR-010).
- Ids are sorted ascending.

## Text answer

- Short card and decision item: one indented line per mark after the card lines:
  `Superseded by #1290`, `Conflicts with #1301, #1302`.
- Full card: the same lines right after the title line.
- `FullCard.Related` no longer lists cards that appear in `superseded_by`, `conflicts_with`, or in
  `supersedes` links where this card is the newer one (research R9).
