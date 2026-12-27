# Code Review: Phase 1

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD
**Files reviewed**: 14
**Rules loaded**: none
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] The secret fixture holds placeholders, not secrets

- **Category**: Spec compliance
- **File**: `internal/outcome/testdata/secrets.json:3`
- **Problem**: T003 asks for the secret test set in every text field. The file holds
  `{{SECRET:<kind>}}` placeholders, because the secret scanner in the git hook blocks literal
  fake tokens. The SC-004 test is not complete until a helper expands the placeholders.
- **Recommendation**: In T029/T039, add a test helper that expands each placeholder with the
  same builders as `internal/redact/cases_fixed_test.go`. Fail the test on an unknown placeholder.

### [INFO] The fixture uses source kind `github` for the "git" card

- **Category**: Spec compliance
- **File**: `internal/mcpserver/agentfixture_test.go:120`
- **Problem**: The store does not accept the source kind `git` yet (feature 011 adds it).
  The fixture uses `github` for the one card from a code source.
- **Recommendation**: In T024 and other source-kind tests, expect `github`. Change the fixture
  when feature 011 is merged.

## Positives

- The new arch component `outcome` has the narrow dependency list of the plan (`store`, `redact`).
- Each `limits/*.json` file breaks exactly one rule; the lengths are exact (2001, 501, 51, 21).
- The fixture test checks project paths, card counts, the pinned card and the 30-day gap of
  `tripbot`, so later tests can trust it.
- No literal secrets in the repository.

REVIEW_RESULT: critical=0 warning=0 info=2 report=specs/018-mcp-agent-tools/reviews/phase-1-workflow-kit-review.md
