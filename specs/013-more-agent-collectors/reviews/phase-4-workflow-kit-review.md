# Code Review: Phase 4

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (T021–T024 and the fix commit e006974, 5 commits)
**Files reviewed**: 7
**Rules loaded**: memortex-review
**Rules not loaded**: none
**Review round**: re-review after the fix round (the first round had 1 CRITICAL, 1 WARNING, 4 INFO)

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **6** |

## Must fix (CRITICAL)

None.

## Status of the first-round findings

- CRITICAL "The codex watcher raises `watch_failed` for missing default roots": **fixed**.
  `Watcher.addRoot` returns without the log line and without `RaiseWarning` when
  `QuietMissingRoots` is true and `errors.Is(err, os.ErrNotExist)`
  (`internal/collector/claudecode/watcher.go:165-167`). The root stays in `unwatched`
  (line 164), so `retryRoots` tries it again every `watcherIdleEvery`. A hand-configured missing
  root still warns once: the codex collector sets `QuietMissingRoots` only for default roots
  (`internal/collector/codex/collector.go:24`). New tests:
  `TestCodexWatcherMissingDefaultRootsNoWarning` and `TestCodexWatcherMissingConfiguredRootWarnsOnce`
  (`internal/collector/codex/watcher_test.go:487-511`). Both pass on Windows. On Windows,
  `fsnotify` v1.10.1 returns `os.NewSyscallError("GetFileAttributes", ...)` for a missing path;
  `SyscallError` unwraps to an `Errno` that matches `os.ErrNotExist` for both
  `ERROR_FILE_NOT_FOUND` and `ERROR_PATH_NOT_FOUND`, and `watchDir` wraps with `%w`. Only
  not-exist errors are quiet; a permission error on the first try still raises the warning.
  Two side effects of the fix remain; see the WARNING and the first INFO below.
- WARNING "User Story 2 has no end-to-end test through the daemon path": **fixed**.
  `TestRunWatcherSyncsAppendedCodexLines` (`internal/app/run_codex_test.go:182`) runs
  `runDaemonWith` with the default registry, appends lines after the first sync, triggers nothing
  after the append, and waits for new segments. It passed in 6.1 s (5 s quiet time + 1 s tick), so
  the event path did the work, not the 60 s idle path or the 900 s source interval.
- INFO "the app watcher test does not prove the codex dialect": **still open** (below).
- INFO "real-time sleep for the negative check": **still open** (below).
- INFO "overlapping roots after the `isRoot` removal": **still open** (below).
- INFO "test trigger uses `context.Background()`": **still open** (below).

## Findings

### [WARNING] A quiet missing root keeps an old `watch_failed` warning forever

- **Category**: Correctness
- **File**: `internal/collector/claudecode/watcher.go:124-126`, `:164-167`, `:247-249`
- **Problem**: A quiet missing default root is added to `unwatched`. `Run` and `retryRoots` call
  `clearWatchWarning` only when `unwatched` is empty. So while any default codex root is missing,
  the watcher never clears a `watch_failed` warning of the codex source. Example: a codex root was
  not watchable in an earlier run (or earlier in the same run), the user fixed it, but
  `~/.codex/archived_sessions` does not exist (common for a Codex user who never archived a
  session). The old `cannot watch <path>` warning then stays in status, API, TUI and panel until
  the user creates the missing folder. No test covers this case: both new tests start from an
  empty warning table.
- **Recommendation**: Keep quiet missing roots apart from roots with a raised warning (for example a
  second set `missingQuiet`, or a flag per root). Retry both, but clear the warning when no root
  with a raised warning is left. Add a test: seed a `watch_failed` warning for the codex source,
  start the watcher with one existing default root and one missing default root, and assert that
  the warning is cleared.

### [INFO] A later non-ENOENT failure of a quiet root is never reported

- **Category**: Correctness
- **File**: `internal/collector/claudecode/watcher.go:161-163`
- **Problem**: When a default root is missing at start, the quiet path sets `unwatched[root]`
  without a warning. On a later retry, the `if w.unwatched[root]` check returns before the error
  kind is looked at. If the folder now exists but `fsnotify` cannot add it (for example access is
  denied), the watcher stays silent for the whole run. The full sync still runs, so data is not
  lost, but the user does not see why new Codex work arrives only on the 15-minute sync. This is a
  rare order of events (missing first, unwatchable later), so the severity is INFO.
- **Recommendation**: The same fix as the WARNING above: the "warning is raised already" shortcut
  must apply only to roots that really raised it. A quiet root that later fails with a non-ENOENT
  error then raises the warning once.

### [INFO] The app watcher test does not prove that the codex source uses its own dialect

- **Category**: Test quality
- **File**: `internal/app/collectors_test.go:566`
- **Problem**: The test checks only that the codex root is watched. A watcher built with the
  Claude Code collector for a codex source (`set.collector(src)` instead of
  `set.codex.collector(src)`) also watches the root, so the test passes with that bug. T023 asks for
  "each source's own collector and roots". The new daemon test reduces the risk (a Claude Code
  dialect watcher stops at depth 1 and would miss the day folder), but it does not name this case.
- **Recommendation**: Create `cx-on/2026/11/27` before the start and assert that this folder is
  watched too (depth 3 is accepted only by the codex dialect; Claude Code stops at depth 1).

### [INFO] Real-time sleep for the negative check in the app watcher test

- **Category**: Test quality
- **File**: `internal/app/collectors_test.go:573-577`
- **Problem**: The test sleeps 300 ms and then checks that the disabled codex root is not
  watched. A watcher that started late would still pass. This is a weak check, not a flaky one.
- **Recommendation**: Call `stop()` first (it waits until every watcher returned, so every
  `addRoot` call ended), then check `watched` for the disabled root. No sleep is necessary.

### [INFO] Possible behavior change for overlapping roots after the `isRoot` removal

- **Category**: Correctness
- **File**: `internal/collector/claudecode/watcher.go:305-308`
- **Problem**: Possible. For Claude Code, a file directly in a root is still rejected:
  `isSessionPath` gives `rel` of length 1 and `claudeDialect.IsSessionFile` needs length 2
  (`dialect.go:93`). `TestWatcherIgnoresFileDirectlyInRoot` covers this, and `isRoot` had no other
  caller. When two configured roots overlap (root B is a project folder of root A), a file directly
  in B was skipped before and is now accepted through A. This matches what `Discover` returns, so
  the full sync already indexed such files; the default config has no overlapping roots.
- **Recommendation**: No change needed. Optionally note the overlap case in the comment.

### [INFO] Test trigger uses `context.Background()`

- **Category**: Test quality
- **File**: `internal/collector/codex/watcher_test.go:127`
- **Problem**: The trigger closure creates `context.Background()` while `t.Context()` exists.
  AGENTS.md asks to pass the context down (contextcheck). A sync that runs during cleanup is not
  cancelled.
- **Recommendation**: Capture `t.Context()` (or the run `ctx`) in the closure.

### [INFO] Wrong task ID in the `@created-by` tag of the new daemon test

- **Category**: Maintainability
- **File**: `internal/app/run_codex_test.go:179`
- **Problem**: `TestRunWatcherSyncsAppendedCodexLines` has `@created-by T025`. T025 is the Phase 5
  backfill test task (`tasks.md:139`). The test belongs to the Phase 4 fix round (US2, T023/T024).
  The tag points a reader to the wrong task.
- **Recommendation**: Change the tag to the Phase 4 task (for example `T023`) or to the phase fix
  label that the project uses.

## Checks of the fix-round claims

- **FR-026 (Claude Code unchanged)**: only `internal/collector/codex/collector.go:24` sets
  `QuietMissingRoots`; the Claude Code collector never sets it, so the new branch at
  `watcher.go:165` is dead for Claude Code sources. The fix commit does not change
  `internal/collector/claudecode/watcher_test.go`. The Claude Code watcher tests
  (`-run "Watcher|QuietMissing"`) pass.
- **Quiet path and non-ENOENT errors**: the first failure of a root is quiet only for
  `os.ErrNotExist`; a permission error or another failure on the first try raises the warning. The
  one gap is a root that was quiet first and fails differently later (INFO above).
- **New daemon test and the real home**: `HOME`, `USERPROFILE` and `CODEX_HOME` point to a short
  `os.MkdirTemp("", "kb")` folder; `config.Config` gets an explicit `DataDir`, so `APPDATA` and
  `LOCALAPPDATA` are not read; `MEMORTEX_TEST_CLAUDE_COMMAND` is a missing command; no fixed port.
  The test cannot read the real user home.
- **New daemon test and flakiness**: low risk. The watch starts before `afterReady`, and the
  append happens only after the first sync stored segments, so the watch of the day folder exists
  by then. If an event were lost, the idle re-read (60 s) still syncs the open segment inside the
  90 s limit. The codex source interval is 900 s, so no periodic full sync can hide a broken
  watcher path in this window. Measured run: 6.1 s.

## Positives

- The fix is narrow (4 lines) and keeps the retry: a Codex install after the daemon start is still
  picked up on the next idle tick.
- The new codex watcher tests read the warnings only after a clock step, and the ticks channel is
  read only after `Run` added the roots, so the checks are deterministic. They also check the log
  text, not only the warning table.
- The new daemon test closes the User Story 2 end-to-end gap: write in a codex root → app watcher →
  `TriggerWatcher` → `claudeCodeJob` dirty sync → stored segments, with no manual trigger after
  the append.
- FR-026: the Claude Code watcher test file only gains a test in this phase; no expectation changed.
- The incremental tests cover all T021 items (resume, carded segments unchanged, SC-003 zero
  re-sync, cut last line, truncation, idle re-read, restart).
- All new tests use short temp dirs, an injected `Getenv` or `t.Setenv` for HOME, USERPROFILE and
  CODEX_HOME, no fixed ports and no real external programs.

## Fixed after this review

Commit `04242e1` (phase runner, after this report):

- WARNING (old `watch_failed` kept alive by quiet missing roots): fixed. The `unwatched` map now
  marks each root as warned or quiet; the warning is cleared when no warned root is left. New test
  `TestCodexWatcherQuietRootsClearOldWarning` (red without the fix).
- INFO (a quiet missing root that later fails with another error is never reported): fixed in the
  same change; a non-`ErrNotExist` error on a quiet root raises the warning.
- INFO (wrong tag `@created-by T025` in `internal/app/run_codex_test.go`): fixed to `T024`.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=1 info=6 report=specs/013-more-agent-collectors/reviews/phase-4-workflow-kit-review.md
