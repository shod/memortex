# Code Review: Phase 2

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD
**Files reviewed**: 22
**Rules loaded**: none
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **1** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The schema version change makes old and new binaries mismatch

- **Category**: Spec compliance
- **File**: `internal/store/store.go:27`
- **Problem**: `SchemaVersion` is now 4. An MCP process from this build refuses a database that an
  older daemon keeps at version 3, and an older MCP process refuses a version 4 database. This
  is the intended behavior of the version check (feature 006), but users must restart the
  daemon and the MCP server together after the upgrade.
- **Recommendation**: In T059 (`docs/mcp-setup.md`), add one line: "After the upgrade, restart
  the daemon first, then the agent."

## Positives

- The `card_type IN (…)` list uses only `?` placeholders; values are bound as arguments.
- `ExcludeProject` compares the slug with `COLLATE NOCASE` and keeps cards without a project.
- `internal/carder/validate.go` is unchanged, so LLM cards stay at importance 1..3.
- Each implementation task has a red test task before it; the tests check real values.
- Migration 0004 is forward-only and adds only a new table and an index.

REVIEW_RESULT: critical=0 warning=0 info=1 report=specs/018-mcp-agent-tools/reviews/phase-2-workflow-kit-review.md
