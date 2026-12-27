# Code Review: Phase 1

**Date**: 2026-12-17
**Feature**: specs/tiny/261216-keep-same-item-links
**Scope**: git diff perf/limit-auto-links...HEAD (commits dc82e71, 383fed8, c796c62)
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

Files: `internal/store/migrations/0017_limit_auto_links.sql`, `internal/store/autolink_limit_test.go`,
`docs/features.md`, `docs/design/schema.sql`.

Verification done during the review:

- `git log main -- internal/store/migrations/0017_limit_auto_links.sql` is empty. No tag and no
  remote branch contains the file. The change to migration 0017 is allowed.
- `go test ./internal/store/ -run TestMigration0017 -count=1 -v`: both
  `TestMigration0017PrunesAutoLinks` and `TestMigration0017KeepsSameItemLinks` pass.
- `linkOutcomeDecisionsTx` (`internal/store/outcome.go:251`) writes the outcome-to-decision pair
  in both directions with weight 1.0. `existingOutcomeTx` confirms that the outcome card and its
  decision cards share one item. The same-item rule covers these rows.
- The runtime limit (`autoLinkCardTx`, `internal/store/cardresult.go`) only limits new inserts.
  It never deletes rows, so the FR-045 links are safe after the migration too.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Same-item rule keeps all intra-item auto links, not only the FR-045 links

- **Category**: Performance
- **File**: `internal/store/migrations/0017_limit_auto_links.sql:39`
- **Problem**: Possible over-retention. The new `INSERT OR IGNORE INTO kept` keeps every
  `related/auto` pair of two cards with the same `item_id`. This matches spec requirement 1.
  But session items can hold many cards (`UNIQUE (item_id, seq)`), and cards of one session
  often share entities. On a long session, each card can keep many more than 30 auto links.
  This weakens the size reduction of issue #108 a little. The comment says "these are the
  outcome-to-decision links of FR-045", but the rule is wider than that.
- **Recommendation**: Accept as is (the spec asks for the broad rule), or narrow the rule to
  items of the `outcome` source kind (join `items` and `sources` with `kind = 'outcome'`). If
  you keep the broad rule, count the kept same-item rows on a copy of the live database and
  adjust the comment so it does not say that all such pairs are FR-045 links.

### [INFO] Architecture doc does not name the same-item exception

- **Category**: Maintainability
- **File**: `docs/design/architecture.md:82`
- **Problem**: The text says that migration 0017 "keeps at most 30 auto related links per card".
  After this phase, the migration also keeps all same-item pairs, whatever their rank. The file
  is outside the phase diff.
- **Recommendation**: Optionally add one short clause, for example "pairs of cards of the same
  item always stay".

## Positives

- The test is a true regression test: the same-item pair has rank 31 for both cards, so
  without the new rule the migration deletes it. The test checks both directions.
- The test has a negative control (a different-item pair in the same rank position must go),
  so it also fails when the rule is too wide (for example, a rule that keeps all weight 1.0 rows).
- The test checks its own test data (shared item, control cards on different items) before it
  runs the migration.
- The fix is minimal: one extra `INSERT OR IGNORE` into the existing `kept` table. The DELETE,
  the temp table design and the no-CTE rule stay the same. No SQL string concatenation.
- `sc.item_id IS NOT NULL` makes the rule safe for cards without an item.
- The header comment and the inline comment explain why the rule exists.
- The schema version docs now match `SchemaVersion` 17.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/tiny/261216-keep-same-item-links/reviews/phase-1-workflow-kit-review.md
