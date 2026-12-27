# Data Model: Markdown Source

Schema version 8 → 9, migration `internal/store/migrations/0009_markdown.sql`, forward only, no data
loss (constitution IV). Decisions: [research.md](research.md).

## Migration 0009

| Change | Detail |
| --- | --- |
| `items.stale_at TEXT NULL` | UTC RFC 3339. Set when the file of a markdown item is gone or its source is removed. NULL = active. |
| `items.folder_id INTEGER NULL REFERENCES scope_folders(id) ON DELETE SET NULL` | Folder fact of a markdown item (R14). |
| `source_files.file_hash TEXT NULL` | `sha256:<hex>` of the raw file bytes (R9). NULL for other source kinds. |
| New table `scope_folders` | See below. |
| `scope_changes.source_kind` CHECK widened to `('repo', 'folder')` | Table rebuild: create `scope_changes_new`, copy rows, drop, rename, re-create `idx_scope_changes_time`. |
| New index `idx_items_stale ON items(stale_at) WHERE stale_at IS NOT NULL` | Counts for `status`. |
| New index `idx_source_files_hash ON source_files(file_hash) WHERE file_hash IS NOT NULL` | Move and revive lookup (R12). |
| New settings `search.stale_pct = '30'`, `markdown.max_segment_chars = '8000'`, `markdown.max_file_bytes = '1048576'` | Inserted with `INSERT OR IGNORE`. The config values (contract) override the two `markdown.*` settings at start. |
| `PRAGMA user_version = 9` | `store.SchemaVersion = 9`; `docs/design/schema.sql` and PRD FR-01 name version 9. |

All existing rows keep their values; new columns are NULL. No existing item becomes stale.

```sql
CREATE TABLE scope_folders (
    id            INTEGER PRIMARY KEY,
    source_id     INTEGER NOT NULL UNIQUE REFERENCES sources(id) ON DELETE CASCADE,
    root_path     TEXT NOT NULL,               -- source root, after redact
    scope         TEXT NOT NULL DEFAULT 'personal' CHECK (scope IN ('personal', 'team')),
    reason        TEXT NOT NULL,               -- 'folder <name>', 'no match', 'bundle invalid', ...
    first_seen_at TEXT NOT NULL,
    checked_at    TEXT NOT NULL
);
```

## Entities

### Markdown source (`sources` row, `kind = 'markdown'`)

| Field | Value |
| --- | --- |
| `name` | `markdown:<name>`; `<name>` from the config entry, else the last folder name of the path; unique (a number suffix on a clash) |
| `namespace` | from the config entry (`personal` by default, or `work`) |
| `config_json` | `{"root": "<abs path>", "exclude": ["..."]}`. The root is the real path from the local config, because the collector reads from it. `status`, the API and logs show it masked. |
| `enabled` | 1 while the entry is in the config; 0 after it is removed |
| `sync_interval_s` | 120 |
| `cursor` | time of the last full check (UTC RFC 3339) |

Validation: the path must be absolute after `~` and environment expansion; a duplicate path is one
entry (the second is reported); a path inside the data folder is rejected (contract).

### Markdown file (`source_files` + `items`, `kind = 'file'`)

| Field | Value |
| --- | --- |
| `source_files.path` | relative slash path, redacted; the walk masks a path before it compares it with this column (research R5, masked compare) |
| `source_files.size_bytes`, `mtime` | from `stat` at the last read |
| `source_files.file_hash` | `sha256:<hex>` of the raw bytes |
| `source_files.state` | `active` or `gone` |
| `items.external_id` | `md:<uid>`, made once by the store uid generator, never changes |
| `items.url` | same as the relative path |
| `items.title` | frontmatter `title`, else the first `#` heading, else the file name without extension (redacted) |
| `items.meta_json` | `{"frontmatter": {...}, "frontmatter_error": "line:col"}` (redacted; keys absent when not used) |
| `items.occurred_at` | file mtime |
| `items.repo_id` | repository of the file, or NULL |
| `items.folder_id` | `scope_folders` row of the source |
| `items.stale_at` | NULL, or the time the file went |

### Segment (`segments`, `kind = 'doc'`)

| Field | Value |
| --- | --- |
| `seq` | ascending inside the item; kept for unchanged segments; new segments take max + 1 |
| `text` | `File: <path>` + optional `Section: <heading>` + a blank line + the masked body part |
| `content_hash` | `sha256(text)` |
| `stats_json` | `{"heading": "...", "part": n, "parts": m}` |
| `started_at`, `ended_at` | file mtime |
| `status` | `pending` on insert; the carder moves it on |

Validation: a part of only spaces is not stored (FR-034); the text length never exceeds
`max_segment_chars` plus the context line.

### Card (`cards`)

No new columns. A card of a markdown item:

- has `title` from the LLM; the card view shows the item title and path next to it;
- gets the frontmatter `tags` added to `keywords` when it is written (no LLM);
- has `scope` from the item (existing step of `ApplyScope`);
- is shown as stale when its item has `stale_at`.

### Scope folder (`scope_folders`)

One row per markdown source. Recomputed by the scope runner (feature 030) every cycle.

## State transitions

### Markdown file

```text
            new path, new hash                text change
 (none) ───────────────────────▶ active ─────────────────▶ active (segments diffed)
                                   │  ▲
                 path gone,        │  │  same hash appears at a new path (move)
                 no move match     ▼  │  or at the old path (revive)
                                 gone + item.stale_at set
```

- `active → active (move)`: a gone path and a new path have the same `file_hash` in one pass →
  `MoveDoc`; `stale_at` stays NULL; `source_id`, `folder_id` and `repo_id` follow the new path; no
  `scope_changes` row (the log line `markdown file moved` names the move).
- `gone → active (revive)`: a new path has the `file_hash` of a stale item → `MoveDoc` to the new
  path, `stale_at = NULL`.
- Source removed from the config: all its files `gone`, all its items `stale_at = now`, source
  `enabled = 0`. A later re-add with the same name revives the items whose files are back with the
  same hash.

### Segment diff on a text change (one transaction)

1. New parts → masked texts → `content_hash` set `N`.
2. Old segments with a hash in `N` stay (status unchanged).
3. Old segments with a hash not in `N` are deleted; cards with `batch_id` equal to their batch are
   deleted (one doc segment per batch, R11); FTS rows follow by trigger.
4. Hashes in `N` without an old segment are inserted as `pending`.

### Scope (R14)

```text
markdown item scope = team  when  folder(item).scope = team
                              or  repo(item).scope   = team
                     personal otherwise (also: no bundle, invalid bundle)
```

Segments and cards copy the item scope; entities and links follow the existing rules of feature 030.

## Counters per source (for `status`)

| Counter | Source of the value |
| --- | --- |
| indexed files | `source_files` rows with `state = 'active'` and `file_hash` set |
| skipped files | `segments_skipped` of the last run that was not a watcher run |
| errors | `parse_errors` of the last run that was not a watcher run: the files that are bad now (not text, read failed, unreadable folder, broken frontmatter). Every full pass counts them again. |
| stale cards | cards whose item has `stale_at` |
| last full check | `sources.cursor` |
