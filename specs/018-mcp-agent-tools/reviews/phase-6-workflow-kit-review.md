# Code Review: Phase 6

**Date**: 2026-11-11
**Feature**: specs/018-mcp-agent-tools
**Scope**: git diff 018-mcp-agent-tools...HEAD (T047–T058, plus the test fix commit c3782d3)
**Files reviewed**: 41
**Rules loaded**: none (`.claude-project.json` has no `review.rules`)
**Rules not loaded**: none

Known context, not findings: the store does not accept source kind `git` yet (feature 011).
`TestPerfSearchP95` and `TestSearchToolP95Latency` are timing tests. They can fail under load.

## Summary

| Category | CRITICAL | WARNING | INFO |
|----------|----------|---------|------|
| Spec compliance | 1 | 0 | 0 |
| Correctness | 0 | 0 | 2 |
| Security | 0 | 0 | 1 |
| Performance | 0 | 0 | 0 |
| Test quality | 0 | 0 | 0 |
| Maintainability | 0 | 1 | 2 |
| Stack rules | 0 | 0 | 0 |
| **Total** | **1** | **1** | **5** |

## Must fix (CRITICAL)

1. A call of an unknown tool is not counted and not logged — `internal/mcpserver/middleware.go:55`

## Findings

### [CRITICAL] A call of an unknown tool is not counted and not logged

- **Category**: Spec compliance
- **File**: `internal/mcpserver/middleware.go:55`
- **Problem**: For an unknown tool name, the middleware returns the error result at once.
  It does not call `reportFailure`. So the daemon gets no report, and stderr gets no line.
  FR-052 says the server MUST report each failed tool call. The phase goal says "every failed call
  is counted". User Story 4 names "unknown tool name" as a failure that the user must see later.
  SC-006 comes from stargazer 031, where the agent called tool names that did not exist.
  This is the main case of the story, and it stays silent now.
  Research R9 can be read as "report only known tools", but the spec has priority.
- **Recommendation**: Call `s.reportFailure(ctx, name, text)` with the unknown-tool text before the
  return. Add a middleware test: an unknown tool sends one `Failure` with the tool name and the text.
  Cut the reported tool name, because the agent controls it (the daemon cuts it to 100 chars already).

### [WARNING] The tool list of the middleware is a second, static copy of the registered tools

- **Category**: Maintainability
- **File**: `internal/mcpserver/middleware.go:24`
- **Problem**: `toolNames` is a fixed list. `knownTool` uses it to decide which calls reach the SDK.
  The tools are registered in `New` in `server.go`. No test compares `toolNames` with the
  registered tools. `TestToolListMatchesContract` compares the registered tools with the contract.
  `TestMiddlewareUnknownTool` compares a fixed string. If a new tool is registered and `toolNames`
  is not changed, every call of the new tool gets "unknown tool". No test fails.
- **Recommendation**: Build the list from the registered tools (for example, collect the names in
  `New` when each tool is added). Or add a test that `toolNames` equals the `tools/list` names.

### [INFO] The CLI status line does not make the error text one line

- **Category**: Correctness
- **File**: `internal/app/status.go:339`
- **Problem**: The TUI uses `oneLine` (with `sanitize`). The tray and the panel use `oneLine`.
  The CLI text puts `f.Last.Error` and `f.Last.Tool` in the line as they are. A stored error with a
  newline or a control character can break the status text. Possible, because most error texts
  of `mcpserver` are fixed texts.
- **Recommendation**: Join the words of the tool and the error into one line, as the other clients do.

### [INFO] Background reports can be lost when the MCP process ends

- **Category**: Correctness
- **File**: `internal/mcpserver/middleware.go:112`
- **Problem**: The report goroutine is not tracked. When the agent closes stdio right after a
  failed call, the process can exit before the report is sent. Then no report and no stderr line
  exist. The answer path is correct: it does not wait, and `context.WithoutCancel` with a 2 s
  timeout is a good choice.
- **Recommendation**: Optional: keep a `sync.WaitGroup` and wait up to the 2 s timeout on shutdown.

### [INFO] Possible: unmasked error text in the stderr line and in the report

- **Category**: Security
- **File**: `internal/mcpserver/middleware.go:105`
- **Problem**: The project rule says collected text goes through `internal/redact` before a log.
  The daemon masks the text before the database (`internal/app/mcpfailures.go`), so the database
  path is correct. But the stderr line writes the raw text. Research R10 accepts this, because the
  error texts of `mcpserver` are fixed safe texts. The text from `err.Error()` (line 84) is not a
  fixed text: an SDK schema error can contain a part of the tool arguments. FR-052 says the report
  holds no tool arguments.
- **Recommendation**: Check which texts SDK schema errors contain. If they can echo argument
  values, replace them with a fixed text (for example "invalid arguments for <tool>").

### [INFO] Unreachable zero-time branch in the recorder

- **Category**: Maintainability
- **File**: `internal/app/mcpfailures.go:47`
- **Problem**: The handler rejects a zero `at` with 400 (`internal/api/handlers_agent.go:54`).
  So the "zero report time becomes the daemon time" branch never runs through the API.
- **Recommendation**: Remove the branch, or keep it and say in the comment that it is a guard only.

### [INFO] Possible wrong traceability tag in the store

- **Category**: Maintainability
- **File**: `internal/store/mcpfailures.go:25`
- **Problem**: The store types and functions carry `@spec FR-017`. The feature spec has no FR-017.
  The requirement is FR-052. The same tag is on lines 38, 49 and 80.
- **Recommendation**: Change the tags to `@spec FR-052`, if FR-017 is not a PRD ID on purpose.

## Positives

- The daemon masks `tool` and `error` with `redact.Default()` before it cuts the text. So a cut never
  leaves a part of a secret. The project redact rule holds on the database path.
- The failure report runs in a goroutine with `context.WithoutCancel` and a 2 s timeout. A test
  checks that a slow daemon does not delay the answer.
- The insert and the 7-day cleanup run in one transaction. The table has an index on `failed_at`.
- The panel uses `html/template`, so the error text is escaped. The comment says this.
- The tray copies the `Last` pointer and does not share state with the input.
- `POST /mcp/failures` validates the body, never logs it, and answers 503 without a recorder.
- The test fix in c3782d3 is correct: `range len(want)` does not skip keys when the loop deletes them.
- Tests come first in the phase (T047–T051), and golden files cover the TUI, the CLI and the panel.

## Fix round

- CRITICAL, unknown tool not reported: fixed in `internal/mcpserver/middleware.go`. The middleware now calls
  `reportFailure` with the tool name and the FR-050 text before it returns. `TestMiddlewareUnknownTool` in
  `middleware_test.go` now checks one report with Tool `get_context` and the FR-050 text. No old test
  said that an unknown tool is not reported.
- WARNING, static tool list: fixed. `server.go` has a helper `addTool` that records each tool name when
  `New` registers it. The names sit sorted in `Server.toolNames`. The static list is removed.
  The new test `TestUnknownToolListMatchesToolsList` checks that the FR-050 list equals the `tools/list` names.
- INFO, CLI status error on one line: fixed in `internal/app/status.go` (`oneLineText` for tool and error).
  New test `TestMCPFailuresTextOneLine` in `status_test.go`.
- INFO, background report lost at exit: not changed. A best-effort send with a 2 s limit is the design
  in R9 and R10.
- INFO, raw stderr text: not changed. Stderr is local, and the daemon masks the text before the database.
- INFO, zero-time branch: removed from `internal/app/mcpfailures.go`. The handler already rejects a zero `at`.
  Behavior is the same.
- INFO, wrong `@spec` tag: fixed in `internal/store/mcpfailures.go` (FR-017 changed to FR-052, 4 places).

REVIEW_RESULT: critical=1 warning=1 info=5 report=specs/018-mcp-agent-tools/reviews/phase-6-workflow-kit-review.md
