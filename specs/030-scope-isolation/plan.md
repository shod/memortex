# Implementation Plan: Scope Isolation

**Branch**: `030-scope-isolation` | **Date**: 2026-11-27 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/030-scope-isolation/spec.md`

## Summary

Every session, segment, card, entity and link gets a `scope` (`personal` by default, or `team`).
Only the allowlist `sources.yaml` of a settings bundle can make an item `team`, and everything fails
closed: no bundle, a broken bundle or an unknown origin means `personal`.

Approach (see [research.md](research.md)):

- Schema version 8 adds a `scope` column to five tables and four small tables: `scope_repos`
  (known repositories), `item_repos` (repositories of touched files), `scope_changes` (history) and
  `scope_state` (bundle state for `status`).
- A new leaf package `internal/gitrepo` finds the repository root of a path and reads its `origin`
  without the `git` binary. It handles worktrees and submodules.
- A new package `internal/bundle` reads `bundle.yaml` and `sources.yaml` (new dependency
  `go.yaml.in/yaml/v3`) and matches normalized origins against the patterns.
- The Claude Code collector stores **facts** only: the repository of the working folder, the
  repositories of the touched files, and a flag for a touched file outside any repository.
- A `scopeRunner` in the daemon recomputes scope every 2 minutes from facts and the allowlist, in one
  writer transaction, and records each change. New rows start `personal`; only the recompute promotes
  to `team`.
- Search gets a scope filter; CLI `search` gets `--scope`; `status` and `/status` show the bundle
  state and card counts per scope.

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`)

**Primary Dependencies**: standard library; `modernc.org/sqlite` (existing); `go-toml/v2` (existing);
new: `go.yaml.in/yaml/v3` (R4).

**Storage**: SQLite, schema version 7 → 8 (`0008_scope.sql`), forward only.

**Testing**: `go test`, table tests; fixture repositories and bundles in `testdata/`; test-first for
`gitrepo`, `bundle`, the recompute rules and the search filter (constitution VI); a control-set test
for SC-001 / NFR-09; the existing search performance test gets a scope case.

**Target Platform**: Windows 11 (main), macOS arm64, Linux; `CGO_ENABLED=0`.

**Project Type**: Background daemon with CLI (`memortex`).

**Performance Goals**: top-8 search with a scope filter in 100 ms or less on 10,000 cards (NFR-01);
a recompute on 10,000 cards and 100 repositories in 1 s or less; a scope change visible in 5 minutes
or less (2-minute interval).

**Constraints**: fail closed everywhere; no LLM call and no session re-read in the recompute; all
stored and printed bundle and path text passes `internal/redact`; no behavior change without a
bundle (SC-9).

**Scale/Scope**: 2 new packages, 1 new runner, 1 migration, about 6 changed packages (`store`,
`search`, `collector/claudecode`, `config`, `app`, `apiproto`).

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Result |
| --- | --- |
| I. Local-first | Pass. Git data is read from local files; no network call. |
| II. Secrets never cross the boundary | Pass. Repository roots, origins (user part removed first), bundle problems and log lines pass `internal/redact` before the database or the log. Test with a token in an origin URL. |
| III. Cheap by design | Pass. No LLM call is added. The recompute is SQL plus file reads. |
| IV. Single writer | Pass. The collector and the `scopeRunner` run inside the daemon. `status` and CLI `search` read only. Migration 0008 is forward only and keeps all data. |
| V. Quality gates | Pass. New components `gitrepo` and `bundle` are added to `.go-arch-lint.yml` first (human approval, see Complexity Tracking). |
| VI. Test-first | Pass. Origin parsing, pattern rules, recompute rules and the search filter are test-first with fixtures. |
| VII. Spec-driven | Pass. Traceability in spec.md; PRD §5 row 030 already exists. |
| VIII. Simplicity, few dependencies | Pass with a justified dependency: `go.yaml.in/yaml/v3` (R4: line and column for FR-007, reused by 032, MIT/Apache-2.0, maintained by the YAML organization, pure Go). No `go-git`, no `git` binary. |
| IX. Tolerant to input drift | Pass. A broken `.git/config`, a missing repository or a broken bundle never stops the daemon; it gives `personal` and a warning. |
| X. Windows-first | Pass. Path handling uses `filepath`; tests cover backslash paths, drive letters and `gitdir:` with Windows paths. |

**Post-design re-check (after Phase 1)**: pass. The design adds no principle violation. The new
dependency and the two new components need a human decision; they are listed below.

## Project Structure

### Documentation (this feature)

```text
specs/030-scope-isolation/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   ├── bundle-files.md        # config keys, bundle.yaml, sources.yaml, problem format
│   └── cli-status-search.md   # search --scope, status line, /status block, log lines
└── tasks.md                   # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/
├── gitrepo/                    # NEW leaf (stdlib only)
│   ├── root.go                 # FindRoot: walk up, .git folder or file, gitdir, commondir
│   ├── origin.go               # Origin: read [remote "origin"] url from config
│   ├── normalize.go            # NormalizeOrigin: host/path, lower case, no user/port/.git
│   ├── cache.go                # per-folder cache for one sync
│   └── *_test.go               # fixtures in testdata/ (plain, worktree, submodule, no origin)
├── bundle/                     # NEW (yaml)
│   ├── bundle.go               # Load(path, folders) → Snapshot{State, ID, Patterns, Folders, Problems}
│   ├── pattern.go              # ParsePattern, Match
│   ├── problem.go              # Problem{File, Line, Column, Message}
│   └── *_test.go               # fixtures in testdata/
├── store/
│   ├── migrations/0008_scope.sql   # NEW
│   ├── store.go                # CHANGED: SchemaVersion = 8
│   ├── scope.go                # NEW: UpsertScopeRepo, ListScopeRepos, ApplyScope (recompute tx),
│   │                           #      ScopeState, CardCountsByScope
│   ├── collector.go            # CHANGED: FileUpdate.Item gets RepoRoot, Origin, TouchedRoots, TouchedOutside
│   ├── cardresult.go           # CHANGED: card scope from item; entity demotion; link scope
│   ├── graph.go, contradiction.go, outcome.go, syncimport.go  # CHANGED: link scope at insert
│   └── candidates.go           # CHANGED: CandidateQuery.Scope filter
├── search/search.go            # CHANGED: Query.Scope
├── collector/claudecode/
│   ├── build.go, normalize.go  # CHANGED: collect raw cwd root and touched paths
│   ├── scope.go                # NEW: RepoProbe interface; map paths to roots
│   └── collector.go            # CHANGED: Options.Repos RepoProbe
├── config/
│   ├── config.go               # CHANGED: [bundle] path, [bundle.folders]
│   └── template.toml           # CHANGED: commented keys
├── apiproto/types.go           # CHANGED: Status.Scope *ScopeStatus
└── app/
    ├── scope.go                # NEW: scopeRunner (2 min, wake), builds Snapshot, calls store.ApplyScope
    ├── run.go                  # CHANGED: register scopeRunner; wire RepoProbe into the collector
    ├── collectors.go           # CHANGED: pass RepoProbe
    ├── status.go, api.go       # CHANGED: Scope line and block
    ├── cli.go, search.go       # CHANGED: --scope flag
    └── *_test.go

docs/design/schema.sql          # CHANGED: version 8
docs/design/architecture.md     # CHANGED: scope, bundle, gitrepo
docs/prd.md                     # CHANGED: FR-01 names version 8; changelog
.go-arch-lint.yml               # CHANGED: components gitrepo, bundle; collector → (interface only)
go.mod, go.sum                  # CHANGED: go.yaml.in/yaml/v3
```

**Structure Decision**: Two pure packages hold the rules (`gitrepo` for git facts, `bundle` for the
allowlist), so both are table-tested without a daemon. The store owns one recompute transaction that
derives scope from facts. The collector knows only a small `RepoProbe` interface, so it does not
depend on `gitrepo`; `internal/app` wires the real implementation, as it does for other options.

## Complexity Tracking

| Item | Why needed | Needs human approval |
| --- | --- | --- |
| New component `gitrepo` in `.go-arch-lint.yml` (leaf, stdlib only) | The collector (through `app`) and the recompute need the same root and origin rules | Yes (AGENTS.md: a new package gets a component first). Approved 2026-11-27 |
| New component `bundle` (`mayDependOn: []`, vendor `go.yaml.in/yaml/v3`) | The allowlist rules must be pure and reusable by 031, 032, 034 | Yes. Approved 2026-11-27 |
| New dependency `go.yaml.in/yaml/v3` | Line and column in bundle errors (FR-007); more YAML in 032 | Yes (constitution VIII). Approved 2026-11-27 |
| Four new tables and a column on five tables | Scope must be a stored property to be recomputed without re-reading sessions (FR-020) | No (normal migration) |
