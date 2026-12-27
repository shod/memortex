# Data Model: Sync export project filter

No database change. The changes are Go types and the files in the own instance folder.

## ExportFilter (new, `internal/brainsync`)

| Field | Type | Rule |
|-------|------|------|
| `Projects` | `[]string` | Project slugs that the export may write. Empty: no limit. |

- `allows(card, projects)`: true when `Projects` is empty, or the card has a project and its slug is
  in `Projects` (exact match).
- `apply(snap store.ExportSnapshot) (kept store.ExportSnapshot, dropped map[string]bool)`: returns the
  filtered snapshot (research R4) and the uids of the dropped live cards. The empty filter returns the
  input and an empty set.

## Deps (changed, `internal/brainsync`)

| Field | Change |
|-------|--------|
| `ExportFilter ExportFilter` | NEW. Built from `config.Config.SyncExportProjects`. |
| `Filter Filter` | Unchanged (import only, FR-008). |

## ExportReport (changed, `internal/brainsync`)

| Field | Type | Meaning |
|-------|------|---------|
| `Notes` | `obsidian.Report` | Unchanged. `Removed` still counts every removed path. |
| `HeaderWritten` | `bool` | Unchanged. |
| `FilteredOut` | `int` | NEW. Card notes removed in this run because the filter drops their live card. |
| `Tombstones` | `int` | NEW. Card notes removed in this run because their card is gone. Equals `len(Notes.RemovedCardKeys) - FilteredOut`. |

## Config (changed, `internal/config`)

| Place | Field | Type | Default |
|-------|-------|------|---------|
| `rawSync` | `ExportProjects` (`toml:"export_projects"`) | `[]string` | nil |
| `File` | `SyncExportProjects` | `[]string` | nil |
| `Config` | `SyncExportProjects` | `[]string` | nil (all projects) |

## API (changed, `internal/apiproto`)

| Type | Field | JSON | Rule |
|------|-------|------|------|
| `ExchangeStatus` | `ExportProjects []string` | `export_projects,omitempty` | The active list. Absent: all projects. Set only when `enabled` is true. |
| `ExchangeExport` | `Filtered int` | `filtered` | Card notes removed because of the filter. `0` in `last_run` of `GET /status` (not stored). |

## Card note lifecycle in the instance folder

```text
              filter allows card            filter drops card (live)
  (absent) ───────────────────────▶ written ─────────────────────────▶ removed, no tombstone
     ▲                                 │                                     │
     │        card deleted locally     │                                     │ filter allows again
     └──── removed + tombstone ◀───────┘                                     ▼
                                                                          written again
```

- A tombstone is written only for a card that is not in the full own snapshot.
- Project and entity notes follow the kept cards (research R4). They never get tombstones.
