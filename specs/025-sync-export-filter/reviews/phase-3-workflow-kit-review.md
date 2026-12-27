# Code Review: Phase 3

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (commits 80fe15b..6b5b7b0, tasks T008–T012)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Files: `internal/brainsync/export.go`, `internal/brainsync/export_filter.go`,
`internal/brainsync/export_filter_test.go`, `internal/brainsync/export_test.go`,
`internal/brainsync/twoinstances_test.go`.

Constitution: `.specify/memory/constitution.md` was not re-read in full for this review; project
rules from `AGENTS.md` / `CLAUDE.md` were applied (test-first, redaction, English text, Conventional
Commits). Tests were not run by the review (read-only rule); the reviewer relied on the code.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

The privacy boundary of US1 holds in the code path that writes notes:

- `Export` passes only the kept snapshot to `obsidian.Export` (`internal/brainsync/export.go:116-117`).
- `obsidian.buildNotes` builds card, entity and project notes only from that snapshot
  (`internal/export/obsidian/sync.go:573-634`), so names and titles of dropped cards, projects
  and b-only entities cannot reach a file. `Related` titles come from the kept cards only
  (`sync.go:585-612`).
- Tombstones still use the full snapshot (`export.go:112`), so a dropped live card never gets a
  tombstone (FR-005, FR-007).
- Redaction still runs inside `obsidian.Export` on the kept snapshot (FR-014), and a test covers it.

## Findings

### [INFO] Tombstones count still includes notes removed by the filter (Phase 4 by design)

- **Category**: Spec compliance
- **File**: `internal/brainsync/export.go:125`
- **Problem**: `rep.Tombstones = len(rep.Notes.RemovedCardKeys)` now also counts notes that the
  note writer removes because the filter drops a live card. Until T015/T016, `internal/app` maps
  this to `tombstones_written` and the CLI output, so a narrowed list shows the removed notes as
  tombstones. `FilteredOut` stays 0. The dropped set from `filter.apply` is discarded
  (`export.go:116`, `kept, _ := ...`). This is the agreed Phase 4 split (research R3), not a
  Phase 3 defect.
- **Recommendation**: Keep as is for Phase 3. Do not release Phase 3 without Phase 4 (tasks.md
  "Incremental Delivery" already says to ship US1 and US2 together). T015 uses the dropped set.

### [INFO] SC-003 test checks the empty filter loosely, not against a pre-feature baseline

- **Category**: Test quality
- **File**: `internal/brainsync/export_test.go` (`TestExportEmptyFilterKeepsOldResult`)
- **Problem**: SC-003 asks for "the same notes, the same counts" as before the feature. The test
  checks that every card has a note, `Notes.Written >= len(snap.Cards)`, and nothing failed or was
  removed. It does not compare the folder with an unfiltered baseline (for example, the entity and
  project notes, or exact `Written`). A regression that drops an entity or project note with an
  empty filter would pass. `apply` returns `snap` itself for an empty list, so the risk today is low.
- **Recommendation**: Optionally export the same snapshot with `ExportFilter{}` and with a filter
  that lists all slugs into two temp folders and compare the `readTree` results, or assert the
  exact `Written` count (cards + entities + projects).

### [INFO] Path check for "no-project" in the filtered export test checks nothing real

- **Category**: Test quality
- **File**: `internal/brainsync/export_test.go` (`TestExportFilterWritesOnlySelectedProject`, the `strings.Contains(lowerRel, "no-project")` condition)
- **Problem**: Possible dead condition: no note name in the fixture contains `no-project`, and the
  card without a project is already checked by uid and by the marker `filterTitleNo`. The
  condition cannot fail for a real leak and can mislead a reader.
- **Recommendation**: Remove the `no-project` condition, or replace it with a check of the actual
  note name of the card without a project.

### [INFO] Test helper without a task tag

- **Category**: Maintainability
- **File**: `internal/brainsync/twoinstances_test.go` (`seedProjectCards`)
- **Problem**: Possible inconsistency: the other new helpers in this phase (`filterFixture`,
  `cardUIDs`, `filterExportSnapshot`) carry `@created-by T00x`; `seedProjectCards` has no
  `@created-by T010` tag.
- **Recommendation**: Add `// @created-by T010` to the helper doc comment.

## Positives

- `ExportFilter.apply` follows research R4 exactly: exact slug match through `ExportCard.ProjectID`,
  cards without a project dropped, projects and entities kept only when a kept card uses them, links
  to dropped own cards removed, links to cards outside the snapshot kept.
- `apply` never changes the input: it builds new slices and new `Links` slices for kept cards, and
  a test (`TestExportFilterApplyDoesNotChangeInput`) checks this with a deep compare.
- The tombstone / note split in `Export` is correct and documented in the doc comment and inline
  comment (FR-005, FR-007).
- Strong leak tests: unique marker strings for the b card title, the b project name, the b-only
  entity and the no-project card, searched in every file name and file body of the instance folder.
- The two-instance test proves US1 scenario 4 end to end through `Run`, and also checks that the
  peer's own export stays unfiltered (FR-008 independence).
- A redaction test with a real secret sample covers FR-014 on the filtered path.
- Commit history follows the test-first pattern (red tests T008–T010, then T011, T012) with
  lower-case Conventional Commit scopes.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/025-sync-export-filter/reviews/phase-3-workflow-kit-review.md
