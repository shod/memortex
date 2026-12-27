# Plan: Markdown source sync opt-out

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go (module `github.com/shod/memortex`), SQLite store, TOML config
- **Tests**: `go test` next to the code (`*_test.go`); `mise run test`
- **Constraints**: AGENTS.md rules: end-to-end test for the wiring, a test that fails when the
  caller does not use the new setting, no fixed ports, short temp dirs, LF line ends

## Approach

The config keeps a per-source flag. The app turns the flags into a list of source names
(`markdown:<name>`) and passes it in `brainsync.ExportFilter`. The filter drops a card when its
`Source.SourceName` is in the list, before the project check. It uses the same drop path as an
unlisted project, so tombstones, note removal and link cleanup stay correct. One helper builds the
filter, so the runner and the command cannot differ.

## Files

| File | Change |
|------|--------|
| `internal/config/config.go`, `internal/config/markdown.go` | key `sync` |
| `internal/brainsync/export_filter.go` | `ExcludeSources` |
| `internal/app/exchange.go`, `internal/app/exchange_cli.go` | shared filter helper |
| `docs/markdown-source.md`, `docs/setup.md` | docs |
