# Code Review: Phase 6

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (commits b7a32cb, 951b668)
**Files reviewed**: 2 (docs/setup.md, docs/design/architecture.md)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] "Tombstones for every project" is broader than the code

- **Category**: Correctness
- **File**: `docs/setup.md:178`, `docs/design/architecture.md:181`
- **Problem**: Possible over-statement. `writeTombstones` uses `removedUIDs` (`internal/brainsync/export.go:163`), which only looks at card notes that are still in the manifest. A card of a project that is not in `sync.export_projects` has no note in the folder (the filter removed it earlier), so if the user deletes that card later, no tombstone is written. The text "Cards that you delete still get tombstones for every project" / "a deleted card of any project still gets one" reads as if every deleted card gets a tombstone. The behavior is correct for FR-005/FR-007 (a tombstone exists for every deleted card whose note is in the folder), and the setup warning already says the filter does not recall data, so only the wording is off.
- **Recommendation**: Narrow the sentence, for example: "A card that you delete still gets a tombstone when its note is in the folder, for every project." Same change in the architecture bullet.

### [INFO] FR-012 config template part is still open

- **Category**: Spec compliance
- **File**: `specs/025-sync-export-filter/tasks.md:125`
- **Problem**: FR-012 asks for the key in the config template and in the user docs. The phase covers the user docs only; T022 is skipped because `internal/config/template.toml` does not exist (feature 024 is not merged). This is the documented plan, not a defect.
- **Recommendation**: Write the note from T022 in the PR body: feature 024 must add `sync.export_projects` to the template and to `internal/config/testdata/template_keys.txt`.

## Fact check (verified against the code)

- Default and empty list = all projects; card without a project is dropped when the list is not empty — `internal/brainsync/export_filter.go:31-53`. Correct.
- Exact match, no trim — `export_filter.go:36-42`, `internal/config/config.go:372` (raw list copied as is; `TestSyncExportProjects` keeps `' b '`). Correct.
- Unknown slug / empty string matches no card, not an error — no validation of values in `config.go`. Correct.
- Wrong type is a config error with file, line, column and key — `decodeError` in `config.go:309-316` gives `config error: <path>:<line>:<column>: invalid value for sync.export_projects: ...`. Correct.
- Import keys unchanged — `ExportFilter` is used only in `brainsync.Export`. Correct.
- Status line `export filter: <slugs>` / `export filter: all projects` — `internal/app/status.go:368-376`. Correct (shown only when `sync.dir` is set; the example sets it).
- Exchange output line `exchange: export written %d, updated %d, removed %d, tombstones %d, filtered %d` — `internal/app/exchange_cli.go:217`. Correct. `removed 12` vs `filtered 9` is consistent: `Removed` counts all notes (cards, projects, entities), `filtered` counts card notes only.
- `filtered` = card notes removed because the filter drops a live card; `tombstones` = the rest of removed card notes — `internal/brainsync/export.go:63-72,132-137`, mapped in `internal/app/api.go:482`. Correct.
- Filter removal writes no tombstone; tombstones come from the full snapshot — `export.go:111-117`. Correct.
- Project note leaves; entity note leaves when no kept card links it — `export_filter.go:55-85`. Correct.
- Local cards are never deleted — the export only writes the folder. Correct.
- Restart needed: a running daemon reads config at start (spec FR-010, Assumptions). Consistent.
- TOML example is valid: `[sync]` table, `dir` is a literal (single-quoted) string so the Windows backslashes need no escape, `export_projects` is an array of basic strings. Same shape as `internal/config/testdata/sync-valid.toml`.
- Section number 10 follows section 9 in `docs/setup.md`. Text is English, as AGENTS.md requires.

## Positives

- Every claim about the output and status lines matches the code formats character for character.
- The privacy limit (FR-012: imported cards stay on other PCs) appears as a warning before the steps.
- The `filtered` vs `tombstones` explanation matches the counting in `brainsync.Export`.
- The architecture bullet names the type (`ExportFilter`) and the key, so a reader can find the code.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/025-sync-export-filter/reviews/phase-6-workflow-kit-review.md
