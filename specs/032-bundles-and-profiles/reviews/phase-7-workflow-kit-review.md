# Code Review: Phase 7

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T044–T051, US5: a profile change re-queues only its own cards)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Files: `internal/app/profiles.go`, `internal/app/profiles_drift_test.go`,
`internal/carder/budget_profile_test.go`, `internal/store/cardresult.go`,
`internal/store/cardresult_profile_test.go`, `internal/store/profiles_state.go`,
`internal/store/profiles_state_test.go`.

Tests were not run (the skill allows only read commands).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 1 | 2 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **6** |

## Must fix (CRITICAL)

1. The drift pass re-queues only the first segment of a multi-segment batch, and the save then deletes the cards of the whole old batch — `internal/store/profiles_state.go:229`

## Findings

### [CRITICAL] Partial re-queue of a multi-segment batch loses card content

- **Category**: Correctness
- **File**: `internal/store/profiles_state.go:229` (with `internal/store/cardresult.go:248` and `internal/store/cardresult.go:309`)
- **Problem**: `cards.segment_id` is the first segment of the batch, not the segment of the card
  (`0001_init.sql:136`, and `storeCardsTx` writes `c.SegmentID = &r.Batch.ID`, where the batch id is
  the first segment id, `queue.go:244`). `queue.Pack` puts several markdown segments of one file
  (one segment per `##` section) into one batch. So `ProfileCardSegments` joins cards only to the
  first segment of each batch. The other segments of the batch never appear in the list and are never
  re-queued. After a version bump, only segment S (the first) goes to `pending`. `NextBatch` then
  makes a batch `[S]` with id S, the same id as the old batch. On save, `oldCardsWhere` matches
  `batch_id = S` and deletes all old cards of the old batch `[S, T, U]`. The new cards come from the
  text of S only. The content of T and U disappears from search, and T and U stay `carded` with no
  card, so no later pass finds them again. This is data loss and breaks FR-025/FR-027.
- **Recommendation**: Select segments by their batch: join cards with
  `c.item_id = g.item_id AND c.batch_id = g.batch_id` (segments keep `batch_id` after
  `finishSegmentsTx`), or re-queue every carded segment of an affected batch (or item) together.
  Add a test with a real multi-segment batch made through `NextBatch` + `ApplyCardResult`, then a
  version bump, then a save. Check that all section texts still have cards.

### [WARNING] Guessed file path and position in the "profile_version went down" problem

- **Category**: Correctness
- **File**: `internal/app/profiles.go:265` (used at `internal/app/profiles.go:241`)
- **Problem**: `profileFile` builds `profiles/<id>.yaml` or `packs/<pack>/profiles/<id>.yaml`. The
  loader reads any `profiles/<name>.yaml` and takes the id from the file content
  (`catalog_load.go:45`, `loadProfile`). When the file name differs from the id (for example
  `profiles/ops-runbook.yaml` with `id: runbook`), `status` points to a file that does not exist.
  The position is always `1:1`, not the `profile_version` value, so the `file:line:col` contract of
  bundle-files.md "Problems" gives a wrong line. The test uses `profiles/runbook.yaml`, so it does
  not catch this.
- **Recommendation**: Keep the source file and the `profile_version` position in `bundle.Profile`
  (the loader already has `file` and `valuePos`), and use them for the problem. Add a test with a
  file name that differs from the id.

### [WARNING] Cards made before the first catalog load are re-queued on every daemon start

- **Category**: Correctness
- **File**: `internal/app/profiles.go:471` (with the drift pass at `internal/app/profiles.go:297`)
- **Problem**: The profile runner loads the catalog after `scopeFirstDelay` (10 s). Until then
  `Profile` returns the default profile, and the carder starts at once (`run.go:490-495`). A markdown
  segment that matches a bundle rule and is carded in this window gets `default` v1 cards. The first
  drift pass then sees `want.ID != "default"` and re-queues it. This costs a second LLM call for the
  same segment on each start, which works against the budget goal of the guard (FR-027, SC-005).
- **Recommendation**: Hold markdown batches (or the whole carder) until the first catalog load, or
  load the catalog once at start before the carder runs. Add a test: a segment carded before the
  first reload is not re-queued.

### [WARNING] Test fixtures do not match the real card/segment model

- **Category**: Test quality
- **File**: `internal/store/profiles_state_test.go:141` and `internal/store/cardresult_profile_test.go:168`
- **Problem**: `seedProfileSegments` and the drift env `seed` (`internal/app/profiles_drift_test.go:78`)
  give each segment its own cards (`cards.segment_id = <that segment>`). In real data only the first
  segment of a batch has cards. `claimByHand` uses the last segment id as the new batch id, but
  `newBatchTx` uses the first segment id, which equals the old batch id. So the tests pass while the
  real flow loses content (see the CRITICAL finding).
- **Recommendation**: Build fixtures through `NextBatch` and `ApplyCardResult`, or seed with
  `segment_id = batch_id = first segment id` and with two or more segments per batch.

### [INFO] Possible full scans in the drift pass and the save

- **Category**: Performance
- **File**: `internal/store/profiles_state.go:229` and `internal/store/cardresult.go:309`
- **Problem**: Possible: `cards` has no index on `segment_id`, `batch_id` or `item_id`. The correlated
  `SELECT MIN(c2.id) ... WHERE c2.segment_id = g.id` runs once per carded markdown segment. SQLite may
  build an automatic index, but if it does not, the cost is segments × cards on each parse. The save
  query `oldCardsWhere` also scans `cards`.
- **Recommendation**: Check `EXPLAIN QUERY PLAN` on a large database. If it scans, add an index on
  `cards(item_id, batch_id)` in a new migration.

### [INFO] Old cards of later batches can vanish before their new cards exist

- **Category**: Correctness
- **File**: `internal/store/cardresult.go:309`
- **Problem**: After the CRITICAL fix, all segments of an old batch go back to `pending`. If
  `queue.Pack` splits them into two new batches (for example `max_card_chars` changed, or a section
  grew), the first save matches `batch_id = <old id>` and deletes all old cards, including the cards
  that cover the second batch. If the daily budget stops the queue between the two saves, that text
  is not searchable until the next budget day (FR-027: "an old card stays searchable until its new
  card replaces it").
- **Recommendation**: Accept and document it, or delete old cards only when every segment of the old
  batch is in the saved batch or already re-carded.

### [INFO] A read error of the stored rows resets drift and the version guard

- **Category**: Correctness
- **File**: `internal/app/profiles.go:207`
- **Problem**: When `ListProfiles` fails, `old` is empty, and `ApplyProfiles` now writes
  `drift = 0` and the catalog version. One read error clears the FR-026 warning and stores a lower
  version without the "went down" problem.
- **Recommendation**: Skip the profile row write (or the whole `persist`) when the read fails.

### [INFO] A lower version is not detected after the profile was removed for one reload

- **Category**: Correctness
- **File**: `internal/app/profiles.go:236`
- **Problem**: `ApplyProfiles` deletes the row of a profile that is not in the catalog (for example
  while its file has a parse problem). When the profile comes back with a lower `profile_version`,
  `old` has no row, so no problem appears and new cards use the lower version silently.
- **Recommendation**: Optional: compare with the highest `profile_version` of the stored cards of
  that profile id, or keep removed rows as `disabled`.

### [INFO] First bundle on an existing database re-queues all rule-matched segments

- **Category**: Spec compliance
- **File**: `internal/app/profiles.go:301`
- **Problem**: All existing markdown cards are `default` v1. The first catalog without problems
  re-queues every segment that a rule maps to another profile. This follows FR-028 and the daily
  budget limits it, and the guard stops it while the catalog has problems. But the user gets only an
  Info log line, with no preview of the count before the spend.
- **Recommendation**: Consider a `status` line or a warning log with the re-queued count on the
  first bundle load, and mention it in `docs/design/settings-bundle.md` (T052).

### [INFO] Doc comment names an index that the query does not use

- **Category**: Maintainability
- **File**: `internal/store/profiles_state.go:218`
- **Problem**: The comment says the query uses `idx_cards_profile`. The query does not filter on
  `profile_id` or `profile_version`, so this index does not help it.
- **Recommendation**: Fix the comment, or remove the claim.

## Positives

- The guard follows research R8 exactly: `allowMove` blocks only moves to another profile id, and
  version bumps of healthy profiles still re-queue. The test covers profile, rule and type file
  problems, and the move on the next clean reload.
- The identity takeover is safe: `uid`/`origin` are freed first (NULLs are distinct in
  `idx_cards_origin_uid`), the new cards are inserted, then the old cards are deleted in the same
  transaction. A new card cannot reuse an old card id, and the `cards_ad` trigger removes the FTS
  rows. Old cards stay searchable between the re-queue and the save.
- Auto links run after the delete (`linkGraphTx` after `storeCardsTx`), so new cards never link to
  the old cards that they replace.
- `RequeueSegments` changes only `carded` segments and updates `requeued_total` in one transaction;
  the id list goes in as one JSON array, so the SQL text stays constant.
- The drift flag stays set after later edits until a version bump, and the pass makes no LLM call.
- Error text is redacted before logs, as AGENTS.md asks.

REVIEW_RESULT: critical=1 warning=3 info=6 report=specs/032-bundles-and-profiles/reviews/phase-7-workflow-kit-review.md

## Follow-up

- The CRITICAL finding is fixed on the phase branch in commit `00e7211` ("re-queue every segment of a
  batch in the drift pass"). `ProfileCardSegments` now matches cards by `batch_id` too, so the drift
  pass re-queues every segment of a batch. New regression tests:
  `TestRequeueWholeBatchKeepsEverySegmentCarded`, `TestProfileCardSegmentsListsWholeBatch`,
  `TestDriftRequeuesEverySegmentOfABatch`. `claimByHand` now uses the first segment id as the batch id.
- The WARNING and INFO findings stay open (review mode is `report`).
