# Code Review: Phase 1

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T001-T003)
**Files reviewed**: 7 (`.go-arch-lint.yml`, `cmd/memortex-tray/main.go`, `go.mod`, `internal/tray/doc.go`, `internal/tray/main.go`, `internal/tray/shell_systray.go`, `mise.toml`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 3 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The build task no longer picks up new commands automatically

- **Category**: Maintainability
- **File**: `mise.toml:99`
- **Problem**: The old `build` task built `./cmd/...`. The new task lists `./cmd/memortex` and `./cmd/memortex-tui` by name. This follows research R13, but a future command (for example `memortex-panel`) is possibly forgotten in `mise run build`, while `go build ./...` in CI still compiles it.
- **Recommendation**: Add a short comment near the task that each new `cmd/*` needs an entry here, or keep `./cmd/...` and exclude only `memortex-tray` when a pattern becomes available.

### [INFO] The version ldflags string is duplicated in two build commands

- **Category**: Maintainability
- **File**: `mise.toml:99-101`
- **Problem**: The long `-X ...version.Version/Commit/BuildDate` string appears twice. A future change to one copy (for example a new field) can miss the other, and `memortex-tray --version` then differs from the other binaries.
- **Recommendation**: Move the shared flags into a mise `[vars]` entry (or task `env`) and reference it from both commands.

### [INFO] Placeholder code keeps an unused constructor alive

- **Category**: Maintainability
- **File**: `internal/tray/shell_systray.go:28`
- **Problem**: `var _ = newSystrayShell` and the empty `type Shell interface{}` are temporary stubs. This matches the T002 text and the test-first stub pattern, but it is dead code if T006/T009 do not remove it.
- **Recommendation**: Remove the `var _` line and the placeholder `Shell` type when T006 adds `internal/tray/shell.go` and T009 wires the shell into `Main`.

## Positives

- T001: the `tray` component and its `mayDependOn: [apiclient, apiproto, platform]` match the task text exactly; `config` and `logging` stay reachable as common components, so T009 does not need a new exception.
- T002: `fyne.io/systray v1.12.2` moved to a direct requirement after `go mod tidy`; the import has a real user inside a function body, as the task asks.
- T002: `cmd/memortex-tray/main.go` is a thin entry point; all logic goes to `internal/tray`, the same pattern as `memortex-tui`.
- T003: Windows builds use `-H=windowsgui` both in `build` (host check through Tera `os()`) and in `build:cross:tray:windows`; both tray cross builds are in `build:cross` `depends` and run with `CGO_ENABLED=0`.
- No secrets, no database access and no collected text in the new code (constitution principle II not affected).

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/008-tray-app/reviews/phase-1-workflow-kit-review.md
