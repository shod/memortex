# Code Review: Phase 6

**Date**: 2026-11-29
**Feature**: specs/033-due-items
**Scope**: git diff 033-due-items...HEAD (commits c78c253 T025, eb16e89 T026 empty)
**Files reviewed**: 1
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The list_due surface parses the text, not the structured answer

- **Category**: Test quality
- **File**: `internal/app/due_scope_controlset_test.go:110`
- **Problem**: `dueControlMCP` reads only the text content and rebuilds the items with the regex at
  line 125. The tool also returns the typed `DueAnswer` as structured content
  (`internal/mcpserver/tools.go:265`), but the test never checks the `scope` field of that structured
  answer on the MCP surface. A line that does not match the regex is dropped without an error. The
  earlier subtests catch a full format break (the team count would be wrong), but a structured `scope`
  that differs from the text label would pass.
- **Recommendation**: Decode `res.StructuredContent` into `mcpserver.DueAnswer` (as
  `decodeStructured` does in `internal/mcpserver/helpers_test.go:76`) and run `dueControlCheck` on it.
  Keep the text check as a second assertion, or count the item lines and compare with `len(Items)`.

### [INFO] The broken-allowlist step does not prove that the notes became personal

- **Category**: Test quality
- **File**: `internal/app/due_scope_controlset_test.go:224`
- **Problem**: After the broken `sources.yaml`, the test checks only that a `team` request is empty.
  Spec User Story 4, scenario 3, says the answer is empty "because every item is `personal`". An empty
  team answer for another reason (for example, the recompute removed the items) also passes.
- **Recommendation**: In the same subtest, ask with scope `personal` and expect `3*perSource`
  personal items and 0 team items.

### [INFO] The "missing allowlist" case of scenario 3 has no test

- **Category**: Spec compliance
- **File**: `internal/app/due_scope_controlset_test.go:219`
- **Problem**: Spec User Story 4, scenario 3, covers "a missing or broken allowlist". The test covers
  only a broken `sources.yaml`. T025 asks only for the broken case, so this is not a task gap.
  Possible coverage of the missing case exists in the feature 030 scope tests.
- **Recommendation**: Optionally remove `sources.yaml` (or the bundle folder), run
  `runner.recompute` and check that a `team` request is empty.

### [INFO] The explicit scope `all` is not tested on this control set

- **Category**: Spec compliance
- **File**: `internal/app/due_scope_controlset_test.go:214`
- **Problem**: The phase "Independent Test" in `tasks.md:134` names `team`, `personal` and `all`.
  The test sends no scope instead of `all`. The default scope `all` has a test in
  `internal/mcpserver/due_tool_test.go:110` and `internal/mcpserver/due_input_test.go:145`, but not on
  the control set with team and personal notes.
- **Recommendation**: Optionally add `ask("all")` and expect `2*perSource` team and `perSource`
  personal items, the same as the no-scope request.

### [INFO] T025 and T026 are not marked done in tasks.md

- **Category**: Maintainability
- **File**: `specs/033-due-items/tasks.md:139`
- **Problem**: Possible: T025 (line 139) and T026 (line 143) still show `[ ]`, while the tasks of
  phases 3-5 show `[x]`. phase-runner can mark them at the phase merge; if it does not, the task list
  will be out of date.
- **Recommendation**: Make sure that the phase merge marks T025 and T026 as `[x]`.

## Positives

- The test uses the real collector, store, scope runner, `list_due` tool and `due` CLI, so it checks
  the full path of SC-002 and intent SC-8 on both surfaces.
- All three sources get the same owners and dates (`dueControlNotes`), so only the scope can tell the
  items apart. This is the control-set design that the spec asks for.
- It covers both team source kinds: an allowlisted repository and a mapped team folder with a long
  name (the high_entropy redaction case from the feature 030 review).
- `dueControlCheck` fails on any item whose scope is not `team` or `personal`, so every item must
  carry its scope (FR-015).
- The due dates use the local date, the same as the server "today", and the window of 30 days keeps
  the result stable across midnight.
- It reuses the existing helpers (`newMdLifeEnv`, `mdControlWriteBundle`, `useConfigStore`,
  `runDueCLI`, `callText`) and follows the style of `markdown_scope_controlset_test.go`.
- T026 follows its task text: no gap was found, the commit is empty and its message records that
  T025 passed without a change (eb16e89).
- The test has `@created-by T025` and `@spec SC-002` tags.

REVIEW_RESULT: critical=0 warning=0 info=5 report=specs/033-due-items/reviews/phase-6-workflow-kit-review.md
