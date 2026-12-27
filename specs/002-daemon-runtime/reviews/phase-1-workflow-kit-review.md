# Code Review: Phase 1

**Date**: 2026-11-04
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (tasks T001–T004)
**Files reviewed**: 13 (go.sum excluded as a lock file)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Placeholder blank imports in `internal/config` have no removal task and a wrong task reference

- **Category**: Maintainability
- **File**: `internal/config/deps_windows.go:5`, `internal/config/deps_unix.go:5`, `internal/config/deps.go:7`
- **Problem**: T001 adds three files that exist only to keep `go-toml/v2` and `golang.org/x/sys` as direct requirements in `go.mod`. The `x/sys` stubs live in the `config` package, but `x/sys` belongs to the `platform` leaf (research R4, T025, T040). The comment says "until platform code (T009/T025) imports it", but T009 is the config loader, not platform code. No task in `tasks.md` removes these files. They can stay as dead code after T009 and T025, and they make `config` (a common component) import OS-specific packages.
- **Recommendation**: Fix the comment to name the real tasks (T009 for `go-toml`, T025/T040 for `x/sys`). Add an explicit step to T009 and T025 (or T055) to delete `deps.go`, `deps_unix.go` and `deps_windows.go` when the real imports exist. Alternatively, put the `x/sys` stubs in `internal/platform` instead of `internal/config`.

### [INFO] Build task depends on `git` at task render time (possible)

- **Category**: Correctness
- **File**: `mise.toml:58`
- **Problem**: Possible problem: the `build` task uses Tera `exec(command='git describe ...')` and `exec(command='git rev-parse ...')`. In a source tree without `.git` (archive download) or without `git` in `PATH`, the template can fail and `mise run build` stops instead of falling back to `dev`/`none`. Depending on how mise renders task templates, the `git` calls may also run for other tasks when the task file loads.
- **Recommendation**: Check `mise run build` and another task (for example `mise run test`) in a folder without `.git`. If they fail, wrap the values in a small script with a fallback, or document that a git checkout is required.

### [INFO] `build` task line is long and hard to maintain

- **Category**: Maintainability
- **File**: `mise.toml:58`
- **Problem**: The full module path `github.com/shod/memortex/internal/version` repeats three times in one long line. A future rename of the package needs three edits in one string.
- **Recommendation**: Optional: use a mise `vars`/`env` entry for the package path, or a multi-line `run` value.

### [INFO] Alignment in the components block changed

- **Category**: Maintainability
- **File**: `.go-arch-lint.yml:16`
- **Problem**: `version:   { in: internal/version }` lost one space of alignment compared with the other component lines. This is cosmetic only.
- **Recommendation**: Optional: restore the alignment in the next change to the file.

## Positives

- T001–T004 match the task text: `go-toml/v2 v2.4.3` and `x/sys` are direct requirements; `logging` and `platform` components are added, `logging` is a common component and `platform` is a leaf with `anyVendorDeps`.
- `cmd` still depends only on `app`, as T002 requires.
- Package docs are short, accurate and point to the contracts in `specs/002-daemon-runtime/contracts/`.
- `version.String()` now prints `memortex <version> (<commit>, <build date>)` as FR-007 and R13 require. Tests cover both the injected values and the defaults, and restore global state with `t.Cleanup`.
- The `build` task passes `Version`, `Commit` and `BuildDate` through `-ldflags -X`, and the Tera approach works the same in `cmd` and `sh` (Windows-first, constitution X).
- No collected text, logs or secrets are touched in this phase (constitution II not affected).

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/002-daemon-runtime/reviews/phase-1-workflow-kit-review.md
