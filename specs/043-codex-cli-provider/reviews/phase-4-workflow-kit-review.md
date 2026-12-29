# Code Review: Phase 4

**Date**: 2026-12-28
**Feature**: specs/043-codex-cli-provider
**Scope**: git diff 043-codex-cli-provider...HEAD (branch `phase/4-043-codex-cli-provider`, tasks T012 and T013)
**Files reviewed**: 4
**Rules loaded**: memortex-review
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 2 | 0 |
| Correctness | 0 | 0 | 0 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **3** | **3** |

## How the review checked the tests

The phase changes test files only. The review ran each new test, then ran it again against
broken production code through `go test -overlay` (no file in the repository changed).

| Broken code (overlay) | Test that must fail | Result |
|---|---|---|
| `codex-cli` removed from the values in `internal/api/settings.go` | 3 API tests, 1 panel test | all 4 fail |
| The carder picks the provider only one time (`carder.go`) | `TestCodexProviderAppliesWithoutRestart` | fails after 30 s |
| `statusModel` ignores `codex-cli` (`status.go`) | `TestCodexProviderNotReady` | fails |
| The auth error keeps the raw event text (`events.go`) | `TestDoctorLLMCodexAuthError` | fails |

All 7 new tests pass on the real code. No new test is vacuous.

Two probe tests (overlay only) showed the real behavior behind findings 1 and 2.

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] A provider change waits up to 60 s, and the status shows a mixed state

- **Category**: Spec compliance
- **File**: `internal/app/codex_provider_e2e_test.go:634` (cause: `internal/carder/carder.go:399`)
- **Problem**: `PATCH /settings` does not wake the carder. After `not_ready` the carder waits
  `idleWait` (60 s) before it reads the settings again. The test hides this wait: it calls
  `POST /sync/pause` and `POST /sync/resume` to wake the carder. The test is honest for the
  contract text ("a change applies to the next batch with no restart"): it proves one daemon run,
  a new provider pick and one `codex-cli` call. It does not prove that the change applies soon.
  A probe without the pause and the resume gave this `status` text 10 s after the PATCH:
  `carder: not_ready — claude command not found` and `provider: codex-cli / codex-default`.
  The provider line names the new provider, and the reason belongs to the old provider. A user
  who selects `codex-cli` and runs `memortex status` at once reads a wrong cause (US2 scenario 3,
  FR-012, SC-006). The state corrects itself after 60 s at most, so this is not a FR-012 break.
  The same wait exists for a change between the two older providers.
- **Recommendation**: Wake the carder when `PATCH /settings` (and the panel save) changes an
  `llm.*` key, as `pauseCache.SetPaused` does. Then remove the pause and the resume from the
  test, so the test fails when the wake is missing. If the team accepts the 60 s wait, write it
  in `contracts/settings.md` and keep the test. This needs a human decision.

### [WARNING] No test for the daemon half of User Story 2, scenario 5 (not signed in)

- **Category**: Spec compliance
- **File**: `internal/app/doctor_cli_test.go:372`
- **Problem**: Scenario 5 says "when the daemon or `doctor --llm` calls it, the user gets a
  message that says to sign in to Codex". Only the `doctor --llm` half has a test. A probe that
  ran the daemon with the fixture `auth.jsonl` gave: segment `failed`, `attempts = 1`,
  `last_error = "auth: sign in to Codex: run codex login"`; `memortex status` showed
  `carder: idle` and `queue: 0 pending, 0 processing, 1 failed (0 final)` with no sign-in text.
  The message is safe, but the user finds it only in the log and in the failed-segment list.
  Each waiting segment uses attempts while the user is not signed in. This is the silent
  "no cards" state that the story wants to prevent. The behavior comes from Phase 3 code
  (`internal/carder/codexcli/events.go:137` returns a `CallError`, not a not-ready state).
- **Recommendation**: Add an end-to-end test with `auth.jsonl` that asserts where the user sees
  the sign-in message and what happens to the segment. Decide (human decision) if a login error
  must give the state `not_ready` with the reason `sign in to Codex`, as a missing command does.

### [WARNING] Two doctor cases of T013 have no report-level test

- **Category**: Test quality
- **File**: `internal/app/doctor_cli_test.go:312`
- **Problem**: T013 asks for three `doctor --llm` cases. The phase adds only the `auth.jsonl`
  case. The other two cases use the older tests `TestDoctorLLMBuildsCodexProvider` (line 312) and
  `TestDoctorLLMUsesTestCommand` (line 354). Those tests call `doctorLLM` directly and check
  parts of the error. No test asserts the contract line
  `the LLM provider call failed: provider codex-cli is not ready: provider not ready: codex command not found`
  on the report result, and no test asserts the status `ok` of the check with `ok.jsonl`. The
  risk is low, because the parts have tests. The join of the parts has no test.
- **Recommendation**: Add two short cases with the new helper `runLLMCheck`: a missing command
  gives `StatusFail`, the exact contract message and a hint; `ok.jsonl` gives `StatusOK`.

### [INFO] The "no input text" check of the doctor auth test is weak

- **Category**: Test quality
- **File**: `internal/app/doctor_cli_test.go:388`
- **Problem**: The fixture `auth.jsonl` never repeats the input. The check that the report does
  not hold `doctorLLMPrompt` can fail only if the provider itself adds the input to the error.
  The check of the raw event text (`Not logged in`, `Run codex login.`) is strong: the overlay
  run proved that it fails. The `stdin.txt` check proves that the input reached the command.
- **Recommendation**: Possible improvement: use an error event that holds a marker from the
  input, and assert that the marker is not in the report.

### [INFO] The 400 ms sleep in `TestCodexProviderNotReady` does not do what its comment says

- **Category**: Test quality
- **File**: `internal/app/codex_provider_e2e_test.go:534`
- **Problem**: The comment says "let many scheduler ticks pass". The scheduler tick does not
  start a carder pass; after `not_ready` the carder waits 60 s. So the test possibly checks one
  carder pass only, and the check "one error log record" does not test the repeat guard. The
  other assertions (pending, 0 attempts, 0 calls, 0 cards, no command call) are still valid for
  that one pass.
- **Recommendation**: Correct the comment, or wake the carder two times before the assertions.

### [INFO] The `@spec` tags name FR-001 for tests of FR-010, FR-012 and FR-013

- **Category**: Maintainability
- **File**: `internal/app/codex_provider_e2e_test.go:591`
- **Problem**: `TestCodexProviderAppliesWithoutRestart` (FR-010), the API and panel tests
  (`internal/api/settings_test.go:672`, `686`, `704`; `internal/panel/page_settings_test.go:846`,
  FR-010) and `TestDoctorLLMCodexAuthError` (`internal/app/doctor_cli_test.go:371`, FR-013 and
  FR-014) carry the tag `@spec FR-001`. The tag does not lead to the requirement under test.
- **Recommendation**: Set the tags to the requirement that each test covers.

## Coverage of User Story 2 and `contracts/settings.md`

| Item | Test | Can fail |
|---|---|---|
| Scenario 1, API list | `TestSettingsListShowsProviderValues` | yes (overlay) |
| Scenario 1, panel option | `TestSettingsOffersCodexProvider` (real API) | yes (overlay) |
| Scenario 2, no restart | `TestCodexProviderAppliesWithoutRestart` | yes (overlay); see finding 1 |
| Scenario 3, `status` text | `TestCodexProviderNotReady` (real `statusCommand`) | yes (overlay) |
| Scenario 4, `doctor --llm` | older T010 and T011 tests | partly; see finding 3 |
| Scenario 5, `doctor --llm` | `TestDoctorLLMCodexAuthError` | yes (overlay) |
| Scenario 5, daemon | none | see finding 2 |
| Contract: `PATCH` error text | `TestPatchSettingsUnknownProviderListsValues` | yes (overlay) |
| Contract: `PATCH codex-cli` stored | `TestPatchSettingsCodexProviderIsStored` | yes (overlay) |
| Contract: default `claude-cli` | registry table in `settings_test.go:32` (older) | yes |
| Contract: `status` lines | `TestCodexProviderNotReady`, exact text | yes (overlay) |
| Contract: `doctor --llm` line | parts only | see finding 3 |

## Positives

- No test can start a real `codex` or `claude`: `newCodexDaemon` sets both test variables,
  `TestMain` points both package commands at missing names, and the tests replace `HOME`,
  `USERPROFILE` and `CODEX_HOME`.
- The status text comes from the real `statusCommand` and matches the contract character for
  character.
- The not-ready test checks the segment row, the queue counts, `llm_calls`, the cards, the error
  log and the record folder of the fake command.
- The switch test checks the state before the change, the daemon exit channel, the `llm_calls`
  provider and the fake command record. It uses the real API with the real token.
- The provider values in the API test are literals, so the test does not trust the registry.
- The panel test reads the options through the real API, not through a fixture.
- No fixed port, short temp folders, and no weakened or removed test.

REVIEW_RESULT: critical=0 warning=3 info=3 report=specs/043-codex-cli-provider/reviews/phase-4-workflow-kit-review.md
