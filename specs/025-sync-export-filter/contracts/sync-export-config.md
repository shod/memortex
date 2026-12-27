# Contract: `sync.export_projects`

This contract adds one key to the `[sync]` table of feature 020
(`specs/020-brain-sync/contracts/sync-config.md`). It replaces the rule "The export always writes all
own cards" of that contract.

```toml
[sync]
dir = "C:\\Users\\me\\OneDrive - Work\\brain-sync"
export_projects = ["acme-b2c"]
```

| Key | Type | Default | Rule |
|-----|------|---------|------|
| `sync.export_projects` | list of strings | empty | Project slugs. Empty or absent: all own cards. Not empty: only own cards of these projects; a card without a project is not written. |

## Rules

1. Matching is exact (case-sensitive, no trim), the same as `sync.import_projects`.
2. An unknown slug or an empty string matches no card. It is not an error.
3. A value that is not a list of strings is a config error. The message names the file, the line, the
   column and the key: `config error: <path>:<line>:<col>: invalid value for sync.export_projects: ...`.
4. The key applies to the export only. `sync.import_projects` and `sync.import_namespaces` do not
   change (FR-008).
5. The daemon reads the key at start. A running daemon applies a changed list after a restart. The
   `exchange` command without a running daemon reads the config on each call.
6. On every exchange run, the own instance folder holds exactly:
   - `instance.json`;
   - the card notes of the own cards that the filter allows;
   - the project notes of the listed projects that have at least one written card;
   - the entity notes linked from the written cards;
   - `tombstones/` of deleted own cards, for any project.
7. A note removed because of the filter gets no tombstone. No local card changes.
8. Cards that other instances imported before are not recalled.

## Config template (feature 024)

The `[sync]` block of `internal/config/template.toml` gets:

```toml
# Project slugs that this PC writes to the sync folder. Empty: all projects.
# Use it when the sync folder is in a work cloud drive.
# export_projects = ["my-project"]
```
