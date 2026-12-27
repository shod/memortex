# Contract: `memortex doctor`

## Synopsis

```text
memortex [global flags] doctor [--json] [--llm]
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `--json` | off | Print one JSON document instead of text. |
| `--llm` | off | Also test the LLM provider. This costs one provider call. |

The command needs the resolved config (like `status`). It reads files and calls the daemon API. It
never changes the agent configuration or a card.

## Exit codes

| Code | When |
| --- | --- |
| 0 | No check is `FAIL` (`WARN` and `SKIP` do not count). |
| 1 | At least one check is `FAIL`. |
| 2 | Bad usage (unknown flag). |
| 3 | The config cannot be resolved (same as other commands). |

## Text output

One line per check, then one summary line. The hint is on the next line, indented, for `WARN` and `FAIL`.

```text
OK    daemon                          running, API answers (v0.2.0)
OK    database                        schema 7 (expected 7)
OK    claude-code: MCP entry          C:\tools\memortex.exe mcp
OK    claude-code: MCP handshake      11 tools
FAIL  write probe                     the daemon refused the write: permission denied
      Fix: check the data folder rights, then restart the daemon (`memortex run`).
WARN  claude-code: session hook       not found in ~/.claude/settings.json
      Fix: see docs/session-start-hook.md (optional).
OK    claude-code: retention          cleanupPeriodDays = 365
OK    collector                       last session 2 hours ago
SKIP  llm provider                    not checked; use --llm
Result: 6 ok, 1 warn, 1 fail, 1 skipped
```

Rules: the status word is padded to 4 characters; no colors when stdout is not a terminal; the text
never contains the token.

## JSON output

```json
{
  "version": "0.2.0",
  "results": [
    {
      "id": "write_probe",
      "name": "write probe",
      "status": "FAIL",
      "message": "the daemon refused the write: permission denied",
      "hint": "check the data folder rights, then restart the daemon (`memortex run`).",
      "duration_ms": 12
    }
  ],
  "summary": { "ok": 6, "warn": 1, "fail": 1, "skip": 1 },
  "exit_code": 1
}
```

`id` values are stable. New checks add new ids. A reader must ignore unknown ids.
