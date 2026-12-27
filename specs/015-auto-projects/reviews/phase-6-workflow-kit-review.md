# Code Review: Phase 6 (Polish & Cross-Cutting Concerns)

**Date**: 2026-11-10
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (base 49b05e1ad678e4b0745dd6de972d7b583a727386, 1 commit: 0c8f3c4)
**Files reviewed**: 3 (`README.md`, `docs/design/architecture.md`, `specs/004-claude-code-collector/research.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none
**Constitution**: `.specify/memory/constitution.md` not read in this run

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Phase 6 diff holds only T016; T017 result is missing

- **Category**: Spec compliance
- **File**: `specs/015-auto-projects/tasks.md:128`
- **Problem**: The phase diff contains only the T016 docs commit. T017 asks for the manual check result in `specs/015-auto-projects/checklists/manual-check.md`. This file does not exist (the folder has only `requirements.md`). The tasks file says not to run the backfill on the live database before T017 passes. T018 (`mise run check`, `graphify update .`) also has no trace in the diff.
- **Recommendation**: Run T017 on a copy of `memortex.db` and commit `checklists/manual-check.md` before the phase merge. Run T018 after that. If T017 and T018 run after this review, review the phase again.

### [INFO] T016 is not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/015-auto-projects/tasks.md:127`
- **Problem**: T016 is still `- [ ]`, but its work is in commit 0c8f3c4. T001-T015 are all `- [x]`. Possible bookkeeping gap only.
- **Recommendation**: Mark T016 `[x]` when the phase is finished.

### [INFO] Superseded note in R12 has a different form

- **Category**: Maintainability
- **File**: `specs/004-claude-code-collector/research.md:144`
- **Problem**: The other R12 bullets use a bold label (`- **Decision**:`, `- **Rationale**:`). The new line is a plain bullet with no label and no final period. The words "for items" are copied from the task and can be unclear to a reader. The text matches what T016 asked for, so this is cosmetic.
- **Recommendation**: Optionally write it as `- **Superseded**: for items by specs/015-auto-projects/research.md R2.`

## Positives

- The README row matches the real CLI usage `backfill-projects [--dry-run] [--json]` in `internal/app/cli.go:124`.
- The README row tells the user to stop the daemon first, which matches research R4.
- The architecture paragraph matches `ProjectFromCwd` in `internal/store/projectslug.go:13`: last path part, lower-case slug, no project for an empty path, a drive, a UNC root and the home folder.
- The architecture paragraph links to the spec folder and research R1, R2 and does not copy the spec text.
- `docs/prd.md` and `docs/intent.md` are not changed, as T016 requires.

REVIEW_RESULT: critical=0 warning=1 info=2 report=specs/015-auto-projects/reviews/phase-6-workflow-kit-review.md
