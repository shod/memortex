# Code Review: Phase 6

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (commit fc90f98)
**Files reviewed**: 1 (`internal/collector/claudecode/secrets_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Phase 6 tasks: T014 (code change, reviewed here), T015 (manual check, done by a person, not in the diff),
T016 (gate run by the orchestrator, not in the diff).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The test does not check that no extra project is created

- **Category**: Test quality
- **File**: `internal/collector/claudecode/secrets_test.go:321`
- **Problem**: The test checks that `stargazer` and `acme-b2c` exist, but not that they are the only
  projects. A possible regression that also creates a worktree project with a masked slug
  (for example a `[redacted]`-based slug) would still pass, because a masked slug holds no leak value.
- **Recommendation**: Add `if n := countProjects(t, e); n != 2 { t.Errorf(...) }` (the helper exists in
  `project_test.go:40`), so the test also proves that the sessions go only to the main projects.

### [INFO] Possible gap: no configured-root (Orca) worktree case in the secret test

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/secrets_test.go:298`
- **Problem**: SC-005 asks for 0 secrets in stored project names, slugs and paths on the secret test set.
  T014 names only the Claude Code and herdr layouts, and the test follows T014. The FR-004 layout
  (`projects.worktree_roots`, Orca) has no secret case, so a secret in `<root>\<repo>\<name>\<sub>`
  is not checked here.
- **Recommendation**: Optional: add a third session with `ProjectRules.WorktreeRoots` set (for example
  `C:\Work\orca`) and a secret worktree name and sub-folder.

## Positives

- Secrets are built at run time with the existing `secretToken` helper and prefixes (`ghp_`, `glpat-`),
  so the secret scanner stays quiet and the values are deterministic.
- The test checks all three stored fields (`slug`, `name`, `local_path`) for every project row, which
  matches SC-005 exactly.
- It reuses the existing helpers (`resolveEnv`, `lowFilter`, `syncFull`, `projectBySlug`) and the file
  pattern; no new test infrastructure.
- It goes through the full `Sync` path, so it proves the redact-before-store rule end to end.
- Traceability tags (`@created-by T014`, `@spec FR-001, FR-002, SC-005`) are present.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/016-worktree-projects/reviews/phase-6-workflow-kit-review.md
