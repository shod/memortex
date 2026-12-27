# Data Model: Config Switch for Agent Session Collectors

No database schema change. No migration. No stored row changes when a switch changes.

## Collector switch (config)

| Field | TOML key | Type | Default | Rule |
|---|---|---|---|---|
| Claude Code | `collectors.claude_code` | boolean | `true` | other type: start error |
| Codex | `collectors.codex` | boolean | `true` | other type: start error |
| Cursor | `collectors.cursor` | boolean | `true` | accepted; no collector yet |
| other key | `collectors.<name>` | any | - | one warning per key; start goes on |

### Resolved form

- `Config.Collectors` holds `ClaudeCodeOff`, `CodexOff` and `CursorOff`. The zero value means all
  on.
- `Collectors.Off(kind)` is true only for a known kind with its switch off.
- `Collectors.OffKinds()` gives the off kinds in the fixed order `claude_code`, `codex`, `cursor`.
- `Config.CollectorProblems` lists the unknown keys with their file positions.

## Effective collector state

A collector runs only when both conditions are true (FR-012).

| Switch | `sources.enabled` | Runs | Shown state |
|---|---|---|---|
| on | 1 | yes | `enabled` |
| on | 0 | no | `disabled` |
| off | 1 | no | `disabled (config)` |
| off | 0 | no | `disabled (config)` |
| off | no source row | no, and no default row | `disabled (config)` in `collectors_off` |

### Transitions

A switch changes only at a daemon start.

- **On to off**: no watcher, no run. Rows, read positions, warnings and queue rows stay.
- **Off to on**: the default source is created if it does not exist. The next run reads from the
  saved positions. Waiting segments go to the card generator by the usual queue rules.

## Queue selection

`NextBatch` ignores a segment when the kind of its source is in the off list. This applies to:

1. a requeued batch (`pending` with `batch_id`),
2. a due retry batch (`failed`),
3. a new batch (`pending` without `batch_id`).

## Off collector summary (read model)

One entry per off kind. It is computed on each status read and is not stored.

| Field | Meaning |
|---|---|
| `kind` | `claude_code`, `codex` or `cursor` |
| `sources` | number of source rows of this kind |
| `sessions` | stored items of these sources |
| `segments` | stored segments of these items |
| `cards` | stored cards of these items |
| `waiting` | segments that the card generator would take if the switch were on |

`waiting` counts `pending` segments and `failed` segments that still have a next attempt.
