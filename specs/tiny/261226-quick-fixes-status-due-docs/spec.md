# Tiny Fix: Quick fixes for due output, Markdown status and source docs

**Date**: 2026-12-26
**Type**: fix
**Branch**: fix/quick-fixes-status-due-docs
**Scope**: small

## What

Four small backlog items in one change:

- Issue #52: `memortex due` prints an extra empty line at the end.
- Issue #54: a Markdown file that comes back to the same source is logged as "moved".
- Issue #48: `memortex status` shows `personal` for a Markdown source on a team repository.
- Issue #90: the docs do not describe the internal source fields of `GET /sources` and
  `memortex status`.

## Root Cause

- #52: the `list_due` text ends with a newline, and `printMemoryAnswer`
  (`internal/app/memory_cli.go`) prints it with `Fprintln`, which adds one more.
  `dueCommand` in `internal/app/due_cli.go` passes the text as it is.
- #54: `moveFile` in `internal/collector/markdown/changes.go` always logs
  `markdown file moved` with `from_source` and `to_source`, also when both are the same source.
- #48: `markdownStatus` in `internal/app/status.go` takes the scope only from the folder row
  (`ListScopeFolders`). The scope of the items comes from the folder or from the repository, and
  the status does not read it.
- #90: PR #89 added `internal`, `cards` and `last_write_at` to a source and a new text line for
  an internal source. `docs/openapi.yaml`, `docs/dashboard-api.md` and `docs/setup.md` were not
  updated.

## Context

| File | Role |
|------|------|
| `internal/app/due_cli.go` | Change — print the text with exactly one newline at the end |
| `internal/app/due_cli_test.go` | Change — regression test |
| `internal/collector/markdown/changes.go` | Change — "restored" log line for the same source |
| `internal/collector/markdown/incremental_test.go` | Change — regression test |
| `internal/store/scope.go` | Change — item counts by scope for each source |
| `internal/store/scope_test.go` | Change — test of the counts |
| `internal/app/status.go` | Change — scope of a Markdown source from its items |
| `internal/app/status_markdown_test.go` | Change — regression test |
| `pkg/apiproto/types.go` | Change — comment of the `scope` field (new value `mixed`) |
| `docs/openapi.yaml`, `docs/dashboard-api.md`, `docs/setup.md` | Change — docs for #90 and the `mixed` value |
| `docs/markdown-source.md`, `specs/031-markdown-source/contracts/status-search-mcp.md` | Change — the `mixed` value |

## Requirements

1. `memortex due` text output ends with exactly one newline, as `memortex recent` does. The
   `--json` output does not change. The `list_due` tool text does not change.
2. When a Markdown file comes back to the source and the path that its stored item already has, the collector
   logs `markdown file restored` with `path` (masked) and `source`. A move between two different
   sources keeps the line `markdown file moved` with `from_source` and `to_source`. The store
   calls do not change.
3. The scope of a Markdown source in `memortex status` and in `GET /status` comes from its items:
   - all items are `team` → `team`;
   - all items are `personal` → `personal`;
   - items of both scopes → `mixed`;
   - no items → the scope of the folder row; without a folder row → `personal`.
4. The counts come from one query for all sources (constant SQL, no query per source).
5. `docs/openapi.yaml`, `docs/dashboard-api.md` and `docs/setup.md` describe `internal`, `cards`
   and `last_write_at` of a source, with the rule that `cards` and `last_write_at` are left out
   when the counts are hidden, and show the text line of an internal source in `memortex status`.
   The docs must match the code: `pkg/apiproto/types.go`, `internal/app/status.go` and
   `internal/api/handlers_read.go`.
6. The docs and the contract of feature 031 name the scope value `mixed`.

## Plan

1. Fix the due output with a regression test.
2. Add the "restored" log line with a regression test.
3. Add the item counts by scope for each source to the store, with a test.
4. Use the counts in `markdownStatus`, with a regression test for a team repository that is not
   in `folders` and for a mixed source.
5. Update the docs for the `mixed` value.
6. Update the docs for the internal source fields.

## Out of Scope

- The 20 seconds with `0 files` after a source comes back (second question of #54).
- A `counts_hidden` field for an internal source (issue #91).
- Counts per scope in the status line of a mixed source.
- A changelog entry: the open pull request #121 changes the same changelog block.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
