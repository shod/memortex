# Code Review: Phase 5

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (T012-T016, User Story 3 - high_entropy)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 2 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] high_entropy masks a normal file name inside a clean URL

- **Category**: Spec compliance
- **File**: `internal/redact/testdata/clean_corpus.txt:71` (rule in `internal/redact/entropy.go:73`)
- **Problem**: `TestCleanCorpus` logs `line 71 changed, types: high_entropy`. The line is
  `https://github.com/golangci/golangci-lint/releases/download/v2.1.6/golangci-lint-2.1.6-linux-amd64.tar.gz`.
  The segment `golangci-lint-2.1.6-linux-amd64.tar.gz` is 38 bytes, has letters and digits, and its
  entropy is above 4.0, so it is masked. FR-007 says the rule MUST NOT mask URLs without credentials,
  and acceptance scenario 2 of US3 says a URL with normal parts stays unchanged. The test passes only
  because SC-002 allows 1% (rate is 0.46%). Release asset names of this shape
  (`<tool>-<version>-<os>-<arch>.tar.gz`) are common in developer sessions, so the real
  false-positive rate can be higher than the corpus shows.
- **Recommendation**: Do not relax the threshold without a spec change (T016). Either record this
  case as an accepted miss in research R8 / spec Assumptions, or add a narrow exclusion (for example,
  tokens that contain a `.` separated file extension and version dots) with table cases. Ask a human
  which option to take, because the spec and the code disagree (constitution VII).

### [INFO] Clean corpus has fewer than 200 non-empty lines

- **Category**: Spec compliance
- **File**: `internal/redact/corpus_test.go:25`
- **Problem**: The corpus has 218 lines, but 23 of them are empty. SC-002 and T012 ask for at least
  200 lines of normal developer text. Only 195 lines have text. The test also counts empty lines in
  the denominator of the rate (`corpus_test.go:46`), which makes the rate slightly lower.
- **Recommendation**: Add a few more text lines to the corpus, or skip empty lines when the test
  counts the rate. Possibly add a check that the corpus has at least 200 non-empty lines.

### [INFO] Phase 5 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/003-secret-redaction/tasks.md:151`
- **Problem**: T012-T016 still show `- [ ]`, while T001-T010 of earlier phases show `- [x]`.
  Possibly phase-runner marks them after the merge.
- **Recommendation**: Mark T012-T016 as `[x]` when the phase merges.

### [INFO] Changed negative cases in cases_fixed_test.go have no comment about the 32-byte limit

- **Category**: Test quality
- **File**: `internal/redact/cases_fixed_test.go:81`, `internal/redact/cases_fixed_test.go:186`
- **Problem**: The token lengths changed (25 -> 23, 10 -> 7) so that the full run stays under the
  32-byte `high_entropy` limit. The intent of each negative case is still correct (the
  `anthropic_key` body is still 20+ characters; the JWT segments still match `+`). But nothing in the
  code says why these numbers are small. A later edit that makes them longer will fail with a
  `high_entropy` match, and the cause will not be clear.
- **Recommendation**: Add a short comment: "total length stays under 32 bytes, so high_entropy does
  not match".

### [INFO] Test helper shannonBits counts runes but divides by bytes

- **Category**: Test quality
- **File**: `internal/redact/cases_entropy_test.go:24`
- **Problem**: The comment says "over bytes", but the loop counts runes and divides by `len(s)`
  (bytes). For the ASCII tokens in this file the result is the same. For non-ASCII input it is
  possibly wrong.
- **Recommendation**: Iterate bytes (`for i := range len(s)`) to match the comment and research R8.

### [INFO] Trim logic is done twice

- **Category**: Maintainability
- **File**: `internal/redact/entropy.go:54`, `internal/redact/entropy.go:88`
- **Problem**: `findHighEntropy` trims `.`, `-`, `_` to compute the span, then `isCandidate` trims
  the already trimmed token again. It is harmless but repeats the rule in two places.
- **Recommendation**: Keep it if `isCandidate` must stay self-contained for its unit test; otherwise
  move the trim into one helper that returns the offset and the trimmed token.

## Positives

- The rule follows research R8 step by step: token byte set, trim, length check, letter and digit,
  UUID exclusion, entropy `> 4.0` over bytes. Non-ASCII bytes split tokens, so Unicode text is safe.
- `high_entropy` is last in `builtinRules()`, so named types win (FR-008).
- Test-first order is kept: corpus, internal tests and table cases came before the implementation.
- Test secrets are built at run time with the seeded `token(...)` helper (research R9, FR-016).
  `TestHighEntropyInputs` checks that the positive token really meets the candidate rules.
- `TestCleanCorpus` supports CRLF and logs only line numbers and types, never line text (FR-015).
- The scan is a single linear pass with a fixed `[256]int` table; no allocation per byte (SC-004).
- `go test ./internal/redact/` passes; coverage is 95.5% (SC-005).

REVIEW_RESULT: critical=0 warning=1 info=5 report=specs/003-secret-redaction/reviews/phase-5-workflow-kit-review.md
