# Code Review: Phase 5

**Date**: 2026-11-14
**Feature**: specs/020-brain-sync
**Scope**: git diff 020-brain-sync...phase/5-020-brain-sync (T045-T048, User Story 3)
**Files reviewed**: 6
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Checked against: spec.md US3 (scenarios 1-4), FR-001, FR-014, FR-016, SC-003, SC-004, SC-007,
contracts/sync-config.md, research.md R14, tasks.md Phase 5.
Targeted tests run: `go test -run 'TestScanFilter|TestImportFilter' ./internal/brainsync/` and
`go test -run TestCopiedDatabaseKeepsInstance ./internal/app/`. Both pass. The perf test was not run.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 1 | 0 |
| Test quality | 0 | 1 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **3** |

## Must fix (CRITICAL)

1. A wider import filter never imports the cards it dropped before - `internal/brainsync/scan.go:194`

## Findings

### [CRITICAL] A wider import filter never imports the cards it dropped before

- **Category**: Spec compliance
- **File**: `internal/brainsync/scan.go:194` (also the doc comment at `internal/brainsync/scan.go:135`, and `internal/store/syncimport.go:302`, which stores every `b.Files` row)
- **Problem**: The filter removes cards from `batch.Cards`, but the `Files` rows of the dropped
  cards stay in the batch. `ApplyImport` stores these rows in `sync_files`. On the next run, the
  scan sees the same size and change time and does not open the file. Example: machine C starts
  with `import_projects = ["acme-b2c"]`. Later the user adds `"scribe"` or clears the list. The
  `scribe` cards never arrive until their origin changes each note. There is no warning, and the
  user cannot see why. The contract says "A changed filter applies from the next import"
  (contracts/sync-config.md), and research R14 says the same. The contract only allows cards that
  were imported before to stay (the narrowing case). The widening case breaks FR-014 and the
  contract. `TestScanFilterKeepsFileRows` (`internal/brainsync/scan_test.go:886`) locks in this
  behavior.
- **Recommendation**: Keep the "no re-read" optimization, but tie it to the filter.
  1. Compute a filter fingerprint: a hash of the sorted `Projects` and sorted `Namespaces`.
  2. Store the fingerprint of the last successful import (for example a key in the exchange state
     or a column on `sync_files`).
  3. In `brainsync.Run`, when the current fingerprint differs from the stored one, pass empty
     `states` to `ScanFiltered` for one run, so all files are read again. Save the new
     fingerprint after the run.
  4. Add a test in `twoinstances_test.go`: import on B with `Projects: ["acme-b2c"]`, then run again
     with `Filter{}`. Expect all six cards on B and `Created` = 4 on the second run.
  5. Update `TestScanFilterKeepsFileRows` and the `ScanFiltered` doc comment.
  A simpler alternative is to drop the `Files` rows of filtered files. That re-reads the filtered
  files on every run, so it costs SC-004 time on a filtered machine. The fingerprint is better.

### [WARNING] TestImportPerf runs in every local `go test ./...` and is close to its limit

- **Category**: Test quality
- **File**: `internal/brainsync/perf_test.go:33`
- **Problem**: The test is skipped only with `-short` or in CI. `mise run test` and the `go-test`
  step of `hk check` (`hk.pkl`) run `go test ./...` without `-short`. So every local check and
  every commit hook seeds 10,000 cards, exports them and imports them. On this machine the first
  import took 1m36s-1m54s against a 2 min limit. That is a margin of only 5-20%. Under a parallel
  `go test ./...` (other packages compete for CPU and disk) the time grows. The project memory
  already notes that p95 perf tests fail under parallel runs. The result is a slow and flaky local
  gate. The project has a pattern for this: `TestReopenOpenSegmentUnderLimit` runs only with
  `MEMORTEX_PERF` set, through `mise run test:perf`.
- **Recommendation**: Skip the test unless `MEMORTEX_PERF=1` is set, like
  `internal/collector/claudecode/bench_test.go:74`. Extend the `test:perf` task in `mise.toml` to
  also run `go test -run TestImportPerf -count=1 -v ./internal/brainsync/`. Keep the `-short` skip.

### [WARNING] SC-003 has almost no headroom; the hot spots were not found or fixed

- **Category**: Performance
- **File**: `internal/brainsync/perf_test.go:62` (limit check); hot path at `internal/brainsync/scan.go:432` (`scanFile`, one sequential read, parse and redact per file)
- **Problem**: SC-003 asks for less than 2 minutes "on a normal laptop". The measured 1m36s-1m54s
  is on the edge. A real sync folder is slower than `t.TempDir()`: it is in OneDrive, the cloud
  client and the antivirus scan each file on open, and many laptops are slower than this machine.
  So SC-003 will probably fail in real use. T048 says "Fix the hot spots if a limit fails". The
  limit almost failed, and the test does not show where the time goes. The cause "file open cost"
  is a guess until a profile confirms it.
- **Recommendation**:
  1. Run `go test -run TestImportPerf -cpuprofile cpu.out ./internal/brainsync/` once and read the
     profile. Also log the scan time and the `ApplyImport` time apart in the test.
  2. If the scan is the hot spot: read, parse and redact files with a bounded worker pool (for
     example `GOMAXPROCS` workers). Keep the result order stable before `resolveConflicts`.
  3. If the import is the hot spot: check `autoLinkCardTx` per card in `importCardTx` and
     `resolvePendingLinksTx` once per 500-card chunk (`internal/store/syncimport.go:298`), and
     check the indexes they use.
  4. Target a first import under about 60 s on this machine, so the 2 min limit has a 2x margin.

### [INFO] Filtered cards are counted but not shown anywhere

- **Category**: Spec compliance
- **File**: `internal/app/exchange.go:104`
- **Problem**: T045 says "filtered cards count as skipped". `Report.Filtered` is set, but
  `runOnce` does not log it, and no "skipped" count includes it. FR-020 and FR-021 (Phase 6) need a
  "skipped" count. Without it the user cannot see that the filter dropped cards.
- **Recommendation**: Add `"filtered", rep.Filtered` to the `exchange.finished` log now. In Phase 6
  (T049 and later), add `Filtered` to the "skipped" count of the exchange command and the status.

### [INFO] The copied-database test covers only a data dir that already has `instance.json`

- **Category**: Test quality
- **File**: `internal/app/exchange_test.go:195`
- **Problem**: The test creates the identity of B before it copies `memortex.db`. T046 also names the
  case "(or creates a new one)": a new machine where the user copies `memortex.db` before the first
  start. That case is not tested. The code path is the same `LoadOrCreateInstance`, so the risk is
  low.
- **Recommendation**: Add a subtest that copies `memortex.db` into an empty dir B with no
  `instance.json`. Expect `loadInstance` to create a new id that is not the id of A, and expect the
  card to keep origin A and to be read-only.

### [INFO] `Scan` is now a wrapper that only tests use

- **Category**: Maintainability
- **File**: `internal/brainsync/scan.go:128`
- **Problem**: Production code calls only `ScanFiltered` (`internal/brainsync/exchange.go:93`).
  `Scan` stays as a second exported entry point with the zero filter. Two exported names for one
  operation make the package API wider.
- **Recommendation**: Optional. Give `Scan` the `filter Filter` parameter and remove
  `ScanFiltered`, or make `Scan` unexported. Update the tests in the same change.

## Positives

- The filter runs after the conflict check and the tombstone drop, so a filtered card never hides
  a conflict, and tombstones still apply to cards that an earlier, wider filter imported.
- The rule "a card without a project passes only when the project list is empty" is implemented
  and tested in both the scan test and the two-instance test (SC-007).
- Filtered cards give no warning, as T045 asks.
- `TestImportFilter` runs the real export on A and the real import on B for five filter cases.
- `TestCopiedDatabaseKeepsInstance` checks the id, the origin of the copied card and the ownership
  guard on update and delete (FR-001, FR-016).
- The perf test measures only the import on B and checks that a repeated import changes 0 cards.

REVIEW_RESULT: critical=1 warning=2 info=3 report=specs/020-brain-sync/reviews/phase-5-workflow-kit-review.md

## Fix round 1

Commit `10f6ee9` fixed the CRITICAL finding, both WARNING findings and two INFO findings before the merge.

- CRITICAL: each instance folder keeps a filter fingerprint row (`rel_path` `.filter`) in `sync_files`. When the filter changes, the next scan reads all files of the folder once. A narrower filter removes no cards. New tests: `TestScanFilterChangeReadsAgain`, `TestImportFilterWidens`.
- WARNING 1: `TestImportPerf` runs only with `MEMORTEX_PERF=1`; `mise run test:perf` runs it.
- WARNING 2: the scan reads note files with a bounded worker pool and keeps the walk order. The first import of 10,000 cards took 21.9 s (was 1m36s-1m54s); a repeated import took 1.13 s and changed 0 cards.
- INFO: `exchange.finished` logs the filtered count; `TestCopiedDatabaseKeepsInstance` also covers a data dir with no `instance.json`.

CHECKS after the fix round (`go test -p 2 ./...`): all packages ok, golangci-lint 0 issues, go-arch-lint OK.
