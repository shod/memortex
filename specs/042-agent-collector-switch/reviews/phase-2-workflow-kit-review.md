# Code Review: Phase 2

**Date**: 2026-12-02
**Feature**: specs/042-agent-collector-switch
**Scope**: git diff 042-agent-collector-switch...HEAD (commits 7281b20, 6902ab5, a15e0ac; tasks T002-T004)
**Files reviewed**: 6
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Some valid TOML forms give an error or a problem with no position

- **Category**: Spec compliance
- **File**: `internal/config/collectors.go:132`
- **Problem**: `contracts/config.md` shows the start error with `<path>:<line>:<column>`.
  `collectorPosition` finds a position for a key under a plain `[collectors]` header and for a
  `[collectors.<name>]` sub-table. By reading the code, it returns 0, 0 for these forms: the dotted
  key `collectors.codex = "off"`, the inline table `collectors = { codex = "off" }`, and a key under
  a header with a trailing comment, such as `[collectors] # switches`. The last form comes from the
  existing `tableKeyPosition` (`internal/config/config.go:752`), which does not cut the comment. The
  error still names the key, so FR-010 holds. No test covers these forms.
- **Recommendation**: Optionally let `tableKeyPosition` read headers with `tableHeader`, which
  ignores the text after `]`. Add one test case for a header with a comment. The dotted and inline
  forms can stay without a position.

### [INFO] `CollectorProblems` holds the raw key name; phase 3 must mask it

- **Category**: Security
- **File**: `internal/config/collectors.go:121`
- **Problem**: The message of an unknown key contains the key name as the user wrote it, with no
  mask and no length limit. A quoted key can be long, can hold control characters, or can be a
  secret that the user pasted in the wrong place. No code logs the value in this phase. Research R2
  and T010 say that the daemon masks and cuts the name. The text of T015 asks only for "one warning
  in the log", so no planned test is named for the mask.
- **Recommendation**: In T010 or T015, add a test with a secret-like unknown key. It must fail when
  the log line holds the raw name.

## Notes

- The new config fields have no consumer in the daemon yet. This is the planned state of phase 2
  (`tasks.md` checkpoint "Nothing uses them yet"), so this review does not report it as unwired.
- The one-line change in `TestTemplateKeysMatchStructs` (`internal/config/template_test.go`) was
  approved by the user. It only adds the three `collectors.<kind>` keys to the expected list. All old
  checks stay, and `research.md` R2 records the reason.
- The review did not run the test suite again. The caller reported that format, lint, arch and the
  full tests passed for this branch.

## Positives

- The zero value of `Collectors` keeps all collectors on, so a config with no switch keys behaves as
  before (SC-005).
- A wrong type stops the load with a fixed message that holds no value. The tests check this with a
  secret-like value in a string, an array, a sub-table and a non-table `collectors` key.
- Unknown keys are sorted, so the order of the problems is stable. A known key still applies when
  unknown keys are present.
- The tests check exact messages, positions, the fixed order of `OffKinds()` and `false` for kinds
  with no switch.
- The template block matches `contracts/config.md`, and its test loads the uncommented block for
  Linux and Windows.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/042-agent-collector-switch/reviews/phase-2-workflow-kit-review.md
