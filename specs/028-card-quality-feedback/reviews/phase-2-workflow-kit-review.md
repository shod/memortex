# Code Review: Phase 2

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (T003-T008, 6 commits)
**Files reviewed**: 19
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Touched Russian header block of schema.sql is not translated

- **Category**: Maintainability
- **File**: `docs/design/schema.sql:2`
- **Problem**: T005 changes line 2 and line 11 of the file header, but the rest of the same header
  block stays in Russian (lines 3-5 "Daemon: ...", "Data flow: ..." (originally in Russian), and the PRAGMA comments on
  lines 9-10). AGENTS.md says: "When you change a block of older non-English text, translate that
  block to English." The project is going open source.
- **Recommendation**: Translate the header block (lines 1-11) to English in the same phase.
  Sections that the phase did not touch can stay as they are.

### [INFO] Reason length limit is hard-coded as 500 in the migration comment

- **Category**: Spec compliance
- **File**: `internal/store/migrations/0007_card_quality.sql:12`
- **Problem**: The comment says "up to 500 runes before masking", but the limit is the setting
  `feedback.reason_max` (50...2000, default 500). The comment copies data-model.md, which has the
  same wording. It is possible that a reader takes 500 as a fixed limit.
- **Recommendation**: Write "up to feedback.reason_max runes (default 500)" in the comment, and
  optionally in data-model.md.

### [INFO] Drift-test helper `contradictSet` now serves the quality and feedback keys

- **Category**: Maintainability
- **File**: `internal/app/settings_drift_test.go:78`
- **Problem**: The seven 0007 keys use the helper `contradictSet`. The name says "contradiction",
  so the reader can think that these keys belong to the contradiction feature. The comment says a
  later task replaces these readers, so this is temporary.
- **Recommendation**: Rename the helper to a neutral name (for example `storedNumber`), or replace
  the readers with the production readers when the quality package exists (later phase).

### [INFO] Duplicate `@modified-by T004` tag on SchemaVersion

- **Category**: Maintainability
- **File**: `internal/store/store.go:28`
- **Problem**: The block already has `@modified-by T004` (feature 006/earlier); the new tag
  `@modified-by T004 (028)` adds a feature suffix that no other tag in the file uses. Possible
  confusion for tools that parse the tags.
- **Recommendation**: Keep one tag format across the repository, or document the feature suffix.

## Positives

- Migration 0007 matches data-model.md exactly: uid-keyed tables with no foreign key,
  `card_quality` with `ON DELETE CASCADE`, both CHECK constraints, the three indexes, a single
  `quality_state` row guarded by `CHECK (id = 1)`, and `INSERT OR IGNORE` settings.
- T003 tests are strong: they check columns, CHECK and FK behavior, indexes, cascade through
  `DeleteCard` and an import tombstone, survival of marks across a batch re-process (FR-029),
  and no feedback fields in export and exchange types plus an unchanged snapshot (FR-030).
- `FeedbackMarksFor` binds every id as a parameter (no SQL injection), chunks ids at 500 to stay
  below the SQLite variable limit, returns an empty non-nil map for no ids, and wraps errors.
  Tests cover no row, zero counts, equal counts, orphan uid rows, unknown ids and multi-chunk input.
- `Feedback` sits on `ShortCard` as a pointer with `omitempty`, so `SearchHit` and `FullCard` get it
  through embedding, and old clients see no change; tests check both nil and set cases.
- `docs/design/schema.sql` now includes the 0006 tables and index, and the schema-match test now
  runs migrations 0001-0007, which closes the earlier drift.
- Updated count assertions (17 -> 24) are real value checks; the "20 keys" sub-test changed
  meaning, but unknown-key handling stays covered by other tests in `settings_test.go`.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/028-card-quality-feedback/reviews/phase-2-workflow-kit-review.md
