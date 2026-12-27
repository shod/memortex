# Contract: Config, CLI and Local API

**Feature**: `034-scope-mcp-profiles` | **Spec**: [../spec.md](../spec.md)

## `config.toml`

```toml
[instance]
mode = "normal"          # normal | team-only; default normal

[mcp]
default_scope = "all"    # personal | team | all; default all

[mcp.profiles.docs-writer]
max_scope = "team"       # required
default_scope = "team"   # required; a subset of max_scope
```

Rules:

- All keys are optional. A config without them behaves as before this feature (SC-004).
- An unknown key under `[mcp]` or `[mcp.profiles.<name>]` is an error with file, line and column.
- The profile name `default` is reserved.
- An invalid value is an error with file, line and column. For `[instance] mode` and
  `[mcp] default_scope`, the config does not load. For a profile, only that profile is invalid
  (see `memortex mcp`).

## `memortex mcp`

```text
memortex mcp [--profile <name>]
```

- No `--profile`: the built-in profile `default`.
- An unknown or invalid profile: exit code 2, stderr `mcp: profile "<name>": <problem>`, no tool is
  served (FR-011).
- A name that fails the name rule (1-40 characters of `a-z`, `0-9`, `_`, `-`) gives the fixed message
  `mcp: profile name is not valid` (exit code 2). The message does not repeat the name.
- An undefined name gives `mcp: profile "<name>": not defined in config`.
- The "MCP usage log" is the usage reports that the server sends to the daemon (card ids only), the
  failure reports, the server log lines and stderr. The chosen profile name goes to the session log
  line `mcp session` (debug level), never the arguments of calls.

## `memortex status`

- The scope block shows `mode: team-only` when it is set.
- In `team-only` mode it also shows the number of `scope_deletions` rows of the last 7 days.

## Daemon start in `team-only` mode

- When the database holds any `personal` row: exit code 2, message
  `team-only mode needs a database with team items only; set a new data folder (--data-dir)`
  (FR-023).

## Local API

### `GET /status` additions

```json
{
  "scope": {
    "mode": "team-only",
    "items": { "personal": 0, "team": 412 }
  }
}
```

Old clients ignore the new fields.

### Write endpoints in `team-only` mode

`POST` endpoints for notes, outcomes and the card exchange import return:

```json
{ "error": { "code": "team_only", "message": "this instance holds team knowledge only" } }
```

with HTTP status `403`. Nothing is stored.

## Tray tooltip

With a bundle (`scope.state` is not `none`), the tooltip has one more line:

```text
Scope: team 412 · personal 0 · allowlist ok (read 14:02)
```

- `allowlist ok` / `allowlist invalid` / `allowlist missing`.
- In `team-only` mode the line starts with `Team-only.`
- `scope.state = invalid` puts the icon in the warning state (FR-032). In `team-only` mode,
  `scope.state = none` (a missing allowlist) does the same, with the cause line `allowlist missing`.
- With `scope.state = none` and a normal instance, there is no scope line.
