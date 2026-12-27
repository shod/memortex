# Code Review: Phase 6

**Date**: 2026-11-23
**Feature**: specs/029-doctor-command
**Scope**: git diff 029-doctor-command...HEAD (commits d64d490 T027, 19ef2f2 T028, e406c09 T029, 14c2e45 T031)
**Files reviewed**: 4 (`README.md`, `docs/prd.md`, `docs/setup.md`, `specs/029-doctor-command/quickstart.md`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] PRD FR-60 describes `/doctor/probe` as the LLM probe, but it is the write probe

- **Category**: Spec compliance
- **File**: `docs/prd.md:79`
- **Problem**: The new FR-60 text says `/doctor/probe` (POST, probe the LLM provider for `doctor --llm`). The route is the write probe: `internal/api/handlers_doctor.go:15` ("the write probe of the doctor"), `specs/029-doctor-command/contracts/api.md`, plan.md line 21 and research R1 all say it runs one writer transaction (insert, read, rollback). The `--llm` check does not use the daemon at all; it calls the provider from the CLI process (`internal/app/doctor_cli.go:101`). The PRD is the source of truth for the API contract, so this wrong text can mislead later specs and readers.
- **Recommendation**: Change the FR-60 entry to `/doctor/probe` (POST, the write probe of `doctor`: one writer transaction that inserts, reads back and rolls back a probe row). Keep the 0.1.13 changelog line as is or adjust its wording.

### [INFO] `--llm` is documented without a provider caveat while the Phase 5 CRITICAL is still open

- **Category**: Spec compliance
- **File**: `docs/setup.md:288` (see `internal/app/doctor_cli.go:101`, `specs/029-doctor-command/quickstart.md:93-94`)
- **Problem**: The setup guide says `--llm` "also test[s] the LLM provider". The Phase 5 review reported that `doctorLLM` sends a `carder.Request` with no `Schema`, so with `llm.provider = anthropic-api` the check fails before any network call. `doctor_cli.go:101` still has no `Schema`. The T031 validation confirms only `claude-cli`, and calls the issue an "open question". Users of `anthropic-api` can get a false `FAIL`.
- **Recommendation**: Fix the Phase 5 finding before the feature merges (send a minimal valid schema and add a test with the real `anthropicapi` provider against an `httptest` server). Until then, do not claim support for all providers in the docs.

### [INFO] Possible confusing error text from the `claude-cli` provider: "claude reported an error: success"

- **Category**: Correctness
- **File**: `specs/029-doctor-command/quickstart.md:89-90` (see `internal/carder/claudecli/claudecli.go:235-239`)
- **Problem**: The hand run with a fake home (no `claude` login) printed `provider: claude reported an error: success`. Possible cause: `mapError` appends the CLI result `subtype` (`success`) when the result text is empty or missing. The FAIL status is correct, but the message does not tell the user that the CLI has no login. This code is outside the Phase 6 diff.
- **Recommendation**: Consider a clearer message in `mapError` when `is_error` is true and the subtype is `success` (for example, "claude CLI returned an error with no text; check `claude` login"). Optional; track as a backlog issue if not done in this feature.

### [INFO] The troubleshooting intro lists fewer checks than the command runs

- **Category**: Maintainability
- **File**: `docs/setup.md:248-249`
- **Problem**: The intro says the command "checks the daemon, the database, the agent setup and the collector". It does not name the write probe or the optional LLM provider check, which are in the example output right below.
- **Recommendation**: Add "the write path" and "(with `--llm`) the LLM provider" to the sentence.

## Positives

- The setup guide example output is the exact example of `contracts/cli.md`, and every message and hint in it matches the code (`internal/doctor/checks.go`: `not found in ...`, `see docs/session-start-hook.md (optional).`, `%d tools`, `last session ...`, `not checked; use --llm`). The check order matches `checks.go`.
- The exit codes 0/1/2/3 in `docs/setup.md` match `contracts/cli.md`, and the `--llm` cost warning comes before the explanation, as the project writing rules require.
- The README anchor `docs/setup.md#12-troubleshooting-with-memortex-doctor` matches the GitHub slug of the new section 12, which follows section 11 in order.
- The PRD changes follow the T027 task exactly: FR-10 subcommand, FR-60 route, §5 row `029 | 029-doctor-command | M2 | FR-10, FR-60, FR-62, NFR-05 | 007, 018`, version bump to 0.1.13 and a changelog line. All text is in English.
- The T031 validation result is honest: it marks scenario 3 as test-only with the test files, marks scenario 6 as partial, and records that the real Claude config and the live daemon were not touched.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/029-doctor-command/reviews/phase-6-workflow-kit-review.md
