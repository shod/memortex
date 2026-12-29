# Data model: Codex CLI provider for cards

This feature adds no table, no column and no migration.

## Stored values that get a new content

| Place | Column | New content |
|---|---|---|
| `settings` | `value` of `llm.provider` | `codex-cli` is a third allowed value |
| `llm_calls` | `provider` | `codex-cli` |
| `llm_calls` | `model` | the requested Codex model, or `codex-default` |
| `llm_calls` | `tokens_in`, `tokens_out` | the usage of the Codex call |
| `llm_calls` | `cost_usd`, `cost_reported` | an estimate from tokens; `cost_reported = 0` |
| `contradiction_calls` | the same columns | the same rules |
| `carder_state` | `provider`, `model`, reason | `codex-cli`; reason `codex command not found` when not ready; `provider` also names the owner of a limit pause (`resume_at`) |

## Values in memory

### Provider (`internal/carder/codexcli`)

| Field | Meaning |
|---|---|
| `command` | the command to run; `codex` or the test command |
| `workDir` | the LLM working folder, `<data dir>/llm-workdir` |

### Call result

| Field of `carder.Response` | Source |
|---|---|
| `Text` | the last `agent_message` item, after null removal |
| `Model` | the requested model, or `codex-default` |
| `TokensIn` | `usage.input_tokens` of `turn.completed` |
| `TokensOut` | `usage.output_tokens` of `turn.completed` |
| `CostUSD` | 0 |
| `CostReported` | false |

### Failures

| Kind | Type | When |
|---|---|---|
| limit | `carder.LimitError` | the message names a usage or rate limit |
| not ready | wraps `carder.ErrNotReady` | the user is not signed in to Codex |
| `schema` | `carder.CallError` | the Codex command rejects the schema, or the schema is over the depth or node limit |
| `version` | `carder.CallError` | the command does not know an option |
| `provider` | `carder.CallError` | another error event |
| `output` | `carder.CallError` | stdout is over the limit of 64 MiB; the command is stopped |
| `workdir` | `carder.CallError` | the provider cannot create the working folder or write the schema file, or the path is not safe for a `.cmd` or `.bat` command |
| `start` | `carder.CallError` | the command cannot start |
| `model` | `carder.CallError` | `llm.model` is not a valid model name for Codex; no command starts |
| `exit`, `timeout`, `empty` | `carder.CallError` | the same meaning as for `claude-cli` |

A not-ready error from `Call` acts like a failed `Ready` check, for each provider. The card
maker state becomes `not_ready` with the reason `sign in to Codex: run codex login`. The segments
stay `pending` and use no attempt. The call gets an `llm_calls` row with the outcome `error` and no
cost. The next pass tries again.

The provider keeps only the first 64 KiB of stderr and discards the rest. The command continues
to run. A request without a schema gives no schema file and no `--output-schema`.

## Environment of the command

The provider stores no environment. For each call it filters the environment of the daemon by
variable name and value (`contracts/codex-command.md`, research R14). Names that start with
`ANTHROPIC_`, `CLAUDE_` or `MEMORTEX_`, names of secrets of other tools, and URLs with a password
(except in proxy variables) do not reach the command.

## Files

| File | Life |
|---|---|
| `<data dir>/llm-workdir/codex-schema-<hash>.json` | the strict schema copy; written when it does not exist; one file per schema content |

## Rules

- The model argument is given only for a Codex model (research R8).
- A key with the value `null` is removed from the answer only when the key is optional in the
  original schema (research R4).
- No message holds stdin, stdout or the answer text (research R7).
