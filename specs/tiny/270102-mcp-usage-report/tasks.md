# Tasks: Add a report of how agents use the MCP tools

**Spec**: [spec.md](spec.md)

## Phase 1: Add a report of how agents use the MCP tools

- [x] T001 Add the component `usagereport` (no project dependencies) to `.go-arch-lint.yml` and write the reader in `scripts/mcp-usage-report/scan.go` (requirements 2, 7, 8 and 9 of the spec, and the section "Facts from real session files"), with a minimal `main` in `scripts/mcp-usage-report/main.go` so that the package builds; test it in `scripts/mcp-usage-report/main_test.go` with one shared helper that writes session files: a subagent file, a repeated call in an `api-request-blob` entry, a repeated `tool_use` ID, string and list answers, a failed call, a session over both periods, a broken line, a line over the limit (make the limit a parameter, so the test stays small) and an old file that is skipped
- [x] T002 Write the flags, the totals and the text output in `scripts/mcp-usage-report/main.go` (requirements 1, 3, 4, 5, 6 and 10 of the spec) and describe the use in the package comment; in `scripts/mcp-usage-report/main_test.go` test the whole path from arguments to output with a fixed time: each number of requirement 5, main sessions and subagents apart, `n/a` for an empty period, the warning for a period that is not complete, and that no query, card title, project name, path or invalid tool name from the files is in the output or in an error
