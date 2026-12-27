# Tiny Fix: Limit auto related links per card

**Date**: 2026-12-16
**Type**: perf
**Branch**: perf/limit-auto-links
**Scope**: small (7 files; 4 of them are one-line version or doc updates)
**Issue**: #108

## What

A new card links to every card that matches the auto-link rule, with no limit. On a live
database with 15 393 cards this gave 3 264 178 `related/auto` rows (139 MB of 400 MB). This fix
keeps at most 30 candidates per new card and removes the extra links that exist now.

## Root Cause

`autoLinkSQL` in `internal/store/cardresult.go` has no `ORDER BY` and no `LIMIT`. A card that
shares 2 entities (for example a project name and a tool name) with 1 900 cards gets 1 900
candidates. `autoLinkCardTx` writes each one in both directions, so the table grows roughly
quadratically. Both callers use this query: `linkGraphTx` (carder results, notes, outcomes) and
`importCardTx` (sync import).

## Context

| File | Role |
|------|------|
| `internal/store/cardresult.go` | Change — `autoLinkSQL`, `linkCandidatesTx`, new constant `autoLinkMaxLinks` |
| `internal/store/migrations/0017_limit_auto_links.sql` | New — removes the extra auto links |
| `internal/store/store.go` | Change — `SchemaVersion` 16 → 17 |
| `internal/store/schema_test.go` | Change — `wantSchemaVersion` 16 → 17 |
| Enterprise `adopt_test.go` (end-to-end) | Change — expected `user_version` 16 → 17 |
| `docs/design/architecture.md`, `CHANGELOG.md` | Change — schema version note, changelog line |
| `internal/store/autolink_limit_test.go` | New — limit test and migration test |
| `internal/store/cardresult_test.go` | Context — helpers `graphBatch`, `entityCard`, `applyGraph`, `wantLink` |
| `internal/store/migrate_test.go` | Context — migration test patterns |

## Requirements

1. A new card gets auto `related` links to at most `autoLinkMaxLinks` = 30 other cards (60 rows:
   both directions).
2. The candidates are ordered by: shared entity count DESC, then the absolute time distance
   between `occurred_at` values ASC, then the other card id DESC. The first 30 stay.
3. The rule of which cards qualify does not change (2 shared entities, or 1 shared entity in the
   same project within 7 days).
4. Migration 0017 removes `related/auto` rows that are not in the top 30 of either card of the
   pair. A pair is kept or removed in both directions together. The rank uses the same order as
   requirement 2, with `weight` as the shared count.
5. The migration does not touch `manual` links, nor `supersedes` and `conflicts` links.
6. The migration uses a temporary table with an index for the ranking (not a CTE inside the
   `DELETE`: SQLite can compute a CTE again for every row). It drops the temporary table.
7. No string concatenation in SQL (gosec G202): pass the limit as a query argument.

## Plan

1. Write the tests first (red): the limit test and the migration test.
2. Add `autoLinkMaxLinks`, the `ORDER BY` and `LIMIT ?3` to `autoLinkSQL`, and pass the limit in
   `linkCandidatesTx`.
3. Add migration `0017_limit_auto_links.sql` and raise `SchemaVersion` to 17.
4. Update the other places that name version 16, and add a changelog line.

## Out of Scope

- The slow exchange snapshot (#109) and the write timeout and logging (#110).
- Links that an older card gets later from newer cards (reverse rows). Their total stays bounded
  by 2 × 30 rows per created card.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.

## Note for the user

On a database with about 3 million links, migration 0017 takes about 2–3 minutes at the first
daemon start (measured on a copy: ranking 92 s, delete check about 40 s). The store makes a
`v16` backup before it runs.
