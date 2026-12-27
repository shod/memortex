# Contract: segment text

`segments.text` is the input of the card generator (feature 005). All text is redacted before
storage. Lines end with `\n`. The order of lines follows the order of events in the transcript.

## Dialog segment (`kind = 'dialog'`)

| Line | Source event |
|---|---|
| `USER: <text>` | Real user message, full text; always the first line of a segment |
| `ASSISTANT: <text>` | Assistant text block, full text |
| `TOOL ERROR: <last 20 lines>` | Failed tool result |
| `[Edit <path>]`, `[Write <path>]`, `[Read <path>]` | File tools; the path is relative to cwd when inside it |
| `[Bash: <command>]` | Command cut to 160 characters |
| `[Task: <description>]` | Sub-agent call |
| `[TodoWrite: <done>/<total> done]` | Plan update |
| `[<tool name>]` | Any other tool |
| `[/<command>]` | Slash command, name only |
| `SUMMARY: <text>` | Summary after `/compact`, full text |

Dropped: hidden reasoning, successful tool output, meta lines, side-chain lines, slash-command output,
file snapshots, system lines.

## Run segment (`kind = 'run'`)

Fixed block order; an empty block is left out, except `TASK`, `FINAL MESSAGE` and `STATS`.

```text
TASK: <user message that started the run, full>
PLAN AT START:
  - <item>
PLAN AT END:
  - [x] <item>
  - [ ] <item>
COMMITS:
  - <commit message>
FILES CHANGED (<n>): <folder> (<count>), … (top 10 folders)
ERRORS (<n>):
  - <first line> — attempts until fix: <k> — <short tail>
AGENT NOTES:
  - <note, up to 400 characters>
FINAL MESSAGE: <last assistant text, full>
STATS: tool_calls=<n> duration=<XhYm> commits=<n>
```

Size rules (research R16): at most 12 000 characters (`llm.max_card_chars`), 15 notes, 10 errors,
20 commits, 30 plan items.

## Statistics (`segments.stats_json`)

```json
{"tool_calls":120,"files_changed":34,"errors":5,"commits":3,
 "todo_first":"0/7","todo_last":"7/7","duration_min":220,"user_turns":4}
```

Every key is always present; numbers are integers; `todo_*` is `""` when no plan exists. `user_turns` is the number of real user messages in the segment (0 for a
 segment closed by idle before any user message); the collector sums it for the session-wide filter (FR-019).
