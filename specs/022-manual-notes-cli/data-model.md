# Data Model: Manual Notes and Memory CLI

No schema migration. All values below already exist in `docs/design/schema.sql`.

## Manual record (input)

| Field | Rule |
|---|---|
| `text` | required; 1-2000 characters after trim |
| `type` | `note` (default) or `decision` |
| `reason` | optional; up to 1000 characters; allowed only for `decision` |
| `project` | optional slug; trimmed and lower-cased; an unknown slug creates the project |
| `tags` | optional; up to 10 items; each 1-50 characters, no spaces |

Validation errors name the field (`text`, `reason`, `type`, `project`, `tags`, `tags[2]`) and the
limit. Nothing is stored when one field fails.

## Stored rows (one transaction)

| Table | Row |
|---|---|
| `sources` | kind `manual`, name `manual`, namespace `personal`; created on first record |
| `items` | kind `note`; `external_id` = `note:` + hex sha256 of `type`, project, masked text (R4); `project_id` or NULL; title = card title |
| `cards` | type `note`/`decision`; title = first line of masked text cut to 120 runes; summary = masked text; atoms = `[{"type":"reason","text":…}]` for a decision with a reason, else `[]`; keywords = masked tags; importance 4; `occurred_at` = call time UTC |
| `entities` / `card_entities` | one `topic` entity per tag |
| `card_links` | the existing link rule (same project, near in time) |

A unique conflict on (`source_id`, `external_id`) means a duplicate: the transaction returns the
existing card id and stores nothing new.

## Note result

| Field | Meaning |
|---|---|
| `card_id` | the new or existing card |
| `duplicate` | true when the same record was stored before |

## Memory query answers

Unchanged answer structs of feature 018 (`DecisionsAnswer`, `RecentAnswer`, `FullCard`). The CLI
prints them as JSON with `--json`, else the same text block as the MCP tool.
