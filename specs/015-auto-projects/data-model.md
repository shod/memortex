# Data Model: Automatic Projects

No table or column changes. This file records how the existing tables are used.

## projects (existing)

| Field | Rule in this feature |
|-------|----------------------|
| `slug` | Unique. Last folder name of the redacted cwd, lower case. The only identity. |
| `name` | Last folder name as written, from the first folder seen. Never changed by later sessions. |
| `namespace` | `personal` (default) |
| `local_path` | Redacted cwd of the first folder seen. Not used for matching. |
| `repo_url`, `aliases` | Not set |

**Validation**: `slug` and `name` are not empty and not a mask marker. A path is `ok` only when it
has a last part that is not `.`, `..`, a drive, and not the home folder.

## items (existing)

`project_id` is set when the item is created or rebuilt (collector) or by the backfill, only when
it is `NULL`. The source is `meta_json.cwd` (already redacted) for the backfill and the redacted
event cwd for the collector.

## cards (existing)

`project_id` is set at creation from the item. The backfill copies it from the item for cards
where it is `NULL`. A card that already has a project is not changed.

## Transient types (code only)

- **ProjectRef**: `{Slug, Name string}` — result of `ProjectFromCwd`.
- **BackfillReport**: `{ProjectsCreated, ItemsLinked, CardsLinked, ItemsSkipped int; BackupPath string}`.
- **Run state map**: `map[slug]projectID`, filled from `ListProjects` at the start of a run and
  extended when `EnsureProject` creates a project.

## State and idempotency

A second backfill finds 0 items and 0 cards with `project_id IS NULL` that have a usable cwd, so it
writes nothing and makes no backup (SC-002).
