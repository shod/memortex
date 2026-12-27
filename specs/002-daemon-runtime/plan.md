# Implementation Plan: Daemon Runtime

**Branch**: `002-daemon-runtime` | **Date**: 2026-11-04 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/002-daemon-runtime/spec.md`

## Summary

Turn `cmd/memortex` into the real daemon. It gets seven commands (`run`, `status`, `search`,
`mcp`, `version`, `install-autostart`, `uninstall-autostart`). It also gets start-up configuration
from TOML with flag and environment overrides, and standard per-user paths. An OS file lock keeps
one writer per data folder. A clean stop recovers `processing` segments, and the same recovery
runs at start. Logs are JSON with size rotation and a secret guard. A per-user autostart in the
HKCU Run key starts the daemon through a headless console. A scheduler runs source sync jobs at
their intervals with "skip if busy", one run after sleep, and "sync now" requests. Details:
[research.md](research.md).

## Technical Context

**Language/Version**: Go 1.27 (pinned in `mise.toml`)

**Primary Dependencies**: standard library (`flag`, `log/slog`, `os/signal`, `context`);
`github.com/pelletier/go-toml/v2` (new, R2); `golang.org/x/sys` (indirect → direct: `windows`,
`windows/registry`, `unix`, R4/R5); existing `internal/store` and `internal/search`

**Storage**: the feature 001 SQLite store; no schema change; new store methods (R10)

**Testing**: `go test`; table tests; fake clock for the scheduler; a subprocess test that builds
and runs the binary for lock, signals, exit codes and logs; registry tests on Windows only
(build tag), with a unique test value name

**Target Platform**: Windows 11 (primary), Linux (CI)

**Project Type**: single Go binary (CLI + background daemon)

**Performance Goals**: start to "waiting for work" < 3 s (SC-001); "already running" < 2 s
(SC-002); clean stop ≤ limit + 2 s (SC-004)

**Constraints**: idle ≤ 100 MB RAM and < 1% CPU (NFR-03); `CGO_ENABLED=0` (NFR-04); single
writer (NFR-05); no collected text in logs (FR-026)

**Scale/Scope**: one user; up to ~10 sources; one daemon per data folder

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Status | How the plan complies |
|---|---|---|
| I. Local-first | PASS | Config, store, logs, lock all in per-user local folders; no network |
| II. Secrets | PASS | No collected text in logs (rule + `ReplaceAttr` deny list + `Secret` type + scan test, R9); no new collector/export path |
| III. Cheap by design | PASS (n/a) | No LLM calls |
| IV. Single writer | PASS | OS lock per data folder (R4); `status`/`search`/`mcp` open the store `ReadOnly` and take no lock; requeue only in the writer (R7) |
| V. Quality gates | PASS | Each task ends with `mise run check`; new components added to `.go-arch-lint.yml` first; no linter exceptions planned |
| VI. Test-first | PASS | Scheduler, config, paths, rotation and requeue are test-first with a fake clock and `testdata/` configs |
| VII. Traceable | PASS | Spec Traceability filled; tasks reference spec FR/US IDs |
| VIII. Simplicity | PASS | One new third-party module (go-toml v2, table below); own rotator and scheduler instead of libraries; `x/sys` is already in the module graph |
| IX. Input drift | PASS | Bad config is a clear error at start, never a crash at run time; scheduler survives job panics |
| X. Windows-first | PASS | `%APPDATA%`/`%LOCALAPPDATA%`, HKCU autostart without admin, `LockFileEx`; OS code behind small interfaces in `internal/platform` with Linux twins and tests |

### New third-party modules (constitution VIII)

| Module | Why | Alternatives | License | Maintenance |
|---|---|---|---|---|
| `github.com/pelletier/go-toml/v2` v2.4.3 | TOML config (PRD FR-11) with strict unknown-key mode and line numbers in errors (spec FR-010) | `BurntSushi/toml` (no positions for unknown keys); own parser | MIT | Active, regular releases |
| `golang.org/x/sys` (already indirect) | `LockFileEx`, `flock`, HKCU registry | `syscall` only (no registry helpers, more unsafe code) | BSD-3-Clause | Go team |

Post-design re-check: PASS. No violations, Complexity Tracking stays empty.

## Project Structure

### Documentation (this feature)

```text
specs/002-daemon-runtime/
├── plan.md              # This file
├── research.md          # Phase 0
├── data-model.md        # Phase 1
├── quickstart.md        # Phase 1
├── contracts/
│   ├── cli.md           # commands, flags, exit codes, output
│   ├── config.md        # config.toml keys, env vars, priority
│   └── scheduler.md     # Job contract, registry, trigger API
└── tasks.md             # /speckit-tasks
```

### Source Code (repository root)

```text
cmd/memortex/
├── main.go              # dispatch, exit codes (thin: calls internal/app)
└── main_test.go         # subprocess tests: exit codes, lock, signals, logs

internal/version/        # + BuildDate
internal/config/         # Config, Load (TOML, strict), DefaultPaths, Resolve (flag > env > file > default)
├── testdata/            # valid, unknown-key, syntax-error, bad-value configs
internal/logging/        # Setup (slog JSON file + console), rotating writer, ReplaceAttr guard, Secret
internal/platform/       # OS-specific, small interfaces, build tags
├── lock.go, lock_windows.go, lock_unix.go          # Acquire/Probe/Release
└── autostart.go, autostart_windows.go, autostart_other.go
internal/app/
├── run.go               # Run lifecycle: lock → store → requeue → scheduler → wait → stop sequence
├── status.go            # Status report (text/JSON)
├── search.go            # debug search command
├── mcp.go               # entry point stub until feature 006
├── autostart.go         # install/uninstall commands
└── scheduler/           # Scheduler, Job, Registry, Clock
internal/store/          # + Status, ListSources, LastSyncs, RequeueProcessing
```

**Structure Decision**: Single Go module. `cmd/memortex` stays thin and depends only on
`app`. New arch-lint components: `logging` (common, leaf) and `platform` (leaf, vendor deps).
`config` already exists as a common component. `internal/app/scheduler` sits inside the `app`
component.

## Complexity Tracking

No violations.
