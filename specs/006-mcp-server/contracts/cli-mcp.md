# Contract: `memortex mcp`

This contract replaces the `mcp` section of
[../../002-daemon-runtime/contracts/cli.md](../../002-daemon-runtime/contracts/cli.md) (the stub).

```text
memortex [--config <p>] [--data-dir <p>] [--log-level <l>] mcp
```

- Serves the MCP protocol over stdin and stdout ([mcp-tools.md](mcp-tools.md)).
- Stdout carries only protocol messages. Logs go to stderr only. The command never opens
  `logs/memortex.log` and never creates the logs folder.
- Opens the store at `config.StorePath(dataDir)` read-only on the first tool call; never migrates,
  never writes. A failed open is retried on the next call.
- Does not take the `run` lock; many `mcp` processes and one `run` can work at the same time.
- Takes no arguments. Extra arguments are a usage error (exit 2).

| Event | Exit code | Stderr |
|---|---|---|
| stdin closed (EOF) | 0 | — |
| interrupt or stop signal | 0 | — |
| configuration error | 3 | `config error: ...` (same as other commands) |
| transport error other than EOF | 1 | `mcp: <error>` |

The exit happens within 2 seconds after EOF or the signal.

## Agent setup (documented in `docs/mcp-setup.md`)

Claude Code:

```text
claude mcp add --scope user brain -- "C:\path\to\memortex.exe" mcp
```

Claude Desktop (`claude_desktop_config.json`):

```json
{ "mcpServers": { "brain": { "command": "C:\\path\\to\\memortex.exe", "args": ["mcp"] } } }
```
