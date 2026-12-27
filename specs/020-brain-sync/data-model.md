# Data Model: Card Exchange Between Instances

Decisions: [research.md](research.md). Requirements: [spec.md](spec.md).

## Instance (file, outside the database)

`<data_dir>/instance.json` (R1).

| Field | Type | Rule |
|-------|------|------|
| `id` | ULID text, 26 chars | Created once on the first start; never changes |
| `created_at` | RFC 3339 UTC | Time of creation |

The human name is not in the file. It comes from `[instance] name` in `config.toml` (default: the
machine name). A missing file → the daemon creates it. A file that does not parse → the daemon stops with
a clear error; it never makes a new id silently, because a new id makes all own cards foreign.

## Schema version 5 (`internal/store/migrations/0005_brain_sync.sql`)

### `cards` — new columns

| Column | Type | Rule |
|--------|------|------|
| `uid` | TEXT | ULID. Set on insert. Never changes (FR-003). NULL only between the migration and `EnsureCardIdentity` |
| `origin` | TEXT | Instance id of the author. Set on insert. Never changes |
| `sync_hash` | TEXT | Hash of the imported note. NULL for own cards |

Index: `UNIQUE (origin, uid)`. Own card ⇔ `origin = <own instance id>`.

### `sync_instances`

Known instances, for display names (FR-017).

| Column | Type | Rule |
|--------|------|------|
| `id` | TEXT PK | Instance id |
| `name` | TEXT NOT NULL | Last name from the instance folder header |
| `folder` | TEXT NOT NULL | Instance folder name in the sync folder |
| `last_seen_at` | TEXT | Last import run that read the header |

The own instance has a row too; the daemon updates its name at start.

### `sync_files` — import state (R10)

| Column | Type | Rule |
|--------|------|------|
| `instance_id` | TEXT NOT NULL | Foreign instance |
| `rel_path` | TEXT NOT NULL | Slash path inside the instance folder |
| `size` | INTEGER NOT NULL | Size at the last read |
| `mtime` | TEXT NOT NULL | Change time at the last read |
| `hash` | TEXT NOT NULL | SHA-256 of the file |
| `uid` | TEXT | Card uid from the frontmatter; NULL for a tombstone |

Key: `(instance_id, rel_path)`. A row is written only after the file imported well, so a skipped file
is read again next time (FR-015). A row whose file is gone is removed.

### `sync_tombstones` (R8)

| Column | Type | Rule |
|--------|------|------|
| `origin` | TEXT NOT NULL | |
| `uid` | TEXT NOT NULL | |
| `deleted_at` | TEXT NOT NULL | From the tombstone file |

Key: `(origin, uid)`. The import never inserts a card with a pair in this table (FR-018).

### `sync_pending_links` (R9)

A manual link from an imported card to a card that is not here yet.

| Column | Type |
|--------|------|
| `src_origin`, `src_uid` | TEXT NOT NULL |
| `dst_origin`, `dst_uid` | TEXT NOT NULL |
| `relation` | TEXT NOT NULL |

Key: all five columns. A row is removed when the link is made, or when the source card changes or is
deleted.

### `exchange_state` (R13)

One row (`id = 1`).

| Column | Type |
|--------|------|
| `started_at`, `finished_at` | TEXT |
| `trigger` | TEXT: `start`, `timer`, `card`, `manual` |
| `status` | TEXT: `ok`, `partial`, `failed`, `skipped` |
| `written`, `updated`, `removed`, `tombstones_written` | INTEGER (export) |
| `imported`, `import_updated`, `deleted`, `unchanged`, `skipped`, `failed` | INTEGER (import) |
| `error` | TEXT, safe and redacted |

### `exchange_warnings` (R13)

| Column | Type | Rule |
|--------|------|------|
| `id` | INTEGER PK | |
| `folder` | TEXT NOT NULL | Instance folder name, or `""` for the sync folder |
| `rel_path` | TEXT NOT NULL | `""` for a folder warning |
| `kind` | TEXT NOT NULL | `placeholder`, `partial`, `bad_frontmatter`, `unknown_format`, `conflict_copy`, `bad_header`, `own_instance_folder`, `folder_unavailable`, `write_failed`, `bad_tombstone`, `unreadable`, `too_large` |
| `message` | TEXT NOT NULL | Safe text: a file name and a reason, no card text |
| `raised_at` | TEXT NOT NULL | |

Key: `(folder, rel_path)`. A new problem with the same file replaces the row. The row is removed when
the file imports well or is gone.

### Existing tables — new values

- `sources.kind`: new value `brain_sync`, one row per foreign instance, `name = 'sync:<instance id>'`.
- `items.kind`: new value `card`, one row per foreign card, `external_id = uid`,
  `occurred_at = card occurred_at`, `project_id = card project`.
- `card_links.origin`: `auto` links are never exchanged; `manual` links are exchanged (FR-012).

## Go types

### `store` (new and changed)

- `Card` gets `UID`, `Origin` (string) and `SyncHash` (string).
- `Option` `WithInstance(id string, newUID func() string)`: the own instance id and the uid maker.
  A writer store without it refuses card inserts with `ErrNoInstance`.
- `ErrForeignCard`: wraps the origin instance id; `errors.As` gives `*ForeignCardError{Origin, Name}`.
- `EnsureCardIdentity(ctx) (int, error)`: fills NULL `uid`/`origin`, returns the count.
- `ExportSnapshot` gets an option `OwnOnly`; `ExportCard.Card` carries `UID` and `Origin`;
  `ExportLink` gets `OtherUID`, `OtherOrigin` and `Manual`.
- `ImportBatch { Instance InstanceRef; Cards []ImportCard; Tombstones []Tombstone; Files []SyncFile;
  GoneFiles []string }`.
- `ImportCard { UID, OccurredAt, Type, Namespace, Title, Summary, Keywords, Questions, AtomsJSON,
  AtomsText, Importance, Pinned, Project *ImportProject, Entities []ImportEntity, Links []ImportLink,
  Hash, RelPath }`.
- `ImportReport { Imported, Updated, Unchanged, Deleted, LinksMade, LinksPending int }`.
- `ApplyImport(ctx, ImportBatch) (ImportReport, error)`, `SyncFileStates(ctx, instanceID)`,
  `SetExchangeState`, `ExchangeStatus`, `ReplaceExchangeWarnings`.

### `brainsync` (new package)

- `NewULID(now time.Time) string`.
- `Instance { ID, Name string }`; `LoadOrCreateInstance(dataDir string) (Instance, error)`.
- `Header { Format int; InstanceID, Name string }` — the file `instance.json` in an instance folder.
- `ParsedNote` — the frontmatter of one card note, validated.
- `Export(ctx, snap, syncDir, self Instance) (ExportReport, error)` — wraps `obsidian.Export` in sync
  mode, writes the header and the tombstones, prunes old tombstones.
- `Scan(ctx, syncDir, self, states) (ScanResult, error)` — walks the foreign folders, applies R7 and
  R11, returns the batches to import and the warnings.
- `Filter { Projects, Namespaces []string }`.
- `Report` — export and import counts, the warnings, the duration.

## State transitions

Foreign card on the importing instance:

```text
(absent) --note arrives, pair not in sync_tombstones--> present
present  --note hash changes--> present (updated in place, same local id, same uid)
present  --tombstone arrives--> deleted (card, links, sync_files row; pair in sync_tombstones)
deleted  --old note copy arrives--> deleted (ignored)
```

File on the importing instance:

```text
new/changed --read ok--> imported (sync_files row, warning removed)
new/changed --placeholder/partial/bad--> skipped (warning row, no sync_files row → retried next run)
imported --same size and mtime--> unchanged (not read)
imported --file removed--> sync_files row removed (the card stays until a tombstone arrives)
```

## Validation rules

- `uid` and `origin`: 26 Crockford base32 characters.
- `format`: 1. Another value → `unknown_format`.
- `type`: one of the card types of the store; `importance`: 1..4; `title`, `summary` not empty.
- `occurred_at`: RFC 3339.
- `origin` of a card note must equal the instance id of its folder header; else `bad_frontmatter`.
- Project slug: the store slug rules (`projectslug.go`).
