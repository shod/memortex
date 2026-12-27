# Contract delta: `status` command, `run.json`, `config.toml`

Changes to the contracts of feature 002 (`specs/002-daemon-runtime/contracts/cli.md`,
`config.md`). Everything else stays the same.

## `config.toml`

| Key | Type | Default | Rule |
|---|---|---|---|
| `api_port` | int | `47821` | `0` (API off) or 1024–65535; other values → config error with line and column |

## `run.json`

- New optional field `api_addr` (string, `127.0.0.1:<port>`), written after the API listens.

## `memortex status`

Text form, new lines after the carder line:

```text
API:        on 127.0.0.1:47821
Paused:     no
```

Other values: `API: off (api_port = 0)`, `API: failed (port_in_use)`, `Paused: yes (since <time>)`.
When the daemon is not running: `API: -`.
The `<time>` comes from the internal setting `daemon.paused_since` (RFC 3339, UTC); the daemon writes it with `daemon.paused` in one transaction.

JSON form, new fields:

```json
"api": {"state": "on", "addr": "127.0.0.1:47821"},
"paused": false
```

`api.state` ∈ `on`, `off`, `failed`; `api.reason` present only for `failed`. The carder state can
now also be `paused_user`.
