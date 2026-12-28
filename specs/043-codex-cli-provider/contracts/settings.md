# Contract: settings

## `llm.provider`

| Item | Before | After |
|---|---|---|
| Allowed values | `claude-cli`, `anthropic-api` | `claude-cli`, `anthropic-api`, `codex-cli` |
| Default | `claude-cli` | `claude-cli` |

- `GET /settings` lists the three values in `values` of the key `llm.provider`.
- `PATCH /settings` with another value answers with the error
  `must be one of: claude-cli, anthropic-api, codex-cli`.
- A change applies to the next batch with no restart.

## `llm.model` with `codex-cli`

| Value | The Codex call |
|---|---|
| empty, `haiku`, `sonnet`, `opus`, or a value that starts with `claude` | no `-m`; the default model of the Codex login |
| any other value | `-m <value>` |

A value for `-m` must match `^[A-Za-z0-9][A-Za-z0-9._:/-]{0,99}$`. Otherwise the call fails with
the error `llm.model is not a valid model name for codex`, and no command starts. The calls and the
status then show `codex-default`, not the value.

## Command output

`memortex status`:

```text
carder:              not_ready — codex command not found
provider:            codex-cli / codex-default
```

`memortex doctor --llm` on failure:

```text
the LLM provider call failed: provider codex-cli is not ready: provider not ready: codex command not found
```

## Test-only environment variable

`MEMORTEX_TEST_CODEX_COMMAND`: the command of the `codex-cli` provider in tests. Daemon tests set
it to a missing command, as they do for `MEMORTEX_TEST_CLAUDE_COMMAND`.
