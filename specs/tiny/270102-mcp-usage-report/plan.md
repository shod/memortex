# Plan: Add a report of how agents use the MCP tools

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, standard library only, `package main` in `scripts/mcp-usage-report/`
- **Tests**: `go test`; session files are written to a temp folder by one shared helper
- **Constraints**: no text from a session file in the output; parsers have limits; dates in UTC

## Approach

Go and not Python: `mise run test` and CI run only Go tests, and the Go version is pinned. The
package is not in `cmd/`, so no build or release task includes it.

The reader turns each file into a small record for each period (counts, tool names, card IDs). Card
IDs and project names stay in memory for the comparison and are never printed. The totals are a pure
function of these records. The program gets the time, the arguments and the writer as parameters, so
a test can run the whole path.

The package imports no package of the project, so the new architecture component has no dependencies.

## Files

| File | Change |
|------|--------|
| `.go-arch-lint.yml` | component `usagereport` for `scripts/mcp-usage-report/**`, no project dependencies |
| `scripts/mcp-usage-report/scan.go` | walk, workers, line reader, calls and answers |
| `scripts/mcp-usage-report/main.go` | flags, totals, text output, usage in the package comment |
| `scripts/mcp-usage-report/main_test.go` | tests |
