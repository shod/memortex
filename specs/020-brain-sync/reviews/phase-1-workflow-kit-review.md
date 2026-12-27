# Code Review: Phase 1

**Date**: 2026-11-13
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...HEAD (commits 156c6f6 T001, 84d0ae9 T002)
**Files reviewed**: 3 (`.go-arch-lint.yml`, `internal/brainsync/doc.go`, `internal/brainsync/testdata/README.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] New architecture rule still needs the human approval it declares

- **Category**: Spec compliance
- **File**: `.go-arch-lint.yml:33`, `.go-arch-lint.yml:81-82`
- **Problem**: The new component `brainsync` and its rule `mayDependOn: [store, redact, export, platform]` carry the comment "needs human approval". AGENTS.md and plan.md (line 190) require a human decision for `.go-arch-lint.yml` changes. The rule matches plan.md (lines 80, 105) and tasks.md T001 exactly, so this is a process reminder, not a defect.
- **Recommendation**: Get the human approval before the merge of the feature branch. Then change the comment to "approved <date>", the same as the existing `store` and `redact` rules.

### [INFO] Possible gap: `badfm/` fixture list does not name the origin mismatch case

- **Category**: Spec compliance
- **File**: `internal/brainsync/testdata/README.md:10`
- **Problem**: Possible. The contract `contracts/sync-folder.md:125` also maps "card `origin` is not the folder instance id" to the warning kind `bad_frontmatter`. The README line for `badfm/` lists only parse errors, missing keys and bad values. A later test author can miss this case.
- **Recommendation**: When the `badfm/` fixtures come with their tests, add a note with an `origin` that does not match `instance.json`, or add a separate fixture for it.

## Positives

- The `.go-arch-lint.yml` component, comment and dependency rule match tasks.md T001 and plan.md word for word.
- `brainsync` may depend on `redact`, so the import path can satisfy the AGENTS.md rule "collected text goes through `internal/redact`".
- No dependency cycle: `export` depends only on `store` and `redact`.
- `doc.go` has the exact package comment from T001.
- The testdata README lists all seven planned fixtures from T002, and the warning kinds match the contract table (`partial`, `bad_frontmatter`, `unknown_format`, `conflict_copy`). It links to the folder contract.
- All new text is in English, as AGENTS.md requires.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/020-brain-sync/reviews/phase-1-workflow-kit-review.md
