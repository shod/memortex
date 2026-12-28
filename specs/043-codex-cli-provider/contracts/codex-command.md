# Contract: the Codex command call

The provider `codex-cli` depends on this behavior of the `codex` command. A test fixture exists
for each row of the output table. Checked with `codex-cli 0.180`.

## Input

```text
codex exec --json --ephemeral --skip-git-repo-check --ignore-user-config --ignore-rules
  --sandbox read-only --web-search disabled --no-read-memories --no-subagents
  [--output-schema <schema file>] [-m <model>] [<system prompt>]
```

The `--output-schema` option is absent when the request has no schema.

| Part | Value |
|---|---|
| Working folder | `<data dir>/llm-workdir` |
| stdin | the masked input (`<meta>...</meta><content>...</content>`) |
| Prompt argument | the system prompt; absent when the system prompt is empty |
| `-m` | present only for a Codex model; a value that is not a valid model name fails the call (`settings.md`) |
| Schema file | the strict copy of the request schema |

### A `.cmd` or `.bat` command

`cmd.exe` ends the command line at the first line end. A multi-line prompt argument arrives broken.
When the resolved command has the extension `.cmd` or `.bat` (any letter case), the provider
passes no prompt argument. It sends the system prompt on stdin before the input:
`<system prompt>`, an empty line, `<input>`. Codex reads its instructions from stdin when it has no
prompt argument.

The provider starts such a command through `cmd.exe` (from `%ComSpec%`) with this raw command line:
`/d /s /c ""<full path>" <arguments>"`. An argument with a space is in double quotes. A path with a
space then works. An argument with `"`, `%`, `^`, `&`, `|`, `<`, `>`, `!` or a control character
fails the call before the start, with the error
`the LLM working folder path is not supported for a codex script command`.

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
