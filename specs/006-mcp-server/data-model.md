# Data Model: MCP Server

No schema change. Schema version stays 3. This feature adds answer shapes (in memory only), rows in
existing tables for the profile, one store setting and two warning kinds.

## Answer shapes (`internal/mcpserver`)

### ShortCard

| Field | Type | Rule |
|---|---|---|
| `id` | integer | `cards.id` |
| `title` | string | `cards.title` |
| `summary` | string | `cards.summary`, cut at 400 runes with "…" |
| `type` | string | `cards.card_type` |
| `project` | string | `projects.slug`, `""` when the card has no project |
| `date` | string | `YYYY-MM-DD` of `cards.occurred_at` in UTC |

### FullCard

ShortCard (with the full summary, not cut) plus:

| Field | Type | Rule |
|---|---|---|
| `atoms` | list of `{type, text}` | from `cards.atoms_json`, order kept |
| `keywords` | string | `cards.keywords` |
| `importance` | integer 1–3 | `cards.importance` |
| `pinned` | boolean | `cards.pinned` |
| `entities` | list of `{kind, name}` | `entities.kind`, `entities.display_name` via `card_entities` |
| `related` | list of ShortCard | up to 5, from `card_links` in both directions, by `weight` desc, then date desc |
| `source` | SourceRef | see below |

### SourceRef

| Field | Type | Rule |
|---|---|---|
| `source` | string | `sources.name` |
| `record_kind` | string | `items.kind` (session, note, …) |
| `record_id` | string | `items.external_id` (for example the session id) |
| `record_title` | string | `items.title`, may be empty |
| `location` | string | `items.url` (file path or URL), may be empty |

### Tool answers

| Tool | Structured output |
|---|---|
| `search` | `{query, count, cards: [ShortCard]}` |
| `get_card` | `FullCard` |
| `recent` | `{days, project, count, cards: [ShortCard]}` |
| `about_me` | `{profile_path, profile: [{id, title, text}], projects: [ActiveProject]}` |

### ActiveProject

| Field | Type | Rule |
|---|---|---|
| `slug`, `name` | string | `projects` |
| `cards_30d` | integer | cards of the project with `occurred_at` in the last 30 days |
| `last_date` | string | `YYYY-MM-DD` of the newest card |
| `latest` | list of `{id, title}` | up to 3 newest cards |

At most 10 projects, newest `last_date` first. Only namespace `personal`.

## Profile rows (written only by `run`)

| Table | Row | Values |
|---|---|---|
| `sources` | one | kind `manual`, name `profile`, namespace `personal`, `sync_interval_s` 900, `config_json` `{}`, `cursor` `sha256:<hex>` of the last file read |
| `items` | one | kind `note`, external id `profile.md`, title `Profile`, url = absolute file path, `occurred_at` = file modification time (UTC) |
| `cards` | one per section | `seq` = section position (0-based), type `person`, pinned 1, importance 3, no project, namespace `personal`, model `profile`, prompt version 1, tokens and cost 0 |

Card fields from a section: see [contracts/profile-file.md](contracts/profile-file.md).

### Profile card state

```text
section appears          → card inserted at seq = position
section text changes     → card updated in place (same id, new occurred_at)
section unchanged        → card untouched (same id, same occurred_at)
section removed (count↓) → cards with seq ≥ new count deleted
file unchanged (hash)    → nothing written
file missing             → cards kept; warning profile_missing
file invalid             → cards kept; warning profile_invalid
```

## Store setting

| Key | Default | Rule |
|---|---|---|
| `profile.path` | not seeded; empty = `<config folder>/profile.md` | relative path → against the config folder; read on each profile sync |

## Source warnings (existing table `source_warnings`)

| Kind | Raised when | Cleared when | Message |
|---|---|---|---|
| `profile_missing` | the file does not exist | the next good read | `profile file not found: <path>` |
| `profile_invalid` | size > 64 KB or not valid UTF-8 | the next good read | `profile file is too large (max 64 KB): <path>` or `profile file is not valid UTF-8: <path>` |

Messages never contain file text.
