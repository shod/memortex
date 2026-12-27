# Contract: Configuration

Decisions: [research.md](../research.md) R1, R14.

```toml
[instance]
name = "home-pc"

[sync]
dir = 'C:\Users\me\OneDrive\memortex-sync'
import_projects = ["acme-b2c"]
import_namespaces = ["personal"]
```

| Key | Type | Default | Rule |
|-----|------|---------|------|
| `instance.name` | string | the machine name (`os.Hostname`) | 1..64 characters after trim; display only (FR-002) |
| `sync.dir` | string | absent | Absent or `""`: the exchange is off. Else: absolute, not a drive root, not inside `data_dir`, not equal to or inside `export.obsidian_dir` |
| `sync.import_projects` | list of strings | empty | Project slugs. Empty: all projects. A card without a project passes only when the list is empty |
| `sync.import_namespaces` | list of strings | empty | Empty: all namespaces |

- A config error names the file, the line, the column and the key, as for `export.obsidian_dir`.
- The filters apply to the import only. The export always writes all own cards.
- A changed filter applies from the next import. Cards imported before stay.
- `Config` gets `InstanceName`, `SyncDir`, `SyncImportProjects`, `SyncImportNamespaces`.
