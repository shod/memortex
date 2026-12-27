# Contract: MCP Tools with Scope

**Feature**: `034-scope-mcp-profiles` | **Spec**: [../spec.md](../spec.md)

## Common `scope` argument

All data tools take an optional argument:

```json
{ "scope": { "type": "string", "enum": ["personal", "team", "all"] } }
```

Data tools: `search`, `search_context`, `get_card`, `recent`, `about_me`, `get_project_summary`,
`find_similar_features`, `get_decisions`, `list_due`, `explain_scope`, `list_sources`.

The write tools (`record_outcome`, `record_note`, `rate_card`) take no `scope` argument. They obey
the ceiling (FR-012) and the `team-only` refusal (FR-021). `rate_card` checks the card against the
ceiling, not against the default scope: a card that the client can see with `scope: all` can be
rated. A card outside the ceiling gives "not found" and no mark is stored.

## Common reply fields

Structured result of every data tool:

| Field | Type | Rule |
|-------|------|------|
| `effective_scope` | string | `personal`, `team` or `all` (FR-003). |
| `scope_warning` | string, optional | Fixed text `allowlist not valid: team items are hidden`, only when the allowlist state is `invalid` and the effective scope includes `team`. The state `none` (no bundle) gives no warning, to keep SC-004. |
| items | array | Each item has `scope` (FR-002). |

Text result: the first line ends with `(scope: <s>)`, after one space, when `effective_scope` is not `all`.

## Errors

| Code | When | Text |
|------|------|------|
| `invalid_scope` | `scope` is not one of the three values. | `scope must be personal, team or all` |
| `scope_outside_ceiling` | The intersection is empty (FR-010). | `scope <requested> is outside the ceiling <max> of this client` |
| `team_only` | A write in `team-only` mode (FR-021). | `this instance holds team knowledge only; personal notes and outcomes are not stored` |
| not found | A hidden or missing id (FR-013). | The existing "not found" text of the tool, the same in both cases. |

Errors return no items. Error text never holds a path, a title or a count of hidden items.

## `explain_scope` (new)

Input (exactly one of `path`, `url`, `card_id`):

| Field | Type | Rule |
|-------|------|------|
| `path` | string, 1-1024 chars | A local folder or file. |
| `url` | string, 1-1024 chars | A repository URL in any form that feature 030 normalizes. |
| `card_id` | integer > 0 | A card id. |
| `scope` | string, optional | Common argument. |

Reply: the "Scope explanation" of [../data-model.md](../data-model.md). Under the ceiling `team`, a
personal source or item gives `kind: hidden` and `message: not in team scope` and no other field
(FR-027). A card id that is missing gives the same `hidden` reply under the ceiling `team`, and the
"not found" error under a wider ceiling.

## `list_sources` (new)

Input:

| Field | Type | Rule |
|-------|------|------|
| `scope` | string, optional | Common argument. |
| `kind` | string, optional | `repo` or `folder`; default both. |
| `limit` | integer, optional | 1-200; default 50 (FR-029). |

Reply: `sources` (source rows of [../data-model.md](../data-model.md)), `total`, `truncated`,
`effective_scope`, `allowlist` (`state`, `last_ok_read_at`). Order: team sources first, then by
name. `total` counts only sources inside the effective scope (FR-028).

## Tool-specific scope rules

| Tool | Rule under a scope without `personal` |
|------|---------------------------------------|
| `about_me` | No profile entries; active projects only from team cards (FR-015). |
| `get_project_summary` | A project with no team cards gives the "unknown project" reply (FR-016). |
| `find_similar_features` | Groups with no allowed card are not shown. |
| `get_decisions` | Only allowed decision cards. |
| `get_card` | Related cards, `superseded_by` and contradictions to hidden cards are left out (FR-014). |
| `list_due` | The existing `scope` argument now also obeys the ceiling. |
| `rate_card` | A hidden card gives "not found"; no mark is stored. |

## Tool count

FR-50 grows to fourteen tools. The `doctor` check and the tool list test use the registered tool
list, so they change with the registration.
