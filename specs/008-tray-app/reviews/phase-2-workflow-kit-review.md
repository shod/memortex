# Code Review: Phase 2

**Date**: 2026-11-08
**Feature**: specs/008-tray-app
**Scope**: git diff 008-tray-app...HEAD (tasks T004–T009, 7 commits)
**Files reviewed**: 15
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] apiDaemon never finds a daemon that starts after the tray unless the loop calls Rediscover on every retry

- **Category**: Correctness
- **File**: `internal/tray/daemon.go:64`
- **Problem**: `newAPIDaemon` tries discovery once. When it fails, `cur()` (`daemon.go:73`) returns `apiclient.ErrNotRunning` for every call until someone calls `Rediscover`. The same happens when the daemon restarts on a new port: the old client keeps getting transport errors (`ErrNotRunning`). But T013 and `data-model.md` §Conn only call Rediscover after `unauthorized`. A connection loop built to that spec stays in `not_running` forever, so FR-004 ("start and stay usable when the daemon is not running ... retry") fails in the common case "tray starts at login before the daemon". The TUI avoids this: its `connectCmd` calls `Rediscover` before every try (`internal/tui/model.go:232`), and research R16 says "same behavior as the TUI: `apiclient.Discover` → `/status`...".
- **Recommendation**: Make the contract explicit before T013/T017: either the connection loop calls `Rediscover` on every connect attempt (as R16 and the TUI do) and T013 tests this (a `fakeDaemon` that returns `ErrNotRunning` until a Rediscover), or `apiDaemon` rediscovers by itself when it has no client or gets `ErrNotRunning`. Update the T013 task text accordingly.

### [WARNING] Main hides a config resolution error and starts with a data folder only

- **Category**: Spec compliance
- **File**: `internal/tray/main.go:91`
- **Problem**: When `config.Resolve` fails with "default paths" (no `--config`, no `MEMORTEX_CONFIG`, no APPDATA/home) and `--data-dir` is set, `Main` replaces the config with `Config{DataDir: o.DataDir}` and continues. FR-003 says the tray finds the address and token like the TUI; the TUI and the daemon exit 1 here. In this state `apiclient.Discover` (`main.go:119`) fails with the same resolve error on every call (it also needs the config path for `api.token`), so the tray can never connect and shows "daemon not running" instead of the real cause. The branch looks like it exists mainly so the tests pass with an empty `getenv` on Windows.
- **Recommendation**: Remove the fallback and return 1 with the config error (like `memortex-tui`), or keep it only if the spec allows it and surface the cause (log + tooltip). In the tests, pass a temp `--config` (or a `getenv` with `MEMORTEX_CONFIG`/`APPDATA` pointing to a temp folder) instead of relying on the fallback.

### [WARNING] The real apiDaemon adapter has no tests

- **Category**: Test quality
- **File**: `internal/tray/daemon.go:169`
- **Problem**: The adapter has non-trivial logic: lazy client creation in `newAPIDaemon` (`daemon.go:64`), `ErrNotRunning` when there is no client (`daemon.go:73`), client swap in `Rediscover`, "old client stays on error", and the nil-`*Stream`-in-interface guard in `Events`. None of it is tested; all tray tests use `fakeDaemon`. AGENTS.md requires tests in the same change.
- **Recommendation**: Add a small `daemon_test.go` with a scripted `discover` func and an `httptest` server: no client → `ErrNotRunning`; Rediscover success swaps the client; Rediscover failure keeps the old client; `Events` error returns a nil interface.

### [INFO] The first discovery error is dropped without a log line

- **Category**: Correctness
- **File**: `internal/tray/daemon.go:65`
- **Problem**: `newAPIDaemon` ignores the error of the first `discover()`. A possible problem: an unreadable token file or a broken `run.json` then looks the same as "not running" (`ErrNotRunning`), and nothing is written to the tray log.
- **Recommendation**: Keep the last discovery error (as `internal/tui/backend.go` does with `b.err`) and return it from `cur()`, or log it once.

### [INFO] Main tests depend on the machine and one test duplicates another

- **Category**: Test quality
- **File**: `internal/tray/main_test.go:143`
- **Problem**: `runTray` (`main_test.go:36`) passes an empty `getenv`, so `config.Resolve` uses the real home folder on Linux/macOS and may read the developer's real config file; on Windows it goes through the "default paths" fallback. `TestMainMissingDaemon` is the same as `TestMainRunsShell` (`main_test.go:128`): it does not check that the controller's API reports "not running".
- **Recommendation**: Pass a temp `--config` in the tests. In `TestMainMissingDaemon`, check through the stubbed `runShell` that `c.api.Status` returns `apiclient.ErrNotRunning`.

### [INFO] "already running" is not written to the tray log

- **Category**: Spec compliance
- **File**: `internal/tray/main.go:108`
- **Problem**: Research R11 says a held lock prints "memortex-tray is already running" to stderr "(and the tray log)". The code writes only to stderr, because the log opens after the lock. On Windows (GUI subsystem, no console) the message is possibly invisible when started from autostart.
- **Recommendation**: Decide if R11 needs the log line. If yes, append one line to the log without rotation, or update R11.

### [INFO] Log file name differs between plan and code

- **Category**: Maintainability
- **File**: `internal/config/paths.go:142`
- **Problem**: `plan.md` "Logging" (line 145) says `<dataDir>\logs\tray.log`; tasks.md T004 and the code use `memortex-tray.log`. T004 cites the plan as its source.
- **Recommendation**: Update `plan.md` to `memortex-tray.log` so quickstart and later tasks use one name.

### [INFO] Wrong spec tag on DaemonAPI and EventStream

- **Category**: Maintainability
- **File**: `internal/tray/daemon.go:15`
- **Problem**: `DaemonAPI`, `EventStream` and `newAPIDaemon` (`daemon.go:15`, `:33`, `:63`) carry `@spec FR-024`, which is "Open logs". The seam implements FR-002/FR-003 (API-only access, discovery).
- **Recommendation**: Change the tags to `FR-002`/`FR-003`.

## Positives

- Clean seams: `Shell`, `DaemonAPI`, `EventStream` and `Launcher` are small and match `data-model.md`; the systray stub satisfies `Shell` at compile time.
- `Events` avoids the classic nil-pointer-in-interface trap.
- `Main` follows the `memortex-tui` pattern (flag set, own usage text, exit codes 0/1/2) and the CLI contract; `--version` format matches.
- Single instance uses the existing `platform.AcquireLock`; lock release and log close run in the right order.
- Fakes are thread-safe, record call logs, and build the test token at run time; the fake clock fires deterministic waiters.
- Path helpers have tests with spaces and Windows backslashes.
- `go test ./internal/tray/ ./internal/config/` passes; package dependencies stay inside `.go-arch-lint.yml` (tray → apiclient, apiproto, platform + common config/logging/version).

REVIEW_RESULT: critical=0 warning=3 info=5 report=specs/008-tray-app/reviews/phase-2-workflow-kit-review.md
