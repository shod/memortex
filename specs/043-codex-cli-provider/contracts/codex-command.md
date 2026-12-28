# Contract: the Codex command call

The provider `codex-cli` depends on this behavior of the `codex` command. A test fixture exists
for each row of the output table. Checked with `codex-cli 0.180`.

## Input

```text
codex exec --json --ephemeral --skip-git-repo-check --ignore-user-config --ignore-rules
  --sandbox read-only --web-search disabled --no-read-memories --no-subagents
  --output-schema <schema file> [-m <model>] [<system prompt>]
```

| Part | Value |
|---|---|
| Working folder | `<data dir>/llm-workdir` |
| stdin | the masked input (`<meta>...</meta><content>...</content>`) |
| Prompt argument | the system prompt; absent when the system prompt is empty |
| `-m` | present only for a Codex model |
| Schema file | the strict copy of the request schema |

## Output: JSON lines on stdout

| Line | The provider does |
|---|---|
| `{"type":"item.completed","item":{"type":"agent_message","text":"..."}}` | keeps `text` as the answer; the last one wins |
| `{"type":"turn.completed","usage":{"input_tokens":N,"output_tokens":M}}` | keeps the tokens |
| `{"type":"error","message":"..."}` or `{"type":"turn.failed","error":{"message":"..."}}` | fails the call; classifies the message |
| `{"type":"item.completed","item":{"type":"error","severity":"warning"}}` | ignores it |
| any other JSON line, or a line that is not JSON | ignores it |

## Guarantees that the provider gives

- It never passes an option that allows writes, approvals, web search or subagents.
- It stops the command and its child processes at the time limit and at daemon stop.
- It returns an error message without stdin, stdout or the answer text.
