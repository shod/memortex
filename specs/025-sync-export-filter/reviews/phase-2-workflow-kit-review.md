# Code Review: Phase 2

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (commits 4f15bb9, 429778f, 65d5897, 3784151; tasks T004-T007)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No test checks that the app passes `sync.export_projects` to `brainsync.Deps`

- **Category**: Test quality
- **File**: `internal/app/exchange.go:292`, `internal/app/exchange_cli.go:159`
- **Problem**: T007 wires `ExportFilter: brainsync.ExportFilter{Projects: cfg.SyncExportProjects}` in two places. No test in `internal/app` checks this wiring. The US1/US2 tests (T009, T010, T013) call `brainsync.Export` directly, so a possible future regression that drops the field in one of the two runners stays silent. This is the privacy boundary of the feature (FR-001, SC-001).
- **Recommendation**: Optional. In Phase 3 or 4, add one app-level test (for example through `exchangeLocalRun` with a temp config that sets `export_projects`) that checks only the listed project reaches the instance folder. Or extract a small `exchangeDeps(cfg, inst, writer)` helper used by both runners and test it.

### [INFO] No wire test for `ExchangeStatus.export_projects`

- **Category**: Test quality
- **File**: `internal/apiproto/types.go:658`
- **Problem**: The new `ExportProjects` field with `omitempty` has no golden JSON test in `internal/apiproto/types_test.go`. The existing status golden test (`internal/api/exchange_test.go:205`) only proves the field is absent when nil. T006 did not ask for this test, and T017/T019 add behavior tests later, so this is a possible gap only.
- **Recommendation**: Optional. Add a wire case with `ExportProjects: []string{"a"}` that expects `"export_projects":["a"]`, next to `TestExchangeResultWire`.

### [INFO] New config fields have no `@spec` tag and carry the test task ID

- **Category**: Maintainability
- **File**: `internal/config/config.go:100-104`, `internal/config/config.go:188-192`
- **Problem**: The sibling fields `SyncImportNamespaces` carry `@spec FR-014`. The new `SyncExportProjects` fields in `File` and `Config` have only `@created-by T004`, while `tasks.md` assigns them to T005 (T004 added them as a compile stub, which matches the test-first stub pattern). Traceability to the spec requirement is lost.
- **Recommendation**: Optional. Add `@modified-by T005` and the matching `@spec` requirement ID (the FR of spec.md that defines `sync.export_projects`) to both field comments.

## Positives

- The config change follows the existing `import_projects` pattern exactly: the same raw struct, the same copy in `validate` and `Resolve`, no trim and no extra validation (research R5, contract rules 1-3).
- T004 tests cover order, no-trim, the absent key (nil), and the non-list error with file, line and a column check. The shared fixture `sync-valid.toml` and its test also cover the key.
- The non-list error reuses the generic `invalid value for <key>` path, so the message format matches `contracts/sync-export-config.md` rule 3 without new code.
- Golden JSON tests were updated for the new `filtered` field instead of being loosened; `filtered` has no `omitempty`, so the wire contract always carries it.
- `ExportProjects` doc comment states the "only when Enabled" rule, which matches T006 and T019.
- Both exchange runners (daemon and offline CLI) get the same wiring, so the filter will apply on both paths once Phase 3 lands. The filter is still a stub by design; behavior is unchanged in this phase.
- Commits are one per task with lower-case Conventional Commit scopes.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/025-sync-export-filter/reviews/phase-2-workflow-kit-review.md
