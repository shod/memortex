# Code Review: Phase 4

**Date**: 2026-11-16
**Feature**: specs/025-sync-export-filter
**Scope**: git diff 025-sync-export-filter...HEAD (T013–T016, commits 10e0d26, 71f257f, 3b9400b, 0eb2836)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Files: `internal/brainsync/export.go`, `internal/brainsync/export_test.go`, `internal/app/api.go`,
`internal/app/exchange.go`, `internal/app/exchange_cli.go`, `internal/app/exchange_test.go`,
`internal/app/exchange_cli_test.go`.

Verification: `go test -p 1 -count=1 ./internal/brainsync/ ./internal/app/ -run 'Export|Exchange'` passes.

## Orchestrator deviations (checked)

1. **T013 case (f), no "stays in the manifest" assertion** — sound. A non-empty folder in place of
   the note fails `info.Mode().IsRegular()` in `removeManifestFile`
   (`internal/export/obsidian/sync.go:486`), so `removeStale` takes the `errUnsafePath` branch
   (`sync.go:278`): `Failed++` and the manifest entry is deleted by design (earlier feature). The
   test (`internal/brainsync/export_test.go`, `TestExportFailedRemovalIsNotFilteredOut`) asserts
   `Notes.Failed >= 1`, `FilteredOut == 0`, `Tombstones == 0` and no tombstone file, and its doc
   comment explains why. Correct for the real code path.
2. **T015, FilteredOut from `RemovedCardKeys`, not a manifest diff** — sound, and stricter than R3.
   `RemovedCardKeys` gets a key only in the success branch of `removeStale` (`sync.go:285-288`), so
   both failure branches (unsafe path and a plain I/O error) are never counted. The key → uid map is
   built from the manifest before `obsidian.Export` changes it (`export.go:120`), and the uid rule
   (file name without `.md`) is the same as in `removedUIDs`. A manifest diff would count the
   unsafe-path failure as filtered out, because that branch drops the entry. The research and task
   text are not updated yet (see INFO 1).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] New T014 tests trace to the wrong requirement (FR-008)

- **Category**: Maintainability
- **File**: `internal/app/exchange_test.go:487`, `internal/app/exchange_test.go:514`, `internal/app/exchange_cli_test.go:321`
- **Problem**: `TestRecordExchangeTombstonesFromExportReport`, `TestExchangeResultFilteredFromExportReport`
  and `TestExchangeCommandFilteredCount` carry `@spec FR-008`. In this feature FR-008 is "The filter
  MUST NOT change the import". The requirement for the reported count is FR-013 ("The manual exchange
  command MUST apply the filter and MUST report the number of notes…"). FR-008 is also an ID that an
  older feature uses in `internal/app/api.go` and `internal/api/*` for an unrelated rule, so a
  traceability search gives wrong hits.
- **Recommendation**: Change the three annotations to `@spec FR-013`.

### [INFO] research R3 and task T015/T013(f) text still describe the manifest-diff method

- **Category**: Spec compliance
- **File**: `specs/025-sync-export-filter/research.md:37`
- **Problem**: R3 says `FilteredOut` = manifest before minus manifest after and "a failed removal
  stays in the manifest". The code uses the successful `RemovedCardKeys` (deviation 2), and an
  unsafe-path failure does not stay in the manifest (deviation 1). The code is right; the design text
  is now stale. `tasks.md:87` (T013 f) and `tasks.md:92` (T015) have the same old wording.
- **Recommendation**: Update R3 (and add a note to T013/T015) to describe the `RemovedCardKeys` method
  and the reason, so a later reader does not "fix" the code back to the diff.

### [INFO] Changed output functions do not reference this feature's FR

- **Category**: Spec compliance
- **File**: `internal/app/api.go:467`, `internal/app/exchange_cli.go:205`
- **Problem**: `exchangeResult` and `printExchangeResult` got `@modified-by T016` but keep only
  `@spec FR-020` (feature 022). The new `filtered` count implements FR-013 of this feature.
- **Recommendation**: Add `FR-013` to the `@spec` lines of the two functions (and of `recordExchange`
  in `internal/app/exchange.go` for the tombstone split, if the project adds FRs per change).

### [INFO] Possible wrong uid when two manifest card notes share one key

- **Category**: Correctness
- **File**: `internal/brainsync/export.go:152`
- **Problem**: Possible. `cardKeyUIDs` keeps one uid per key and the last map iteration wins. If the
  manifest ever holds two card notes with the same `card:<id>` key (for example a local id reused
  after a delete), the key can map to the wrong uid and a removal can be counted in the wrong bucket.
  Only the counts are affected, not the files.
- **Recommendation**: Optional. Map the removed path instead of the key (or keep a set of uids per key
  and count the key as filtered only when all its uids are dropped). Accept as is if local ids are
  never reused.

### [INFO] Tombstones is a subtraction, so it can count a removal that wrote no tombstone

- **Category**: Correctness
- **File**: `internal/brainsync/export.go:137`
- **Problem**: Possible. `Tombstones = len(RemovedCardKeys) - FilteredOut` counts every successful
  removal whose uid is not dropped. A removed note whose card is still live and kept (for example a
  re-carded card, new local id and same uid, whose note path also changed) is counted as a tombstone,
  but `writeTombstones` writes none for a live uid. This is the same count as before the phase
  (`len(RemovedCardKeys)`), so it is not a regression.
- **Recommendation**: Optional. Count as a tombstone only a removed key whose uid is not in the live
  set of the full snapshot (the same rule as `removedUIDs`).

## Positives

- Test-first order is clear: T013/T014 commits are red tests, T015/T016 make them pass.
- The T013 tests cover every scenario of the task: narrowed filter (a), widened filter (b), a card
  moved out of the filter (c), a deleted card outside the filter (d), a deleted card inside the
  filter (e), a failed removal (f), plus the `partial` status for `Notes.Failed > 0`.
- Case (f) uses a non-empty folder, not a read-only file, as constitution X asks, and the comment says
  why.
- `exchangeFilteredReport` uses counts that differ from `len(RemovedCardKeys)`, so the T014 tests
  really prove that the app reads `ExportReport` and not the key list.
- The key → uid map is taken before the note writer changes the manifest; the comment explains it.
- The text and JSON output match `contracts/exchange-output.md`, and the two existing contract tests
  are updated to the new line.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/025-sync-export-filter/reviews/phase-4-workflow-kit-review.md
