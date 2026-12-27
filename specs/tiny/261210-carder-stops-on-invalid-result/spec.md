# Tiny Fix: Keep the carder running after an invalid batch result

**Date**: 2026-12-10
**Type**: fix
**Branch**: fix/carder-stops-on-invalid-result
**Scope**: small

## What

One invalid LLM result stopped the carder until the next daemon start, and `status` still showed
`carder: working`. On the live daemon the queue grew for 21 hours (2026-12-09 19:37 to
2026-12-10 16:33). This fix keeps the carder running and shows a stopped carder in `status`.

## Root Cause

1. `internal/carder/validate.go` `Validate` accepts `{"skip": true, "skip_reason": "", "cards": []}`
   (or a missing `skip_reason`). `MapAnswer` then gives a result with no cards and an empty skip
   reason.
2. `internal/carder/batch.go` returns the `store.ErrInvalidCard` error of `ApplyCardResult`
   ("batch 18010 has no cards and no skip reason") as a fatal error. `Carder.Run` returns it,
   and the carder goroutine ends. `safeCarder.Run` (`internal/app/carder.go`) only logs
   `carder stopped`.
3. The carder state lives in the `carder_state` row. Nothing writes it when the run ends, so
   `status` and the TUI keep the last state, `working`.

Reproduce: a fake provider returns a skip answer with an empty `skip_reason`; `RunOnce` returns an
error and `Run` ends.

## Context

| File | Role |
|------|------|
| `internal/carder/validate.go` | Change — a skip answer with a blank reason gets a default reason |
| `internal/carder/batch.go` | Change — `ErrInvalidCard` from `ApplyCardResult` is a failed attempt, not a fatal error |
| `internal/app/carder.go` | Change — `safeCarder` writes state `stopped` with a reason when the run ends with an error |
| `internal/app/status.go` | Context — `carderStateText` prints state and reason |
| `internal/store/cardresult.go` | Context — the `ErrInvalidCard` checks |
| `internal/carder/validate_test.go`, `internal/carder/retry_test.go` | Change — regression tests |
| `internal/app/carder_stop_test.go` | Change — regression test for the stopped state |

## Requirements

1. A skip answer with an empty or blank `skip_reason` is valid and gets the reason `no_reason`.
   The batch ends as a skip; no error.
2. When `ApplyCardResult` returns `store.ErrInvalidCard`, the carder records a failed attempt of
   that batch with the normal backoff (`handleFailure`) and goes on with the next batch.
   `Run` does not end.
3. Other errors keep today's behavior.
4. When `Carder.Run` ends with an error that is not a cancel, the carder state becomes `stopped`
   with a short fixed-form reason (the error text, bounded; no collected text). `status` shows
   `carder: stopped — <reason>`.
5. A clean stop of the daemon (context canceled) does not write `stopped`.

## Plan

1. Add tests: blank skip reason (validate and a carder run); `ErrInvalidCard` does not end `Run`.
2. Default the skip reason in `Validate`; route `ErrInvalidCard` to `handleFailure` in `batch.go`.
3. Add a test: a carder run that ends with an error leaves state `stopped` with a reason.
4. Write the `stopped` state in `safeCarder.Run`; give `safeCarder` the store it needs.

## Out of Scope

- A restart loop for the carder after a fatal error.
- The TUI layout (it prints the state text from `status`).

## Done When

- All tasks in `tasks.md` are `[x]`.
- The project checks pass (phase CHECKS).
- The review has no CRITICAL findings, or the user accepted them.
