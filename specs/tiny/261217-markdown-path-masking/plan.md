# Plan: Keep normal Markdown file names unmasked

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go (version from `mise.toml`), SQLite FTS5
- **Tests**: `go test`, tests next to the code, fixtures in `testdata/`
- **Constraints**: collected text goes through `pkg/redact`; no raw token in logs or warnings;
  short temp dirs (`os.MkdirTemp("", "kb")`) for paths that go through `pkg/redact`

## Approach

Relative paths get their own redactor, `redact.Secrets()`, the same rule set that the collector
already uses for repository keys (`redactKey`). Fixed token rules still mask secrets in names.
As a safety net, `maskPath` adds a stable short hash of the raw path to every path that masking
changes, so no file is skipped and the full and incremental passes agree. Stored rows with the old masked path move to the new path
through the existing hash-based move logic.

## Files

| File | Change |
|------|--------|
| `internal/collector/markdown/collector.go` | `Options.PathRedactor`, `maskPath` with the hash suffix |
| `internal/collector/markdown/changes.go` | use `maskPath` for relative paths |
| `internal/collector/markdown/walk.go` | doc comments of `Candidate` and `markConflicts` |
| `internal/app/markdown.go` | `PathRedactor: redact.Secrets()` |
| `specs/031-markdown-source/research.md` | R5 text |
| `CHANGELOG.md` | `### Fixed` line |
