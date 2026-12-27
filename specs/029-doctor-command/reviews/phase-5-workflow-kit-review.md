# Code Review: Phase 5

**Date**: 2026-11-23
**Feature**: specs/029-doctor-command
**Scope**: git diff 029-doctor-command...HEAD (commits ee88fbc T024, 2bf0b7e T025, f18a071 T026)
**Files reviewed**: 4 (`internal/app/doctor_cli.go`, `internal/app/doctor_cli_test.go`, `internal/app/doctor_deps.go`, `internal/doctor/checks_test.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 2 |
| Correctness | 0 | 1 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **4** |

## Must fix (CRITICAL)

1. `doctor --llm` always fails for the `anthropic-api` provider: the request has no schema — `internal/app/doctor_cli.go:101`

## Findings

### [CRITICAL] `doctor --llm` always fails for the `anthropic-api` provider

- **Category**: Spec compliance
- **File**: `internal/app/doctor_cli.go:101` (see `internal/carder/anthropicapi/anthropicapi.go:156-158`)
- **Problem**: `doctorLLM` sends `carder.Request{Input, Model, Timeout}` with no `Schema`. `anthropicapi.Provider.Call` runs `json.Unmarshal(req.Schema, &schema)` first. With a nil `Schema` this returns an error, so the call returns `CallError{Kind: "schema", "the card schema is not valid JSON"}` before any network call. Result: with `llm.provider = anthropic-api` and a valid key, `memortex doctor --llm` prints FAIL and exits 1. The check never proves that the key works (research R8, US3, FR-009). The `claude-cli` provider gets `--json-schema ""` (`internal/carder/claudecli/claudecli.go:172`, `cliSchema(nil)` returns `""`); possible failure there too, depending on how the claude CLI treats an empty schema. The tests use a fake provider, so they do not catch this.
- **Recommendation**: Send a valid schema in the doctor request (the embedded card schema, or a minimal `{"type":"object"}` schema the providers accept), or add a provider path that does not need a schema. Add a test that runs the real `anthropicapi` provider against an `httptest` server (or asserts that the request has a non-empty, valid JSON `Schema`).

### [WARNING] The 20 s call timeout is cut by the 8 s check limit

- **Category**: Correctness
- **File**: `internal/app/doctor_cli.go:80` (and `internal/doctor/checks.go:122`, `internal/doctor/doctor.go:19`)
- **Problem**: `doctorLLMTimeout = 20 * time.Second`, but the `llm` check runs with `Limit: LongLimit` (8 s), and `runOne` wraps it in `context.WithTimeout(parent, 8s)`. The 20 s value never applies. A real `claude-cli` call starts a process and often needs more than 8 s, so a healthy provider can give FAIL (time-out) by chance.
- **Recommendation**: Give the `llm` check its own limit that is a little longer than `doctorLLMTimeout` (for example an `LLMLimit` of 25 s), or set `doctorLLMTimeout` below the check limit. Keep the two values in one place so they stay in sync. Note that SC-002 (10 s) excludes the LLM check (spec.md:169), so a longer limit is allowed.

### [WARNING] No test covers the real provider path or the error wrapping

- **Category**: Test quality
- **File**: `internal/app/doctor_cli_test.go:216`
- **Problem**: `runDoctorLLMCheck` always injects the fake provider, so `doctorLLMSettings`, `providerDeps`/`carder.NewProvider` and the request shape for real providers have no test (this is how the CRITICAL finding passed). The fake never fails, so the FAIL path through `doctorLLM` (error text names the provider, no key, `Ready` error stops before `Call`) is also not tested at this level.
- **Recommendation**: Add cases where the fake `Ready` fails (expect `Call` = 0, FAIL, message contains `provider fake`) and where `Call` fails with a message that contains a fake key (expect the key masked). Add one test that checks the built `Request` is accepted by the real providers' input validation.

### [INFO] The OK result does not show the provider name

- **Category**: Spec compliance
- **File**: `internal/doctor/checks.go:400`
- **Problem**: Research R8 and T026 say "Show the provider name". The name appears only in error messages from `doctorLLM`. On success the line is the fixed text "the provider answers", so the user does not see which provider was checked.
- **Recommendation**: Return the provider name from `Deps.LLM` (for example `func(ctx) (string, error)`) or put it in the OK message, for example "claude-cli answers".

### [INFO] No "low token limit" on the call

- **Category**: Spec compliance
- **File**: `internal/app/doctor_cli.go:101`
- **Problem**: R8 and T025 ask for "a low token limit". `carder.Request` has no max-tokens field, so the code limits only the prompt size and the time. The test (`doctor_cli_test.go:258-263`) checks prompt bytes and timeout instead. This is a reasonable substitute, but it differs from the written task.
- **Recommendation**: Record the substitute in research R8 / tasks.md, or add a max-tokens field to `carder.Request` if a hard cost cap is needed.

### [INFO] The doctor call is possibly not metered

- **Category**: Correctness
- **File**: `internal/app/doctor_cli.go:101`
- **Problem**: plan.md (Constitution III) says the `--llm` call "is metered like other calls", and quickstart Scenario 6 tells the user to check the cost counter. `doctorLLM` calls `Provider.Call` directly and discards the `Response` (tokens, cost). Possible gap: the call is not recorded in the usage/cost data.
- **Recommendation**: Record the call usage the same way the carder does, or update plan.md and quickstart.md to say that the doctor call is not metered.

### [INFO] Hard-coded default provider name

- **Category**: Maintainability
- **File**: `internal/app/doctor_cli.go:117`
- **Problem**: The fallback `carder.Settings{Provider: "claude-cli"}` repeats the carder default (`defProvider` in `internal/carder/settings.go:23`). If the default changes, the doctor checks a different provider than the carder uses. A store open failure is also silent here, so the doctor can check the default provider while the user configured another one.
- **Recommendation**: Use an exported carder default (or a `carder.DefaultSettings()` helper). Consider adding "settings not read; checked the default provider" to the message when the store open fails.

## Positives

- SC-005 is well protected: both the engine test (`checks_test.go`) and the app test (`doctor_cli_test.go`) prove that no provider method runs without `--llm`.
- The provider is injected through `doctorOutside.provider`, which keeps tests free of real LLM calls and network.
- Error messages name the provider and never the key; the check engine also masks secrets with `safe()`.
- The settings are read with a read-only store open, the same pattern as other read-only commands.
- `Ready` runs before the paid `Call`, so a missing CLI or key fails without cost.

REVIEW_RESULT: critical=1 warning=2 info=4 report=specs/029-doctor-command/reviews/phase-5-workflow-kit-review.md
