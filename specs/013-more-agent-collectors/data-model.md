# Data Model: Codex Session Collector

**Feature**: [spec.md](spec.md) | **Research**: [research.md](research.md)

No schema change: the store already has every table and the `codex` source kind (research R14).
This document lists the rows the Codex collector writes and the in-memory model it uses.

## Stored rows

### Codex source (`sources`)

| Field | Value |
|---|---|
| `kind` | `codex` |
| `name` | `codex` (default row) |
| `enabled` | `1` for the default row |
| `config_json` | `{}` for the default row; keys in [contracts/source-config.md](contracts/source-config.md) |
| `cursor` | the normalization version, as for Claude Code (rebuild of `pending` segments after a rule change) |

The daemon creates the default row once when no `codex` source exists (FR-002) and never changes an
existing row.

### Tracked file (`source_files`)

Same fields and rules as specs/004 data-model: `path`, `size_bytes`, `mtime`, `byte_offset`,
`open_offset`, `last_line_uuid` (the line id `o<ordinal>`, research R5), `last_line_at`, `state`
(`active`, `idle`, `gone`), `item_id`. A session that is found under two roots (active and archive)
has two rows and one item; the second row is a mirror until the first is gone (research R6).

### Session record (`items`)

| Field | Rule |
|---|---|
| `kind` | `session` |
| `external_id` | `session_meta.payload.id`, else the uuid at the end of the file name |
| `title` | first real user message, redacted, at most 120 characters |
| `url` | the file path of the first file read |
| `project_id` | from the first working folder through `store.ProjectFromCwd` (FR-013); `NULL` for a Codex Desktop chat folder (FR-013a), an excluded folder or an unusable folder; never changed once set |
| `started_at` / `occurred_at` | time of the first and the last line |
| `meta_json` | `cwd`, `cli_version`, `originator`, `client_source`, `gitBranch` (when known), `root`, `cwd_excluded`; every value redacted |

### Segment (`segments`)

Same fields, kinds (`dialog`, `run`), statuses (`open`, `pending`, `skipped`, later statuses of
feature 005) and skip reasons (`too_short`, `excluded`, `commands_only`) as specs/004. `from_uuid` and
`to_uuid` hold line ids. `stats_json` has the same keys (`tool_calls`, `files_changed`, `errors`,
`commits`, `todo_first`, `todo_last`, `duration_min`, `user_turns`).

### Sync run and warnings

`sync_runs` rows as for Claude Code. Warning kinds of a Codex source: `format`, `root_missing`
(only for roots set by hand, research R8), `watch_failed`. No `retention` warning.

## In-memory model

### Parser state (one per pass)

| Field | Set from | Seeded from |
|---|---|---|
| session id | `session_meta.payload.id` | file name uuid |
| cwd | `session_meta.cwd`, `turn_context.cwd`, `CommandExecution.cwd` (URI decoded) | item `meta_json.cwd` |
| version | `session_meta.cli_version` | item `meta_json.cli_version` |
| client | `session_meta.originator`, `session_meta.source` | — |
| item stream seen | any `item_completed` line in this pass | — (legacy message events are ignored after it, research R3) |

### Event mapping

See [contracts/codex-format.md](contracts/codex-format.md) for the full table. Each Codex line gives
zero, one or two `claudecode.Event` values; ids follow research R5.

### State transitions

Unchanged from specs/004: a segment is `open` while its session can grow, becomes `pending` on the
next real user message or after `cc.idle_minutes`, or `skipped` with a reason; a file becomes `gone`
when it disappears from an existing root and `active` again when it comes back.
