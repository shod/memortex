# Data Model: Storage and Search (001)

The source of truth for columns, types, indexes and triggers is `docs/design/schema.sql`
(schema version 1). This file lists the Go-side entities, rules and state that the code enforces.
It does not copy the column lists.

## Store metadata

| Item | Rule |
|---|---|
| Schema version | `PRAGMA user_version`; code constant `store.SchemaVersion = 1` |
| Newer version on disk | `Open` fails with `ErrSchemaTooNew`; no writes |
| Older version on disk | backup (3 newest kept), then steps `old+1 … SchemaVersion`, one transaction each |
| Read-only open | requires `user_version == SchemaVersion`, else `ErrSchemaMismatch` |
| Backup file name | `<db file name>.v<old>.<UTC yyyymmddThhmmss>.bak`, same folder |

## Entities (Go types in `internal/store`)

| Type | Table | Key fields and rules |
|---|---|---|
| `Source` | `sources` | unique name; sync state |
| `SyncRun` | `sync_runs` | belongs to `Source` |
| `Project` | `projects` | unique slug; search filter uses slug |
| `SourceFile` | `source_files` | belongs to `Source`; read position (byte offset) |
| `Item` | `items` | one session / e-mail / page; metadata only; optional `Project` |
| `Segment` | `segments` | belongs to `Item`; status is the queue state (owned by feature 005) |
| `Card` | `cards` | see below |
| `Entity` | `entities` | unique (`kind`, normalized `name`) |
| `CardEntity` | `card_entities` | (card, entity) pair, unique |
| `CardLink` | `card_links` | (src, dst, relation) unique; relation ∈ related, supersedes, fixes, continues |
| `Setting` | `settings` | key → text value |

### Card rules

- `card_type` ∈ note, decision, task, error_fix, howto, person, idea, run.
- `importance` ∈ 1…3; values out of range are rejected on write (`ErrInvalidCard`).
- `pinned` is boolean; pinned cards have freshness factor 1.
- `namespace` default `personal`.
- `occurred_at` is RFC 3339 UTC text; required.
- `title`, `summary` required, non-empty.
- `(item_id, seq)` unique.
- The FTS index updates in the same transaction as the card row (triggers in schema 1).
- `atoms_text` is derived from `atoms_json` by the writer (feature 005); the store stores both.

## Search types (`internal/search`)

| Type | Fields |
|---|---|
| `Query` | `Text`, `Namespace` (default `personal`), `Project` (slug, optional), `Type` (optional), `From`, `To` (optional time), `Limit` (0 → default) |
| `Result` | `CardID`, `Title`, `Summary`, `Type`, `Project` (slug or empty), `OccurredAt`, `BM25`, `AgeDays`, `Score` |

### Ranking

`score = bm25 × (1 + 0.25 × (importance − 1)) × freshness`

- `bm25` = `-bm25(cards_fts, 5, 4, 3, 2, 1)` (positive, larger is better).
- `freshness` = 1 for pinned cards, else `0.5 ^ (age_days / half_life_days)`.
- `age_days` = max(0, now − occurred_at) in days.
- Ties: newer `occurred_at` first, then lower `CardID`.

## Settings used by this feature

| Key | Default | Valid range | Used by |
|---|---|---|---|
| `search.half_life_days` | 120 | 1…3650 | ranking |
| `search.top_k` | 8 | 1…50 | default limit |
| `search.candidates` | 50 | 1…500 | BM25 candidate count |

Max result limit: 50 (constant). All other default keys from schema 1 are seeded but read by later
features.
