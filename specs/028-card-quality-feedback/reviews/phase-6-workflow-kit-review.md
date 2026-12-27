# Code Review: Phase 6

**Date**: 2026-11-18
**Feature**: specs/028-card-quality-feedback
**Scope**: git diff 028-card-quality-feedback...HEAD (tasks T039–T044, US4 "find cards that nobody uses")
**Files reviewed**: 16
**Rules loaded**: none (`.claude-project.json` has no `review.rules`); project rules from AGENTS.md and CLAUDE.md
**Rules not loaded**: none

Checked against: spec.md (US4, FR-004, FR-005, FR-025, FR-026), plan.md, contracts/http-api.md
(`POST /usage`), contracts/mcp-tools.md ("Usage reporting"), data-model.md (`card_usage`, usage
lifecycle), research.md R6, AGENTS.md.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 1 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **6** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Possible panic on a typed nil pointer in usageIDs

- **Category**: Correctness
- **File**: `internal/mcpserver/middleware.go:198`
- **Problem**: The pointer cases (`*SearchAnswer`, `*RecentAnswer`, `*DecisionsAnswer`, `*SimilarAnswer`,
  `*ProjectSummaryAnswer`, `*FullCard` at line 218) read fields without a nil check. Today the SDK
  gives `json.RawMessage` and `decodeUsageResult` always returns a non-nil pointer, so this is only
  possible. But a tool that one day puts a typed nil pointer into `StructuredContent` would panic in the
  middleware, on the path of the agent answer. This would break the rule that usage never changes the
  answer.
- **Recommendation**: Return no ids when the pointer is nil, or recover inside the middleware usage part.

### [INFO] The 400 field problem always names "returned"

- **Category**: Correctness
- **File**: `internal/api/handlers_agent.go:195`
- **Problem**: A body with too many ids in `opened` only gets the field problem `returned`. The limit is on
  both lists together, so the name can mislead a client.
- **Recommendation**: Use a neutral name (for example `ids`) or name the longer list.

### [INFO] The result is decoded on the answer path

- **Category**: Performance
- **File**: `internal/mcpserver/middleware.go:153`
- **Problem**: `usageIDs` unmarshals the raw structured result (for `get_card` the full card) before the
  middleware returns the answer. The cost is small (well under a millisecond for normal answers), and
  the post itself is in the background. The rule "the post must never delay an MCP answer" still holds
  in practice, but the decode work is not needed before the answer.
- **Recommendation**: Optional: move the `usageIDs` call into the background goroutine of `reportUsage`.

### [INFO] tasks.md checkboxes for T039–T044 are not marked

- **Category**: Spec compliance
- **File**: `specs/028-card-quality-feedback/tasks.md:143`
- **Problem**: T039–T044 (lines 143–151) are still `- [ ]` while the code is committed. Earlier phases
  marked them after the review.
- **Recommendation**: Mark the tasks `[x]` when the phase merges.

### [INFO] Negative usage checks rely on fixed sleeps

- **Category**: Test quality
- **File**: `internal/mcpserver/usage_test.go:183`
- **Problem**: `TestUsageFailedCallPostsNothing` waits 300 ms and then checks that no post came; the
  "exactly one post" checks at lines 104 and 252 use a 100 ms sleep. A slow machine could post late and
  hide a bug, but it can not make the tests fail by mistake.
- **Recommendation**: Acceptable for now. A test hook that signals the end of the background goroutine
  would make the checks exact.

### [INFO] get_project_summary test does not cover LastKnown or de-duplication

- **Category**: Test quality
- **File**: `internal/mcpserver/usage_test.go:145`
- **Problem**: `TestUsageReturningTools` checks only that some ids are posted. It does not check that
  `summaryIDs` adds `LastKnown` and posts each card once when a card is in two lists (agreements and
  latest work). FR-005/FR-026 and the main paths are covered well.
- **Recommendation**: Add a unit test for `summaryIDs` and `similarIDs` with a repeated card.

## Positives

- Single writer holds: the MCP server never touches `card_usage`; it posts to `POST /usage`, and only
  the daemon calls `store.AddUsage` (`internal/app/feedbackapi.go`, `internal/app/api.go`).
- No text in usage: `apiproto.UsageRequest` has only the tool name and id lists, and
  `TestUsageRequestHasNoTextField` guards it by reflection. The store keeps only counts and
  `last_used_at`; the tool name is not stored (data-model.md `card_usage`). The handler never logs ids.
- The middleware follows R6: background goroutine, `context.WithoutCancel`, 2 s timeout, errors ignored
  with no stderr line, at most 50 ids per post (`usageChunks`), returned and opened in separate posts.
  The tests cover a failing daemon, a hung daemon (answer under 500 ms) and a failed tool call.
- All seven tools of R6 are read, with typed and raw-JSON structured results; `get_card` reports
  `opened`, the others `returned`. Unknown tools and `isError` results post nothing, and the usage
  middleware wraps the failure middleware, so unknown tools are filtered first.
- FR-026: `ReportUsage` is called only from `internal/app/mcpdaemon.go`; the panel, TUI and CLI
  reads do not pass the MCP server and never post usage.
- `AddUsage` maps ids to uids, skips unknown ids, writes in one transaction and returns
  `ErrReadOnly` in read-only mode; the report tests prove that one return stops a card from being
  unused and that young cards are never unused (US4 scenarios 3–4).
- `mcpserver` keeps its own `UsageReport` type and does not import `apiproto` (arch rules).

Tests were not run by this review (report-only mode).

REVIEW_COUNTS: critical=0 warning=0 info=6 report=specs/028-card-quality-feedback/reviews/phase-6-workflow-kit-review.md

## Resolution (phase-runner)

- INFO typed nil pointer in `usageIDs`: fixed. `usageIDs` now recovers and gives no ids, so a bad
  result never breaks an MCP answer. `TestUsageIDsTypedNilPointer` checks it.
- INFO tasks.md checkboxes: marked after this review.
- Other INFO findings: left as they are (field name in the 400 problem, decode cost, fixed sleeps
  in negative tests, `summaryIDs` test coverage); no behavior change is needed.

REVIEW_RESULT: PASS
