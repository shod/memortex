# Code Review: Phase 6

**Date**: 2026-12-03
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD
**Files reviewed**: 5
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 4 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 1 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The bad-value test drops the fake claude command

- **Category**: Stack rules (tests start no real external program)
- **File**: `internal/app/collectorswitch_guide_test.go:38-39`
- **Problem**: `newSwitchEnv` sets `MEMORTEX_TEST_CLAUDE_COMMAND`, but the test calls `Main` with an environment function that always returns `""`. `runCommand` reads the variable through that function (`internal/app/run.go:205`), so `hooks.claudeCommand` is empty and the daemon would use `claude` from `PATH`. This matters in the case that the test guards: if a bad value no longer stops the start, a real daemon runs with the real command. The test then fails after the timeout, but it cannot stop that goroutine, because `Main` listens only for OS signals.
- **Recommendation**: Pass an environment function that returns the fake command for `claudeCommandEnv` (or pass `os.Getenv`) and `""` for the other names.

### [INFO] The definition of "segment" is not correct

- **Category**: Correctness
- **File**: `docs/setup.md:295-296`
- **Problem**: The guide says that a segment is a part of a session that waits in the queue for the LLM. A segment is a stored part of a session in any state. The example at `docs/setup.md:319` shows 40 segments and only 3 waiting, which contradicts the definition.
- **Recommendation**: Write "A segment is a part of a session. A new segment waits in a queue for the LLM."

### [INFO] The error position is not always present

- **Category**: Correctness
- **File**: `docs/setup.md:328-329`
- **Problem**: The guide says that the error names the line and the column. For the dotted form (`collectors.codex = "x"`, the form that `quickstart.md` uses) or an inline table, `collectorPosition` (`internal/config/collectors.go`) finds no position and returns `0, 0`, so the error omits it. The table form that the guide shows does give the position.
- **Recommendation**: Limit the statement to the `[collectors]` table form, or teach `collectorPosition` the dotted form.

### [INFO] The steps to add the table do not say where to add it

- **Category**: Correctness
- **File**: `docs/setup.md:281-286`
- **Problem**: Possible user trap. If the user adds the `[collectors]` lines above a top-level setting such as `api_port`, TOML puts that setting into the table. The daemon then only logs an unknown-key warning and ignores the setting.
- **Recommendation**: Write "Add these lines at the end of the file".

### [INFO] Small gaps around the status example and the doctor section

- **Category**: Correctness
- **File**: `docs/setup.md:316-321`
- **Problem**: The status example follows "Turn off the Codex collector", but its last line also needs `cursor = false`, and the text does not say so. Also, the `SKIP` row of the doctor table in section 12 (`docs/setup.md:374`) does not name the new reason: the collector is off in the config.
- **Recommendation**: Say that the example has `codex` and `cursor` off. Add the config reason to the `SKIP` row.

### [INFO] The log assertion matches only the kind, not the source name

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_guide_test.go:155-166`
- **Problem**: The filter looks for string values that contain `claude_code`. The default source name is `claude-code`, so a log record of a run or a watcher that names only the source would pass this assertion. The row counts at line 152 still fail for such a regression (no source row, no sync run), so the test as a whole can fail.
- **Recommendation**: Also match the source name `claude-code`.

## Positives

- The statements of the new guide section agree with the code for the three keys and defaults, the queue skip (also for retries), manual sync with the tray and panel messages, the default sources, the hidden status fields, the `stored:` and `no source yet` lines, the warning for unknown keys and the two doctor skips.
- All four new tests pass. With a `go test -overlay` mutation (no repository file changed) that removed the carder skip and created the Claude Code default source although its switch was off, `TestGuideQuickstartManualCheck` and `TestGuideOffCodexStillMakesClaudeCodeCards` both failed.
- `TestGuideOffCodexStillMakesClaudeCodeCards` is not vacuous: the Codex fixture is newer than the Claude Code fixture, so a carder without the skip takes the Codex segments first.
- The time format fix in `contracts/outputs.md` matches the RFC 3339 output of `memortex status`.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/042-agent-collector-switch/reviews/phase-6-workflow-kit-review.md
