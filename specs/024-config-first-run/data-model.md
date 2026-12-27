# Data Model: Config File on First Run and Locations Info

No database change.

## Config template (file)

| Part | Rule |
|------|------|
| Header | 3–6 comment lines: what the file is, that `#` starts a comment, that the daemon reads it at start, link to `docs/setup.md`. |
| Key block | One or more explanation lines that start with `#` and a space, then `# key = value`. |
| Table block | `# [table]` line, then the key blocks of the table. |
| Active lines | None. Every non-empty line starts with `#`. |
| Line ending | CRLF on Windows, LF elsewhere (research R5). |

Keys (from `rawFile`): `data_dir`, `log_level`, `log_max_size_mb`, `log_max_files`,
`shutdown_timeout`, `api_port`, `panel_port`, `[projects] worktree_roots`, `[export] obsidian_dir`,
`[instance] name`, `[sync] dir`, `[sync] import_projects`, `[sync] import_namespaces`,
`[sync] export_projects` (added on main by feature 025).
Full text rules: [contracts/config-template.md](contracts/config-template.md).

## DaemonInfo (`apiproto`)

The `info` object of `GET /status`. Contract: [contracts/status-info.md](contracts/status-info.md).

| Field | Type | Source | Rule |
|-------|------|--------|------|
| `config_path` | string | `cfg.ConfigPath` | absolute path as resolved |
| `config_exists` | bool | `os.Stat(cfg.ConfigPath)` at request time | false on any stat error |
| `data_dir` | string | `cfg.DataDir` | |
| `log_path` | string | `config.LogPath(cfg.DataDir)` | |
| `token_path` | string | `config.TokenPath(cfg.ConfigPath)` | path only, never the token |
| `api_port` | int | `cfg.APIPort` | `0` when the API is off (then no client can read it) |
| `instance_name` | string | `cfg.InstanceName` | set also when the exchange is off |
| `sync_dir` | string | `cfg.SyncDir` | omitted when empty (exchange off) |

## EnsureFile result

| Result | Meaning | Daemon log |
|--------|---------|------------|
| `created` | the file did not exist and is now written | info `config file created` with `path` |
| `exists` | a file (also empty or invalid) exists | nothing |
| error | folder or file could not be written | warn `config file not created` with `path` and `reason` |
