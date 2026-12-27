# Contract: Command Line

```text
memortex [global flags] <command> [command flags] [args]
```

Global flags (also accepted after the command): `--config`, `--data-dir`, `--log-level`
(see [config.md](config.md)), `-h` / `--help`.

## Commands

| Command | Store access | Takes lock | Output |
|---|---|---|---|
| `run` | read-write | yes | logs to file; text logs to stderr when a console is attached |
| `status [--json]` | read-only (if the store exists) | no (probe only) | report on stdout |
| `search [flags] <query...>` | read-only | no | results on stdout |
| `mcp` | read-only (feature 006) | no | protocol only on stdout; logs to stderr only |
| `version` | none | no | `memortex <version> (<commit>, <build date>)` |
| `install-autostart` | none | no | one line on stdout |
| `uninstall-autostart` | none | no | one line on stdout |

### `run`

After start, the daemon writes a log record with `msg="ready"`. It stops on Ctrl+C, console
close, logoff, shutdown or SIGTERM. A second signal during the stop ends the process with
code 130. "Already running" message (stderr, exit 4):

```text
memortex is already running (pid 1234, since 2026-11-04T09:00:00Z, data D:\brain-data)
```

### `status`

> Note: feature 007 extends this command (API line, pause line, `paused_user` carder state) and
> `run.json`. See
> [`specs/007-local-api/contracts/status-delta.md`](../../007-local-api/contracts/status-delta.md).

Output: aligned `key: value` lines, or JSON (`--json`) with the fields from
[../data-model.md](../data-model.md) "Status report". Exit 0 if running, 5 if not running, 1 on
error. The command never creates the data folder or the store.

### `search`

Flags: `--project <slug>`, `--type <type>`, `--namespace <ns>` (default `personal`),
`--since <YYYY-MM-DD>`, `--until <YYYY-MM-DD>`, `--limit <n>` (default: store setting
`search.top_k`), `--json`. The query is the remaining arguments joined by spaces. Text row:

```text
 1  0.8123  #42  decision  memortex  2026-11-03  SQLite chosen over Postgres
```

JSON: a list of `{rank, score, card_id, title, summary, type, project, occurred_at}`.
Missing store: stderr `store not found: <path>`, exit 1. An empty query is a usage error (exit 2).
Dates: `--since D` means from `D 00:00 UTC`; `--until D` includes the whole day `D` (the end is `D+1 00:00 UTC`, exclusive). A bad date is a usage error (exit 2).

### `mcp`

Until feature 006: stderr `mcp: no tools available yet (feature 006)`, exit 1, empty stdout.

> Note: this stub is replaced. See
> [`specs/006-mcp-server/contracts/cli-mcp.md`](../../006-mcp-server/contracts/cli-mcp.md).

Logging: `mcp` logs to stderr only; the MCP host keeps them. It never opens
`logs/memortex.log`, which only the `run` daemon writes.

### `install-autostart` and `uninstall-autostart`

Windows: a registry value (see [../data-model.md](../data-model.md)) with this data:

```text
"C:\Windows\System32\conhost.exe" --headless "<abs exe path>" run [--config "<p>"] [--data-dir "<p>"]
```

The command writes the overrides only when they were given to `install-autostart`. Output:
`autostart installed: <value name>`, `autostart removed: <value name>` or
`autostart not installed` (exit 0). Other systems: stderr
`autostart: not supported on this platform`, exit 1.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success; `status`: running |
| 1 | general failure |
| 2 | usage error |
| 3 | configuration error |
| 4 | already running |
| 5 | `status`: not running |
| 130 | ended by a second stop signal |
