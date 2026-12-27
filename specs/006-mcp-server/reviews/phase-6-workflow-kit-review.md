# Code Review: Phase 6

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T025–T026, the `recent` MCP tool)
**Files reviewed**: 4 (`internal/mcpserver/format.go`, `internal/mcpserver/recent_test.go`, `internal/mcpserver/server.go`, `internal/mcpserver/tools.go`)
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 1 |
| Maintainability | 0 | 0 | 1 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Two ways to compute a day window

- **Category**: Maintainability
- **File**: `internal/mcpserver/tools.go:243`
- **Problem**: `recent` uses `now - days×24h`, while `about_me` uses `now.AddDate(0, 0, -30)` (`internal/mcpserver/tools.go:100`). Both follow their task text (T026 says `now - days×24h`), but the package now has two window rules. Across a DST change in a local-time clock they differ by one hour.
- **Recommendation**: Optional. Keep as is (T026 asks for it), or use one helper for both tools in a later clean-up.

### [INFO] Possible grammar issue for one card: "Newest 1 cards"

- **Category**: Correctness
- **File**: `internal/mcpserver/tools.go:270`
- **Problem**: Possible. With one card the header is `Newest 1 cards in the last ... days:`. This matches the contract template literally and the `search` header (`Found %d cards`, `tools.go:83`), so it is consistent, but it reads badly for agents and humans.
- **Recommendation**: Optional. If the contract changes, handle the singular in both `search` and `recent` together.

### [INFO] TestRecentDefaults does not prove the 7-day cut-off

- **Category**: Test quality
- **File**: `internal/mcpserver/recent_test.go:69`
- **Problem**: The doc comment says "Cards older than 7 days are absent", but the test seeds 10 cards inside the window, so the limit 8 hides the 8-day and 30-day cards (`recent_test.go:80`) even without a date filter. The window is still covered by `TestRecentEmpty` ("default" case: a 20-day card is not returned) and by `TestRecentProjectAndDays`.
- **Recommendation**: Optional. Seed fewer than 8 in-window cards in this test, or reword the comment.

## Positives

- The handler matches FR-030/FR-031 and `contracts/mcp-tools.md`: defaults 7 days / 8 cards, ranges 1–365 and 1–50 via the shared `checkDays`/`checkLimit`, newest first through the single-query `store.RecentCards`, project filter, namespace `personal`.
- Text and empty text match the contract exactly; the structured answer always has a non-nil `cards` list.
- Tests use an injected clock (`WithClock`), a real in-memory MCP client, and check real values: ids and order, header text, bounds 1/365 and 1/50, error texts, the exact `ShortCard` shape and the `YYYY-MM-DD` date.
- The `notImplemented` stub and `errNotImplemented` are removed now that all four tools have handlers; no dead code is left.
- No new package dependencies; no collected text goes to logs; no card text in errors.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/006-mcp-server/reviews/phase-6-workflow-kit-review.md
