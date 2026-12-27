# Contract: Note format and folder layout

## Folder layout

```text
<obsidian_dir>/
├── .memortex-export.json        # manifest (research R3)
├── .memortex-export.lock        # lock file (research R11)
├── cards/
│   ├── <project folder>/          # project slug after the name rules (R7)
│   │   └── <title> (c<id>).md
│   └── _no-project/
│       └── <title> (c<id>).md
├── entities/
│   └── <display name> (<kind>).md
└── projects/
    └── <project name> (project).md
```

Names follow research R7. All text is redacted before naming and rendering (R8). Line ends are LF.
The file is UTF-8 without BOM.

## Card note

```markdown
---
shodbrain: card
id: 12
type: "decision"
project: "scribe"
namespace: "personal"
occurred: 2026-11-10
importance: 2
pinned: false
keywords:
  - "fts5"
  - "search"
entities:
  - "SQLite (tech)"
  - "FTS5 (tech)"
source: "claude-code"
tags:
  - "shodbrain/decision"
---

# Choose FTS5 for search

Project: [[scribe (project)|scribe]]

<summary text>

## Questions

- <question 1>
- <question 2>

## Atoms

- **decision**: <text>
- **command**: `<text>`
- **error**: <text>
- **fact**: <text>

## Related

- [[Fix FTS5 prefix query (c15)|Fix FTS5 prefix query]] — fixes
- [[Old search plan (c3)|Old search plan]] — supersedes (incoming)

## Entities

- [[SQLite (tech)|SQLite]]
- [[FTS5 (tech)|FTS5]]

## Source

- Source: claude-code
- Record: session `<record id>`
- Title: <record title>
- Location: `<location>`
```

Rules:

- `shodbrain`, `id`, `type`, `namespace`, `occurred`, `importance`, `pinned`, `tags` are always present.
  `project` is absent for a card without a project. Empty lists are written as `[]`.
- `occurred` is the UTC date `YYYY-MM-DD` (an Obsidian date property).
- Keywords and questions are split on commas or new lines as stored; empty parts are dropped.
- A section with no rows (`Questions`, `Atoms`, `Related`, `Entities`) is left out. `Source` lines with
  an empty value are left out.
- `Related` lists every link in both directions (FR-005), sorted by relation, then by title. An incoming
  link adds `(incoming)`.
- A `command` atom is in inline code; a backtick inside it makes the writer use a double-backtick span.
- The body never holds raw HTML from the card; `<` and `>` stay as text (Obsidian shows them as text in
  list items).

## Entity note

```markdown
---
shodbrain: entity
id: 42
kind: "tech"
name: "SQLite"
tags:
  - "shodbrain/entity/tech"
---

# SQLite

Kind: tech
```

The entity note lists no cards: Obsidian shows them as backlinks. So a new card does not rewrite the
entity notes it links to (spec SC-003).

## Project note

```markdown
---
shodbrain: project
id: 3
slug: "scribe"
namespace: "personal"
tags:
  - "shodbrain/project"
---

# scribe
```

## Link rules

- Every link is `[[<LinkName>|<display text>]]`. `LinkName` is the file name without `.md`.
- The display text has `|`, `[`, `]` replaced by a space.
- Every link target is a note in the same run (FR-008). A card note links only to notes of cards,
  entities and projects in the snapshot.
