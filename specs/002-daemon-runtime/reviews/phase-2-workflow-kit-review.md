# Code Review: Phase 2

**Date**: 2026-11-04
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T005–T016, 13 commits)
**Files reviewed**: 27
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 3 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The bad log level test passes for the wrong reason on Windows

- **Category**: Test quality
- **File**: `internal/app/cli_test.go:161`
- **Problem**: `TestMainBadLogLevelExitsWithConfigError` runs `status --log-level loud` with an environment that returns `""` for every key except `MEMORTEX_DATA_DIR`. On Windows, `config.Resolve` calls `DefaultPaths("windows", ...)`, which fails because `APPDATA` is empty. No `--config` is given, so `Resolve` returns `config error: default paths: APPDATA is not set` (`internal/config/config.go:236-237`) before it checks the log level. The test checks only the exit code 3 and the `config error: ` prefix, so it passes without testing the log-level check. Windows is the main target platform and the developer machine. On Linux the test checks the intended path.
- **Recommendation**: Pass `--config <temp path of a missing file>` (or set `APPDATA`/`LOCALAPPDATA` in the fake env). Also assert that stderr names the bad value (`"loud"`) or the source (`--log-level`).

### [INFO] `@spec` tags do not match the FR numbers of spec.md

- **Category**: Spec compliance
- **File**: `internal/store/runtime.go:136`
- **Problem**: `RequeueProcessing` has the tag `@spec FR-004` (status), but start-up recovery is FR-016. `ListSources` (`runtime.go:34`) and `LastSyncs` (`runtime.go:77`) have `@spec FR-016`, but they feed the status report (FR-004). In `internal/config/config.go:46` `Overrides` has `FR-010`, but overrides are FR-009; `Error` (`config.go:75`) has `FR-009`, but config errors are FR-010. `configMessage` (`internal/app/cli.go:235`) has `FR-007` (version); the config error exit is FR-010 / FR-002. The traceability tags are not correct.
- **Recommendation**: Swap the tags to the matching FR IDs (FR-016 for requeue, FR-004 for status helpers, FR-009 for overrides, FR-010 for config errors).

### [INFO] Phase 2 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/002-daemon-runtime/tasks.md:52`
- **Problem**: T005–T016 have code and commits on this branch, but their boxes are still `- [ ]`. Phase 1 tasks (T001–T004) are marked `[x]`. Possible: the phase runner marks them at merge.
- **Recommendation**: Mark T005–T016 as `[x]` when the phase merges.

### [INFO] The data folder fails when only APPDATA is missing on Windows

- **Category**: Spec compliance
- **File**: `internal/config/config.go:228`
- **Problem**: `DefaultPaths` returns both paths empty when one variable is missing (`internal/config/paths.go:28-33`). So with `--config` given, `LOCALAPPDATA` set, and `APPDATA` missing, the data folder is not resolved, and the message says `APPDATA is not set` although only `LOCALAPPDATA` is needed. This is a rare edge case.
- **Recommendation**: Resolve the config path and the data folder separately, or accept the current behavior and document it in contracts/config.md.

### [INFO] Possible root-level paths on Linux when the home folder is unknown

- **Category**: Correctness
- **File**: `internal/app/cli.go:193`
- **Problem**: `home, _ := os.UserHomeDir()` ignores the error. When `HOME` and the XDG variables are not set, `DefaultPaths` builds `/.config/memortex/config.toml` and `/.local/share/memortex`, in the file system root. Possible: a later `run` tries to create a data folder there.
- **Recommendation**: When `UserHomeDir` fails and an XDG fallback is needed, return a `config.Error` (for example `HOME is not set`), like the Windows branch does.

### [INFO] Config error shows a false position 1:1 when the key is not found

- **Category**: Correctness
- **File**: `internal/config/config.go:202`
- **Problem**: `keyPosition` returns line 1, column 1 when it cannot find the key line, for example for a quoted key (`"log_level" = "verbose"`) or a dotted key. The message then points to a wrong place. contracts/config.md says that an unknown position is left out.
- **Recommendation**: Return `0, 0` when the key is not found, so `Error()` omits `:<line>:<column>`. Also match a quoted key.

### [INFO] The deny-list guard does not cover a group with a denied name

- **Category**: Security
- **File**: `internal/logging/logging.go:45`
- **Problem**: slog calls `ReplaceAttr` for leaf attributes only, not for group attributes. `slog.Group("secret", "value", x)` or `logger.WithGroup("token").Info("m", "v", x)` writes `secret.value` / `token.v` in clear text. The tests cover denied leaf keys inside groups, but not denied group names. Possible gap for constitution II (defense in depth; the main rule is "do not log collected text").
- **Recommendation**: Pass the `groups` slice to the check and redact a leaf when any group name in the path is on the deny list. Add a test for it.

## Positives

- Strict TDD order: each implementation commit follows a red test commit with a compiling stub (T005/T006, T008/T009, T010/T011, T012/T013, T014/T015).
- `config.Load` uses `DisallowUnknownFields()` and maps `StrictMissingError` and `DecodeError` to positions; `File` uses pointers, so "not set" differs from a zero value.
- `Resolve` handles the priority flag > env > file > default, ignores empty env values, and works without `APPDATA` when `--config` and a data folder are given.
- The CLI binds global flags on the global and the command flag sets, so they work before and after the command; help goes to stdout, usage errors go to stderr.
- `logging.Secret` implements `LogValuer`; the tests check that the raw value never reaches the output, also inside groups.
- Store timestamps use a fixed-width layout, so the `ORDER BY finished_at` in `LastSyncs` is correct; `RequeueProcessing` keeps `attempts`, `next_attempt_at` and `last_error` and refuses ReadOnly mode.
- The subprocess harness isolates every test (temp `MEMORTEX_DATA_DIR`, `MEMORTEX_CONFIG`, `HOME`, `APPDATA`), uses a new process group and CTRL_BREAK on Windows, and kills leftover processes in `t.Cleanup`.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/002-daemon-runtime/reviews/phase-2-workflow-kit-review.md
