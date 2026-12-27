# Code Review: Phase 1

**Date**: 2026-12-10
**Feature**: specs/tiny/261210-carder-stops-on-invalid-result
**Scope**: git diff fix/carder-stops-on-invalid-result...HEAD
**Files reviewed**: 7
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **2** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The new carder state `stopped` is not in the documented API contract

- **Category**: Spec compliance
- **File**: `docs/openapi.yaml:409`
- **Problem**: The change adds the carder state `stopped` (`internal/app/carder.go:127`,
  `internal/store/carder.go:156`). The dashboard API contract still lists a closed enum:
  `enum: [idle, working, paused_budget, paused_limit, paused_user, not_ready]`.
  `docs/dashboard-api.md:113`, `docs/design/architecture.md:148` and
  `docs/design/schema.sql:340` list the same old set. A strict API client or a generated
  client can reject or mishandle the value `stopped`, and the docs do not describe it.
- **Recommendation**: Add `stopped` to the enum in `docs/openapi.yaml` and to the state lists in
  `docs/dashboard-api.md`, `docs/design/architecture.md` and the `schema.sql` comment.
  Describe that the carder ended with an error and that a daemon restart starts it again.

### [WARNING] No test fails when `buildCarderRunner` does not pass the store to `safeCarder`

- **Category**: Test quality
- **File**: `internal/app/carder_stop_test.go:192`
- **Problem**: `TestSafeCarderWritesStoppedOnError` and `TestSafeCarderCanceledKeepsState`
  build a `safeCarder` by hand with the `run` seam and `st` set. The real wiring is
  `safeCarder{..., st: st}` in `buildCarderRunner` (`internal/app/carder.go:202`). If that
  field is removed, `Run` silently writes nothing (`s.st == nil` returns early) and all tests
  still pass. The memortex rules ask for a test that fails when the caller does not use the new
  dependency, and for one end-to-end test of the user-visible behavior (status shows
  `carder: stopped — <reason>`).
- **Recommendation**: Add a test that builds the runner with `buildCarderRunner` (as
  `internal/app/carder_skip_test.go` does) with a provider or store state that makes
  `Carder.Run` return a non-cancel error, then checks that `CarderStatus` reports `stopped`.
  Alternatively, assert in a small test that `buildCarderRunner(...)` returns a
  `safeCarder` whose `st` is not nil.

### [INFO] Possible: the `stopped` reason is not redacted before it goes to the database and `status`

- **Category**: Security
- **File**: `internal/app/carder.go:140`
- **Problem**: `stoppedReason` copies `err.Error()` into `carder_state.reason`, which `status`,
  the TUI and the dashboard API show. `handleFailure` uses `errorText`, which runs
  `pkg/redact` first (`internal/carder/batch.go:293`). The errors that reach `Carder.Run` are
  store and setup errors and are documented to carry no segment, card or answer text, so the
  risk is low. But the reason has no redact pass as a second defense, while the batch error path
  has one.
- **Recommendation**: Pass the error text through `redact.Default().Redact(...)` before the cut,
  in the same way as `errorText`, or keep a fixed reason (for example
  `carder stopped: run error, see the log`) and leave the error detail in the log only.

### [INFO] Test seam `run` lives in the production struct

- **Category**: Maintainability
- **File**: `internal/app/carder.go:103`
- **Problem**: `safeCarder.run` exists only for tests. It is small and documented, but it adds a
  second code path to the production runner, and it is the reason the tests above do not cover
  the real `c.Run` call.
- **Recommendation**: Optional. When the wiring test from the WARNING above exists, consider a
  fake `carder.Provider` or store state that makes the real `Carder.Run` fail, and remove the
  seam.

## Positives

- The root cause is fixed at the source: `Validate` gives a blank `skip_reason` the reason
  `no_reason`, so the store check `no cards and no skip reason` cannot fire for a valid skip.
- `store.ErrInvalidCard` from `ApplyCardResult` now goes through `handleFailure`, so the batch
  is failed by `batch_id` with normal backoff, the error text is redacted and bounded, and the
  transaction of `ApplyCardResult` is rolled back by its `defer`. Other errors keep the old path
  (Requirement 3).
- `safeCarder.Run` does not write `stopped` on `context.Canceled` or when `ctx` is done
  (Requirement 5), and a failed state write logs a fixed message only.
- On the next daemon start, `loadState` ignores the `stopped` state (it is not a limit state),
  so the carder recovers without a manual step.
- Regression tests are focused: blank and whitespace skip reasons, a skip batch with zero
  attempts, an `ErrInvalidCard` batch that becomes a failed attempt while the next batch is
  carded, and the stopped and canceled cases of `safeCarder`. No real LLM, no fixed port.

REVIEW_RESULT: critical=0 warning=2 info=2 report=specs/tiny/261210-carder-stops-on-invalid-result/reviews/phase-1-workflow-kit-review.md
