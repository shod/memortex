# Contract: Sync folder layout and note format

Decisions: [research.md](../research.md) R6, R7, R8, R11. Base format:
[010 note-format.md](../../010-obsidian-export/contracts/note-format.md).

## Layout

```text
<sync dir>/
├── home-pc--01JCX4ZK8Q2M7N3P5R6S8T9V0W/      # instance folder: <sanitized name>--<instance id>
│   ├── instance.json                         # header (written first, then on a name change)
│   ├── .memortex-export.json               # manifest of the 010 writer
│   ├── .memortex-exchange.lock             # run lock of this instance
│   ├── cards/
│   │   ├── <project folder>/<uid>.md
│   │   └── _no-project/<uid>.md
│   ├── entities/<display name> (<kind>).md   # as in 010; the import does not read them
│   ├── projects/<project name> (project).md  # as in 010; the import does not read them
│   └── tombstones/<uid>.json
└── cloudpc--01JCY0A1B2C3D4E5F6G7H8J9K0/
    └── ...
```

Rules:

- An instance writes only inside its own instance folder (FR-005). It never changes or removes a file in a
  foreign instance folder.
- The import reads only `instance.json`, `cards/**.md` and `tombstones/*.json` of foreign folders.
- Files whose name starts with `.` or `~`, or ends with `.tmp`, are ignored without a warning.
- Every file is written to a temporary file and renamed (010 R6). Line ends are LF; UTF-8 without BOM.

## Header `instance.json`

```json
{
  "format": 1,
  "instance_id": "01JCX4ZK8Q2M7N3P5R6S8T9V0W",
  "name": "home-pc",
  "written_at": "2026-11-13T10:00:00.000Z"
}
```

The folder name must end with `--<instance_id>`. Mismatch, a missing file or a bad file → warning
`bad_header`, the folder is skipped.

## Card note

The body is the 010 card body. The frontmatter is the 010 frontmatter plus the fields marked **new**.
All scalars are JSON-quoted strings, numbers or booleans; lists are lists of JSON-quoted strings.

```markdown
---
shodbrain: card
format: 1                                   # new
uid: "01JCX5A0000000000000000000"            # new
origin: "01JCX4ZK8Q2M7N3P5R6S8T9V0W"         # new
id: 12
type: "decision"
project: "acme-b2c"
project_name: "Acme B2C"                    # new
namespace: "personal"
occurred: 2026-11-10
occurred_at: "2026-11-10T14:03:22.120Z"     # new: full UTC time
importance: 2
pinned: false
title: "Choose FTS5 for search"             # new: the raw title
summary: "Two to four sentences.\nSecond line."   # new: raw text, JSON escapes
keywords_raw: "fts5, search, sqlite"          # new: the stored keywords text
questions_raw: "Why FTS5?\nHow to rank?"     # new: the stored questions text
atoms_json: "[{\"type\":\"decision\",\"text\":\"Use FTS5\"}]"   # new: the stored atom JSON
keywords:
  - "fts5"
  - "search"
  - "sqlite"
entities:
  - "SQLite (tech)"
entity_refs:                                # new: kind:display name
  - "tech:SQLite"
links:                                      # new: manual outgoing links only
  - "fixes 01JCX5B0000000000000000000@01JCX4ZK8Q2M7N3P5R6S8T9V0W"
source: "claude-code"
body_sha256: "<hex SHA-256 of all bytes after the closing --- line>"   # new
tags:
  - "shodbrain/decision"
---

# Choose FTS5 for search
...
```

Rules:

- `id` is the local id on the origin. The import ignores it.
- `project`, `project_name` are absent for a card without a project.
- `links` lists only links with origin `manual` whose source is this card. Format:
  `<relation> <target uid>@<target origin>`. Automatic links are never written (FR-012).
- `body_sha256` covers the body exactly as written. A mismatch means a partial file (R7).
- The import ignores unknown keys (constitution IX) but requires `shodbrain: card`, `format`, `uid`,
  `origin`, `type`, `namespace`, `occurred_at`, `importance`, `pinned`, `title`, `summary`,
  `body_sha256`.

## Tombstone `tombstones/<uid>.json`

```json
{
  "format": 1,
  "origin": "01JCX4ZK8Q2M7N3P5R6S8T9V0W",
  "uid": "01JCX5A0000000000000000000",
  "deleted_at": "2026-11-13T10:05:00.000Z"
}
```

- The origin writes it before it removes the card note (FR-018).
- The origin removes its own tombstones 30 days after `deleted_at`.
- A tombstone wins over a card note with the same `(origin, uid)` in the same folder.

## Import result per file

| Situation | Result | Warning kind |
|-----------|--------|--------------|
| Placeholder (Files On-Demand) | skipped, not opened | `placeholder` |
| Hash mismatch, cut frontmatter | skipped, retried | `partial` |
| Frontmatter does not parse, a required key is missing, a bad value | skipped, retried | `bad_frontmatter` |
| `format` is not known | skipped, retried | `unknown_format` |
| Two notes with one `(origin, uid)` | the later change time wins | `conflict_copy` (for the loser) |
| Card `origin` ≠ folder instance id | skipped | `bad_frontmatter` |
| Outside the project or namespace filter | not written, counted as skipped | none |
| Pair is in `sync_tombstones` | not written | none |
