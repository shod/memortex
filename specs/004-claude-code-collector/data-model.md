# Data Model: Claude Code Session Collector

**Feature**: `004-claude-code-collector` | **Date**: 2026-11-05

The tables come from schema version 1 (`internal/store/migrations/0001_init.sql`). This feature adds
migration `0002_collector.sql` (schema version 2). Only the fields this feature reads or writes are
listed.

## Migration 0002 (forward-only)

| Change | Purpose |
|---|---|
| `source_files.open_offset INTEGER NOT NULL DEFAULT 0` | Byte position of the first line of the open segment (research R4) |
| `sync_runs.segments_new INTEGER NOT NULL DEFAULT 0` | New segments in the run (FR-026) |
| `sync_runs.segments_skipped INTEGER NOT NULL DEFAULT 0` | Segments closed as `skipped` in the run (FR-026) |
| `sync_runs.lines_total INTEGER NOT NULL DEFAULT 0` | Lines read in the run (FR-023) |
| `sync_runs.parse_errors INTEGER NOT NULL DEFAULT 0` | Lines that are not valid JSON or too long (FR-022) |
| new table `source_warnings` | Active warnings per source (FR-023, FR-024, FR-025) |

```text
source_warnings
  id          INTEGER PRIMARY KEY
  source_id   INTEGER NOT NULL REFERENCES sources(id) ON DELETE CASCADE
  kind        TEXT NOT NULL      -- format | retention | root_missing | watch_failed
  message     TEXT NOT NULL      -- safe text: no collected text, may hold a root path
  raised_at   TEXT NOT NULL
  UNIQUE (source_id, kind)
```

The store keeps the allowed values in Go: segment status gets `open`; warning kinds as above.

## Entities

### Source (`sources`, kind `claude_code`)

- `name` `claude-code` for the default row (research R10).
- `config_json`: see [contracts/source-config.md](contracts/source-config.md).
- `sync_interval_s`: timer interval of the full scan (default 900).

### Tracked file (`source_files`)

| Field | Rule |
|---|---|
| `path` | Absolute path of the `.jsonl` file; unique per source |
| `size_bytes`, `mtime` | Values at the last process; `mtime` NULL = discovered, not processed yet (R9) |
| `byte_offset` | Always right after a `\n`; never inside a line |
| `open_offset` | ≤ `byte_offset`; start of the open segment, or = `byte_offset` when no segment is open |
| `last_line_uuid`, `last_line_at` | uuid and timestamp of the last complete line |
| `item_id` | The session record of this file |
| `state` | `active` → `gone` when the file is missing; `gone` → `active` when it appears again |

### Session record (`items`, kind `session`)

| Field | Rule |
|---|---|
| `external_id` | `sessionId` of the lines; the file name without `.jsonl` when missing. Unique per source, so two roots with one session share one record |
| `project_id` | Longest prefix match of the normalized cwd on `projects.local_path` (R12); NULL when no match |
| `title` | First real user message, redacted, cut to 120 runes |
| `url` | Absolute file path |
| `meta_json` | `{"cwd","gitBranch","cli_version","root"}`, string values redacted |
| `started_at` / `occurred_at` | Timestamp of the first / last line of the session |

### Segment (`segments`)

| Field | Rule |
|---|---|
| `seq` | 1, 2, 3 … per item; never reused; a rebuild keeps the number |
| `kind` | `dialog` or `run` (FR-016); decided at close; an open segment has the kind of its current numbers |
| `from_uuid` / `to_uuid` | uuid of the first / last line of the segment |
| `started_at` / `ended_at` | Timestamps of the first / last line |
| `text` | Redacted text: dialog lines or run digest, see [contracts/segment-text.md](contracts/segment-text.md) |
| `text_chars` | Rune count of `text` |
| `stats_json` | `{"tool_calls","files_changed","errors","commits","todo_first","todo_last","duration_min"}` |
| `content_hash` | Hex SHA-256 of `text` |
| `redactions` | `redact.Result.Total` of the text |
| `status`, `skip_reason` | See the state machine below |

### Sync run (`sync_runs`)

The scheduler opens and closes the row (feature 002). This feature fills `items_seen`, `items_new`,
`items_updated` and the four new counters through the job result.

### Warning (`source_warnings`)

Upsert on raise, delete when the condition is gone in a later run (for example the retention value is
fixed, or a later run is below 20% bad lines).

## Segment state machine

```text
            (first line read)
                  │
                  ▼
               ┌──────┐   next user message, or idle ≥ cc.idle_minutes
               │ open │ ───────────────────────────────────────────────┐
               └──────┘                                                │
                  │ rebuild (truncate, new normalization): delete,    ▼
                  │ build again                      ┌───────────────────────────┐
                  ▼                                  │ filters (FR-019) at close │
               (gone)                                └───────────────────────────┘
                                                        │                  │
                                                        ▼                  ▼
                                                   ┌─────────┐       ┌─────────┐
                                                   │ pending │       │ skipped │ (final)
                                                   └─────────┘       └─────────┘
                                                        │ feature 005: processing → carded | failed
```

- This feature writes only `open`, `pending` and `skipped`.
- A rebuild may delete only `open` and `pending` rows.
- `skipped` reasons: `too_short`, `excluded`, `commands_only`.

## Tracked file state machine

```text
(discovered: mtime NULL) ──process──▶ active ──file missing──▶ gone ──file back──▶ active
```

`gone` never deletes items, segments or cards (FR-005).
