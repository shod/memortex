# Data Model: Doctor command

No database table changes. These are in-memory types.

## Status

`OK`, `WARN`, `FAIL`, `SKIP`. Only `FAIL` changes the exit code.

## Result (one check)

| Field | Type | Rule |
| --- | --- | --- |
| `id` | string | Stable identifier, for example `daemon`, `database`, `agent.claude-code.mcp_entry`. Never changes between versions. |
| `name` | string | Short label for the text output. |
| `status` | Status | One of the four values. |
| `message` | string | What the check saw. Redacted. |
| `hint` | string | The fix. Required for `WARN` and `FAIL`. Empty for `OK` and `SKIP`. |
| `duration_ms` | int | Time of the check. |

## Report

| Field | Type | Rule |
| --- | --- | --- |
| `version` | string | memortex version. |
| `results` | []Result | Fixed order (research R10). |
| `summary` | object | Counts for `ok`, `warn`, `fail`, `skip`. |
| `exit_code` | int | 1 when `fail` > 0, else 0. |

## Order of checks and the rules

| # | `id` | Needs | FAIL when | WARN when | SKIP when |
| --- | --- | --- | --- | --- | --- |
| 1 | `daemon` | none | API does not answer with the token | none | none |
| 2 | `database` | none | cannot open, or `user_version` differs from the binary | file missing before first run | none |
| 3 | `agent.<name>.mcp_entry` | none | entry has a missing binary path | no entry for this agent | no agent detected |
| 4 | `agent.<name>.mcp_handshake` | check 3 OK | start, handshake or `tools/list` fails or times out | none | check 3 not OK |
| 5 | `write_probe` | check 1 OK | probe step fails | none | none |
| 6 | `agent.<name>.hook` | none | command does not start, `store not found`, time-out | hook missing | no agent detected |
| 7 | `agent.<name>.retention` | none | none | `cleanupPeriodDays` below 365 or not set | no agent detected |
| 8 | `collector` | check 1 OK | none | no session in 7 days | none |
| 9 | `llm` | `--llm` | Ready or Call fails | none | no `--llm` flag |

When check 1 fails, checks 5 and 8 return `FAIL` with the hint "start the daemon" and do not call the API.

## Agent (package `agents`)

| Field | Type | Meaning |
| --- | --- | --- |
| `Name` | string | `claude-code` |
| `Installed` | bool | Settings folder or `claude` binary found. |
| `MCPEntry` | `{Found bool, Scope string, Command string, Args []string, Source string}` | Where the entry was read. |
| `Hook` | `{Found bool, Command string, Source string}` | The `SessionStart` command with `memortex`. |
| `SettingsPath` | string | Path of `settings.json`. |

## Deps (package `doctor`)

Functions only. The engine never imports the API client, the store or the SDK.

| Function | Used by |
| --- | --- |
| `Status(ctx) (DaemonState, error)` | check 1 |
| `SchemaVersion(ctx) (found, want int, err error)` | check 2 |
| `Agents(ctx) []Agent` | checks 3, 4, 6, 7 |
| `Handshake(ctx, Agent) ([]string, error)` | check 4 (tool names) |
| `Probe(ctx) (ProbeAnswer, error)` | check 5 |
| `RunHook(ctx, command string) (exit int, out string, err error)` | check 6 |
| `Retention(ctx, Agent) string` | check 7 |
| `LastSession(ctx) (time.Time, bool, error)` | check 8 |
| `LLM(ctx) error` | check 9 |
| `Now() time.Time` | check 8 |

## ProbeAnswer (API)

`{ "ok": true, "steps": ["insert", "read", "rollback"] }` or
`{ "ok": false, "failed_step": "insert", "error": "<safe text>" }`. See [contracts/api.md](contracts/api.md).
