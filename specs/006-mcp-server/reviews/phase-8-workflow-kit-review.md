# Code Review: Phase 8

**Date**: 2026-11-07
**Feature**: specs/006-mcp-server
**Scope**: git diff 006-mcp-server...HEAD (T030–T033)
**Files reviewed**: 5
**Rules loaded**: none (`.claude-project.json` → `review` has no `rules`)
**Rules not loaded**: none

Notes: `-race` cannot run on this machine (CGO off), so the race findings come from reading the code only. `TestIdleDaemonResources` is a known flaky test and is out of scope.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 0 | 0 | 0 |
| Correctness | 0 | 0 | 1 |
| Security | 0 | 0 | 0 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 1 | 2 |
| Maintainability | 0 | 0 | 0 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **0** | **1** | **3** |

## Must fix (CRITICAL)

No critical findings.

## Findings

### [WARNING] Stdio test leaves a built binary in the OS temp folder on every run

- **Category**: Test quality
- **File**: `internal/app/mcp_stdio_test.go:37`
- **Problem**: `buildMCPBinary` creates `memortex-mcp-bin-*` with `os.MkdirTemp("", ...)` and never removes it. Each `go test ./internal/app` run leaves one full `memortex` executable (many MB) in the temp folder. The comment says "removed by the OS temp cleanup", but Windows does not clean `%TEMP%` on a schedule by default. The sibling helper in `cmd/memortex/main_test.go:42-56` uses `TestMain` and removes its folder.
- **Recommendation**: Add a `TestMain` in package `app` (or a package-level cleanup after `m.Run()`) that removes the binary folder. Ignore the remove error on Windows if the file is still locked.

### [INFO] Possible use of a closed store by a tool call that is still running when Run returns

- **Category**: Correctness
- **File**: `internal/mcpserver/server.go:155`
- **Problem**: Possible issue. `Run` closes the store in a `defer` after `s.mcp.Run` returns. If the SDK returns before all tool handlers finish (for example on context cancel), a running handler can use a closed store, or a new `getStore` call can open a store again that nobody closes. `mcp.Server.Run` probably waits for the handlers, but the code does not document this.
- **Recommendation**: Confirm that `mcp.Server.Run` waits for in-flight handlers, and add a comment. Or add a "closed" flag that `getStore` checks, so no store opens after `closeStore`.

### [INFO] The SC-005 test does not prove that writes and reads overlap

- **Category**: Test quality
- **File**: `internal/app/mcp_concurrency_test.go:115`
- **Problem**: The writer goroutine and the 1 000 calls run at the same time, but the test does not check that they overlap. If the writer finishes all 1 000 inserts before the first calls, the test passes without read-while-write load. Also, both sides run in one process. SC-005 talks about "the other process", but separate `sql.DB` handles on one WAL file are a fair proxy.
- **Recommendation**: Record how many calls finished while the writer was still running (for example, read `written` under the mutex per call) and expect a number above zero. Or log it next to the existing duration log.

### [INFO] TestRunWithoutOpenDoesNotClose has no positive assertion

- **Category**: Test quality
- **File**: `internal/mcpserver/close_test.go:56`
- **Problem**: The test only fails if the opener is called. It does not check that `Run` returned (a hang only shows as the global test timeout) or that `closeStore` handled a nil store. The test name says "does not close", but nothing checks that.
- **Recommendation**: Wait for `done` with a timeout (for example 2 seconds) and fail with a clear message if `Run` does not return.

## Positives

- The T033 fix is small and correct: `closeStore` holds the same mutex as `getStore`, handles a nil store, logs close errors without card text, and resets the cache.
- `TestRunClosesStore` checks real behavior: the store works during `Run` and fails after `Run` returns.
- The stdio test drives the real binary with raw JSON-RPC lines, checks every stdout line is JSON-RPC 2.0, checks exit 0 within 2 seconds after EOF, and checks that no `logs` folder and no database are created (FR-027).
- The stdio test isolates the environment (data dir, config, HOME, TEMP, no LLM command), so it does not touch the real user data.
- The robustness tests tell a tool error (`isError`) apart from a protocol error, as the MCP tools contract requires, and check that the next call still works.
- The concurrency test checks that the MCP side writes nothing: the card count equals seed plus written cards.
- Cleanup order in the concurrency test is correct: the server stops and closes its store before the temp folder is removed.

REVIEW_RESULT: critical=0 warning=1 info=3 report=specs/006-mcp-server/reviews/phase-8-workflow-kit-review.md
