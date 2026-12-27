# Tiny Fix: Exclude two internal docs from the public export

**Date**: 2026-12-12
**Type**: chore
**Branch**: chore/exclude-internal-docs-export
**Scope**: small

## What

A privacy check of the exported copy found two internal documents that must stay in the private
repository: a draft PRD in Russian (`docs/PRD-outside-sources.md`) and a competitor review with a
company name (`docs/backlog-2-second-brain-research-for-memortex.md`). The user decided on
2026-12-12 to exclude both from the export. An older tiny spec also names the private repository
in an issue link. The user decided to keep only the issue number.

## Context

| File | Role |
|------|------|
| `internal/publicexport/markers.go` | Change — `Excluded` matches whole-file paths too |
| `internal/publicexport/markers_test.go` | Change — `TestExcludedPaths` cases for the two files |
| `internal/publicexport/export_test.go` | Change — sample tree holds the two files; the copy must not |
| `docs/releasing.md` | Change — the "Excluded paths" list names the two files |
| `specs/tiny/261207-internal-sources/spec.md` | Change — issue link without the repository name |

## Requirements

1. `Excluded("docs/PRD-outside-sources.md")` and
   `Excluded("docs/backlog-2-second-brain-research-for-memortex.md")` return true.
2. A file path matches only as a whole path. `docs/PRD-outside-sources.md.bak`,
   `docs/prd.md` and `docs/PRD-outside-sources` return false.
3. The existing folder prefixes keep their behavior (a folder name alone is not excluded).
4. `Export` does not write the two files to the copy. `check` does not scan them.
5. `docs/releasing.md` lists the two files under "Excluded paths".
6. `specs/tiny/261207-internal-sources/spec.md` writes the issue link as `#76`.

## Plan

1. Add test cases for the two files and the near-miss paths in `markers_test.go`.
2. Add the two files to the sample tree and to the "must not be in the copy" list in `export_test.go`.
3. Add an `excludedFiles` list (exact match) next to `excludedPrefixes` in `markers.go` and check it
   in `Excluded`.
4. Update `docs/releasing.md` and the old tiny spec.

## Out of Scope

- Translation or removal of the two documents in the private repository.
- Other open step-2 items (#28, #94, flaky tests).

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
