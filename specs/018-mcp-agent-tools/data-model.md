# Data Model: MCP Agent Tools

**Feature**: `018-mcp-agent-tools` | **Date**: 2026-11-11 | **Research**: [research.md](research.md)

The schema of feature 001 stays. This feature adds one table (migration `0004`), one card type, one
importance level, three atom types and one source kind. Read views are not stored.

## Stored data

### Table `mcp_failures` (new, migration `0004_mcp_failures.sql`, R8)

| Column      | Type    | Rule |
|-------------|---------|------|
| `id`        | INTEGER | primary key |
| `tool`      | TEXT    | not null; tool name as the agent sent it, masked, max 100 chars |
| `error`     | TEXT    | not null; masked error text, max 300 chars; never tool arguments |
| `failed_at` | TEXT    | not null; UTC RFC 3339 time of the failed call (from the MCP process) |

- Index: `idx_mcp_failures_time ON mcp_failures(failed_at DESC)`.
- Each insert deletes the rows with `failed_at` older than 7 days, in the same transaction.
- Read: `COUNT(*) WHERE failed_at >= now - 24 h` and the newest row.
- `PRAGMA user_version` goes from 3 to 4. Forward-only, no data change (constitution IV).

### `sources` row of kind `outcome`

- One row: `kind = 'outcome'`, `name = 'Agent outcomes'`, `enabled = 1`, no cursor, no sync runs.
- Created by the first stored outcome (`UpsertSource`). Never deleted by this feature.

### `items` row of kind `outcome` (one per stored outcome)

| Field         | Value |
|---------------|-------|
| `source_id`   | the outcome source |
| `external_id` | `outcome:<sha256 hex of the canonical masked outcome>` (R4); unique per source |
| `kind`        | `outcome` |
| `project_id`  | the outcome project (created when unknown) |
| `title`       | first line of the masked summary, max 120 chars |
| `meta_json`   | `{"tags": [...], "decisions": n, "rejected": n, "problems": n}` (masked) |
| `started_at`, `occurred_at` | the call time (daemon clock, UTC) |

### Cards of an outcome (R5)

| `seq` | `card_type` | Content |
|-------|-------------|---------|
| 0     | `outcome` (new type) | summary; tags as keywords; atoms `problem`, `rejected` |
| 1..n  | `decision`  | one decision; atoms `decision`, `reason` (optional), `rejected` (all rejected options of the call) |

Common fields: `project_id` of the outcome, `namespace = 'personal'`, `occurred_at` = call time,
`importance = 4` (R6), `pinned = 0`, `model = ''`, `prompt_version = 0`, tokens and cost 0.

**Card type list** (store, MCP `search`/`search_context` type filter, API `type` parameter, panel and
TUI filters): `note, decision, task, error_fix, howto, person, idea, run, outcome`. The carder (LLM)
list stays without `outcome`.

**Importance**: store range 1..4. Level 4 = recorded by an agent; only the outcome path writes it.
Search factor: 1 → 1.0, 2 → 1.25, 3 → 1.5, 4 → 1.75.

**Atom types** (in `atoms_json`): existing `decision | error | fact | command`, new
`reason | rejected | problem`. Only the outcome path writes the new ones.

### Entities and links of outcome cards (R7)

- Entities: `topic` entities from tags; existing `tech`/`topic` entities of the project whose name
  occurs as a whole word in the outcome text.
- Links: outcome card ↔ each decision card (`related`, `auto`); then the auto-link rule of feature 005
  (≥ 2 shared entities, or 1 shared entity + same project + within 7 days).

## Input entity: Outcome (API and MCP, not stored as one row)

| Field       | Type | Rule (FR-040) |
|-------------|------|---------------|
| `project`   | string | required; trimmed and lower-cased like `ProjectFromCwd` (feature 015); 1-100 chars; no `/`, `\` or control characters |
| `summary`   | string | required; 1-2 000 chars after trim |
| `decisions` | list of `{text, reason?}` | 0-20 items; `text` 1-500 chars; `reason` 0-500 chars |
| `rejected`  | list of `{option, reason?}` | 0-20 items; `option` 1-500 chars; `reason` 0-500 chars |
| `problems`  | list of `{problem, fix?}` | 0-20 items; `problem` 1-500 chars; `fix` 0-500 chars |
| `tags`      | list of string | 0-20 items; 1-50 chars each; no spaces |

- All string fields are masked with `redact` before the hash, the store and any log (FR-042).
- A failed rule gives one `FieldProblem` per field (R3); nothing is stored.
- Lists also accept a plain string item (`"decisions": ["use FTS5"]`), read as `{text: "use FTS5"}`,
  because rules files show short lists.

## Read views (not stored)

### Project summary (`get_project_summary`)

| Field | Source |
|-------|--------|
| `project` | `{slug, name, path}` from `projects` (lookup `COLLATE NOCASE`) |
| `first_activity`, `last_activity`, `cards` | `MIN/MAX(occurred_at)`, `COUNT(*)` of the project's cards |
| `technologies` | top 10 `tech` entities by the number of the project's cards |
| `agreements` | pinned cards of the project, then the newest `decision` cards; max 7 |
| `latest_work` | newest cards of the last 30 days (any type, outcomes included); max 7; when empty, the newest card of the project with its date |

Each card item is a `ShortCard` of feature 006 (id, title, short text, project, date, type).

### Decision item (`get_decisions`)

| Field | Source |
|-------|--------|
| `card_id`, `date`, `project` | the card |
| `text` | decision card: its title; decision atom: the atom text |
| `reason` | `reason` atom of the card, else empty |
| `rejected` | `rejected` atoms of the card, else empty list |
| `source` | `session` (`claude_code`), `git`, `outcome`, or the raw source kind |

Order: `occurred_at` DESC, then card id DESC, then atom position. A card of type `decision` with
decision atoms gives one item (the card), not one per atom.

### Similar features (`find_similar_features`)

Groups `{project, cards: [ShortCard]}`, projects ordered by their best card score, total ≤ `limit`.

### MCP failure summary (status)

`{count_24h, last: {tool, at, error}}`; `last` is absent when there was no failure in 7 days.

## State transitions

An outcome has no states: it is stored once, or the call fails and nothing is stored. A newer outcome
of the same project comes first in `latest_work` and `get_decisions` by date; nothing is deleted.
