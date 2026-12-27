# Tasks: Keep the carder running after an invalid batch result

**Spec**: [spec.md](spec.md)

## Phase 1: Keep the carder running after an invalid batch result

- [x] T001 Add regression tests: `Validate` gives the skip reason `no_reason` for a skip answer with an empty or blank `skip_reason` in `internal/carder/validate_test.go`; a carder run with a fake provider that returns such an answer ends the batch as a skip, and a batch whose result `ApplyCardResult` rejects with `store.ErrInvalidCard` is recorded as a failed attempt while `RunOnce` returns no error and the next batch is processed, in `internal/carder/retry_test.go`
- [x] T002 Default a blank skip reason to `no_reason` in `Validate` in `internal/carder/validate.go`, and route a `store.ErrInvalidCard` error of `ApplyCardResult` to `handleFailure` in `internal/carder/batch.go`
- [x] T003 Add a regression test: when the carder run ends with an error that is not a cancel, the stored carder state is `stopped` with a non-empty reason, and a canceled run does not write `stopped`, in `internal/app/carder_stop_test.go`
- [x] T004 Write the carder state `stopped` with a bounded reason in `safeCarder.Run` when the run ends with a non-cancel error, and give `safeCarder` the store, in `internal/app/carder.go`
