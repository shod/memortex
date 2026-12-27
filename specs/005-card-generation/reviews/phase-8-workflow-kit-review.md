# Code Review: Phase 8

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (commits f45d35c, ed13130, adcfc6d, f707673, ebc268d; tasks T045-T048)
**Files reviewed**: 18 (11 Go/module files + 7 JSON fixtures)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 1 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A not_ready pass can erase a stored paused_limit state before loadPause reads it

- **Category**: Correctness
- **File**: `internal/carder/carder.go:94` (also `:99`, `:153`)
- **Problem**: `RunOnce` now calls `providerReady` before `loadPause`. If the daemon starts while the stored state is `paused_limit` with a future `resume_at`, and the provider is not ready on the first pass, `providerReady` overwrites `carder_state` with `not_ready`. Later, when the provider becomes ready, `loadPause` runs for the first time and reads `not_ready`, so the pause is lost and the carder calls the provider before the retry time. This breaks the FR-013a rule "the pause stays after a restart" for this edge case.
- **Recommendation**: Call `c.loadPause(ctx)` before `providerReady`, or keep `resume_at` when `not_ready` replaces a `paused_limit` state. Add a test: stored `paused_limit` in the future, provider not ready on the first pass, then ready → no call before `resume_at`.

### [WARNING] The anthropic-api provider in the daemon logs to slog.Default, not to the daemon log

- **Category**: Maintainability
- **File**: `internal/app/carder.go:109`
- **Problem**: `providerDeps` builds the provider with `anthropicapi.New()` without `anthropicapi.WithLogger(logger)`. `New` falls back to `slog.Default()`, and the daemon never calls `slog.SetDefault`. So the `anthropic-api call failed` warnings (`anthropicapi.go:278`) go to the default stderr handler and not to the daemon log file with the configured level. The claude-cli path and the carder use the daemon logger.
- **Recommendation**: Pass the daemon logger into `providerDeps` and build the provider with `anthropicapi.New(anthropicapi.WithLogger(logger))`. Optionally pass the carder clock too.

### [INFO] Possible long SDK wait on a 529 answer

- **Category**: Correctness
- **File**: `internal/carder/anthropicapi/anthropicapi.go:229`
- **Problem**: `noLimitRetry` turns off the SDK retry only for 429. A 529 (overloaded) answer still gets one SDK retry with the SDK back-off or its `Retry-After` handling, before the provider maps it to `LimitError`. Research R6 says the limit must not be hidden by internal retries. The delay is bounded by `WithMaxRetries(1)`, so the impact is small (possible).
- **Recommendation**: Also set `X-Should-Retry: false` for status 529 in `noLimitRetry`.

### [INFO] No test for the network error mapping

- **Category**: Test quality
- **File**: `internal/carder/anthropicapi/anthropicapi.go:271`
- **Problem**: contracts/provider.md requires network errors → `CallError{Kind: "network"}`, and the timeout path gives `Kind: "timeout"`. `anthropicapi_test.go` covers 400/429/500/529, refusal and max_tokens, but not a closed server or a timeout.
- **Recommendation**: Add a test with a closed `httptest.Server` (expect `Kind: "network"`) and one with a short `req.Timeout` and a slow handler (expect `Kind: "timeout"`).

### [INFO] Stale comment about the not_ready state

- **Category**: Maintainability
- **File**: `internal/app/carder.go:80`
- **Problem**: The `safeCarder` comment says "the full not_ready state comes later". T048 implemented the state in this phase, so the comment is out of date.
- **Recommendation**: Remove the parenthetical text.

## Notes

- `cmd/memortex/scheduler_test.go` (commit ebc268d): the test now accepts exactly one `carder: provider not ready` ERROR record and still fails on any other error record and on a count other than one. The test env uses a missing `claude` command on purpose, and FR-017 requires one clear error. The change was approved by the user. It is a narrow and correct adjustment, not a weakened test.
- `go-arch-lint`: `internal/carder/anthropicapi` is covered by the existing providers component (`.go-arch-lint.yml:51`, approved in plan 005).
- The tasks T045-T048 are still unchecked (`[ ]`) in `tasks.md`; confirm that phase-runner marks them.

## Positives

- The API key is read only from `ANTHROPIC_API_KEY` at each call, is never stored, and `safeText` removes it from error texts and redacts them; `TestKeyNeverLogged` checks errors and logs (FR-016).
- `option.WithoutEnvironmentDefaults()` stops the SDK from reading other environment settings.
- Provider selection per batch through `Deps` factories keeps the import direction clean (`carder` does not import provider packages) and gives FR-020 without a restart.
- The not_ready error record is deduplicated by provider and reason, so one record per cause, not one per loop (FR-017); tests cover recovery and the provider switch.
- The cross-provider test (`TestSameBatchSameCardsThroughBothProviders`) proves the same card fields through both providers, and API keys in tests are built at run time.

REVIEW_RESULT: critical=0 warning=2 info=3 report=specs/005-card-generation/reviews/phase-8-workflow-kit-review.md
