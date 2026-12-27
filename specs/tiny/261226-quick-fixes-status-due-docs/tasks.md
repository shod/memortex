# Tasks: Quick fixes for due output, Markdown status and source docs

**Spec**: [spec.md](spec.md)

## Phase 1: Quick fixes for due output, Markdown status and source docs

- [x] T001 Add a regression test that the text output of `memortex due` ends with exactly one newline in `internal/app/due_cli_test.go`, then fix it in `internal/app/due_cli.go` (requirement 1)
- [x] T002 Add a regression test for a file that comes back to the same source in `internal/collector/markdown/incremental_test.go`, then log `markdown file restored` in `internal/collector/markdown/changes.go` (requirement 2)
- [x] T003 Add `ItemScopeCountsBySource` (one query, item counts by scope for each source) in `internal/store/scope.go`, with a test in `internal/store/scope_test.go` (requirement 4)
- [x] T004 Add regression tests for a team repository that is not in `folders`, a mixed source and a source without items in `internal/app/status_markdown_test.go`, then compute the scope from the item counts in `internal/app/status.go` and update the field comment in `pkg/apiproto/types.go` (requirement 3)
- [x] T005 Describe the scope value `mixed` in `docs/openapi.yaml`, `docs/markdown-source.md` and `specs/031-markdown-source/contracts/status-search-mcp.md` (requirement 6)
- [x] T006 Describe the internal source fields `internal`, `cards` and `last_write_at` and the status text line in `docs/openapi.yaml`, `docs/dashboard-api.md` and `docs/setup.md` (requirement 5)
