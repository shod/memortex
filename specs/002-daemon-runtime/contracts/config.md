# Contract: Configuration

## File

Default path: Windows `%APPDATA%\memortex\config.toml`; Linux
`$XDG_CONFIG_HOME/memortex/config.toml` (fallback `~/.config/memortex/config.toml`). A missing
file means all defaults. The daemon never writes this file.

```toml
# all keys are optional
data_dir         = 'D:\brain-data'   # default: per-user local data folder
log_level        = "info"            # debug | info | warn | error
log_max_size_mb  = 10                # 1..1024
log_max_files    = 5                 # 1..100
shutdown_timeout = "10s"             # Go duration, 1s..120s
```

> Note: feature 007 adds the key `api_port`. See
> [`specs/007-local-api/contracts/status-delta.md`](../../007-local-api/contracts/status-delta.md).

Unknown keys, wrong types and out-of-range values are errors. Message format (stderr, exit 3):

```text
config error: <path>:<line>:<column>: <problem>
```

When the position is not known, `:<line>:<column>` is left out.

## Overrides

| Setting | Flag | Environment | File key |
|---|---|---|---|
| configuration path | `--config <path>` | `MEMORTEX_CONFIG` | — |
| data folder | `--data-dir <path>` | `MEMORTEX_DATA_DIR` | `data_dir` |
| log level | `--log-level <level>` | `MEMORTEX_LOG_LEVEL` | `log_level` |

Priority: flag > environment > file > default. Empty environment values are ignored.

## Test-only environment

`MEMORTEX_TEST_TICK` (Go duration) replaces the 30-second scheduler tick. Only tests use it. It is
not a user setting, and the help text does not show it.
`MEMORTEX_TEST_SLOW_STOP` (Go duration) adds a delay to the stop sequence. Only tests use it.
`MEMORTEX_TEST_STOP_LIMIT` (Go duration) replaces the time limit of the stop sequence. Only tests use it.
`MEMORTEX_TEST_CLAUDE_COMMAND` (command name or path) replaces the `claude` command of the `claude-cli`
provider. Only tests use it: they set a missing command, so the carder stays off and makes no paid call.

## Linux defaults

Data folder: `$XDG_DATA_HOME/memortex/` (fallback `~/.local/share/memortex/`).

Tunable product settings (search, budgets, intervals) are not in this file. They live in the store
(feature 001, PRD FR-06) and change without restart.
