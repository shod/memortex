# Code Review: Phase 1

**Date**: 2026-12-02
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD (commit 30b51eb, task T001)
**Files reviewed**: 1
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The environment guard against the real claude command has no effect here

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_helpers_test.go:54`
- **Problem**: Only `runCommand` reads `MEMORTEX_TEST_CLAUDE_COMMAND` (`internal/app/run.go:202`). The
  helper starts `runDaemonWith` and does not set `runHooks.claudeCommand`, so the variable changes
  nothing. The comment at lines 47-48 says that the helper makes sure that no run starts the real
  `claude` command. In fact `TestMain` gives this protection (`internal/app/main_test.go:17`). No
  paid call is possible now, but the comment points a reader to the wrong guard.
- **Recommendation**: Set `claudeCommand` in the `runHooks` literal of `start` to the missing command,
  or change the comment to name `TestMain` as the guard. The `t.Setenv` line can stay, because
  `AGENTS.md` asks for it.

### [INFO] The smoke test checks less than its comment says

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_helpers_test.go:280`
- **Problem**: With the API on, the test checks only that `Status` returns no error. The test also
  passes a fake provider, but no assertion proves that the daemon uses it (no card or provider call
  is checked). Later tests of this feature depend on both: they count provider calls and read status
  fields.
- **Recommendation**: Check at least one field of the `Status` answer, for example the state
  `running`. Wait for one card, or count the calls of the fake provider.

### [INFO] `switchClaudeStored` is a second, weaker copy of `codexItemStored`

- **Category**: Maintainability
- **File**: `internal/app/collectorswitch_helpers_test.go:221`
- **Problem**: The function repeats the body of `codexItemStored`
  (`internal/app/run_codex_test.go:55`) with another kind. It also returns only one boolean. It gives
  `false` for a missing source row, a missing item and a store open error. The planned tests T015 and
  T016 must prove that an off kind has no source row. A negative check with this helper cannot prove
  that, and it can pass when the store does not open.
- **Recommendation**: Add one helper that takes the kind and the session id and returns
  `sourceFound` and `itemFound`. Make negative checks fail on a store error.

## Positives

- The helpers drive the real path: config file, `config.Resolve`, `runDaemonWith`, store and local API.
- `HOME`, `USERPROFILE` and `CODEX_HOME` point to a short temporary folder, so the test does not read
  real session folders.
- No fixed port: the API uses `loopbackPort` or is off.
- The ready hook avoids a false "ready" from the log of an earlier run, which matters for restart
  tests. The comment gives this reason for the difference from `startAPIRun`.
- Waits scale with `perfslack`, and the cleanup stops the daemon before the temporary folders go away.
- The smoke test covers both API modes and checks `run.json` and the exit code.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/042-agent-collector-switch/reviews/phase-1-workflow-kit-review.md
