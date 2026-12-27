# Code Review: Phase 3

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T013–T014, the `search` MCP tool)
**Files reviewed**: 5 (`internal/mcpserver/format.go`, `helpers_test.go`, `search_test.go`, `server.go`, `tools.go`)
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Context read: `spec.md`, `plan.md`, `tasks.md`, `contracts/mcp-tools.md`, `research.md` (R4),
`.specify/memory/constitution.md`, `CLAUDE.md`, `AGENTS.md`, `internal/search/search.go`,
`internal/search/match.go`, `internal/mcpserver/input.go`, `types.go`, `server.go`.
Tests were not run by this review (read-only mode). Known and out of scope: the flaky
`TestIdleDaemonResources` in `internal/app`.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 1 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **0** | **4** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [INFO] Query quoting differs between the "found" and the "empty" text

- **Category**: Correctness
- **File**: `internal/mcpserver/tools.go:71`, `internal/mcpserver/format.go:55`
- **Problem**: `formatSearchText` quotes the query with `%q` (Go escaping: `"` becomes `\"`, an inner newline or tab becomes `\n`/`\t`). `emptySearchText` puts the raw query between plain quotes. So the same query shows in two forms, and a query with an inner newline gives a multi-line "empty" text. `checkQuery` trims only the edges, so inner control characters can reach both texts. The contract shows `"<query>"` for both forms.
- **Recommendation**: Use one quoting rule for both texts (for example `%q` in `emptySearchText` too, or plain quotes in both), and add a test with a query that has `"` inside.

### [INFO] Wrong `@spec` IDs on the new search code (repeat of the phase 2 finding)

- **Category**: Spec compliance
- **File**: `internal/mcpserver/tools.go:21`, `internal/mcpserver/tools.go:22`, `internal/mcpserver/tools.go:62`, `internal/mcpserver/format.go:53`
- **Problem**: `searchTool` is tagged `FR-001` and `FR-005`, `formatSearchText` and `emptySearchText` `FR-001`. In this spec, FR-001 is the STDIO command and FR-005 is the missing-database start. The `search` tool is FR-010…FR-013, the answer format is FR-050…FR-053. The test tags in `search_test.go` have the same problem. Traceability from code to spec is misleading.
- **Recommendation**: Retag: `searchTool` → `FR-010`, `FR-011`, `FR-012`, `FR-013`; text forms → `FR-051`, `FR-052`; input error test → `FR-006`, `FR-010`.

### [INFO] No test checks the rank order of the search answer

- **Category**: Test quality
- **File**: `internal/mcpserver/search_test.go:92`
- **Problem**: Scenario US1-1 and FR-013 say "best first". `TestSearchDefaultShortCards` checks only that the SQLite decision card is somewhere in the list. A handler that reorders the results (for example by id or date) still passes. The ranking itself has tests in `internal/search`, but the mapping in `searchTool` does not.
- **Recommendation**: Assert that the decision card is the first card (the fixture already makes it rank highest), or compare the order of `ans.Cards` with `search.New(st).Search` on the same query.

### [INFO] Tool-level input errors cover only `limit`

- **Category**: Test quality
- **File**: `internal/mcpserver/search_test.go:259`
- **Problem**: Possible gap: `TestSearchInputErrors` checks `limit` 0 and 51 only. The wiring of `checkQuery` and `checkType` in `searchTool` (`tools.go:24-30`) has no end-to-end test (empty or whitespace query, query over 1000 characters, unknown `type`). `input_test.go` tests the check functions, but not that the handler calls them. The task text asks only for the limit cases, so this is optional.
- **Recommendation**: Add table rows for `query: "   "`, a 1001-rune query and `type: "bogus"` through the MCP client.

## Positives

- `searchTool` follows the contract exactly: trimmed query, `personal` namespace, `limit` absent → `search.top_k` via `Limit: 0`, explicit limit checked 1–50.
- No LLM or network call at search time (constitution III); the handler reuses `search.Searcher` with the filters pushed down to the store.
- Short cards hide atoms, keywords and questions (FR-052), and a test proves it in both the text and the structured content.
- `cards` is always an empty array, never `null`, and a test checks it.
- `helpers_test.go` documents why it seeds through the public store API instead of `storetest` (arch rule), and keeps fixtures small and readable.
- Errors go through the shared `bind`/`errorText` flow, so store errors never leak SQL or card text.

REVIEW_RESULT: critical=0 warning=0 info=4 report=specs/006-mcp-server/reviews/phase-3-workflow-kit-review.md
