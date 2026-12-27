# Code Review: Phase 6 (User Story 4 - Cards connect through shared entities)

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (commits a4d223f T039, f76f844 T040, 353e8eb T041)
**Files reviewed**: 4 (`internal/store/cardresult.go`, `internal/store/cardresult_test.go`, `internal/store/cardresult_bench_test.go`, `internal/store/graph.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Accepted context (not reported as findings):

- `BenchmarkApplyCardResultLinks` measures about 74 ms per batch against the 50 ms plan budget
  (plan.md Performance Goals). The user accepted this known gap; the PR description will record it.
- The T039 rebuild test checks the old card by title, because SQLite can reuse a deleted rowid
  (user-approved).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A blank entity name passes the validator but fails the whole batch in the store

- **Category**: Correctness
- **File**: `internal/store/cardresult.go:159` (call to `upsertEntity` in `linkGraphTx`); related `internal/carder/validate.go:293` and `internal/store/graph.go:99`
- **Problem**: The carder validator checks `entities.name` only by rune length (1-60), so a name
  like `" "` is valid. `upsertEntity` normalizes it to `""` and returns `ErrInvalidEntity`. Before
  T040 the entities were ignored, so this could not fail. Now one blank entity makes
  `ApplyCardResult` roll back the full transaction: the cards, the segment status and the
  `llm_calls` rows of a paid call are lost, and `carder/batch.go:89` returns a generic error. The
  batch can then be sent to the LLM again and paid again.
- **Recommendation**: Make the two layers agree. Either trim the name in the validator (so a blank
  name is a validation error and gets the repeat request), or skip entities whose normalized name
  is empty in `linkGraphTx`. Add a test for a blank or white-space-only entity name.

### [INFO] Possible: auto links cross namespaces

- **Category**: Spec compliance
- **File**: `internal/store/cardresult.go:138-148` (`autoLinkSQL`)
- **Problem**: Possible issue. The candidate query does not compare `cards.namespace`, so a
  `personal` card can link to a `work` card that shares two entities. FR-022 and card-prompt.md §4
  do not mention namespaces, and only `personal` exists now (PRD §OOS: `namespace=work` comes in a
  later feature). PRD FR-05 filters search by namespace, so a later graph view could show links
  across the namespace boundary.
- **Recommendation**: Decide this before the `work` namespace arrives. If links must stay inside a
  namespace, add `AND oc.namespace = nc.namespace` and a test.

### [INFO] Two inserts per candidate inside the link loop

- **Category**: Performance
- **File**: `internal/store/cardresult.go:221-231` (`autoLinkCardTx`)
- **Problem**: The candidate search is one query (R11), but each candidate costs two separate
  `INSERT ... ON CONFLICT` statements. With the weaker rule (same project, ±7 days, 1 shared
  entity) a card with 15 popular entities can have hundreds of candidates. This is a likely part
  of the accepted 74 ms vs 50 ms benchmark gap.
- **Recommendation**: If the budget gap is addressed later, write both directions with one
  `INSERT INTO card_links ... SELECT` from the candidate query (or a prepared statement reused in
  the loop), and re-run `BenchmarkApplyCardResultLinks`.

### [INFO] Missing negative and boundary cases in the link tests

- **Category**: Test quality
- **File**: `internal/store/cardresult_test.go:497` (`TestApplyCardResultLinksSameProjectNearInTime`)
- **Problem**: The tests do not cover: two cards without a project and 1 shared entity (must give
  no link, the `nc.project_id IS NOT NULL` branch); the exact 7-day boundary (must give a link);
  two cards in the same batch that share entities (the order of `linkGraphTx` makes the second
  card write both directions). The code handles these cases, but no test protects them.
- **Recommendation**: Add these three cases to the existing table of link tests.

### [INFO] Card-entity link SQL duplicates `LinkCardEntity`

- **Category**: Maintainability
- **File**: `internal/store/cardresult.go:163-164`
- **Problem**: T040 asked to reuse the `LinkCardEntity` logic inside the transaction.
  `upsertEntity` was extracted for reuse, but the `INSERT OR IGNORE INTO card_entities` statement
  is copied from `graph.go:155-156`. Two copies can drift.
- **Recommendation**: Extract a small `linkCardEntity(ctx, execer, cardID, entityID)` helper, as
  was done for `upsertEntity`, and call it from both places.

## Positives

- Entities, card-entity rows and links are written in the same transaction as the cards, so a
  failure never leaves half a graph.
- One SQL query per card finds the candidates (R11); it uses `idx_card_entities_entity`, excludes
  self links with `o.card_id <> mine.card_id`, and counts shared entities from `card_entities`, so
  duplicate entity names in one card do not inflate the weight.
- Rebuild correctness relies on the existing `ON DELETE CASCADE` of `card_links`, and a test
  proves that old links disappear and new links appear.
- `upsertEntity` behind a small `rowQuerier` interface keeps one normalization path for the pool
  and the transaction.
- Tests check real values (weights, directions, row counts, normalized names), and every new
  function carries `@created-by` / `@spec` tags.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/005-card-generation/reviews/phase-6-workflow-kit-review.md
