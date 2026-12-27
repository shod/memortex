# Code Review: Phase 7

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (commits T020–T027)
**Files reviewed**: 7
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Quickstart results still record scenario 5 as FAIL after T027 fixed the cause

- **Category**: Spec compliance
- **File**: `specs/003-secret-redaction/quickstart.md:76`
- **Problem**: T026 recorded `mise run check` as `FAIL (environment)` because the `typos` hook
  step broke on Windows (lines 76–93). T027 (commit 3015ddf) then fixed the cause in `hk.pkl`
  with `batch = true`. The "Results" section was not updated. It still says the scenario
  "needs a re-run" (line 93). T026 asks to record the real results of scenarios 1–5, so the
  document now shows an out-of-date state and no passing record for scenario 5.
- **Recommendation**: Re-run `mise run check` on the phase branch. Update row 5 and replace the
  "Scenario 5 failure" subsection with the actual result (or a short note that T027 fixed it).

### [INFO] Phase 7 tasks are not marked done in tasks.md

- **Category**: Spec compliance
- **File**: `specs/003-secret-redaction/tasks.md:209`
- **Problem**: Possible gap. T020–T027 are still `- [ ]`, while all tasks of phases 1–6 are
  `- [x]`. The code for all eight tasks is in the diff. If phase-runner marks the boxes at
  merge time, this is not a problem.
- **Recommendation**: Make sure T020–T027 are marked `[x]` before or at the phase merge.

### [INFO] The `leaky` closure does not test a real leak path

- **Category**: Test quality
- **File**: `internal/redact/guard_test.go:92`
- **Problem**: The canary value lives only inside a closure. `New` can never put closure data
  into an error text, so the `strings.Contains(msg, secret)` check always passes. The test
  still checks the useful part (the name and the reason are in the message), but the "no
  secret text" part gives no real protection.
- **Recommendation**: Optional. Keep the test as is, or replace the canary with a value that
  could reach the message (for example in `Marker`), and assert the expected format instead.

### [INFO] The guard does not catch the builtin `print` / `println`

- **Category**: Test quality
- **File**: `internal/redact/guard_test.go:66`
- **Problem**: Possible gap. `TestNoIOImports` catches `fmt.Print*` and `fmt.Fprint*` only.
  The builtins `print` and `println` write to stderr without any import, so they pass the
  guard. Research R12a does not list them, so this is outside the task text.
- **Recommendation**: Optional. Also fail on `*ast.CallExpr` whose `Fun` is an `*ast.Ident`
  named `print` or `println`.

## Positives

- All Phase 7 test tasks match the task text closely: `TestDefaultOrder` pins the exact R4
  order and the `Default()` singleton; `FuzzRedact` checks no panic, idempotence (FR-009) and
  `Total == sum(ByType)` with the required seeds (empty, CRLF, invalid UTF-8, nested markers).
- Fake secrets in `fuzz_test.go` and `perf_test.go` are built from parts at run time
  (research R9), so the secret scanner stays clean.
- `TestRedact1MBUnderOneSecond` skips in CI with the same pattern as earlier perf tests, and it
  fails when the generated text has no replacements, so it cannot pass on empty work.
- `TestNoIOImports` fails when it finds no non-test files, so the guard cannot silently check
  nothing; it also handles a renamed `fmt` import.
- The `architecture.md` update records the open logger-redaction question (R12) and the
  future callers (004, 005, 010) without copying spec text.
- The `hk.pkl` fix is narrow, keeps every file checked, and carries a comment with the reason.
- Coverage (96.6%) and the speed result (about 384 ms for 1 MB) are well inside SC-004/SC-005.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/003-secret-redaction/reviews/phase-7-workflow-kit-review.md
