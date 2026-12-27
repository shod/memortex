# Code Review: Phase 9

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (commits b3c162b..cc7d715, tasks T049–T053)
**Files reviewed**: 8
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Context (user decisions, not findings):

- The T050 measurement test lives in `internal/app/measure_test.go`, not in `internal/carder/`. This avoids an
  arch-lint exception (user-approved).
- The real measurement run and the research.md "R16 Measurement result" section are a manual step for the user.
  T050 stays open.
- `graphify-out/` is not tracked in git.

Checks run during the review (read-only):

- `go test -cover`: `internal/queue` 100.0 %, `internal/store` 81.9 %, `internal/carder` 91.0 %. NFR-08 holds.
- `go vet -tags measure ./internal/app/`: clean. The measure test compiles.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] research R14 and T050 still give the old measure test path

- **Category**: Spec compliance
- **File**: `specs/005-card-generation/research.md:242`
- **Problem**: R14 says to run `go test ./internal/carder/... -run Measure -tags measure`. The test now lives
  in `internal/app/measure_test.go`. The old command finds no test and passes silently, so a reader thinks
  the measurement ran. `tasks.md:228` also names `internal/carder/measure_test.go`. The quickstart and the
  measure README already use the new path.
- **Recommendation**: Update the R14 command to `go test ./internal/app/ -tags measure -run Measure -v`.
  Add one sentence about why the test is in `internal/app` (arch-lint: `carder` cannot import providers).
  Optionally note the new path in the T050 text.

### [INFO] Measure test uses fixed prices for the SC-003 verdict

- **Category**: Correctness
- **File**: `internal/app/measure_test.go:96`
- **Problem**: `carder.Settings{PriceIn: 0.10, PriceOut: 0.50}` copies the migration defaults
  (`internal/store/migrations/0003_carder.sql:42-43`). For `anthropic-api` the cost comes only from these
  prices, so the line `300_cards_usd=... within_1_usd=...` depends on them. Possible risk: if the real
  price of the model differs from the default, the SC-003 verdict in R16 is wrong. There is no way to
  override the prices without a code change.
- **Recommendation**: Read optional `MEASURE_PRICE_IN` / `MEASURE_PRICE_OUT` variables (like `MEASURE_MODEL`),
  or print the prices in the log, so the R16 record shows which prices it used.

### [INFO] quickstart §4 and T050 name different places for the measurement result

- **Category**: Spec compliance
- **File**: `specs/005-card-generation/quickstart.md:62`
- **Problem**: Step 3 says "Record ... in a follow-up change". T050 and the measure README
  (`internal/carder/testdata/measure/README.md:29-31`) say to add "R16 Measurement result" to `research.md`.
- **Recommendation**: Point quickstart §4 step 3 to the R16 section of `research.md`.

### [INFO] Measured validity rate skips the production retry

- **Category**: Test quality
- **File**: `internal/app/measure_test.go:125`
- **Problem**: The measure test validates the first answer only. Production does one retry with the
  validation error (FR-008). The printed validity rate is therefore a lower bound of the real rate, and
  the cost per card does not include retry calls. Possible confusion when the numbers go to R16.
- **Recommendation**: State this in the log line or in the README, or add the one retry to match production.

### [INFO] Read-only and closed-store tests use a state that does not exist

- **Category**: Test quality
- **File**: `internal/store/queue_reuse_test.go:174`
- **Problem**: `CarderState{State: "running"}` (also line 204) is not one of the documented states
  (`idle | working | paused_budget | paused_limit | not_ready`, `0003_carder.sql:31`). The tests only check
  that the write fails, so they pass, but they model an impossible input.
- **Recommendation**: Use `working`.

## Positives

- `internal/carder/secrets_test.go` covers every SC-007 place: provider input, `cards`, `entities`,
  `llm_calls.error`, `segments.last_error` and the captured log. It fails when `redact.Default()` gets a new
  type without a sample, and it builds secrets at run time, so the secret scanner stays quiet.
- The secret tests have non-vacuous guards: they check that the card, the entity and the error rows exist
  before they assert "no leak". Both `CallError` and plain errors are covered.
- The measure test prints numbers only (no batch or card text), skips providers that are not ready, and runs
  only with `-tags measure`, so CI makes no paid calls.
- `.gitignore` ignores the local batches but keeps the README.
- T052 tests cover real edges: NULL vs empty `skip_reason`, mixed twins, the exact 7-day link boundary,
  read-only and closed-store errors. Coverage targets of NFR-08 are met.
- The `docs/design/card-prompt.md` §3 flags, `max_tokens`, effort, model alias and `idleWait` in
  `architecture.md` match the code (`claudecli.go:171-174`, `anthropicapi.go:37,59,188`, `clock.go:7`).
  The prompt text did not change.

REVIEW_RESULT: critical=0 warning=1 info=4 report=specs/005-card-generation/reviews/phase-9-workflow-kit-review.md
