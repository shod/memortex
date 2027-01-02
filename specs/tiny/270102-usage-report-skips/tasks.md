# Tasks: Count unread content in the MCP usage report

**Spec**: [spec.md](spec.md)

## Phase 1: Count unread content in the MCP usage report

- [ ] T001 Split the reading of the files out of `scan` in `scripts/mcp-usage-report/scan.go` without a change of behavior, and add two tests in `scripts/mcp-usage-report/main_test.go`: a skipped file (requirement 4, green) and a bad content list (requirements 1 to 3, red until T002)
- [ ] T002 Count a line with a content list that does not decode as a skipped line (requirements 1 to 3) in `scripts/mcp-usage-report/scan.go`
