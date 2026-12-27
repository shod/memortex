# Code Review: Phase 2

**Date**: 2026-11-10
**Feature**: specs/016-worktree-projects
**Scope**: git diff 016-worktree-projects...HEAD (commits 6fef666 T002, 480c383 T003)
**Files reviewed**: 12
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] New `Options.ProjectRules.Home` path in the collector has no test

- **Category**: Test quality
- **File**: `internal/collector/claudecode/project.go:20`
- **Problem**: `resolveProject` now prefers `c.opts.ProjectRules.Home` and uses `Getenv("USERPROFILE")`/`Getenv("HOME")` only as a fallback. All tests in `internal/collector/claudecode/project_test.go` (and `collector_test.go`, `secrets_test.go`) set only `Getenv`; no test sets `Options.ProjectRules`. So the production wiring path (home from `projectRules(cfg, os.UserHomeDir())` in `internal/app/collectors.go:83`) and the "rules win over env" order are not checked. A regression where the collector ignores `ProjectRules` would stay green, and FR-009 (one rule source for collector and backfill) is not proven at the collector side.
- **Recommendation**: Add a test in `project_test.go` that sets `env.c.opts.ProjectRules = store.ProjectRules{Home: <home>}` with `Getenv` returning a different folder, and checks that a session in `<home>` gets no project. Phase 3 tests (T005) can also set `ProjectRules` instead of `Getenv`.

### [INFO] Stored `local_path` is now the normalized path, not the raw redacted cwd

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/project.go:35`, `internal/store/backfill_projects.go:132`
- **Problem**: Before this phase the collector stored `LocalPath: redacted` and the backfill stored `m.Cwd` as written. Now both store `ref.Path` (spaces trimmed, `/` turned into `\` for Windows paths, trailing separators removed). This matches T002 and data-model.md (`Path` = trimmed cwd), and both writers now agree, which is good. But the phase checkpoint says "the 015 behavior is unchanged": new projects from a cwd like `C:/Projects/Tripbot/` now get a different `local_path` than under 015. Projects that already exist keep the old value (`EnsureProject` does not overwrite), so old and new rows can differ in spelling.
- **Recommendation**: No code change needed if this is intended. Possibly note in the spec or plan that `local_path` is normalized from 016 on.

### [INFO] Possible small home mismatch between collector and backfill when the home is unknown

- **Category**: Correctness
- **File**: `internal/collector/claudecode/project.go:21`, `internal/app/backfill.go:64`
- **Problem**: Possible: both callers get the home from `os.UserHomeDir()` via `projectRules`, but only the collector falls back to `USERPROFILE` then `HOME` when it is empty. On Windows `os.UserHomeDir()` reads only `USERPROFILE`; if it is empty and `HOME` is set, the collector treats `HOME` as home while the backfill treats no folder as home. Then a session started in `HOME` gets no project from the collector but gets one from the backfill. This is a rare edge case, but FR-009 asks that both writers always agree.
- **Recommendation**: Move the env fallback into `projectRules` (or into one shared helper), so both writers get the same `Home`, and keep the collector fallback only for tests that build `Options` directly.

### [INFO] Duplicate and confusing provenance tags on `ProjectFromCwd`

- **Category**: Maintainability
- **File**: `internal/store/projectslug.go:27-29`
- **Problem**: The doc comment now has `@created-by T002`, `@modified-by T003`, `@modified-by T002`. The first two come from feature 015 tasks, the last from feature 016 T002. Task IDs restart per feature, so the tags do not say which feature changed the function, and the same ID appears as both creator and modifier.
- **Recommendation**: Optional: qualify the tag with the feature (for example `@modified-by 016/T002`) if the project wants the tags to stay traceable across features.

## Positives

- The signature change is complete: every caller of `ProjectFromCwd` and every `BackfillOptions` user is updated, and no caller still passes a raw `home` string.
- `ProjectRef` with a `Path` field and the rule "all fields empty when `ok=false`" are tested in `TestProjectFromCwdFixture` with a separate `trimmedCwd` helper.
- `projectRules` gives one wiring point for the collector and the backfill (FR-009), with small focused tests.
- The collector still derives the project from the redacted cwd, so `ref.Path` never holds unredacted text (constitution rule on `internal/redact`).
- No new package, no migration, no change to `.go-arch-lint.yml`, as research R9 asks.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/016-worktree-projects/reviews/phase-2-workflow-kit-review.md
