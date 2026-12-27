# Code Review: Phase 2

**Date**: 2026-11-15
**Feature**: specs/023-card-contradictions
**Scope**: git diff 023-card-contradictions...HEAD (T003-T008)
**Files reviewed**: 16
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Related tests pass: `go test ./internal/store/ ./internal/api/ ./internal/app/ -run 'Contradict|Scan|Reject|Reapply|LinkMarks|Budget|Cost|Setting|Migrat' -p 1`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 2 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **7** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A 'rejected' verdict is checked in one direction only; a flipped pair re-creates the link

- **Category**: Spec compliance (FR-011)
- **File**: `internal/store/contradiction.go:249` (also `:168-171` StoredVerdicts, `:560-565` reapplyCandidates, `:533-536` markRejected)
- **Problem**: The pair key is (older_uid, newer_uid). The order uses occurred_at, and a tie uses the card **id** (markRejected, and the T009 candidate rule "same time -> lower id"). Cards from one session often have the same occurred_at. After a re-process the ids change, so the order of a tied pair can flip. Then the detection writes (B,A) while the rejected row is (A,B). `recordPair` reads only the (older,newer) row, sees no 'rejected', and creates the auto links again. `StoredVerdicts(newerUID)` and `ReapplyVerdicts` also ignore a rejected row in the reverse direction. This breaks "MUST NOT create it again for that pair" and the uid-based design (research R4).
- **Recommendation**: In `recordPair` and `reapplyCandidates`, skip a pair when a 'rejected' row exists in either direction (`(older_uid=? AND newer_uid=?) OR (older_uid=? AND newer_uid=?)`). Alternatively use the uid (ULID) as the stable tie-break instead of the id, in `markRejected` and in the Phase 3 candidate order.

### [WARNING] The caller cannot compute the retry time: the attempt count is not exposed

- **Category**: Correctness (R8)
- **File**: `internal/store/contradiction.go:381` (`RecordScanFailure`), `internal/store/contradiction.go:22-31` (`ScanCard`)
- **Problem**: R8 says: store `attempts + 1` and `next_attempt_at` from `queue.NextAttempt(attempts, now)`; after 4 attempts the status is `failed`. `RecordScanFailure` takes `next` from the caller, but the attempt count lives only in SQL (`attempts + 1` or reset to 1 on a new hash). `ScanCard` has no `Attempts` field and no store method reads it. The Phase 3 detector (T012/T016) cannot know the count, so `retry`/`failed` and the backoff delay can disagree with the stored `attempts`, and a scan can retry forever or stop too early.
- **Recommendation**: Compute the next attempt inside the transaction: read the new `attempts`, call `queue.NextAttempt(attempts, now)`, and set `status`/`next_attempt_at` from it (`queue` is already a lower-level package). Or add `Attempts` to `ScanCard` (0 when the hash changed) and document that the caller passes `NextAttempt(card.Attempts+1, now)`.

### [INFO] Wrong @spec tags on new functions

- **Category**: Spec compliance
- **File**: `internal/store/contradiction.go:460`, `:380`
- **Problem**: `RejectContradiction`/`markRejected` cite FR-010 (unchanged answers), but rejection is FR-011. `RecordScanFailure` cites FR-012 (panel/TUI marks); retries are research R8.
- **Recommendation**: Change the tags to FR-011 and remove FR-012 (or cite the retry edge case).

### [INFO] Possible stale auto links when the newer card is re-scanned with other candidates

- **Category**: Correctness
- **File**: `internal/store/contradiction.go:211-215`
- **Problem**: Possible. `RecordScan` deletes and re-creates links only for the pairs in `r.Pairs`. When the text of the newer card changes and the new scan picks other older cards, the old auto `supersedes`/`conflicts` links of pairs with stale hashes stay.
- **Recommendation**: Decide in Phase 3 if a re-scan removes auto links of this card's old pairs whose `newer_hash` no longer matches; add a test for the chosen rule.

### [INFO] Pair rows with an empty uid are possible in markRejected

- **Category**: Correctness
- **File**: `internal/store/contradiction.go:502`
- **Problem**: Possible. `COALESCE(uid, '')` lets a card without uid write a pair row keyed by `''`. All uid-less cards then share one key. Today no code creates auto contradiction links on uid-less cards, so the risk is low.
- **Recommendation**: Return an error (or skip the mark) when a card has an empty uid.

### [INFO] Error text is stored without masking in the store layer

- **Category**: Security
- **File**: `internal/store/contradiction.go:391-408`, `:358-361`
- **Problem**: `last_error` and `contradiction_calls.error` must be masked (data-model). The store trusts the caller. AGENTS.md: collected text goes through `internal/redact` before the database.
- **Recommendation**: Make sure the Phase 3 detector masks `cause` and `Error`, and add a test (T012 covers only the reason). Or mask in the store.

### [INFO] ScanQueue reads and hashes every card on each tick

- **Category**: Performance
- **File**: `internal/store/contradiction.go:101-107`
- **Problem**: Possible. The query has no filter on the scan state, so each call reads `title` and `summary` of all cards and computes SHA-256 in Go, also when all scans are `done`. The runner wakes after each carder batch.
- **Recommendation**: Pre-filter in SQL (no scan row, `retry` due, or the card changed after `scanned_at`, for example via an `updated_at` column) and hash only those rows.

### [INFO] Lookups by uid have no usable index

- **Category**: Performance
- **File**: `internal/store/contradiction.go:282`, `:563-564`
- **Problem**: The only index is `UNIQUE(origin, uid)`. `WHERE uid = ?` and `JOIN cards ON uid = ...` cannot use it as a prefix, so each lookup can scan `cards`.
- **Recommendation**: Add `CREATE INDEX idx_cards_uid ON cards(uid)` in migration 0006 (not yet released).

### [INFO] Setting keys are string literals in two places

- **Category**: Maintainability
- **File**: `internal/api/settings.go:93-94`
- **Problem**: The budget settings take keys, defaults and ranges from `internal/queue` constants. The new `contradict.*` keys are literals; the Phase 3 reader will repeat them, and the values can drift.
- **Recommendation**: Define `KeyMaxPairs`, `KeyDailyUSD`, defaults and ranges as constants in `internal/contradict` (or a shared package) and use them in the registry.

## Checked, no problem found

- Migration 0006 matches data-model.md: columns, CHECKKs, PKs, `budget_day` index, `INSERT OR IGNORE` settings; `SchemaVersion` = 6.
- `recordPair` never overwrites a 'rejected' row in the same direction (`ON CONFLICT ... WHERE verdict != 'rejected'`) and creates no links for it.
- `RejectContradiction` deletes only `origin='auto'` `supersedes`/`conflicts` links, in both directions, in one transaction; manual and `related` links stay.
- `LinkMarks`: placeholders and args match (2 x n); `SupersededBy` = src of supersedes rows with dst = X; `ConflictsWith` = dst of conflicts rows with src = X; `related` is ignored.
- `BudgetUsage` adds the contradiction cost once; `Cards` and `Calls` stay the same. The carder cap uses `CarderStatus` -> `BudgetUsage`, so the shared budget works (FR-007). `CostSummary` uses `UNION ALL` with 0 cards; no double count.
- Time strings use fixed-width `formatTime`, so the text order of `occurred_at` is the time order.

## Positives

- All writes of one scan are in one transaction, with `ErrReadOnly` checks on every write.
- Cards are keyed by uid, and `ReapplyVerdicts` restores links after re-processing only when both hashes match.
- Good test coverage for the store API (614 lines of contradiction tests, LinkMarks and budget tests).

## Fixes applied (phase-runner)

- WARNING rejected verdict direction: fixed. A 'rejected' row blocks the pair in either direction
  (recordPair, StoredVerdicts, reapplyCandidates). Test: TestRejectedPairIsSymmetric.
- WARNING attempt count: fixed. ScanCard has Attempts, filled by ScanQueue. Test:
  TestScanQueueReportsAttempts.
- INFO @spec tags: fixed (FR-011 for reject, FR-007 for RecordScanFailure).
- INFO cards(uid) index: fixed (idx_cards_uid in migration 0006).
- Other INFO findings: left for later phases (masking of error text is the detector's job in Phase 3).

REVIEW_RESULT: critical=0 warning=2 info=7 report=specs/023-card-contradictions/reviews/phase-2-workflow-kit-review.md
