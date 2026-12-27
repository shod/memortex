# Contract: `[collectors]` in `config.toml`

## Template block

The config template gets this block. All lines are comments.

```toml
# [collectors]
# Switch of each agent session collector. false turns the collector off: it reads no
# session files and makes no cards from waiting segments. Stored data stays.
# Claude Code sessions. Default: true.
# claude_code = true
# Codex sessions. Default: true.
# codex = true
# Cursor sessions (reserved; there is no Cursor collector yet). Default: true.
# cursor = true
```

## Examples

A test daemon that must not read agent sessions:

```toml
[collectors]
claude_code = false
codex = false
cursor = false
```

## Errors and warnings

| Input | Result |
|---|---|
| `codex = "off"` | start error `config error: <path>:<line>:<column>: collectors.codex: must be true or false` |
| `codex = 0` | the same error; the value is not shown |
| `gemini = false` | log warning that names `collectors.gemini`; the daemon starts |
| no `[collectors]` table | all collectors on; no change in behavior |

## Apply time

The daemon reads the switches at its start. A change applies after a restart.
