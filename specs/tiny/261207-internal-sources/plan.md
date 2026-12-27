# Plan: Show internal sources apart from collectors

**Spec**: [spec.md](spec.md) · **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, SQLite (FTS5), `html/template` + htmx panel
- **Tests**: `go test` next to the code; panel goldens in `internal/panel/testdata/` (`-update`)
- **Constraints**: `AGENTS.md` — constant SQL (no string concatenation), `ctx` down the call
  chain, fail closed when scope hides items, short temp dirs, shared test helpers, no migration change

## Approach

One store function decides "internal" by kind and name, so API, panel and status agree. A second
store read gives the card count and the newest `items.updated_at` per internal source. The API
sends three new optional fields; the panel and `memortex status` use them and hide the interval,
`never synced` and **Sync now** for internal sources. Old clients keep working: `interval_s` stays.

## Files

| File | Change |
|------|--------|
| `internal/store/internalsources.go` | new: `IsInternalSource`, `InternalSourceWrites` |
| `internal/apiproto/types.go` | `Source.Internal`, `Source.Cards`, `Source.LastWriteAt` |
| `internal/api/handlers_read.go` | fill the fields; hide counts when `hidesAll` |
| `internal/panel/page_sources.go`, `web/templates/sources.html` | "Internal sources" panel |
| `internal/panel/web/templates/summary.html` | summary row of an internal source |
| `internal/app/status.go` | `SourceStatus` fields, `sourcesLines` text |
| `docs/design/panel-visual.md` | sources page layout |
