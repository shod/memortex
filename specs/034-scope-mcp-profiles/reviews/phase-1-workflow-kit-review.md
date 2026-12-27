# Code Review: Phase 1

**Date**: 2026-11-29
**Feature**: specs/034-scope-mcp-profiles
**Scope**: git diff 034-scope-mcp-profiles...HEAD (tasks T001, T002)
**Files reviewed**: 11
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] No upgrade test from a seeded v10 database

- **Category**: Test quality
- **File**: `internal/store/migrate_test.go:624`
- **Problem**: T001 asks for a "forward-only, no row changes" migration test.
  `TestScopeMCPMigration` checks a fresh database only: version 11, columns, index, CHECK and
  an empty table. No test opens a seeded v10 database and checks that its rows stay. The
  existing `TestUpgradeV9ToV10KeepsData` (`internal/store/profiles_schema_test.go:301`) now
  runs through 0011 too, so the risk is low. Earlier migrations (0008, 0009, 0010) each have
  their own `TestUpgradeVnToVn+1KeepsData`.
- **Recommendation**: Add `TestUpgradeV10ToV11KeepsData` with a shared seed helper, or
  extend the v9 test name and comment to say it covers 0011.

### [INFO] Possible: redaction of `source_key` is not enforced by the schema

- **Category**: Security
- **File**: `internal/store/migrations/0011_scope_mcp.sql:9`
- **Problem**: Possible. The column comment says "redacted", but nothing in Phase 1 writes it.
  The purge writer of a later phase must pass the origin or root path through
  `internal/redact` before the insert (AGENTS.md: collected text goes through redact before
  the database).
- **Recommendation**: In the purge task, add a test that inserts a root path with a secret-like
  part and checks the stored `source_key` is masked.

## Positives

- Migration 0011 is a new file; no existing migration changed. Columns, CHECK and the
  `deleted_at DESC` index match data-model.md exactly.
- All tests that pinned schema version 10 now pin 11 in the same change; no test was
  weakened.
- The migration test checks real behavior: the CHECK accepts `repo` and `folder` and
  refuses `other`.
- The shared fixture `seedScopeFixture` uses only the public store API, a fixed UTC clock,
  no disk, no ports and no external programs. It covers every case that T002 lists (team and
  personal repos, shared words, related and `superseded_by` links to a personal card, profile
  card, two due notes) and has its own self-check test.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/034-scope-mcp-profiles/reviews/phase-1-workflow-kit-review.md
