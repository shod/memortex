# Plan: Quick fixes for due output, Markdown status and source docs

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite; docs in Markdown and OpenAPI YAML
- **Tests**: Go `testing`, next to the code; shared helpers of each package
- **Constraints**: constant SQL (gosec G202); no collected text in logs (masked path only);
  scope checks fail closed; run `mise run md <path>` for each changed Markdown file

## Approach

Each issue gets one task that holds its regression test and its fix; the test is written first.
The scope of a Markdown source is computed from the stored item scopes, because the items already
hold the correct scope from the folder and repository rules. A new value `mixed` is an additive
change of the status contract. The docs task for #90 only describes behavior that the code has.

## Files

| File | Change |
|------|--------|
| `internal/app/due_cli.go` | one newline at the end of the text output |
| `internal/collector/markdown/changes.go` | `markdown file restored` for the same source |
| `internal/store/scope.go` | `ItemScopeCountsBySource` |
| `internal/app/status.go` | scope of a Markdown source from the item counts |
| `docs/*`, `specs/031-markdown-source/contracts/status-search-mcp.md` | docs |
