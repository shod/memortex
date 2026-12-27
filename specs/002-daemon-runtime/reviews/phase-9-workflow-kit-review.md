# Code Review: Phase 9

**Date**: 2026-11-05
**Feature**: specs/002-daemon-runtime
**Scope**: git diff 002-daemon-runtime...HEAD (T044–T047)
**Files reviewed**: 10
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Extra focus: secret safety of the log pipeline (constitution II, FR-026) and Windows file handling in
`internal/logging/rotate.go`. Note: the review did not run `mise run check` (read-only review).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **8** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] `logModeMCP` makes a second process write to the same rotating log file

- **Category**: Correctness
- **File**: `internal/app/run.go:459` (with `internal/app/run.go:419`)
- **Problem**: `newLogger` always opens `config.LogPath(cfg.DataDir)`. Research R10 says `mcp`
  also logs to the file, so the `mcp` process (often several, one per agent session) and the `run`
  daemon will each own a `RotatingWriter` on the same `memortex.log`. Each writer tracks its
  own `size`, so rotation is not coordinated. On Windows, Go opens files without
  `FILE_SHARE_DELETE`, so a rename in `shift()` fails while another process holds the file open.
  Rotation then fails on every write and the file grows without a limit (SC-009 breaks). On Linux,
  the other process keeps writing into the renamed `.1` file. This is latent now (`mcp` is
  `notImplemented`), but the design is fixed in this diff.
- **Recommendation**: Before feature 006 wires `mcp`, give `mcp` its own log file (for example
  `brain-mcp-<pid>.log` or `brain-mcp.log` with its own rotation), or let only the daemon rotate.
  Record the decision in research R9/R10.

### [INFO] Write after Close silently reopens the log file

- **Category**: Correctness
- **File**: `internal/logging/rotate.go:93`
- **Problem**: `Close` sets `w.file = nil`, and `Write` treats `nil` as "failed reopen" and opens the
  file again. A late log call after `closeLog()` (for example the "forced stop" record from
  `watchSignals` in `run.go`, or a straggler goroutine) reopens the file and leaks a handle. On
  Windows, an open handle blocks rename and delete of the file (and `t.TempDir` cleanup in tests).
  The doc comment of `Close` does not mention this.
- **Recommendation**: Add a `closed` flag; after `Close`, return `os.ErrClosed` from `Write` instead
  of reopening.

### [INFO] Possible: no console logs in Git Bash / mintty on Windows

- **Category**: Correctness
- **File**: `internal/platform/terminal_windows.go:17`
- **Problem**: Possible. `GetConsoleMode` fails for the pipe that mintty uses, so `run` from Git Bash
  shows no log on stderr. FR-023 asks for console output "when one is attached"; a mintty user can
  read this as "no console".
- **Recommendation**: Accept and document it, or also detect a Cygwin/MSYS pipe name
  (`GetFileInformationByHandleEx` with `FileNameInfo`), as `go-isatty` does.

### [INFO] Persistent rotation failure retries on every write

- **Category**: Performance
- **File**: `internal/logging/rotate.go:90`
- **Problem**: When the rename fails (for example a log viewer or antivirus holds the file on
  Windows), every later write closes the file, tries `Remove`/`Rename` and reopens it, and returns
  an error. This is costly per record and the file grows past `maxBytes` until the lock goes away.
  No line is lost, which is good.
- **Recommendation**: After a failed rotation, wait a short back-off (time or byte count) before the
  next attempt.

### [INFO] SC-009 bound holds only for records smaller than the rotation size

- **Category**: Spec compliance
- **File**: `internal/logging/rotate.go:90`
- **Problem**: An oversized write goes whole into a fresh file, so one file can exceed `maxBytes`,
  and the total can exceed `(count + 1) × size`. With 1 MB minimum and short records this is very
  unlikely.
- **Recommendation**: Document the assumption in the `RotatingWriter` comment, or cap a single
  record length in the handler.

### [INFO] Safety test pins a private standard-library type name

- **Category**: Test quality
- **File**: `internal/app/logsafety_test.go:156` (also line 181)
- **Problem**: `"job failed: *fmt.wrapError"` depends on an unexported type of package `fmt`. A Go
  upgrade can change it and fail the test for a reason that has nothing to do with secret safety.
- **Recommendation**: Wrap the cause with a test-defined error type, or check the prefix
  `"job failed: "` only.

### [INFO] Log safety test does not scan the console output

- **Category**: Test quality
- **File**: `internal/app/logsafety_test.go:108`
- **Problem**: `stderr` is a `bytes.Buffer`, so the text handler is off and the end-to-end safety
  scan covers only the JSON file. The console path is only checked for one `token` key in
  `TestNewLoggerRunModeTerminal`.
- **Recommendation**: Fake a terminal (`stderrIsTerminal`) in the safety test and scan `stderr` for
  the planted values too.

### [INFO] The MCP stdout check is weak

- **Category**: Test quality
- **File**: `internal/app/run_logging_test.go:84`
- **Problem**: `newLogger` never receives `os.Stdout`, so the empty-stdout check cannot fail.
  The test proves only that stderr gets a text record.
- **Recommendation**: Keep the stderr assertion; move the "nothing on stdout" proof to the future
  `mcp` command test, where stdout is really in play.

### [INFO] Duplicate default and different zero handling for log settings

- **Category**: Maintainability
- **File**: `internal/app/run.go:405`
- **Problem**: `defaultLogSizeMB = 10` copies `defaultLogMaxSizeMB` from `internal/config`. A
  hand-built `Config` with `LogMaxSizeMB == 0` gets 10 MB, but `LogMaxFiles == 0` gets 1 file (the
  writer clamps it), not the config default 5.
- **Recommendation**: Export the defaults from `internal/config` (or a `config.Defaults()` helper)
  and use them for both values.

## Secret safety (focus area)

- Both handlers (JSON file and text stderr) use `logging.HandlerOptions`, so the deny-list guard and
  `Secret` masking apply to every sink (`run.go` `newLogger`).
- Job errors reach the log and `sync_runs.error` only as `safeErrorText` / `panicText`; the panic
  value and the error text are dropped. The end-to-end test proves 0 hits for the planted Anthropic
  key, GitHub token and session text in every file of `logs/` (rotated files included) and in
  `sync_runs.error` (SC-008).
- The fallback warning prints only the open error (a path), which FR-026 allows.
- No constitution II violation found in the diff.

## Windows file handling (focus area)

- The file is closed before every rename and delete (research R9); `os.Rename` replaces existing
  targets on Windows.
- A failed shift or rename reopens the current file, so no record is lost; the error is returned
  once per write.
- Main risk: other processes that hold the file open (see the WARNING above and the retry INFO).

## Positives

- Rotation is simple, mutex-guarded, never splits a record, and counts the size of an existing file.
- Good test coverage: shift order, deletion above `maxFiles`, total size bound, 8-goroutine
  concurrency with exact line accounting, unwritable folder.
- FR-027 edge case "log folder cannot be written" works as specified: one warning, stderr-only
  logging, daemon still reaches ready (tested end to end).
- Secrets in the test source are built from parts, so the source has no secret-like literal.
- OS-specific terminal detection sits behind `platform.IsTerminal` with build tags and tests
  (constitution X).

REVIEW_RESULT: critical=0 warning=1 info=8 report=specs/002-daemon-runtime/reviews/phase-9-workflow-kit-review.md
