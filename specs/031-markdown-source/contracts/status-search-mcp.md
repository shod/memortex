# Contract: Status, Search and MCP Output for Markdown Cards

All text below is masked (`internal/redact`) before it is printed or sent.

## `memortex status`

One block per markdown source, after the Claude Code source lines:

```text
Markdown sources:
  notes      C:\Notes            personal  412 files  3 skipped  1 error  5 stale  checked 14:02
  team-kb    ~/src/team-kb       team      128 files  0 skipped  0 errors 0 stale  checked 14:03
    warning: md_frontmatter: guides/setup.md:3:7: mapping values are not allowed here
```

- The block is absent when no markdown source is configured.
- The scope column is `personal`, `team` or `mixed`. See [Source scope](#source-scope).
- A disabled (removed) source is not listed; its stale cards are in the total stale count.
- Warnings use the kinds below, with the masked relative path and no file text.

## Local API `/status` (`apiproto.Status`)

New optional field `Markdown []MarkdownSourceStatus`:

```json
{
  "name": "notes",
  "root": "C:\\Notes",
  "scope": "personal",
  "files": 412,
  "skipped": 3,
  "errors": 1,
  "stale_cards": 5,
  "last_check_at": "2026-11-28T14:02:11Z",
  "warnings": [{"kind": "md_frontmatter", "message": "guides/setup.md:3:7: ..."}]
}
```

Older clients ignore the field.

## Source scope

The `scope` of a source line and of the JSON field is `personal`, `team` or `mixed`. It comes
from the live (not stale) items of the source:

- All items are `team`: `team`.
- All items are `personal`: `personal`.
- Items of both scopes: `mixed`.
- No live items: the scope of the folder row, or `personal` without one.

A source on a team repository (the `origin` matches `repos` in `sources.yaml`) is `team` also
when its folder is not in `folders`. A source can hold files of several repositories (nested
clones), so it can be `mixed`.

## Warning kinds (`source_warnings.kind`)

| Kind | When | Counter |
| --- | --- | --- |
| `root_missing` | the source path does not exist or is not a folder | — |
| `watch_failed` | the watcher cannot start or lost events | — |
| `md_too_large` | a file is above `max_file_bytes` | skipped |
| `md_not_text` | invalid UTF-8 or a NUL byte | errors |
| `md_read_failed` | a read error; the next pass tries again | errors |
| `md_frontmatter` | the frontmatter block does not close or is invalid YAML | errors |

One row per kind keeps the latest message; the log has one line per file:
`level=WARN msg="markdown file skipped" source=notes kind=md_not_text path=bin/data.md`.

## Search (`search.Query`, CLI, MCP)

| Surface | New input | Default |
| --- | --- | --- |
| `search.Query` | `ExcludeStale bool` | `false` |
| CLI `memortex search` | `--no-stale` | off |
| MCP `search` | `include_stale` (boolean) | `true` |

New output fields of a search result (Go `search.Result`, MCP result item, CLI line):

| Field | Meaning |
| --- | --- |
| `path` | relative file path of a markdown card; empty for other cards |
| `section` | the `##` heading of the segment; empty for a whole file |
| `stale_since` | UTC RFC 3339 when the file went; absent for active cards |

CLI line example: `[stale 2026-11-20] Decision: use SQLite FTS5 — notes:adr/0003.md#Decision`.

## Card view (CLI `memortex card <id>`, MCP `get_card`, API `/cards/{id}`)

New fields for a markdown card: `source` (`markdown:<name>`), `path`, `section`, `stale_since`,
`frontmatter` (object, masked values). Other cards do not change.

## Ranking

`score = bm25 · freshness · importance · feedback · stale`, where `stale = search.stale_pct / 100`
(default 0.30) for a card whose item has `stale_at`, else 1.
