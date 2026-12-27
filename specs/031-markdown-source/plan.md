# Implementation Plan: Markdown Source

**Branch**: `031-markdown-source` | **Date**: 2026-11-28 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/031-markdown-source/spec.md`

## Summary

The daemon indexes `*.md` and `*.txt` files of configured folders and git repositories, as a new
source kind `markdown`. One file is one item; a file of up to 8,000 characters is one segment, a
longer file is split at `##` headings. Cards come from the existing carder and LLM budget.

Approach (see [research.md](research.md)):

- A new collector package `internal/collector/markdown`: file walk with the exclude rules, a pure
  splitter, a frontmatter parser (`yaml.v3`, already a dependency), masking with `internal/redact`, an
  `fsnotify` watcher (already a dependency) and a 120-second full check.
- Change detection by a whole-file hash (no parse for an unchanged file) and by the segment
  `content_hash` (no LLM call for an unchanged section).
- A new store file `docs.go` with one transaction per document update. It diffs segments by hash,
  handles moves (the item keeps its id), deletes (the item gets `stale_at`) and revives.
- Schema version 9 (`0009_markdown.sql`): `items.stale_at`, `items.folder_id`,
  `source_files.file_hash`, a `scope_folders` table, and `'folder'` in `scope_changes.source_kind`.
- The scope runner of feature 030 recomputes folder scope; `itemScopeExpr` gets a markdown branch.
- Search demotes stale cards (`search.stale_pct`, default 30) and can exclude them; results and the
  card view show the path, the section and `stale_since`; `status` shows one line per source.

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`)

**Primary Dependencies**: standard library; existing `github.com/fsnotify/fsnotify`,
`go.yaml.in/yaml/v3`, `modernc.org/sqlite`, `go-toml/v2`. No new module.

**Storage**: SQLite, schema version 8 → 9 (`0009_markdown.sql`), forward only.

**Testing**: `go test`, table tests. Test-first (constitution VI) for the splitter, the frontmatter
parser, the glob rules, the segment diff, the move and stale logic and the scope expression.
Fixtures in `internal/collector/markdown/testdata/` (normal, large, broken frontmatter, binary, CRLF,
BOM, fenced `##`, secrets in text, frontmatter and file names). A watcher test with a temporary
folder; a scope control-set test (SC-006); an LLM call count test with the fake provider (SC-002,
SC-003).

**Target Platform**: Windows 11 (main), macOS arm64, Linux; `CGO_ENABLED=0`.

**Project Type**: Background daemon with CLI (`memortex`).

**Performance Goals**: a full check of 10,000 unchanged files in 2 s or less with 0 reads and 0 LLM
calls (R17); a new file searchable in 5 minutes or less (SC-001); top-8 search in 100 ms or less on
10,000 cards with the stale join (NFR-01).

**Constraints**: all text, frontmatter values and paths masked before the database, an LLM, a log or
an export (constitution II); no crash on bad input (IX); idle daemon below 100 MB and 1% CPU (intent
SC-7); no behavior change without a markdown source (SC-009).

**Scale/Scope**: 1 new collector package, 1 new store file, 1 migration, about 8 changed packages
(`store`, `search`, `queue`, `config`, `app`, `apiproto`, `mcpserver`, `api`).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result |
| --- | --- |
| I. Local-first | Pass. Files are read from local disk; no network call. A deleted file never deletes its card (stale mark). |
| II. Secrets never cross the boundary | Pass. Body, frontmatter keys and values, relative paths and file names pass `internal/redact` once per file before any store, LLM, log or export path (R15). Control-set test for SC-005. |
| III. Cheap by design | Pass. Whole-file hash and segment `content_hash` (FR-46); no LLM call for unchanged text or moves; frontmatter without an LLM; no LLM at search time. |
| IV. Single writer | Pass. The collector runs in the daemon; readers only read. Migration 0009 is forward only; the `scope_changes` rebuild copies all rows. |
| V. Quality gates | Pass. No new architecture component: the package is inside `collector` (R1). |
| VI. Test-first | Pass. Splitter, frontmatter, globs, diff, move and scope rules are test-first with fixtures. |
| VII. Spec-driven | Pass. Traceability in spec.md; PRD §5 row 031 exists. |
| VIII. Simplicity, few dependencies | Pass. No new module (R2). One new store file; no abstraction without a second use. |
| IX. Tolerant to input drift | Pass. Binary, oversized, unreadable files and broken frontmatter give counters and warnings; the walk goes on (R16). |
| X. Windows-first | Pass. Slash paths in the store, `filepath` on disk, junctions skipped, CRLF and BOM handled, case-insensitive globs on Windows; watcher tests on Windows and Linux. |

**Post-design re-check (after Phase 1)**: pass. The design adds no principle violation and needs no
human approval for a new component or module.

## Project Structure

### Documentation (this feature)

```text
specs/031-markdown-source/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── config-markdown.md      # [markdown] and [[markdown.sources]] keys, rules, globs
│   └── status-search-mcp.md    # status block, /status field, warnings, search and card fields
├── checklists/requirements.md
└── tasks.md                    # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── collector/markdown/             # NEW (collector component: store, redact)
│   ├── doc.go
│   ├── config.go                   # ParseConfig(config_json), defaults, glob compile
│   ├── walk.go                     # Walk(root, rules) → candidates; .git, excluded roots, links
│   ├── glob.go                     # slash globs with **, case rule per OS
│   ├── frontmatter.go              # Split frontmatter, decode with yaml.v3, line/column errors
│   ├── split.go                    # Split(body, threshold) → parts (## outside fences, paragraphs)
│   ├── collector.go                # Collector.Sync(mode): diff by stat, hash, mask, apply, moves, stale
│   ├── watcher.go                  # fsnotify on root and subfolders, 2 s debounce, overflow warning
│   ├── probe.go                    # RepoProbe interface (Root, Origin), as in claudecode
│   └── *_test.go, testdata/
├── store/
│   ├── migrations/0009_markdown.sql   # NEW
│   ├── store.go                    # CHANGED: SchemaVersion = 9
│   ├── docs.go                     # NEW: ApplyDocUpdate, MoveDoc, MarkDocsStale, FindDocByHash,
│   │                               #      DocCounters, DisableMarkdownSource
│   ├── items.go                    # CHANGED: item kind "file"; Item.StaleAt
│   ├── sources.go                  # CHANGED: SourceFile.FileHash
│   ├── scope.go                    # CHANGED: scope_folders upsert and targets; markdown branch in
│   │                               #          itemScopeExpr; 'folder' scope changes
│   ├── candidates.go               # CHANGED: StaleAt, path and section in candidates; ExcludeStale
│   └── cardresult.go               # CHANGED: frontmatter tags into keywords for file items
├── queue/pack.go                   # CHANGED: a doc segment is alone in its batch
├── search/search.go, rank.go       # CHANGED: Query.ExcludeStale, stale factor, Result fields
├── config/config.go, template.toml # CHANGED: [markdown], [[markdown.sources]] with positions
├── apiproto/types.go               # CHANGED: Status.Markdown, card and result fields
├── api/handlers_read.go            # CHANGED: card fields
├── mcpserver/                      # CHANGED: include_stale; path, section, stale_since, frontmatter
└── app/
    ├── markdown.go                 # NEW: sync config → source rows, factory, watchers, job adapter
    ├── run.go, collectors.go       # CHANGED: register the markdown kind; start watchers
    ├── scope.go                    # CHANGED: folder targets in computeScope
    ├── status.go                   # CHANGED: "Markdown sources" block
    ├── cli.go, search.go           # CHANGED: --no-stale; card fields
    └── *_test.go

docs/design/schema.sql              # CHANGED: version 9
docs/design/architecture.md         # CHANGED: markdown source
docs/prd.md                         # CHANGED: FR-01 names version 9; changelog
```

**Structure Decision**: The collector holds all file rules as pure functions (walk rules, globs,
split, frontmatter), so they are table-tested without a daemon. The store owns one transaction per
document change, so segments and cards never go out of step. `internal/app` wires the config, the
repository probe, the watcher and the scope runner, as it does for Claude Code.

## Complexity Tracking

| Item | Why needed | Needs human approval |
| --- | --- | --- |
| A new store file `docs.go` next to `collector.go` | Documents need a segment diff that deletes carded sections and their cards; the session path (`ApplyFileUpdate`) must not change (R10) | No |
| A table rebuild of `scope_changes` in migration 0009 | SQLite cannot change a CHECK constraint in place; the table is small | No (normal migration) |
| One doc segment per batch in the queue pack | Cards of a removed section can be deleted by batch without touching kept sections (R11) | No |
