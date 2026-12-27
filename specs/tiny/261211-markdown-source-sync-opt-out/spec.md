# Tiny Fix: Markdown source sync opt-out

**Date**: 2026-12-11
**Type**: feat
**Branch**: feat/markdown-source-sync-opt-out
**Scope**: small

## What

A `[[markdown.sources]]` entry gets a new optional key `sync` (boolean, default `true`).
With `sync = false`, the sync export never writes the cards of that source to the sync folder.
Today the export filter checks only the project slug (`sync.export_projects`). The carder sets the
project of a Markdown card from the LLM project hint, so the cards of a private spec folder can get
a listed project and leave the machine.

## Context

| File | Role |
|------|------|
| `internal/config/config.go` | Change — `MarkdownSource` gets the field `Sync bool` |
| `internal/config/markdown.go` | Change — parse and check the key `sync` |
| `internal/brainsync/export_filter.go` | Change — `ExportFilter` gets `ExcludeSources []string` |
| `internal/app/exchange.go` | Change — build the export filter from the config (one helper) |
| `internal/app/exchange_cli.go` | Change — use the same helper |
| `internal/app/markdown.go` | Context — the source name is `markdown:` + the entry name |
| `internal/store/export.go` | Context — `ExportCard.Source.SourceName` holds the source name |
| `docs/markdown-source.md` | Change — document the key |
| `docs/setup.md` | Change — one line next to `sync.export_projects` |

## Requirements

1. `sync` is optional. A missing key means `true`. The current behavior does not change.
2. A value that is not a boolean is a config problem with the file, the line and the column,
   like the other keys of the entry. The entry is then disabled, as for the other bad keys.
3. With `sync = false`, the export drops every card whose source name is `markdown:<name>`.
   This applies also when the card has a project in `sync.export_projects`, and also when
   `sync.export_projects` is empty (no project limit).
4. A dropped card gets no tombstone. Its note, if an earlier export wrote it, is removed and
   counted as filtered out, as for a card of an unlisted project. Links to a dropped card are
   removed from the kept cards.
5. The daemon exchange runner and the `memortex exchange` command use the same filter.
6. The import side does not change.

## Plan

1. Add the key to the config, with tests for: missing (true), `false`, and a wrong type.
2. Add `ExcludeSources` to `brainsync.ExportFilter` and apply it, with unit tests.
3. Add one helper in `internal/app` that builds `brainsync.ExportFilter` from `config.Config`.
   Use it in the exchange runner and in the exchange command.
4. Add one end-to-end test: config with a `sync = false` source → a real store with a card of
   that source and a listed project → the real exchange path → no note file for that card. The
   test fails when the caller does not pass the excluded sources.
5. Document the key in `docs/markdown-source.md` and `docs/setup.md`.

## Out of Scope

- The filter text in the panel and the TUI.
- Other source kinds (Claude Code, Codex).
- The import filter.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
