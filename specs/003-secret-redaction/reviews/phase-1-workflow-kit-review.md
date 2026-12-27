# Code Review: Phase 1

**Date**: 2026-11-05
**Feature**: specs/003-secret-redaction
**Scope**: git diff 003-secret-redaction...HEAD (commits 8d8d456 T001, b21473f T002)
**Files reviewed**: 3 (`internal/redact/doc.go`, `internal/redact/redact.go`, `internal/redact/cases_test.go`)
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

### [WARNING] Test helpers use package `redact`, the tasks ask for `redact_test`

- **Category**: Spec compliance
- **File**: `internal/redact/cases_test.go:1`
- **Problem**: T002 and the tasks.md conventions (tasks.md line 32) say that tests use the external package `redact_test`, with `*_internal_test.go` only for unexported code. The helper file declares `package redact` and calls `Redact(...)` without a qualifier. Go compiles `package redact` test files and `package redact_test` files into two different packages. If T003 (`redact_test.go`, which uses `redact.New` / `redact.RegexpRule`) and the later case files follow the documented convention, they cannot see `cases`, `register`, `token`, `marker` or `runTypeCases`. The R10 meta test and the `init()` registrations will then not compile, or the case files must silently switch package.
- **Recommendation**: Change the file to `package redact_test` and call `redact.Redact(...)`, as T002 says. If the internal package is a deliberate choice, update tasks.md (conventions and T002/T003) so that all later case files use the same package.

### [INFO] `redact.go` stub is outside the Phase 1 task scope

- **Category**: Spec compliance
- **File**: `internal/redact/redact.go:1`
- **Problem**: Neither T001 nor T002 lists `redact.go`. T003 creates the compiling stub with the full contract API. The stub here has only `Result` and `Redact`, so the helpers compile. This is expected by the test-first stub pattern, but it is a scope shift. `Redact` is documented in the contract as `Default().Redact(text)`; the stub comment says so only indirectly.
- **Recommendation**: Note the early stub in the T002 commit or tasks.md. In T003, extend this file with the full API (`Rule`, `RegexpRule`, `Redactor`, `New`, `Default`, `Types`) instead of a second stub.

### [INFO] Positive cases with no types accept a non-nil empty `ByType`

- **Category**: Test quality
- **File**: `internal/redact/cases_test.go:73`
- **Problem**: Contract C9 and the `Result` comment say `ByType` is nil when `Total == 0`. The runner checks `len(got.ByType) != 0`, so an empty non-nil map passes. Possible gap for the C9 contract.
- **Recommendation**: Check `got.ByType != nil` when `pc.types` is empty, or leave the strict nil check to the dedicated C9 test in T003 and document that here.

### [INFO] Negative cases do not check `ByType`

- **Category**: Test quality
- **File**: `internal/redact/cases_test.go:84`
- **Problem**: The negative branch checks `Text` and `Total`, but not `ByType`. A bug that leaves a non-empty `ByType` with `Total == 0` would pass. This matches the T002 text ("text unchanged, Total 0"), so it is a possible weakness only.
- **Recommendation**: Add `if got.ByType != nil { t.Errorf(...) }` to the negative branch.

## Positives

- `doc.go` matches T001 exactly: marker format, name regex, "no I/O, no logging, safe for concurrent use", and both links.
- `token` is deterministic (`rand.NewChaCha8` with a fixed seed), as research R9 requires, so no literal secrets appear in the repository and no scanner exception is needed.
- `register` panics on a duplicate type name, which protects the R10 meta test from silent overwrites.
- `TestHelpers` tests the helpers themselves (determinism, length, seed difference, marker, runner) and removes its temporary type with `defer delete`.
- The `Result` type matches the contract field names, types and comments.
- `internal/redact` already has a component in `.go-arch-lint.yml`.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/003-secret-redaction/reviews/phase-1-workflow-kit-review.md
