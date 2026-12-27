# Contract: Codex lines → events → segment text

Input format: [research.md](../research.md) R2. Event model: `claudecode.Event` and
`claudecode.Block` (specs/004). Segment text rules: specs/004
[contracts/segment-text.md](../../004-claude-code-collector/contracts/segment-text.md); this contract
lists only what is Codex-specific.

## Line classes

| Line | Class | Events |
|---|---|---|
| not JSON, over the line limit, cut | parse error | — |
| JSON without `type`, unknown top-level `type` | unrecognized | — |
| `session_meta`, `turn_context` | ignored | — (parser state only) |
| `response_item` (any payload) | ignored | — |
| `world_state`, `token_usage_record` | ignored | — |
| `event_msg` `task_started`, `task_complete`, `token_count`, `thread_settings_applied`, unknown types | ignored | — |
| `event_msg` `item_completed` | OK | by item type, below |
| `event_msg` legacy types (`user_message`, `agent_message`, `exec_command_end`, `patch_apply_end`, `plan_update`) | OK | by type, below; message types are ignored after an `item_completed` line of the session, also in a later pass (`ParserSeed.ItemStream`, research R3) |

Ignored lines never count toward the format warning; parse errors and unrecognized lines do
(research R13).

## Items → events

| Item | Events | Segment text |
|---|---|---|
| `UserMessage` / `user_message` | `user` + `text` | `USER: <text>`; starts a segment. Ignored when the text starts with `<environment_context>`, `<user_instructions>`, `<turn_aborted>` or `# AGENTS.md instructions` |
| `AgentMessage` / `agent_message` | `assistant` + `text` | `ASSISTANT: <text>` (commentary and final answer alike) |
| `CommandExecution` / `exec_command_end` | `assistant` + `tool_use Bash`, `user` + `tool_result` | `[Bash: <command, 160 chars>]`; on `exit_code != 0` also `TOOL ERROR: <last 20 lines of output>` |
| `FileChange` / `patch_apply_end`, `add` or `update` | `assistant` + `tool_use Edit` per path | `[Edit <path relative to cwd>]` |
| `FileChange` / `patch_apply_end`, `delete` | `assistant` + `tool_use Delete` (label = path) | `[Delete: <path relative to cwd>]` |
| `FileChange` with `status` not `completed`, `patch_apply_end` with `success = false` | adds `user` + `tool_result` error | `TOOL ERROR: <last 20 lines of stderr>` |
| `Extension` `web.search` | `assistant` + `tool_use WebSearch` (label = query) | `[WebSearch: <query>]` |
| other `Extension` kinds, unknown item types | `assistant` + `tool_use <type or kind>` | `[<type or kind>]` |
| `plan_update` | `assistant` + `tool_use TodoWrite` | `[TodoWrite: <done>/<total> done]` |
| `Reasoning` | — | — |

Rules:

- Compaction: no compaction item has been seen in a real sample. An item named like a compaction
  follows the unknown-item row (generic marker); the collector never invents summary text. When a
  real sample (task T041) shows the shape, add a row here with the summary text mapped as a
  summary line, and a case to the mapping tests.
- The command string: the script of `[<shell>, -Command|-c|/c, <script>]` for a known shell, else
  the argv joined with spaces (research R12).
- `CommandExecution.cwd` is a `file:///` URI; it is decoded to a local path before it updates the
  parser state.
- The new content and the diff of a file change never go into an event (FR-015, constitution II).
- A `git commit` in a command counts one commit; the digest takes its `-m` message (specs/004).
- Event ids: `o<ordinal>`, `o<ordinal>#2` for the second event of a line, `b<offset>` without an
  `ordinal` (research R5).

## Session meta

| Item meta key | Source |
|---|---|
| `cwd` | first working folder of the session (redacted) |
| `cli_version` | `session_meta.cli_version` |
| `originator` | `session_meta.originator` (for example `Codex Desktop`, `codex_exec`) |
| `client_source` | `session_meta.source` (for example `vscode`, `cli`, `exec`) |
| `gitBranch` | `session_meta.git.branch` when present |
| `root` | the configured root that holds the file |
| `cwd_excluded` | the exclusion decision, sticky (specs/004) |
| `item_stream` | `true` once the session has an `item_completed` line, sticky (research R3) |
