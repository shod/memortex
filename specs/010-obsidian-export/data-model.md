# Data Model: Obsidian Export

No schema change. The export reads existing tables and keeps its own state in a file in the export
folder.

## ExportSnapshot (store, read only)

Returned by `(*store.Store).ExportSnapshot(ctx)`. All rows come from one read transaction (research R10).

| Field | Type | Source |
|-------|------|--------|
| `Cards` | `[]ExportCard` | `cards` joined with `projects`, `items`, `sources` |
| `Entities` | `[]store.Entity` | `entities` that have at least one row in `card_entities` |
| `Projects` | `[]ExportProject` | `projects` that have at least one card |

### ExportCard

| Field | Type | Notes |
|-------|------|-------|
| `Card` | `store.Card` | all card columns; `AtomsJSON` is parsed by the export |
| `ProjectID` | `*int64` | nil when the card has no project |
| `EntityIDs` | `[]int64` | from `card_entities`, sorted |
| `Links` | `[]ExportLink` | both directions from `card_links`, sorted by other card id, relation |
| `Source` | `store.SourceRef` | source name, record kind, record id, title, location |

### ExportLink

| Field | Type | Notes |
|-------|------|-------|
| `OtherID` | `int64` | the card on the other side |
| `Relation` | `string` | `related`, `supersedes`, `fixes`, `continues` |
| `Outgoing` | `bool` | true when this card is `src_card_id` |

### ExportProject

| Field | Type | Notes |
|-------|------|-------|
| `ID` | `int64` | |
| `Slug` | `string` | folder name base (research R7) |
| `Name` | `string` | note name base |
| `Namespace` | `string` | |

**Validation**: a link whose other card is not in `Cards` is dropped (cannot happen in one transaction,
but the renderer guards it, FR-008). An atom JSON that does not parse gives an empty atom list and a
`bad_atoms` counter in the report.

## Note (export package, in memory)

| Field | Type | Notes |
|-------|------|-------|
| `Kind` | `card` \| `entity` \| `project` | |
| `Key` | `string` | `card:<id>`, `entity:<id>`, `project:<id>` — stable identity in the manifest |
| `RelPath` | `string` | slash path relative to the export folder, for example `cards/scribe/Title (c12).md` |
| `LinkName` | `string` | file name without `.md`; the `[[...]]` target |
| `Body` | `[]byte` | full file content (frontmatter + Markdown), LF line ends |
| `Hash` | `string` | hex SHA-256 of `Body` |

Folder layout and the content of each kind: [contracts/note-format.md](contracts/note-format.md).

## Manifest (file `.memortex-export.json` in the export folder)

```json
{
  "version": 1,
  "notes": {
    "cards/scribe/Choose FTS5 for search (c12).md": {"kind": "card", "key": "card:12", "hash": "ab12…", "state": "done"}
  }
}
```

| Field | Notes |
|-------|-------|
| `version` | 1. Another value: the manifest is ignored and a full export runs |
| `notes` | map from relative path to entry |
| `state` | `done` after a successful write; `pending` before a write (research R4) |

State transitions of one path:

```text
(absent) --plan write--> pending --rename ok--> done
pending  --rename fail--> pending (retried next run; the file may be missing or old)
done     --hash differs or file missing--> pending --> done
done / pending --key not in snapshot or path changed--> remove file --> (absent)
```

A missing or unreadable manifest is an empty manifest: all notes are written (FR-019).

## Report (result of one run)

| Field | Notes |
|-------|-------|
| `Written` | new paths |
| `Updated` | existing paths with a new hash, or a missing file |
| `Removed` | paths removed |
| `Unchanged` | paths skipped |
| `Failed` | notes that could not be written or removed |
| `BadAtoms` | cards with atom JSON that did not parse |
| `Duration` | run time |

## Config

| Key | Type | Default | Validation |
|-----|------|---------|------------|
| `[export] obsidian_dir` | string | `""` (export off) | absolute path; not a drive root; not inside the data folder. Details: [contracts/export-config.md](contracts/export-config.md) |

`config.Config.ObsidianDir string` carries the value.
