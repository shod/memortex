# Code Review: Phase 4

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (tasks T022–T032, US2 "an agent marks a card as useful or wrong")
**Files reviewed**: 31
**Rules loaded**: none (`.claude-project.json` has no `review.rules`); project rules from AGENTS.md and CLAUDE.md
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 1 | 1 |
| Correctness | 0 | 1 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **2** | **5** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] The feedback.recorded event has no verdict

- **Category**: Spec compliance
- **File**: `internal/app/feedbackapi.go:101`
- **Problem**: contracts/http-api.md ("Events") defines the payload as `{"card_id": 42, "verdict": "wrong"}`.
  The recorder publishes only `{"card_id": ...}`. The test `TestFeedbackRecorderPublishesOncePerStoredMark`
  (`internal/app/feedbackapi_test.go:133`) checks only the event name, so it does not catch this.
  The panel live update (US5, FR-027) may need the verdict.
- **Recommendation**: Add `"verdict": mark.Verdict` to the payload. Assert the payload in the test.

### [WARNING] The CLI shows a 400 answer as "API is not available"

- **Category**: Correctness
- **File**: `internal/app/rate_cli.go:136`
- **Problem**: The CLI does not check the reason length. A reason over `feedback.reason_max` gets
  400 `bad_request` from the daemon. `rateErrorText` then prints
  "the brain daemon API is not available (bad_request). Nothing was changed". The message is wrong:
  the API is available, the input is invalid. FR-019 asks for a clear error. contracts/cli.md gives
  exit 2 with usage for bad arguments. The field problems from the daemon (`DaemonError.Fields`) are lost.
- **Recommendation**: Add a `bad_request` case that prints the field problems (like `RateErrorText` in
  `internal/mcpserver/ratecard.go:125`). Optionally check the reason length in `parseRateArgs` and exit 2.
  Add a test for a too-long reason.

### [INFO] The reason problem text does not state the limit

- **Category**: Spec compliance
- **File**: `internal/quality/feedback.go:48`
- **Problem**: "must be at most the allowed number of characters" does not say the number. FR-019 and the
  spec edge case ask for a clear error. The client problem on line 54 does state "64".
- **Recommendation**: Include `reasonMax` in the text, for example "must be at most 500 characters".

### [INFO] Possible: the MCP reason limit is fixed at 500

- **Category**: Correctness
- **File**: `internal/mcpserver/input.go:95`
- **Problem**: The daemon reads `feedback.reason_max` (50..2000). The MCP tool always rejects reasons over
  500 runes, also when the user raises the setting. contracts/mcp-tools.md says "≤ 500", so this matches
  the contract today, but the two limits can drift. A lower setting works, because the daemon problem is
  mapped back to the agent.
- **Recommendation**: Keep as is, or note in the contract that the MCP check is the default only.

### [INFO] Possible: a pruned mark can lose its dedup row

- **Category**: Correctness
- **File**: `internal/store/feedback.go:95`
- **Problem**: The 10-minute dedup reads `card_feedback` rows. The prune in `writeFeedback` keeps 20 rows
  per card. When a card gets more than 20 newer marks inside 10 minutes, an earlier mark row is deleted,
  and a repeat of it counts again (FR-020). This needs many marks in a short time, so the impact is small.
- **Recommendation**: No change needed now. Mention the limit in a comment, or keep a separate dedup key.

### [INFO] Possible: the client name is stored without redaction

- **Category**: Security
- **File**: `internal/mcpserver/ratecard.go:87`
- **Problem**: The client name comes from the MCP `initialize` request and goes to the database as is.
  `MaskFeedback` (`internal/quality/feedback.go:65`) masks only the reason. The value is at most 64 runes
  and is normally a fixed client name, so the risk is low. AGENTS.md asks that collected text goes through
  `internal/redact`.
- **Recommendation**: Optionally mask `Client` in `MaskFeedback` too.

### [INFO] The @spec tags point to unrelated requirement IDs

- **Category**: Maintainability
- **File**: `internal/app/feedbackapi.go:19`
- **Problem**: New feedback code carries `@spec FR-010` (spec: report filters), `@spec FR-001` (spec: thin
  cards; `internal/apiclient/client.go:523`, `internal/app/mcpdaemon.go:88`) and `@spec FR-006` (spec:
  report content; `internal/mcpserver/ratecard.go:65`). The matching spec requirements are FR-014…FR-021.
  The same pattern is in `internal/quality/feedback.go:15` and `internal/api/deps.go:165`.
- **Recommendation**: Use the US2 requirement IDs (FR-014, FR-016, FR-017, FR-018, FR-019, FR-020, FR-021).

## Positives

- The daemon stays the only writer: the MCP tool and the CLI go through `POST /feedback` (FR-018);
  the MCP package keeps no store access in `rateCardTool`.
- The reason is masked with `redact.Default()` before the store call (FR-017); the handler and the
  recorder never log the body; SC-004 has a fixture test with 0 secrets left.
- `AddFeedback` does lookup, dedup, insert, counter update and prune in one transaction on the
  single-connection writer, so parallel requests cannot double-count.
- Error mapping is consistent: 404 `card_not_found`, 400 with field problems in the common envelope
  (the contract was updated to match), 503 without a recorder, daemon-down text from the contract.
- Tests cover all US2 acceptance scenarios, the error paths and the late `--reason` flag; the
  settings drift test now uses the real `readFeedbackReasonMax`.

REVIEW_RESULT: critical=0 warning=2 info=5 report=specs/028-card-quality-feedback/reviews/phase-4-workflow-kit-review.md

## Resolution (phase-runner)

- WARNING event data: fixed. `feedback.recorded` now carries `card_id` and `verdict`; the test
  checks the verdict.
- WARNING CLI 400 text: fixed. `rate` prints the field problems of a `bad_request` answer
  (`TestRateCommandBadRequestShowsFields`).
- INFO client name not redacted: fixed. `MaskFeedback` masks the client name too.
- Other INFO findings: left as they are (small text details, an edge case of more than 20 marks
  in 10 minutes, and tag details).

REVIEW_RESULT: WARN
