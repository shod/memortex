# Plan: Count unread content in the MCP usage report

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, standard library only, `package main` in `scripts/mcp-usage-report/`
- **Tests**: `go test`; use the helpers `writeSession`, `message`, `mcp` and `wantCalls`
- **Constraints**: no text or path of a session file in the output; tests run on Windows and Linux

## Approach

The skipped line is counted as a whole, like a line with bad JSON. This is the rule that the report
already has. A split of `scan` gives the test a path that does not exist, without a mock, a link or
a file permission that works on one system only.

## Files

| File | Change |
|------|--------|
| `scripts/mcp-usage-report/scan.go` | split `scan`; `blocks` reports a bad list; both callers count it |
| `scripts/mcp-usage-report/main_test.go` | tests for a bad content list and for a skipped file |
