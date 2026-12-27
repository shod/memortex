# Tiny Fix: Keep same-item links in migration 0017

**Date**: 2026-12-16
**Type**: fix
**Branch**: perf/limit-auto-links
**Scope**: small

## What

Migration 0017 (issue #108) must not delete the `related/auto` links between cards of the
same item. Two docs still name schema version 16; they must name 17.

## Root Cause

`internal/store/migrations/0017_limit_auto_links.sql` keeps a `related/auto` pair only when it
is in the top 30 of one of its cards. `linkOutcomeDecisionsTx` (`internal/store/outcome.go`)
writes `related/auto` links with weight 1.0 between an outcome card and its decision cards
(FR-045). On a large database both cards can have 30 stronger links, so the migration deletes
the pair, and no code writes it again. All these cards belong to the same item (`cards.item_id`).

Reproduce: seed an outcome card and a decision card with the same `item_id`, give each one 30
stronger auto links, link the two with weight 1.0, set `user_version = 16` and reopen the store.

## Context

| File | Role |
|------|------|
| `internal/store/migrations/0017_limit_auto_links.sql` | Change — keep same-item pairs |
| `internal/store/autolink_limit_test.go` | Change — regression test |
| `internal/store/outcome.go` | Context — `linkOutcomeDecisionsTx` writes the links |
| `docs/features.md` | Change — current schema version 17 |
| `docs/design/schema.sql` | Change — header names version 17 |

## Requirements

1. Migration 0017 keeps every `related/auto` row whose two cards have the same non-NULL
   `item_id`, in both directions, also when the pair is outside the top 30 of both cards.
2. All other rules of migration 0017 stay the same (spec 261216-limit-auto-links, 4–6).
3. A test fails when the same-item rule is missing.
4. `docs/features.md` and the header of `docs/design/schema.sql` name schema version 17.

## Plan

1. Add a test case: a same-item pair outside both top 30 lists stays after the upgrade.
2. In migration 0017, insert the same-item pairs into the `kept` table before the DELETE.
3. Change the version in the two docs.

## Update After Review

The phase review (INFO) found that the same-item rule also keeps every auto link between the
cards of one session item. A long session has many cards, so the rule weakened the size
reduction of issue #108. The rule is now narrower: it keeps only the pairs of one item whose
source kind is `outcome`. The test `TestMigration0017KeepsOutcomeLinks` records the outcome
through `RecordOutcome` and checks that a same-item pair of a session item is removed.

## Out of Scope

- `VACUUM` after the prune (the file keeps its size; SQLite reuses the pages).
- Changes to the runtime auto-link limit.

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
