# Code Review: Phase 8

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T042–T043, User Story 6 — configuration and data paths)
**Files reviewed**: 2
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The "log level did not change" check in the T043 test cannot fail

- **Category**: Test quality
- **File**: `internal/app/run_test.go:228`
- **Problem**: The test rewrites the config file to `log_level = "debug"` and then asserts that no
  `DEBUG` record is in the log. In the run path, the only `Debug` calls are in
  `internal/app/scheduler/scheduler.go:289` and `:292` ("trigger dropped"). They run only when a
  trigger is dropped, and the test sends no trigger. So the log has no debug record even if the
  daemon re-read the file and switched to debug level. The main claim of T043 ("the running config
  does not change") is therefore not really proven by this assertion. The fixed
  `time.Sleep(200 * time.Millisecond)` at `internal/app/run_test.go:212` also makes the check
  depend on timing, not on an observed event.
- **Recommendation**: Make the observation real. For example, produce a debug-level event after the
  file edit (send a trigger that is dropped, or use a test hook that logs one debug record per
  tick), and assert that it is absent. Or expose the active level through a test hook and assert it
  stays `info`. Wait for a number of scheduler ticks instead of a fixed sleep.

### [INFO] Test location and task boxes differ from tasks.md

- **Category**: Spec compliance
- **File**: `specs/002-daemon-runtime/tasks.md:183`
- **Problem**: T043 says to add the test in `internal/app/lifecycle_test.go`. The test is in
  `internal/app/run_test.go:157`. The doc comment explains why (the running config is observed
  through `runDaemonWith`), so this is a documented, acceptable deviation. Also, T042 and T043 are
  still `[ ]` in `tasks.md:182-183`.
- **Recommendation**: Mark T042 and T043 as done when the phase merges. Optionally update the T043
  text to name `run_test.go`, so the task list matches the code.

### [INFO] The T043 test guards `runDaemonWith` only, not the CLI config load

- **Category**: Test quality
- **File**: `internal/app/run_test.go:165`
- **Problem**: The test calls `config.Resolve` itself and passes the resolved `config.Config` by
  value to `runDaemonWith` (`internal/app/run_test.go:183`). The production load happens once in
  `internal/app/cli.go:209`, before dispatch. The test protects against a future re-read inside
  `runDaemonWith`, but not against a re-read added in `runCommand` or a watcher started from the
  CLI layer. The current production code is correct (one `Resolve` call, no write to the config
  file anywhere in `internal/app` or `internal/config`).
- **Recommendation**: Optional. A subprocess variant in `cmd/memortex/config_test.go` (start
  `run`, rewrite the file, check `status --json` and the log, stop) would cover the full path.

## Positives

- T042 covers every item of the task: env paths, flag over env, env over file, file over default,
  the `unknown-key.toml` error with exact `config error: <path>:1:1:` prefix and exit code 3 for
  both `run` and `status --json`, and defaults for a missing file (spec US6 scenarios 1–4,
  FR-009, FR-010, contracts/config.md).
- The tests check real values (`config_path`, `data_dir`, exit codes, stderr prefix) and also the
  negative side effects: no data folder is created on a config error or with defaults.
- `samePath` compares paths case-insensitively on Windows and cleans them, so the tests are stable
  on Windows and on the Linux CI.
- The config file in `TestConfigFileDataDir` uses a TOML literal string, so Windows backslashes in
  the temp path do not break the test.
- The missing-file test builds the expected defaults from the isolated `APPDATA` / `LOCALAPPDATA` /
  `HOME` of `testEnv`, so it never touches the real user profile.
- The T043 test checks that the file is not written during start-up and is byte-equal to the test
  edit after stop, which proves the "never written" half of FR-011.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/002-daemon-runtime/reviews/phase-8-workflow-kit-review.md
