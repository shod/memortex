# Code Review: Phase 6

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (T017-T019, User Story 4 - a new secret type is easy to add)
**Files reviewed**: 3
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible order coupling between TestHelpers and TestTypeCoverage

- **Category**: Test quality
- **File**: `internal/redact/cases_test.go:120` (reader at `internal/redact/cases_test.go:157`)
- **Problem**: Possible problem. `TestHelpers` adds the type `helpers_only` to the shared
  package map `cases` and removes it with `defer`. `TestTypeCoverage` reads the same map and
  reports each map type that is not in `Default().Types()`. Today both tests are sequential, so
  the result is correct. If someone adds `t.Parallel()` to one of them, `TestTypeCoverage` can
  see `helpers_only` and fail with `cases exist for unknown type "helpers_only"`.
- **Recommendation**: Give `runTypeCases` a `typeCases` value (or a map) as a parameter, so
  `TestHelpers` does not write to the shared map. Or add a comment that the two tests must not
  run in parallel.

### [INFO] Parameter `cases` shadows the package variable `cases`

- **Category**: Maintainability
- **File**: `internal/redact/cases_test.go:132`
- **Problem**: `coverageProblems(types []string, cases map[string]typeCases)` uses the same name
  as the package variable `cases` (`internal/redact/cases_test.go:28`). The code is correct, but a
  reader can confuse the fake map in `TestCoverageProblems` with the real case map.
- **Recommendation**: Rename the parameter, for example to `byType` or `caseMap`.

### [INFO] The "Add a secret type" doc does not say that register runs from init()

- **Category**: Maintainability
- **File**: `internal/redact/doc.go:19`
- **Problem**: Step 1 says "Write the cases file with register". All existing case files call
  `register` from `func init()` in a `cases_<type>_test.go` file (for example
  `internal/redact/cases_env_test.go:8`). The doc does not say this. A developer can call
  `register` from a test function instead; then `TestTypeCoverage` does not see the cases and
  fails with a confusing message.
- **Recommendation**: Add to step 1: "Create `cases_<type>_test.go` and call `register` from
  `init()`."

## Positives

- T017 covers all points of the task: the marker with the custom type name, `ByType`, `Types()`,
  a negative text, and the duplicate-name error together with a nil `Redactor`. The secret is
  built at run time with `token(...)`, not written as a literal.
- T018 follows research R10 exactly: `coverageProblems` is a pure helper, it reports both "too few
  cases" and "orphan case type", and it sorts the messages, so the output is stable.
- `TestCoverageProblems` proves US4 scenario 2 with a fake type that has no cases at all, and also
  checks that a fully covered type gives no messages.
- T019 gives the four numbered steps from the task, explains rule priority, and warns about secret
  literals and the secret scanner. It states that callers do not change (SC-006).
- The phase tests pass:
  `go test ./internal/redact/ -run 'TestExtend|TestTypeCoverage|TestCoverageProblems' -count=1`.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/003-secret-redaction/reviews/phase-6-workflow-kit-review.md
