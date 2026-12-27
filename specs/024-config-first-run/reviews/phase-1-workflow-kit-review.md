# Code Review: Phase 1

**Date**: 2026-11-16
**Feature**: specs/024-config-first-run
**Scope**: git diff 024-config-first-run...HEAD
**Files reviewed**: 3
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `internal/config/template.go`, `internal/config/template.toml`,
`internal/config/testdata/template_keys.txt`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Key list has one more key than the T002 text in tasks.md

- **Category**: Spec compliance
- **File**: `internal/config/testdata/template_keys.txt:14`
- **Problem**: The T002 text in `specs/024-config-first-run/tasks.md:33` lists 13 keys. The file has 14 keys: it adds `sync.export_projects`. This is intentional and correct. Feature 025 added the `export_projects` field to `rawSync` (`internal/config/config.go:255`) on main after tasks.md was written. Test T004(c) compares the list with the `toml` tags of the config structs, and the 14 keys match those tags exactly. Only the task text is out of date.
- **Recommendation**: Optionally add `sync.export_projects` to the T002 text in tasks.md (and to the key table in `contracts/config-template.md` / `data-model.md`, if they list keys), so that T007/T008 authors write a `# sync.export_projects` line in the template.

## Positives

- The `Template` and `EnsureFile` signatures and doc comments match `contracts/config-template.md` word for word.
- The stubs return the agreed values (`""` and `false, nil`), so the T004/T005 tests can fail red for the right reason.
- `//go:embed template.toml` follows the embed pattern of sibling packages (`internal/carder/prompt.go`, `internal/store/migrate.go`).
- The new code stays inside the existing `config` component of `.go-arch-lint.yml`; no new package and no new dependency.
- `@created-by T001` markers follow the project convention.
- The key list matches all 14 `toml` tags of `rawFile`, `rawProjects`, `rawExport`, `rawInstance` and `rawSync`.

REVIEW_RESULT: critical=0 warning=0 info=1 report=specs/024-config-first-run/reviews/phase-1-workflow-kit-review.md
