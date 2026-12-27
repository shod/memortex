# Code Review: Phase 3

**Date**: 2026-11-06
**Feature**: specs/005-card-generation
**Scope**: git diff 005-card-generation...HEAD (T015–T027 and the phase-3 fix commit)
**Files reviewed**: 29 (36 changed; 7 testdata fixtures read only as needed)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 1 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 0 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **3** | **3** |

## Must fix (CRITICAL)

1. Requeued segments keep their `batch_id` and `NextBatch` never takes them again — `internal/store/queue.go:84`

## Findings

### [CRITICAL] Requeued segments keep their batch_id and are never taken again

- **Category**: Spec compliance
- **File**: `internal/store/queue.go:84` (also `internal/store/runtime.go:142`)
- **Problem**: `newBatchTx` selects only rows with `status = 'pending' AND batch_id IS NULL`. `retryBatchTx` selects only `status = 'failed'`. `RequeueProcessing` (daemon start and stop, `internal/app/lifecycle.go:130` and `:144`) sets `processing` → `pending` and keeps `batch_id`, as data-model.md § Segment states requires ("`batch_id` (first time only)", "It never changes"). So a batch that is in flight when the daemon stops (normal stop, crash, or the phase-3 error path that leaves segments `processing`) becomes `pending` with a `batch_id` and no query ever selects it again. These segments are never carded. This breaks the state table `processing → pending (daemon start or stop)` and FR-001 ("take segments with the status `pending`"). The phase-4 test T030 ("after the next start the segments of the batch are pending and are processed again") will fail on this code.
- **Recommendation**: In `NextBatch`, first take a `pending` batch that already has a `batch_id` (select all segments with that `batch_id`, keep the id, do not re-pack), then fall back to new packing of `batch_id IS NULL` rows. Add a store test: `NextBatch` → `RequeueProcessing` → `NextBatch` returns the same batch id and segments.

### [WARNING] One provider or validation error stops the carder until the daemon restarts

- **Category**: Correctness
- **File**: `internal/carder/carder.go:111-116`, `internal/app/carder.go:89-95`
- **Problem**: `processBatch` returns an error on any `CallError`, `LimitError`, timeout or invalid answer. `Run` returns that error, and `safeCarder.Run` logs "carder stopped" and returns nil. The carder then does no more work for the life of the daemon, and the batch stays `processing` (and, with the CRITICAL finding above, is lost for carding after restart). The batch.go doc says retry handling comes later (US2), so this is a known gap, but in phase 3 one transient timeout disables card generation silently except for one log line.
- **Recommendation**: Keep this on the phase-4 list (T032). Until then, consider logging and continuing the loop after a batch error instead of returning, so a single bad batch does not stop all carding.

### [WARNING] The LLM skip reason is stored without the second redaction pass

- **Category**: Security
- **File**: `internal/carder/mapping.go:29-31`, `internal/store/cardresult.go:231`
- **Problem**: `MapAnswer` redacts title, summary, keywords, questions, atoms and entity names, but copies `a.SkipReason` (LLM output, up to 200 runes) as is. `finishSegmentsTx` writes it to `segments.skip_reason` as `llm:<reason>`. FR-009 asks the carder to redact stored answer text once more before the write (constitution principle II).
- **Recommendation**: Pass the skip reason through `redact.Default().Redact(...)` in `MapAnswer`, and add a mapping test with `secretToken` in `skip_reason`.

### [WARNING] No test covers the requeue-then-retake path of NextBatch

- **Category**: Test quality
- **File**: `internal/store/queue_test.go:87-212`
- **Problem**: The `NextBatch` tests cover newest-item order, batch id and status, the empty queue, `open`/`skipped` rows and read-only mode. None covers a `pending` segment that already has a `batch_id`, which is why the CRITICAL finding passed all gates.
- **Recommendation**: Add the test described in the CRITICAL finding.

### [INFO] Wrong requirement ID in the MapAnswer doc comment

- **Category**: Spec compliance
- **File**: `internal/carder/mapping.go:21-26`
- **Problem**: The comment says the card text is redacted once more "(FR-021)" and lists `@spec FR-007, FR-018, FR-021`. In spec.md, FR-021 is entity upsert; the redaction rule is FR-009.
- **Recommendation**: Replace FR-021 with FR-009 in the comment and the `@spec` tag.

### [INFO] Possible mismatch between the llm_calls cost and the sum of card costs

- **Category**: Correctness
- **File**: `internal/carder/batch.go:132`, `internal/carder/mapping.go:124-131`
- **Problem**: The `llm_calls` row stores the unrounded `CallCost(resp, set)`. The card shares come from `splitCost`, which rounds the total to whole micro-dollars first. The sum of card costs can differ from the call cost by up to 0.5 micro-dollar, so "the sums are exact" (research R9) holds only against the rounded value. Possible effect on budget reports that compare the two tables.
- **Recommendation**: Store the same rounded cost in the `llm_calls` row, or document that the card sum equals the rounded call cost.

### [INFO] Possible wrong model name when the CLI reports several models

- **Category**: Correctness
- **File**: `internal/carder/claudecli/claudecli.go:189-197`
- **Problem**: When `modelUsage` has more than one key (for example a helper model next to the main one), the provider takes the alphabetically first key. That can be the helper model, not the model that wrote the answer, so `cards.model` and `llm_calls.model` may be wrong.
- **Recommendation**: Prefer the key that matches `req.Model` (prefix match), else the key with the most output tokens.

## Positives

- Strong test-first trail: red tests with compiling stubs (T015–T018, T024) precede each implementation commit, and the golden input file is checked in.
- `ApplyCardResult` writes cards, `llm_calls` rows and segment status in one transaction with a rollback test; oversize parts are written together.
- The `claude-cli` provider never copies stdin or stdout into errors; stderr is redacted and cut to 500 runes; Windows process trees are killed with `taskkill /T`.
- Tests cannot make paid calls: `TestMain` and `MEMORTEX_TEST_CLAUDE_COMMAND` point the provider at a missing command, and the new env variable is documented in contracts/config.md.
- The carder has its own `Clock` interface (no import of `internal/app/scheduler`), and the adapter goroutine ends on daemon stop.
- `.go-arch-lint.yml` change is narrow and carries a reason.

REVIEW_RESULT: critical=1 warning=3 info=3 report=specs/005-card-generation/reviews/phase-3-workflow-kit-review.md
