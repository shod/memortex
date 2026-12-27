# Code Review: Phase 3

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (T014–T020 and the fix commit 6b11cf5, 8 commits;
re-review after a fix round)
**Files reviewed**: 21
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Status of the previous findings

The previous report had 2 CRITICAL, 3 WARNING and 5 INFO findings. The review checked each fix
in the code.

### Fixed: the codex collector has no scope gate in team-only mode (was CRITICAL)

`codexSet` now holds the claude_code set (`internal/app/collectors.go:77`). `codexSet.collector`
takes `s.cc.baseOptions(src)` under `s.cc.mu` (`internal/app/collectors.go:103-105`).
`baseOptions` sets `Gate = s.gate.claudeCode()` when the gate exists
(`internal/app/collectors.go:228-230`). `run.go:580` calls `ccSet.setGate` before `lc.Start`, so
the gate exists before the scheduler builds the first codex collector.
`TestTeamOnlyGateReachesCodexCollector` (`internal/app/team_only_wiring_test.go:135`) goes
through `registerCollectors` and `set.codex.factory()`. Its gated case stores no item from a
personal cwd. Without the gate the item is stored, so the test fails when the gate is lost.

### Fixed: the daemon test for an unknown kind uses `codex` (was CRITICAL)

`cmd/memortex/scheduler_test.go:141` now seeds `no-such-kind`. The `sources.kind` column has no
CHECK constraint (`internal/store/migrations/0001_init.sql:14`), so the raw insert works. The
assertions did not change. `internal/app/scheduler/runs_test.go:20` still uses `codex` as the
unknown kind, but that test uses its own registry without a codex factory, so it stays correct.

### Fixed: the codex collector gets no repository probe (was WARNING)

`baseOptions` passes `Repos: s.probe` and `OnRepoFacts: s.wakeScope`
(`internal/app/collectors.go:225-226`). `TestCodexCollectorGetsRepoProbe`
(`internal/app/team_only_wiring_test.go:180`) checks that a codex session in a git repository
calls the wake function.

### Fixed: the `Delete` label is absolute (was WARNING)

`fileChange` now sets `Label: relativeToCwd(path, b.p.cwd)` (`internal/collector/codex/items.go:160`).
The unit test expects `old.go`, and the new end-to-end test `TestSyncDeleteMarkerIsRelativeToCwd`
(`internal/collector/codex/collector_test.go:521`) checks the segment text for `[Delete: old.go]`
and for no absolute path.

### Fixed: no daemon-path test creates the codex source (was WARNING)

`TestRunCreatesAndSyncsCodexSource` (`internal/app/run_codex_test.go:49`) runs `runDaemonWith`
with the default registry. It checks the codex source row and one stored item from
`$CODEX_HOME/sessions`. A removed `ensureCodexSource` call or a removed codex registration fails
it. The test sets `HOME`, `USERPROFILE` and `CODEX_HOME` to a short `os.MkdirTemp("", "kb")`
folder, and sets `MEMORTEX_TEST_CLAUDE_COMMAND` to a missing command. The codex roots resolve only
from `CODEX_HOME` and `USERPROFILE`/`HOME` (`internal/collector/codex/config.go:57-65`), and the
claude_code root from `USERPROFILE` (`internal/collector/claudecode/config.go:72`), so the test
does not read the real user home.

### FR-026: Claude Code behavior did not change

`claudeCodeSet.collector` now calls `baseOptions` and then sets `Config`
(`internal/app/collectors.go:253-254`). The fields and values are the same as before:
`SourceID`, `LLMWorkDir`, `Store`, `Getenv`, `Logger`, `ProjectRules`, `Repos`, `OnRepoFacts`
and the gate. The call still runs under `s.mu`. The lock order is codex `mu` then claude_code
`mu`; no path takes them in the other order, so the shared lock cannot deadlock.

## Findings

### [INFO] `gitBranch` from `session_meta.git.branch` is not read (still open)

- **Category**: Spec compliance
- **File**: `internal/collector/codex/parse.go:64`
- **Problem**: contracts/codex-format.md "Session meta" lists `gitBranch` from
  `session_meta.git.branch` when present. `metaLine` has no `git` field, so the key is never
  set. T016 does not list the key, so this is possibly planned for later.
- **Recommendation**: Read `git.branch` into `Event.GitBranch`, or remove the row from the
  contract.

### [INFO] A missing `exit_code` counts as success (still open)

- **Category**: Correctness
- **File**: `internal/collector/codex/items.go:43`
- **Problem**: Possible problem. `Exit int` decodes a missing or `null` `exit_code` as `0`. A
  command that failed or was declined without an exit code then gives no `TOOL ERROR` line.
- **Recommendation**: Use `*int` and treat a missing value together with a non-`completed`
  status as an error, if real samples show such items.

### [INFO] Failed-patch `stderr` can hold file lines (still open)

- **Category**: Security
- **File**: `internal/collector/codex/items.go:48`
- **Problem**: Possible problem. The contract allows the last 20 lines of `stderr` for a failed
  change. Codex patch errors often quote the expected lines of the file, so a small part of a
  file body can reach a segment (FR-015). Redaction still applies.
- **Recommendation**: Check a real failed-patch sample (T041) and cut `stderr` to its first line
  if it quotes file content.

### [INFO] In-process daemon tests now also read the real `~/.codex` folder

- **Category**: Test quality
- **File**: `internal/app/idle_test.go:70` (also the other `runDaemonWith` tests without a test
  registry, for example `internal/app/carder_e2e_test.go`)
- **Problem**: Possible problem. `run.go:505` now ensures the codex source on every start. The
  older in-process daemon tests in `internal/app` run with the default registry and do not set
  `HOME`, `USERPROFILE` or `CODEX_HOME`. On a developer machine they sync the real
  `%USERPROFILE%\.codex\sessions` into a temp database. The same was already true for
  `~/.claude/projects`, so this extends an existing pattern; no LLM runs, because the claude
  command is missing. `TestRunCreatesAndSyncsCodexSource` also probes the fixture cwd
  `C:\Projects\demo-app` on the real file system.
- **Recommendation**: Add a shared test helper (or a `TestMain`) in `internal/app` that points
  `HOME`, `USERPROFILE` and `CODEX_HOME` to a temp folder for every daemon test. Track it as a
  backlog issue.

### [INFO] A dialect `Meta` key can shadow an engine meta key (still open)

- **Category**: Maintainability
- **File**: `internal/collector/claudecode/build.go:319`
- **Problem**: `ev.Meta` keys go through `setMeta` before the engine sets `root`. A dialect that
  sends `root`, `cwd_excluded` or `item_stream` changes engine state. Codex sends only
  `originator` and `client_source`, so there is no bug now.
- **Recommendation**: Skip reserved keys in the loop, or document the reserved keys on
  `Event.Meta`.

### [INFO] `relativeToCwd` copies the engine `relativePath`

- **Category**: Maintainability
- **File**: `internal/collector/codex/items.go:174`
- **Problem**: The new function is a copy of `relativePath` in
  `internal/collector/claudecode/normalize.go:238`. The comment says so. A later fix in one copy
  (for example a UNC or drive-letter case) can miss the other, and `Edit` and `Delete` markers
  then render paths differently.
- **Recommendation**: Export one helper from the claudecode engine (for example
  `claudecode.RelativePath`) and call it from the codex dialect.

The previous INFO "`codexSet.collector` repeats `claudeCodeSet.collector`" is resolved: both sets
now call `baseOptions`.

## Positives

- The fix removes the cause of the earlier gaps: one `baseOptions` helper now builds the shared
  options for both agents, so the gate, the probe and the wake function cannot drift apart.
- Each fix has a test that fails without it: the gate test, the probe test, the delete-marker
  end-to-end test and the daemon-path test.
- The daemon-path test uses short temp folders, a missing claude command, no fixed port, and
  isolates `HOME`, `USERPROFILE` and `CODEX_HOME`.
- FR-026 holds: the Claude Code options are the same, and the engine changes from T014–T019 keep
  `externalID`, the retention rule and the watcher warning.
- `Event.Meta` values go through `setMeta` → `redactMeta` before `meta_json`; new log texts use
  fixed messages.

REVIEW_RESULT: critical=0 warning=0 info=6 report=specs/013-more-agent-collectors/reviews/phase-3-workflow-kit-review.md
