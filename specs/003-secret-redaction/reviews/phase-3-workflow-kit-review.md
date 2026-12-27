# Code Review: Phase 3

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (tasks T006, T007)
**Files reviewed**: 3 (`internal/redact/cases_fixed_test.go`, `internal/redact/fixed.go`, `internal/redact/rules.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Note: `docs/design/architecture.md`, `docs/design/tui-decision.md` and `docs/prd.md` have uncommitted changes in the working tree. They are not part of this phase and were not reviewed.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] A short `sk-ant-` string can be labeled `openai_key`

- **Category**: Correctness
- **File**: `internal/redact/fixed.go:15`
- **Problem**: Possible label error. `anthropic_key` needs 20+ characters after `sk-ant-`, and `openai_key` needs 20+ characters after `sk-`. A string `sk-ant-` + 16..19 characters fails the Anthropic rule but matches the OpenAI rule (`ant-` + 16 = 20). It is masked, so no secret leaks, but it counts as `openai_key`. FR-008 and the comment at `internal/redact/cases_fixed_test.go:72` say an `sk-ant` key is never `openai_key`. The patterns follow research R5 exactly, so this is a gap in the design, not in the implementation.
- **Recommendation**: Decide if this matters. RE2 has no negative lookahead, so the OpenAI rule cannot simply exclude `ant-`. Options: add a test that documents the current behavior, or lower the Anthropic minimum length.

### [INFO] PGP private key blocks are not masked

- **Category**: Spec compliance
- **File**: `internal/redact/fixed.go:11`
- **Problem**: Possible gap. The pattern requires `PRIVATE KEY-----` right after the kind. The PGP armor line `-----BEGIN PGP PRIVATE KEY BLOCK-----` does not match, so the `private_key` rule does not mask a PGP block. FR-004 lists RSA, EC, OPENSSH and plain keys, so the spec is met. "Any key kind" in FR-004 can be read wider. Only the `high_entropy` safety net (a later phase) may catch the body lines.
- **Recommendation**: Confirm the scope with the spec owner. If PGP keys are in scope, allow an optional `BLOCK` suffix in the BEGIN and END parts and add a test.

### [INFO] Two `github_token` negative cases fail for the wrong reason

- **Category**: Test quality
- **File**: `internal/redact/cases_fixed_test.go:118`
- **Problem**: `"ghx_" + 27 chars` and `"xghp_" + 26 chars` (line 119) are shorter than the 30-character minimum. They do not match because of the length, not because of the bad prefix or the leading boundary. If the prefix check or the boundary breaks, these cases still pass.
- **Recommendation**: Use 36 characters in both cases, so only the prefix (`ghx_`) or the boundary (`xghp_`) prevents the match.

## Positives

- All 8 patterns in `internal/redact/fixed.go` match research R5 character for character. The priority order matches research R4 and task T007.
- Test-first order holds: the red test commit (T006) comes before the implementation (T007).
- Every type has at least 5 positive and 3+ negative cases (FR-014). The cases cover quotes, brackets, `Bearer`, end of sentence, exact AWS and Telegram lengths, LF and CRLF key blocks, truncated blocks, a `PUBLIC KEY` block, FR-008 overlap and US1 scenario 2.
- All synthetic secrets are built at run time from parts with a seeded generator (research R9, FR-016). The tests are deterministic.
- The adjacent-match case (two AWS keys split by one comma) is tested against the built-in rule.
- `go test ./internal/redact/ -count=1` passes.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/003-secret-redaction/reviews/phase-3-workflow-kit-review.md
