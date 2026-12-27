# Code Review: Phase 1

**Date**: 2026-12-16
**Feature**: specs/tiny/261216-limit-auto-links
**Scope**: git diff perf/limit-auto-links...HEAD (commits c5cf17d..b2ad10f, tasks T001–T004)
**Files reviewed**: 11
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Migration 0017 can remove outcome-to-decision links (FR-045)

- **Category**: Correctness
- **File**: `internal/store/migrations/0017_limit_auto_links.sql:35`
- **Problem**: The DELETE removes every `related/auto` row outside the top 30 of both cards.
  `linkOutcomeDecisionsTx` (`internal/store/outcome.go:251`) also writes `related/auto` links,
  with weight 1.0, between an outcome card and its decision cards. They are not shared-entity
  links. On a large database, an outcome card and a decision card can each have more than 30
  links with weight 2 or more from the old unlimited linker. Then the weight 1.0 pair is outside
  both top 30 lists, and the migration deletes it. No code builds these links again. The cards
  still share `item_id`, so the relation is not fully lost, but `get_card`, the API and the graph
  stop showing it. The spec (requirements 4 and 5) did not consider this link source.
- **Recommendation**: Keep the outcome-to-decision pairs in `kept`. For example, also keep
  `related/auto` pairs whose two cards have the same `item_id`. Add a case to
  `TestMigration0017PrunesAutoLinks`. Or confirm in the spec that losing these links is accepted.

### [WARNING] Two docs still name schema version 16

- **Category**: Maintainability
- **File**: `docs/features.md:140`, `docs/design/schema.sql:2`
- **Problem**: `docs/features.md` says "The current version is 16". The header of
  `docs/design/schema.sql` says "schema version 16, PRAGMA user_version = 16". The phase raised
  `SchemaVersion` to 17 and updated `docs/design/architecture.md`, but not these two places.
- **Recommendation**: Change both to version 17. The `schema.sql` body needs no change, because
  migration 0017 changes data only.

### [INFO] The database file does not get smaller after the prune

- **Category**: Performance
- **File**: `internal/store/migrations/0017_limit_auto_links.sql:35`
- **Problem**: Possible user surprise. The store does not use `auto_vacuum` and runs no `VACUUM`.
  The migration frees about 139 MB of pages in a 400 MB file, but the file size stays the same.
  SQLite reuses the free pages for new rows. The issue (#108) is about size, and the CHANGELOG
  line does not say that the file keeps its size.
- **Recommendation**: Optional. Add a note to the CHANGELOG or the user guide about a manual
  `VACUUM`, or track a separate backlog issue. Do not run `VACUUM` inside the migration
  transaction.

## Positives

- One change to `autoLinkSQL` (`ORDER BY` + `LIMIT ?3`) limits both callers, `linkGraphTx` and
  `importCardTx`. The limit is a bound argument, so there is no SQL concatenation (gosec G202).
- `autoLinkMaxLinks` is wired: `linkCandidatesTx` passes it, and
  `TestAutoLinkLimitKeepsStrongestAndNearest` fails without it. The test also checks all three
  order keys, including the tie on the same day that the card ID breaks.
- The migration is a new file (not in `main` or a tag), forward-only and data-only. It uses
  indexed temporary tables instead of a CTE inside the DELETE, drops them, and runs in the
  `applyMigration` transaction after the automatic `v16` backup.
- `TestMigration0017PrunesAutoLinks` goes through the real upgrade path (`user_version = 16`,
  reopen). It checks the top 30, the pair kept by one side only, the pruned pairs in both
  directions, the untouched manual, `supersedes` and `conflicts` links, and the exact row count.
- Tests that named version 16 now use `SchemaVersion`, so the next migration does not need to
  change them.

REVIEW_RESULT: critical=0 warning=2 info=1 report=specs/tiny/261216-limit-auto-links/reviews/phase-1-workflow-kit-review.md
