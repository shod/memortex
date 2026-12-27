# Code Review: Phase 6

**Date**: 2026-12-02
**Feature**: specs/013-more-agent-collectors
**Scope**: git diff 013-more-agent-collectors...HEAD (branch `phase/6-013-more-agent-collectors`, commits of T028 and T029)
**Files reviewed**: 6
**Rules loaded**: memortex-review
**Rules not loaded**: none

Phase 6 is User Story 4: long autonomous Codex runs become one short digest. T028 adds the digest tests.
T029 maps the legacy `plan_update` event to a `TodoWrite` tool_use. It also fixes the night-run fixture
builder, regenerates `codex_run_night.jsonl` and adds `codex_run_night.digest.golden`.

## Verification notes

- **"300 tool calls" (spec.md line 180, SC-004)**: the fixture has 293 planned commands, 5 failed
  attempts and 2 plan updates, so 300 tool calls in total. The Claude Code night fixture
  (`internal/collector/claudecode/fixtures_test.go:323-351`) also counts its 2 `TodoWrite` calls inside
  its 300 calls, and `normalize.go:110` counts every `tool_use` block. The interpretation is consistent.
- **TodoWrite input shape**: `planEvents` emits `{"todos": []any{map[string]any{"content", "status"}}}`.
  `claudecode.todoItems` (`normalize.go:169-176`) reads exactly `input["todos"].([]any)`, then
  `m["content"].(string)` and `m["status"] == "completed"`. The shape matches.
- **Edge cases**: a missing or unknown status counts as not done; an empty step gives an empty plan line;
  a non-array `plan` makes the whole `itemLine` unmarshal fail and gives no events (no panic). A huge plan
  is capped by the engine (`maxDigestPlanItems = 30`, `maxDigestPlanChars` per line) and by the 32 MB
  line limit of the reader. Plan text goes through `redactPart` in the digest; the normalized text and
  `todo_first` / `todo_last` hold only counts.
- **Golden file**: 5 200 characters (limit 12 000). It holds the task, the plans, commit messages, error
  first lines, cut agent notes, the final message and the stats line. It holds no file bodies, no command
  output beyond error lines and no secrets. The text is synthetic fixture text.
- **FR-026**: the diff does not touch `internal/collector/claudecode/`. The Claude Code output cannot change.
- **Fixtures**: among the fixtures, only `testdata/codex_run_night.jsonl` changed (8 lines removed at the
  end, ordinals renumbered from 319). The new file is `codex_run_night.digest.golden`. The golden file is
  stored with LF (`git ls-files --eol`: `i/lf w/lf`).
- **T028 task text**: all items are tested: 1 segment, kind `run`, at most 12 000 characters, golden
  equality with `-update`, `tool_calls = 300`, `commits = 3`, `errors = 5`, `todo_first = 0/3`,
  `todo_last = 3/3`, the three commit messages and the five error attempts.
- **T029 task text**: `plan_update` is mapped; `git commit -m` in a PowerShell-wrapped command string
  counts a commit (unit test and the digest test). The T041 part ("if Codex Desktop plan items appear")
  stays open; see INFO 3.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 3 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The night-run digest does not prove the "changed files grouped by folder" part of US4

- **Category**: Test quality
- **File**: `internal/collector/codex/fixtures_test.go:459`
- **Problem**: US4 acceptance scenario 2 (spec.md line 189-192) lists "the changed files grouped by
  folder" as a digest part, and the Independent Test (spec.md line 180-182) asks for "all digest parts".
  `nightRollout` has only command, agent and plan items, so the golden file
  (`testdata/codex_run_night.digest.golden`) has no files block, and `files_changed` is 0. The Codex
  parser already maps `FileChange` items to `Edit` tool_use blocks (`items_test.go:215`), so this part
  is testable now. No Codex test proves that file changes reach the digest of a run.
- **Recommendation**: Add a few `FileChange` items (in two folders) to `nightRollout`, keep the total at
  300 tool calls, regenerate the fixture and golden file, and assert `files_changed` in
  `TestRunNightDigestStats`.

### [INFO] US4 scenarios 1 and 3 are only partly asserted for Codex

- **Category**: Test quality
- **File**: `internal/collector/codex/digest_test.go:68`
- **Problem**: Scenario 1 (a segment below the thresholds is a `dialog`) and the duration path of the run
  threshold have no Codex test; the night fixture spans 5 minutes (`STATS: ... duration=0h5m`) because
  `r.step` is one second, although `task_complete` says 1 hour. Scenario 3 lists `files_changed` and the
  duration in the stats; the test does not check them. The engine is shared and the Claude Code suite
  covers these rules, so the risk is low.
- **Recommendation**: Optional: assert `files_changed` and `duration_min` in `TestRunNightDigestStats`,
  and add one short Codex session that gives kind `dialog`.

### [INFO] The plan_update unit test can panic instead of fail

- **Category**: Test quality
- **File**: `internal/collector/codex/items_test.go:346`
- **Problem**: `todos[0]` is read before the `len(todos) != 2` check. If the mapping gives an empty or
  wrong `todos` value, the test panics with "index out of range" and the real cause is hidden.
- **Recommendation**: Check `len(todos) != 2` first, then read `todos[0]`.

### [INFO] Possible gaps: no test for an unknown status, an empty step or a large plan

- **Category**: Test quality
- **File**: `internal/collector/codex/items.go:122`
- **Problem**: The code handles these inputs safely (see the verification notes), but no Codex test pins
  the behavior. A later change in `planEvents` (for example, a status map) could break it silently.
- **Recommendation**: Optional: add table cases for `status: ""`, `status: "blocked"`, `step: ""` and a
  plan with more than 30 steps.

### [INFO] Possible double count when a session has both plan formats

- **Category**: Correctness
- **File**: `internal/collector/codex/items.go:73`
- **Problem**: The mapping reads only the legacy `event_msg` `plan_update`. If the T041 real samples show
  that the item stream also carries plan items (or both formats in one session), plans can be lost in
  new sessions or counted twice as tool calls. This is possible, not proven: the real samples were not
  checked in this phase.
- **Recommendation**: When T041 samples arrive, check them for plan items and map one format only per
  session (for example, skip `plan_update` when `p.itemStream` is set and a plan item exists).

### [INFO] The golden file has trailing spaces that `.editorconfig` asks editors to strip

- **Category**: Maintainability
- **File**: `internal/collector/codex/testdata/codex_run_night.digest.golden:21`
- **Problem**: Lines 21-23 end with a space (a note cut at 400 characters). `.editorconfig` sets
  `trim_trailing_whitespace = true` for all files. An editor that saves the golden file removes the
  spaces, and `TestRunNightDigestGolden` then fails with an unclear diff.
- **Recommendation**: Add a `.editorconfig` section for `**/testdata/*.golden` with
  `trim_trailing_whitespace = false`, or change the fixture note so the cut does not end at a space.

## Positives

- The tool-call count follows the Claude Code rule exactly (TodoWrite counts as a tool call), and the
  fixture comment explains the 293 + 5 + 2 split.
- `planEvents` emits the exact `todos` shape that the engine reads, so no engine change is needed (FR-025,
  FR-026).
- The golden test fails with a clear message when the golden file is missing, and the digest stays well
  under the 12 000-character limit.
- The commit detection test uses a PowerShell-wrapped command, which is the real Codex shape on Windows.

## Fixed after this review

Test-only fix commit by the phase runner, after this report:

- WARNING (the night-run digest does not prove "changed files grouped by folder"): fixed.
  `nightRollout` now has 2 file-change items with 6 paths in 3 folders; the total stays 300 tool
  calls (287 commands + 5 retries + 2 plan updates + 6 file paths). The golden shows
  `FILES CHANGED (4): internal/parser (2), docs (1), internal/writer (1)`. The engine does not
  count the 2 deleted paths in `files_changed`; this is the shared engine rule. New test
  `TestRunNightDigestGroupsFilesByFolder`.
- INFO (`todos[0]` read before the length check): fixed.
- INFO (no tests for plan edge cases): fixed with `TestItemPlanUpdateEdgeCases`. The parser keeps
  every step; the 30-item cap is in the digest.
- INFO (trailing spaces in the golden file): fixed with a `[*.golden]` rule in `.editorconfig`.

The counts in the line below are the counts of this review, before these fixes.

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/013-more-agent-collectors/reviews/phase-6-workflow-kit-review.md
