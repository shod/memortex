# Contract: settings

## `llm.provider`

| Item | Before | After |
|---|---|---|
| Allowed values | `claude-cli`, `anthropic-api` | `claude-cli`, `anthropic-api`, `codex-cli` |
| Default | `claude-cli` | `claude-cli` |

- `GET /settings` lists the three values in `values` of the key `llm.provider`.
- `PATCH /settings` with another value answers with the error
  `must be one of: claude-cli, anthropic-api, codex-cli`.
- A change of an `llm.*` or `budget.*` key applies at once to the next batch, with no restart. The
  write wakes the card maker.
- A usage limit pause belongs to the provider that reported the limit. It does not hold after a
  change of `llm.provider`: the next pass uses the new provider. A change of `llm.model` only does
  not end it. The pause is then forgotten: after a switch back, the card maker calls the first
  provider again, and one extra call can report the same limit.
- A daily budget pause holds for all providers, because they share the budget. The user pause of
  the queue also holds.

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

`memortex status` when the user is not signed in to Codex:

```text
carder:              not_ready — sign in to Codex: run codex login
provider:            codex-cli / codex-default
```

The segments stay `pending` and use no attempt. The next pass tries again.

`memortex doctor --llm` on failure:

```text
the LLM provider call failed: provider codex-cli is not ready: provider not ready: codex command not found
```

## Test-only environment variable

`MEMORTEX_TEST_CODEX_COMMAND`: the command of the `codex-cli` provider in tests. Daemon tests set
it to a missing command, as they do for `MEMORTEX_TEST_CLAUDE_COMMAND`.
