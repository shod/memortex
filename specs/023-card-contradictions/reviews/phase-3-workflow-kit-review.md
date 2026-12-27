# Code Review: Phase 3

**Date**: 2026-11-15
**Feature**: specs/023-card-contradictions
**Scope**: git diff 023-card-contradictions...HEAD (tasks T009-T019)
**Files reviewed**: 22
**Rules loaded**: none (no `review.rules` in `.claude-project.json`)
**Rules not loaded**: none

Checks run: `mise exec -- go test -p 1 ./internal/contradict/ -count=1` passed. The full test
suite was not run (memory limit).

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 2 | 2 |
| Correctness | 0 | 0 | 3 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **2** | **7** |

## Must fix (CRITICAL)

1. The contradiction check does not follow the `llm.provider` setting — `internal/app/run.go:408`

## Findings

### [CRITICAL] The contradiction check does not follow the `llm.provider` setting

- **Category**: Spec compliance
- **File**: `internal/app/run.go:408`, `internal/app/contradict.go:164-166`, `internal/app/carder.go:140-144`
- **Problem**: `newProvider` always returns the claude-cli provider (or the test provider). The
  carder gets `carder.WithDeps(providerDeps(...))`, so it picks the provider from `llm.provider`
  at every batch (`internal/carder/select.go:56-63`). The detector keeps the claude-cli instance
  forever. When the user selects `anthropic-api`, cards come from the API, but the contradiction
  check still runs `claude -p` with the `llm.model` value of the API. If claude is not installed,
  `Ready` fails and the detection never runs (only a `contradict.not_ready` info log). If it is
  installed, the user pays through a provider that they turned off. This breaks research R6
  ("reuse the provider that the daemon builds for the carder ... the PRD FR-41 provider choice
  applies to both") and spec.md:200 ("same cheap LLM provider and settings as card generation").
  The comment "One provider for the carder and the contradiction check" (run.go:405) is true only
  for the first batch.
- **Recommendation**: Give the detector a provider selector: when `hooks.provider == nil`, call
  `carder.NewProvider(set.Provider, providerDeps(...))` at the start of every `Tick` (for example a
  `ProviderFor func(name string) carder.Provider` field on `Detector`); keep the injected provider
  for tests. Add a test that switches `llm.provider` and checks the detector call goes to the new
  provider.

### [WARNING] The user pause does not stop the contradiction check

- **Category**: Spec compliance
- **File**: `internal/app/run.go:413`, `internal/app/contradict.go:63-91`
- **Problem**: The scheduler and the carder get `pause.Paused` (run.go:419, 451; FR-021, tray
  "pause" FR-71). `buildContradictRunner` gets no pause function, so after a user pause the runner
  still makes paid LLM calls on its 15-minute timer and on every wake.
- **Recommendation**: Pass `pause.Paused` to `buildContradictRunner` and skip `pass` while it
  reports true (re-arm the timer with `contradictInterval`); add a runner test with a paused func.

### [WARNING] Calls with the outcome `limit` are never stored

- **Category**: Spec compliance
- **File**: `internal/contradict/detector.go:340-346`
- **Problem**: `judge` builds a call row with `outcomeLimit` (detector.go:192-193), but a limit
  always ends in a pause, and `keepCosts` drops every `limit` row. data-model.md says
  `contradiction_calls` meters every LLM call (FR-013) and the CHECK includes `limit`. The `limit`
  value can never reach the table.
- **Recommendation**: Store all calls in `keepCosts` (remove the `c.Outcome != outcomeLimit`
  filter); a limit row has zero or reported cost, so the budget stays correct.

### [INFO] `contradict.max_pairs = 0` also stops the re-apply of stored verdicts

- **Category**: Spec compliance
- **File**: `internal/contradict/detector.go:277-279`
- **Problem**: Possible problem: `Tick` returns before `ReapplyVerdicts`. Re-apply makes no LLM
  call, so links of stored verdicts are not created again after re-processing while the detection
  is off.
- **Recommendation**: Run `ReapplyVerdicts` before the `MaxPairs == 0` check, or document the choice.

### [INFO] The eval test is in `internal/app`, not in `internal/contradict/eval_test.go`

- **Category**: Spec compliance
- **File**: `internal/app/contradict_eval_test.go:1-11`
- **Problem**: T019 names `internal/contradict/eval_test.go`. The file comment explains the move
  (arch rules forbid provider imports in `contradict`). The reason is valid, but tasks.md is not updated.
- **Recommendation**: Update the T019 text in tasks.md to the real path.

### [INFO] Paid calls are lost on a store error or a stop in the middle of a scan

- **Category**: Correctness
- **File**: `internal/contradict/detector.go:309-311`, `internal/contradict/detector.go:331-332`
- **Problem**: Possible problem: when ctx ends or another error comes after some paid calls, `Tick`
  returns without storing `res.Calls`. The day cost is then a little too low, so the caps can be
  passed by the cost of those calls.
- **Recommendation**: Call `keepCosts` (with a fresh short context on cancel) before the return.

### [INFO] The answer check accepts field names in any letter case

- **Category**: Correctness
- **File**: `internal/contradict/validate.go:57`
- **Problem**: `encoding/json` matches keys without case, so `{"VERDICT":"none","Reason":"x"}` is
  valid, and duplicate keys keep the last value. The contract asks for one strict object.
- **Recommendation**: Accept it as is, or decode into `map[string]json.RawMessage` and read the
  exact keys `verdict` and `reason`.

### [INFO] `Wait` doc says it returns true when Run never started

- **Category**: Correctness
- **File**: `internal/app/contradict.go:128-131`, `internal/app/contradict.go:53`
- **Problem**: `wg.Add(1)` runs in the constructor, so `Wait` blocks until the timeout and returns
  false when `Run` never started. The doc says the opposite.
- **Recommendation**: Fix the comment (or track a started flag).

### [INFO] Old timer goroutines live until their time ends

- **Category**: Performance
- **File**: `internal/app/contradict.go:81`, `internal/app/contradict.go:88`
- **Problem**: Each `carderClock.After` starts a goroutine and a ticker. A debounce pass replaces
  `timer` with a new 15-minute timer; the old goroutine stays until it fires or the daemon stops.
  With many wakes this keeps up to ~180 idle goroutines. They end on stop (done channel), so there
  is no leak after shutdown.
- **Recommendation**: Acceptable; or reuse one `time.Timer` with `Reset`.

### [INFO] One pass can hold the provider for a long time

- **Category**: Maintainability
- **File**: `internal/app/contradict.go:23`, `internal/contradict/detector.go:300`
- **Problem**: One pass takes up to 20 cards x 3 pairs x 2 calls = 120 sequential CLI calls during
  the backfill. A ctx stop works, but a new wake waits for the whole pass.
- **Recommendation**: No change needed now; note it for the backfill tuning.

## Verified as correct

- Candidate filters and order (`candidates.go:61-79`): same project, type `decision`, older by
  `occurred_at` then lower id, not the card itself, stored verdict with both hashes skips, a
  `rejected` verdict always skips; older card goes first in the input.
- Masking: every text field of both cards, every atom and the validation error go through
  `redact` (`prompt.go:110-142`); the reason is masked before it is stored (`detector.go:211`);
  call errors and the failure cause are masked and cut (`detector.go:189`, `detector.go:259`,
  `detector.go:354-360`); logs carry no card text.
- Retry: `queue.NextAttempt(card.Attempts+1, now)` matches `RecordScanFailure`, because
  `ScanQueue` returns attempts 0 when the hash changed and the store restarts at 1.
- Budget: own cap and total budget are checked before every call, with the unsaved cost of the
  current scan; `BudgetUsage` includes the contradiction cost; the pause ends at the next local
  midnight; a pause uses no attempt and keeps the paid calls.
- Runner: Wake never blocks (buffered channel), debounce restarts, a pause blocks debounce passes,
  `Run` returns on ctx stop; wakes are wired from the carder emitter and the outcome and note paths.
- `RecordContradictionCalls` is one transaction, refuses read-only mode, and does nothing on an
  empty list.

## Positives

- Clear split: pure prompt/validate code, a detector with typed `PausedError`/`FailedError`, and a
  thin runner with a fake tick in tests.
- Strong secret handling: mask before cut, no answer text in validation errors.
- Good test coverage of the detector (limits, caps, repeat, failures) with a fake provider.

## Fixes applied (phase-runner)

- CRITICAL provider choice: fixed. `Detector.Select` picks the provider by `llm.provider` at each
  Tick, with `carder.NewProvider` and `providerDeps` from `internal/app`. Tests:
  TestTickFollowsProviderSetting, TestContradictRunnerFollowsLLMProvider.
- WARNING user pause: fixed. The runner gets `pause.Paused` and makes no pass while paused. Tests:
  TestContradictRunnerUserPauseMakesNoPass, TestContradictRunnerNoTickAtStartWhenPaused.
- WARNING limit rows: fixed. Every call row is stored. Test: TestTickStoresLimitCall.
- INFO Wait comment: fixed.
- INFO max_pairs 0: fixed. ReapplyVerdicts still runs. Test:
  TestTickMaxPairsZeroStillReappliesVerdicts.
- INFO T019 path: tasks.md now names `internal/app/contradict_eval_test.go`.
- Other INFO findings: left as they are.

REVIEW_RESULT: critical=1 warning=2 info=7 report=specs/023-card-contradictions/reviews/phase-3-workflow-kit-review.md
