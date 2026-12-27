# Contract: Status, API and Client Outputs

All new JSON fields are left out when no switch is off. So the output with no `[collectors]` table
does not change (SC-005).

## Team-only mode

In team-only mode with an allowlist state that is not `ok` (feature 030, FR-025), the entries of
`collectors_off` keep `kind` and `sources`. The fields `sessions`, `segments`, `cards` and `waiting`
are zero. The rule applies to `GET /sources`, `GET /status` and `memortex status`.

## `GET /sources`

- A source of an off kind has `"disabled_by_config": true`. The field `enabled` keeps the value of
  the stored row.
- For such a source, `warnings` is `[]`. `last_sync` keeps the times and the counters. Its `status`
  and `error` are empty.
- The answer gets `collectors_off`:

```json
{
  "sources": [],
  "collectors_off": [
    {"kind": "codex", "sources": 1, "sessions": 12, "segments": 40, "cards": 31, "waiting": 3}
  ]
}
```

## `GET /status`

- The field `collectors_off` has the same form as in `GET /sources`.
- The field `warnings` holds no warning of a source of an off kind.

## `POST /sync`

- The answer gets `off`: the names of the requested sources that did not start because their switch
  is off.
- A request for one off source gives `202` with `started: []`, `busy: []` and `off: ["<name>"]`.
- A request for all sources starts the other sources and lists each off source in `off`.
- While the user pause is on, the answer stays `409 paused`.

## `memortex status`

Text form, in the `sources:` section:

```text
  codex                codex        disabled (config) every 900s, last sync 2026-11-03T10:00:00Z (-)
  stored: 12 sessions, 40 segments, 31 cards, 3 waiting
```

An off kind with no source row gets one line:

```text
  -                    cursor       disabled (config) no source yet
```

The section appears also when the store has no source rows and a switch is off. When the store is
not present, the command prints the off kinds without counts.

JSON form: `sources[].disabled_by_config` and `collectors_off`, as in the API. A source of an off
kind has no `last_status`, no `backfill` and an empty `warnings` list.

## TUI

The status screen shows one row per entry of `collectors_off`:
`<kind>  disabled (config) · <sessions> sessions · <cards> cards · <waiting> waiting`.

## Panel

- The sources page shows the state `disabled (config)` with a neutral badge and the stored counts.
- An off source has no "Sync now" button.
- An off kind with no source row gets its own table row.
- After a sync request that lists names in `off`, the page shows the notice
  "The collector is off in the config. It did not sync."
- The summary page uses the same state word for an off source.

## Tray

After "Sync now" with a not empty `off` list, the tray shows one message:
"Not synced, off in the config: <names>."

## Doctor

| Check | Condition | Result |
|---|---|---|
| retention of Claude Code | `claude_code` off | SKIP, "the collector is off in the config" |
| collector (last session) | `claude_code` and `codex` off | SKIP, "the agent collectors are off in the config" |

## Log

At the start, the daemon writes one info record that lists the off kinds. It writes nothing when all
switches are on.
