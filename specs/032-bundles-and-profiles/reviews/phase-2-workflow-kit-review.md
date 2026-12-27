# Code Review: Phase 2

**Date**: 2026-11-29
**Feature**: specs/032-bundles-and-profiles
**Scope**: git diff 032-bundles-and-profiles...HEAD (T004–T015, 12 commits)
**Files reviewed**: 27
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: in T015 the user approved a change of the T014 test fixtures from the custom type `incident`
to the built-in type `decision`. Custom card types in the store come later with T029 (phase 4).
This review does not count that change as a weakened test.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] ComposeSchema and Validate treat an empty Types list differently

- **Category**: Correctness
- **File**: `internal/carder/profile.go:76` (and `internal/carder/validate.go:154`)
- **Problem**: `Validate` treats an empty `allowed` list as the built-in list. `ComposeSchema` copies
  an empty `p.Types` as it is, so the schema gets `"enum": []` in dialog mode (no valid card type)
  or `["run"]` in run mode. A `ProfileFunc` that returns a profile with no types (for example a zero
  `Profile{}`) sends the provider a schema that allows no card, while the validator accepts the
  built-in types. The catalog of phase 3 will forbid empty `card_types`, but the carder API does not
  guard the case itself.
- **Recommendation**: Use the same rule in both places. For example, in `ComposeSchema` use
  `cardTypes` when `p.Types` is empty, or normalize the profile once in `processBatch`
  (empty ID → `default`, version 0 → 1, empty types → built-in list). Add a test for the case.

### [WARNING] Column comments in migration 0010 do not match data-model.md

- **Category**: Maintainability
- **File**: `internal/store/migrations/0010_card_profiles.sql:18`, `:20` (same text in `docs/design/schema.sql:594`, `:596`)
- **Problem**: The `layer` comment lists `'builtin', 'bundle' or 'user'`, but data-model.md lists
  `builtin`, `pack:<id>`, `bundle` (there is no `user` layer). The `drift` comment says
  "cards that use an older version of this profile", but data-model.md says "1 when the content
  changed without a higher version" (a flag, not a card count). The migration is forward-only, so a
  wrong comment stays in every database schema text.
- **Recommendation**: Fix the two comments in the design schema now. For the migration file, decide
  if a comment-only change is acceptable before the feature merges (the migration is not released
  yet); `TestMigrationMatchesDesignSchema` keeps both in sync.

### [INFO] BatchContext now runs before the reuse check

- **Category**: Correctness
- **File**: `internal/carder/batch.go:51`
- **Problem**: Possible behavior change: before T015 a batch with a reusable twin did not read
  `BatchContext`. Now an error from `BatchContext` (for example `ErrNotFound` for a missing item)
  fails a batch that the reuse path could finish before. This is needed because the profile depends
  on the context, and the case is rare.
- **Recommendation**: No change needed. Optionally add a comment or test that confirms the order is
  intended.

### [INFO] Test helper names still say "incident"

- **Category**: Maintainability
- **File**: `internal/carder/batch_profile_test.go:55`, `:66`
- **Problem**: After the approved fixture change to `decision`, the helpers `incidentProfile` and
  `incidentAnswer` build a profile `ops-notes` and an answer of any type. The names no longer say
  what they hold.
- **Recommendation**: Rename them (for example `opsProfile`, `answerOfType`), or change them back
  when T029 adds custom types to the store.

## Positives

- The default path is byte-for-byte stable: `ComposeSystem` and `ComposeSchema` return
  `SystemPrompt` and `CardSchema` unchanged for the built-in profile (SC-001), with tests.
- The profile is picked once per batch and used for every part and retry; `FindReuse` matches the
  profile id and version, so a profile change does not reuse old results (research R7).
- Defaults are normalized in one place in the store (`profileIDOrDefault`,
  `profileVersionOrDefault`) for cards, `llm_calls` and reuse.
- Migration 0010 is additive, has column defaults, and has an upgrade test from version 9 with data
  (`TestUpgradeV9ToV10KeepsData`).
- `Validate` error text names the rejected type and the allowed list (FR-012), and run mode always
  allows `run` (FR-013), in both the schema and the validator.
- Red tests come first for every task (T004, T006, T008, T010, T012, T014), following the project
  test-first rule.

REVIEW_RESULT: critical=0 warning=2 info=2 report=specs/032-bundles-and-profiles/reviews/phase-2-workflow-kit-review.md
