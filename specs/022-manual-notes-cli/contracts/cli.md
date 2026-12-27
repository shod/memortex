# Contract: Memory CLI Commands

Extends [002 cli](../../002-daemon-runtime/contracts/cli.md). Global flags, exit codes and the
"store not found" message stay.

| Command | Store access | Needs daemon | Mirrors |
|---|---|---|---|
| `note [flags] <text...>` | none (API) | yes | `record_note` |
| `decisions [flags]` | read-only | no | `get_decisions` |
| `recent [flags]` | read-only | no | `recent` |
| `card [--json] <id>` | read-only | no | `get_card` |

## `note`

Flags: `--decision` (type `decision`; default type `note`), `--reason <text>` (only with
`--decision`), `--project <slug>` (default: project of the working folder; none if the folder has no
project), `--tag <word>` (repeatable), `--json`. The text is the remaining arguments joined by spaces.

Output: the `record_note` answer text, or with `--json` the structured answer of
[mcp-tools.md](mcp-tools.md). Exit codes: 0 stored or duplicate; 1 daemon not running, API error or
invalid field (the message names the field and the limit); 2 empty text, `--reason` without
`--decision`, a flag error, or a known flag after the text (flags go before the text; nothing is
stored).

## `decisions`

Flags: `--project <slug>` (default: project of the working folder), `--module <name>`,
`--limit <n>` (default 7, 1-50), `--json`. No project and a folder without a project: usage error,
exit 2, message `decisions: no project; use --project <slug>`.

## `recent`

Flags: `--project <slug>` (default: all projects), `--days <n>` (default 7), `--limit <n>`
(default 8), `--json`.

## `card`

One argument: the card id (a positive number; else exit 2). Flag `--json`.

## Output rules (all read commands)

- Without `--json`: the same text block as the MCP tool, then a newline.
- With `--json`: exactly one JSON value (the MCP structured answer) and a newline; nothing else on
  stdout.
- A tool error (bad limit, unknown project, card not found): its text on stderr, exit 1.
- Errors never go to stdout.

## `search`

Summary in help: `search the cards in the store`. Flags and output unchanged.
