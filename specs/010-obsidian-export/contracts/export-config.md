# Contract: `[export]` config table

```toml
[export]
obsidian_dir = 'C:\Users\me\Obsidian\Brain\memortex'
```

| Key | Type | Default | Meaning |
|-----|------|---------|---------|
| `obsidian_dir` | string | `""` | Export folder. Empty: the export is off (FR-001) |

## Validation (at start, with the key position, like other config errors)

- An empty string or a missing key is valid: export off.
- A relative path is an error: `export.obsidian_dir must be an absolute path`.
- A drive root (`C:\`, `/`) is an error: `export.obsidian_dir must not be a drive root`.
- A folder inside the data folder is an error: `export.obsidian_dir must not be inside data_dir`.
- An unknown key in `[export]` is an error (as for every table).
- The folder does not need to exist. The export creates it.

## Overrides

- Flag `--dir` of `memortex export` overrides the value for one run.
- No environment variable in this feature.
