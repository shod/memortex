# Code Review: Phase 3

**Date**: 2026-11-09
**Feature**: specs/015-auto-projects
**Scope**: git diff 015-auto-projects...HEAD (T006-T009)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Test rename check (requested by the caller)

`TestSyncProjectWithHighEntropyFolderIsMatched` became `TestSyncProjectWithHighEntropyFolderGivesNoProject`
(`internal/collector/claudecode/collector_test.go:1976`). This is a correct consequence of the spec, not
a weakened test:

- FR-011 says the slug and the project name come from the **redacted** cwd. Research R3 says a folder
  name that holds the mask marker is unusable (`ok=false`), so no project is named after a mask.
- `store.ProjectFromCwd` rejects a last folder that contains `[REDACTED:` (`internal/store/projectslug.go:42-43`).
  The entropy folder is redacted, so `nil` is the expected project.
- The old test matched on the raw cwd against a pre-made project with a raw `local_path`. With the
  new slug rule, a raw-path match does not exist any more, and storing a raw `local_path` would break FR-011.
- The new test is stronger on the secret side. It keeps the `meta_json` check and adds a check that no
  project row (slug, name, local_path) holds the raw folder name (SC-005).
- The test still detects a regression: any usable cwd gives a non-nil project, so a project here
  means the redaction or the marker check failed.

The behavior loss (a project folder with a long random-looking name gets no project) is accepted in R3
as "acceptable and rare".

## Findings

### [WARNING] Sessions in excluded folders now create projects (including the daemon's LLM work folder)

- **Category**: Spec compliance
- **File**: `internal/collector/claudecode/build.go:337`
- **Problem**: `resolveProject` runs for every item, also when `excluded` is true. The old
  `matchProject` only linked to existing projects, so an excluded folder never made a new row. Now the
  daemon's own card-generation sessions (cwd `<dataDir>\llm-workdir`, always excluded per 004 FR-020)
  create a project `llm-workdir`, and every user-excluded folder becomes a visible project in MCP, the
  panel and the TUI. The spec does not cover excluded folders (spec gap): FR-002 literally says
  "usable folder", but a project for the daemon's internal folder is noise in the project list, and it
  can push the project count above the number of real slugs (SC-001). The Phase 4 backfill will have
  the same question.
- **Recommendation**: Decide in the spec whether an excluded cwd is "unusable" (FR-004). If yes, skip
  `resolveProject` when `excluded` is true and add a test with the LLM work folder. Apply the same rule
  in `BackfillProjects` (meta `cwd_excluded`).

### [WARNING] The "item keeps its project" path (research R10) has no test

- **Category**: Test quality
- **File**: `internal/collector/claudecode/build.go:336-343`
- **Problem**: T008 adds the rule "an item that already has a project keeps it" (`it.ProjectID == nil`
  guard). No test syncs an item that already has a project from a different slug and checks that the
  project does not change and that no new project row appears. A store error from `EnsureProject` that
  must stop the file (`process.go:160-163`) is not tested either. AGENTS.md asks for tests in the same change.
- **Recommendation**: Add a collector test: set `project_id` of a stored item to another project, append
  lines to the session, sync, and check the old project stays and the project count is unchanged.

### [INFO] A project lookup failure gets the log class "other", not "store"

- **Category**: Correctness
- **File**: `internal/collector/claudecode/process.go:160-163`
- **Problem**: `buildUpdate` now can return the error of `resolveProject`
  (`internal/collector/claudecode/project.go:32-34`), which wraps an `EnsureProject` store error without
  `withClass(classStore, ...)`. `errorClass` then logs it as `other` (FR-022 log classes). All other store
  errors in `processFile` carry `classStore`.
- **Recommendation**: Wrap the error with `withClass(classStore, err)` in `resolveProject` or at the call site.

### [INFO] The secret test does not check the result of resolveProject

- **Category**: Test quality
- **File**: `internal/collector/claudecode/project_test.go:137`
- **Problem**: `TestResolveProjectStoresNoSecret` drops the returned ID (`_ = resolve(...)`). T006 (e) says
  the call gives `nil, nil` or a masked name. With the current R3 rule the result must be `nil`; the test
  would not catch a change that creates a project named `[redacted]`-like but without the token.
- **Recommendation**: Assert `nil` (the R3 rule), or assert that the project count did not grow.

## Positives

- The cwd is redacted before the slug, the name and `local_path` are derived (FR-011, constitution II);
  the raw cwd stays in memory only, and the raw value is used only for the exclusion decision.
- `run.slugs` caches the slug-to-ID map per sync, filled once from `ListProjects`, so one sync makes at
  most one store write per new slug. `EnsureProject` uses `ON CONFLICT(slug) DO NOTHING`, so two writers
  for the same slug give one row.
- Store errors are returned and stop the file, not hidden.
- `matchProject` and its tests are removed cleanly; `newEnv` now relies on the slug rule (`demo`).
- The end-to-end test covers case, place, sub-folder, home and drive root, and the card step (FR-005),
  and it counts projects by slug with a clear note about the `demo` project of `newEnv`.
- `TestResolveProjectFillsRunMap` proves the run map stops a store write with a fake ID, a precise test.

REVIEW_RESULT: critical=0 warning=2 info=2 report=specs/015-auto-projects/reviews/phase-3-workflow-kit-review.md
