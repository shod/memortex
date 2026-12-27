# Session start hook

A `SessionStart` hook (a command that Claude Code runs when a session starts) can load the past
decisions of the current project. The hook runs `memortex decisions --limit 10`. Claude Code
adds the output to the session context. The agent starts the work with the decisions already known.

## What the hook does

- `memortex decisions` reads the memortex database in read-only mode. The daemon does not need to run.
- The default project is the project of the working folder. The command prints the same text block as the MCP tool `get_decisions`.
- `--limit 10` asks for up to 10 decisions, in the order of `get_decisions`. The allowed range is 1 to 50.
- Claude Code adds the plain-text standard output of a `SessionStart` hook to the context of Claude.

## Before you start

1. Build the program: `mise run build`.
2. Run the daemon at least once: `memortex run`. The daemon creates the database.
3. Find the full path of the program. On Windows it is `memortex.exe`.
4. While the daemon runs, record at least one decision: `memortex note --decision "<text>"`.

Warning: use the full path of the program in the hook. A relative path can fail in Claude Code.

## Add the hook

1. Open the file `~/.claude/settings.json`. This file applies to all your projects.
2. Add the `hooks` key. If the key exists, add the `SessionStart` entry to it.
3. Use the command form for your system.

Windows. In JSON, write each `\` as `\\`:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          {
            "type": "command",
            "command": "\"C:\\path\\to\\memortex.exe\" decisions --limit 10"
          }
        ]
      }
    ]
  }
}
```

macOS:

```json
{
  "hooks": {
    "SessionStart": [
      {
        "matcher": "startup",
        "hooks": [
          {
            "type": "command",
            "command": "/path/to/memortex decisions --limit 10"
          }
        ]
      }
    ]
  }
}
```

4. Replace the path with your path.
5. Save the file.

The matcher `startup` runs the hook for a new session only. Other matchers exist:

| Matcher | When the hook runs |
| :- | :- |
| `startup` | A new session |
| `resume` | `--resume`, `--continue` or `/resume` |
| `clear` | `/clear` |
| `compact` | Compaction of the context |

To use several matchers, write them with `|`, for example `startup|resume`.

## What happens when the output is empty

The hook never stops the session. The session starts in each case below.

- **No project.** The working folder gives no project (for example the home folder or a disk root),
  and you give no `--project`. The command prints
  `decisions: no project; use --project <slug>` and exits with code 2. The hook adds no context.
- **Unknown project.** Most folders give a project slug from the folder name, also when memortex
  has no project with that slug. The command prints `unknown project "<slug>"; known projects: ...`
  and exits with code 1. The hook adds no context. The error notice shows the names of your
  projects.
- **No decisions.** The project has no decisions. The command prints
  `no recorded decisions for <slug>` and exits with code 0. The hook adds no decision text to the
  context.
- **No store.** The database does not exist. The command prints `store not found: <path>` and
  exits with code 1. The hook adds no context.

Claude Code treats a non-zero exit of a `SessionStart` hook as an error that does not block. It
shows a hook error notice with the error text. The session continues.

To fix a missing store, run `memortex run` once.

## Check the hook

1. Open a terminal in a project folder.
2. Run the command from the hook. Example: `memortex decisions --limit 10`.
3. Check that the output lists your decisions. Exit code 0 means success.
4. Start a new Claude Code session in the same folder.
5. Ask the agent: "Which decisions do you know for this project?"
6. If the agent does not know them, run `claude --debug`. Read the hook lines in the log.

## Related pages

- [MCP setup](mcp-setup.md)
