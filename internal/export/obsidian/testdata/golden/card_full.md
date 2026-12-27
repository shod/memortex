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
entities: []
source: "claude-code"
tags:
  - "shodbrain/decision"
---

# Choose FTS5 for search

Use FTS5 for card search.

## Questions

- Which tokenizer fits?
- How to rank results?

## Atoms

- **decision**: Use FTS5 with the unicode61 tokenizer
- **command**: `go test ./...`
- **command**: ``echo `date` ``
- **error**: no such module: fts5
- **fact**: FTS5 ships with the driver

## Source

- Source: claude-code
- Record: session `sess-12`
- Title: Search design
- Location: `/work/scribe`
