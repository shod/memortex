# Implementation Plan: Worktree Projects

**Branch**: `016-worktree-projects` | **Date**: 2026-11-10 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/016-worktree-projects/spec.md`

## Summary

A session in a git worktree folder now links to the project of its repository. The project rule of
feature 015 (`store.ProjectFromCwd`) gets a worktree step before the last-folder rule. Two layouts are
built in (Claude Code `.claude\worktrees`, herdr `.herdr\worktrees`). A third layout comes from the new
config key `projects.worktree_roots` (Orca). The match works on path segments, ignores case and the kind
of separator, and accepts a masked worktree name (research R3, R5).

The rule takes one input value, `store.ProjectRules` (home and roots), and returns `store.ProjectRef`
(slug, name, path). `app` builds the rules once and gives them to the collector and to the backfill, so
both use the same rule (FR-009, research R1, R2). No schema change, no new package, no new dependency.

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: standard library; existing `github.com/pelletier/go-toml/v2` for the config.
No new dependency (research R9).

**Storage**: SQLite, tables `projects`, `items`, `cards` as in 015. No migration.

**Testing**: `go test` with table tests and a JSON fixture in `internal/store/testdata/`; config tests with
TOML inputs; store backfill tests on a temporary database

**Target Platform**: Windows (main), Linux (CI); `CGO_ENABLED=0`

**Project Type**: Go daemon with a CLI (`cmd/memortex`)

**Performance Goals**: the rule is a pure function on short strings; the backfill time of 015
(under 5 seconds for about 450 sessions) does not change

**Constraints**: the rule reads no file system and no git (spec Assumptions); every stored path comes from
redacted text (Constitution II); the `.go-arch-lint.yml` layers stay as they are

**Scale/Scope**: about 450 sessions, 3 worktree tools, usually 0–2 configured roots, one user

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | No network calls |
| II. Secrets never cross the boundary | Pass | The cwd and the roots are redacted before the rule; a masked repo gives no project (R5, FR-006) |
| III. Cheap by design | Pass | No LLM call; a deterministic segment match |
| IV. Single writer | Pass | Writers stay the collector in the daemon and the backfill command with the run lock (015 R4) |
| V. Quality gates | Pass | `mise run check` before done; no rule is disabled |
| VI. Test-first | Pass | The rule and the config validation are core logic: fixture tests first |
| VII. Spec-driven, traceable | Pass | `## Traceability` is filled in spec.md |
| VIII. Simplicity, few dependencies | Pass | No new module, no new package, no new abstraction layer |
| IX. Tolerant to input drift | Pass | An unknown layout falls back to the 015 rule; nothing crashes |
| X. Windows-first | Pass | `\` and `/`, drive letters, UNC and case are in the fixture; the absolute check works for Windows paths on Linux CI (R7) |

Post-design re-check (after Phase 1): no violation. The arch rules need no change: `app` already
depends on `config`, `redact` and `store`; `collector` already depends on `store`.

## Project Structure

### Documentation (this feature)

```text
specs/016-worktree-projects/
├── plan.md              # this file
├── research.md          # Phase 0: decisions R1–R9
├── data-model.md        # Phase 1: ProjectRules, ProjectRef, config field
├── quickstart.md        # Phase 1: validation steps
├── contracts/
│   ├── project-rule.md           # rule signature and fixture examples
│   └── worktree-roots-config.md  # TOML key and validation
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/store/
├── projectslug.go            # changed: ProjectRules, ProjectRef, worktree layouts before the 015 rule
├── projectslug_test.go       # changed: new signature; worktree fixture test; 015 fixture keeps its results
├── testdata/
│   ├── project_cwds.json     # unchanged rows (015 cases)
│   └── worktree_cwds.json    # new: worktree cases from contracts/project-rule.md
├── backfill_projects.go      # changed: BackfillOptions.Rules replaces Home; stores ProjectRef.Path
└── backfill_projects_test.go # changed: worktree sessions link to the repo project

internal/config/
├── config.go                 # changed: [projects] worktree_roots, validation, Config.WorktreeRoots
└── config_test.go            # changed: valid, empty, relative and drive-root entries

internal/collector/claudecode/
├── collector.go              # changed: Options.ProjectRules
├── project.go                # changed: new rule call; stores ProjectRef.Path
└── project_test.go           # changed: worktree cwd links to the repo project

internal/app/
├── projectrules.go           # new: build store.ProjectRules from Config (redacted roots, home)
├── projectrules_test.go      # new
├── collectors.go             # changed: pass the rules to claudecode.Options
├── backfill.go               # changed: pass the rules to BackfillOptions
├── backfill_test.go          # changed: new rule signature
└── backfill_search_test.go   # changed: new rule signature
```

**Structure Decision**: No new package. The rule stays in `internal/store/projectslug.go` (a leaf
layer that both writers use). The config key lives with the other keys in `internal/config`. A small
helper in `internal/app` builds the rules once, so the collector and the backfill get the same value.

## Complexity Tracking

No Constitution violation. One API change needs care: `store.ProjectFromCwd` gets a new signature,
and all four callers change in the same task (research R1).
