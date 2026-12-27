# Implementation Plan: Automatic Projects

**Branch**: `015-auto-projects` | **Date**: 2026-11-09 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `/specs/015-auto-projects/spec.md`

## Summary

The collector now creates a project for every session folder and links the session to it. A new
daemon command, `backfill-projects`, does the same for the data already in the database and
links the old cards. The slug is the last folder name in lower case. The slug alone decides
identity: the same slug from any path is one project (research R1, R2).

The work has four small parts: a pure slug function, a "find or create" store method, a change in
the collector to use them, and a backfill in the store with a CLI command. No schema change is
needed. The search index does not hold the project, so it needs no rebuild (R5).

## Technical Context

**Language/Version**: Go (version pinned in `mise.toml`)

**Primary Dependencies**: standard library, `modernc.org/sqlite` (already used); no new dependency

**Storage**: SQLite. Tables `projects`, `items`, `cards` already exist. No migration (R6).

**Testing**: `go test` with table tests and fixtures in `testdata/`; store tests on a temporary database

**Target Platform**: Windows (main), Linux (CI); `CGO_ENABLED=0`

**Project Type**: Go daemon with a CLI (`cmd/memortex`)

**Performance Goals**: the backfill of 444 sessions and 1385 cards finishes in under 5 seconds

**Constraints**: only the daemon writes to the database (Constitution IV); every stored path passes
`internal/redact` (Constitution II); `.go-arch-lint.yml` layers stay as they are

**Scale/Scope**: about 450 sessions, about 25 projects, one user

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | Note |
|-----------|--------|------|
| I. Local-first | Pass | No network calls |
| II. Secrets never cross the boundary | Pass | Slug and name come from the redacted cwd (R3, FR-011) |
| III. Cheap by design | Pass | No LLM call; deterministic code |
| IV. Single writer | Pass | The collector runs in the daemon. The backfill command refuses to run while the daemon runs (R4) |
| V. Quality gates | Pass | `mise run check` before done; no rule is disabled |
| VI. Test-first | Pass | The slug function and the backfill are core logic: tests with fixtures first |
| VII. Spec-driven, traceable | Pass | `## Traceability` is filled |

Post-design re-check (after Phase 1): no violation. No new package and no new layer dependency.

## Project Structure

### Documentation (this feature)

```text
specs/015-auto-projects/
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   └── backfill-projects-cli.md
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
internal/store/
├── projectslug.go            # new: ProjectFromCwd (pure function)
├── projectslug_test.go       # new: table tests
├── projects.go               # changed: EnsureProject (insert if missing, never overwrite)
├── projects_test.go          # changed
├── backfill_projects.go      # new: BackfillProjects, backup, report
├── backfill_projects_test.go # new
└── testdata/                 # new fixtures: cwd list

internal/collector/claudecode/
├── project.go                # changed: slug-based resolve replaces local_path prefix match
├── build.go                  # changed: resolve before buildItem; redact first
├── collector.go              # changed: run state keeps a slug -> ID map
└── project_test.go           # changed

internal/app/
├── cli.go                    # changed: register the command
├── backfill.go               # new: backfillProjectsCommand
└── backfill_test.go          # new
```

**Structure Decision**: No new package. The pure function and both writers live in `internal/store`
(a leaf layer, allowed to be used by `collector` and `app`). The collector keeps its own file
for the lookup rule. The CLI command sits next to the other commands in `internal/app`.

## Complexity Tracking

No Constitution violation. One behavior change needs a human check: the collector stops matching
by `local_path` prefix (R2). It replaces the rule of feature 004 (R12 there). See research R2.
