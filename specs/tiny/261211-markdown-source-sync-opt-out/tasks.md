# Tasks: Markdown source sync opt-out

**Spec**: [spec.md](spec.md)

## Phase 1: Markdown source sync opt-out

- [x] T001 Add the optional key `sync` (default true, strict boolean, problem with line and column) to `[[markdown.sources]]` in `internal/config/config.go` and `internal/config/markdown.go`, with tests in `internal/config/markdown_test.go`
- [x] T002 Add `ExcludeSources []string` to `ExportFilter` and drop the cards of a listed source name (also with an empty project list; links to them removed) in `internal/brainsync/export_filter.go`, with tests in `internal/brainsync/export_filter_test.go`
- [x] T003 Add one helper that builds `brainsync.ExportFilter` from the config (projects plus `markdown:<name>` of every source with `sync = false`) and use it in `internal/app/exchange.go` and `internal/app/exchange_cli.go`
- [x] T004 Add an end-to-end test through the real exchange path (config with a `sync = false` source, a real store card of that source with a listed project, no note file in the sync folder) in `internal/app/exchange_sync_optout_test.go`
- [x] T005 Document the key `sync` in `docs/markdown-source.md` and add one sentence next to `sync.export_projects` in `docs/setup.md`
