# Code Review: Phase 3

**Date**: 2026-12-03
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD (tasks T005-T015, T001 helper)
**Files reviewed**: 27
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] A manual sync of a disabled source of an off kind does not say that the collector is off

- **Category**: Spec compliance
- **File**: `internal/app/scheduler/scheduler.go:614`
- **Problem**: `handleSources` drops a disabled source row before the switch check. So
  `POST /sync` for a source that is disabled and also off gives `202` with `started: []` and no
  `off` field. FR-008 says that a sync of only this source answers that the collector is off.
  `data-model.md` shows the state "off and `enabled = 0`" as `disabled (config)`. T006 and the
  `TriggerReport` comment limit `Off` to enabled sources, so the code follows the tasks. This is a
  possible gap in the spec text, not a collection risk: nothing runs.
- **Recommendation**: Decide which text is right. Either add "enabled" to FR-008 or to
  `contracts/outputs.md`, or list a requested disabled source of an off kind in `Off`.

### [INFO] The watched-folder check of the watcher skip test does not check what it says

- **Category**: Test quality
- **File**: `internal/app/collectorswitch_wiring_test.go:157`
- **Problem**: The `select` takes the first watched folder and does not check it. With a correct
  skip there is only one watcher with one root, so the loop at line 163 normally checks nothing.
  Also, `strings.Contains(dir, tc.kind)` can match the folder of the kind that is on, because
  `t.TempDir()` holds the subtest name (`claude_code_off`, `codex_off`). The test still fails for a
  missing skip through the "collector built" checks below, so the wiring is covered.
- **Recommendation**: Keep the first folder and check it too. Compare each folder with
  `roots[tc.kind]`, not with the kind name.

### [INFO] Two test helpers answer the same question

- **Category**: Maintainability
- **File**: `internal/app/collectorswitch_helpers_test.go:222`
- **Problem**: `switchClaudeStored` (T001) and `switchItemExists` (T010, line 316) both tell whether
  a source of a kind holds an item. The older helper also hides store errors.
- **Recommendation**: Use `switchItemExists` in `TestSwitchHelpersSmoke` and remove
  `switchClaudeStored`.

## Notes

- No full test run was made in this review. Only `TestStartWatchersSkipsOffKinds` ran, and it
  passed.
- The status, API source list, TUI, panel badge and doctor views of FR-009, and the user guide
  (FR-011, `docs/setup.md`), belong to phases 5 and 6. This review does not report them.

## Positives

- All three batch selections of `NextBatch` use the same constant condition with `json_each(?)`.
  The tests prove that skipped rows do not change and that the usual order stays.
- The switch is wired at each point that starts work: default source, scheduler, watcher start and
  carder. Each point has a test that fails when the caller does not use the config.
- The US1 end-to-end test goes through the config file, the daemon, the store and the API. It makes
  the Codex segments the newest ones, so a missing skip cannot pass by chance.
- Unknown key names are cleaned, redacted and cut before the log, and the fallback text fails
  closed.
- With no switch, the behavior and the JSON of `POST /sync` stay the same (`off` has `omitempty`).

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/042-agent-collector-switch/reviews/phase-3-workflow-kit-review.md
