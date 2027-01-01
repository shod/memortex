# Code Review: Phase 1

**Date**: 2027-01-01
**Feature**: `specs/tiny/270101-mcp-server-instructions`
**Scope**: `git diff feat/mcp-server-instructions...HEAD`
**Files reviewed**: 7
**Rules loaded**: `memortex-review`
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

### [INFO] The text and the `about_me` description give different advice

- **Category**: Correctness
- **File**: `internal/mcpserver/instructions.go:16`
- **Problem**: Possible mixed signal. The instructions tell the agent to call `about_me` for
  questions about the user or the active projects. The tool description in
  `internal/mcpserver/server.go:321` says "Call this first in a new conversation". The client gets
  both texts. The code follows the spec: the spec sets the exact text, and requirement 5 keeps the
  tool descriptions.
- **Recommendation**: No change in this phase. Choose one rule in a later change and use it in both
  places.

### [INFO] No test covers client profiles and team-only mode

- **Category**: Test quality
- **File**: `internal/mcpserver/instructions_test.go:38`
- **Problem**: Requirement 1 says that the field is present in all client profiles and in team-only
  mode. The tests use only the default options. The code is correct today, because `New` passes the
  constant with no condition. A later condition on the profile or the mode would not fail a test.
- **Recommendation**: Add a subtest that uses `connectWith` with `WithTeamOnly(true)` and one with
  `WithProfile`.

### [INFO] The end-to-end test repeats existing setup code

- **Category**: Maintainability
- **File**: `internal/app/mcp_stdio_test.go:335`
- **Problem**: The database setup is a copy of the setup in `TestMCPStdioWithDatabase` (line 240).
  The `initialize` message at line 345 is a copy of the message in `handshake` (line 204).
  `AGENTS.md` asks for shared helpers for test data.
- **Recommendation**: Move the database setup to a helper. Let `handshake` return the `initialize`
  answer, and use it in the new test.

## Positives

- The constant is the same as the text in the spec. A direct comparison found no difference.
- The wiring is complete: `memortex mcp` builds the server with `mcpserver.New`, and the end-to-end
  test reads the field from the real binary, with and without a database.
- The text is a constant. It holds no user data, and the server does not open the store to build it.
- The tests check the 2000-byte limit and compare each tool name with the registered core tools.
- The marks `Superseded by` and `Conflicts with`, the type `error_fix`, the `rate_card` verdicts and
  the `record_note` type `decision` match the code.
- The card generation does not load the user's MCP servers: the `claude-cli` and `codex-cli`
  commands have the flags that the plan names.
- The docs keep the manual block as an optional step and keep both warnings.

## Checks run

- The new tests in `internal/mcpserver` and `internal/app` passed.
- This review did not run the full test suite.

REVIEW_RESULT: critical=0 warning=0 info=3 report=specs/tiny/270101-mcp-server-instructions/reviews/phase-1-workflow-kit-review.md
