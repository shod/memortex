# Plan: Give the agent usage instructions from the MCP server

**Spec**: [spec.md](spec.md) **Tasks**: [tasks.md](tasks.md)

## Technical Context

- **Stack**: Go, package `internal/mcpserver`, `github.com/modelcontextprotocol/go-sdk` v1.8.0
- **SDK**: `mcp.ServerOptions.Instructions` sets the field on the server.
  `ClientSession.InitializeResult().Instructions` reads it in a test.
- **Tests**: `go test`; unit tests with `connectStore` from `internal/mcpserver/helpers_test.go`,
  one end-to-end test that runs the built `memortex mcp` command (`internal/app/mcp_stdio_test.go`)
- **Constraints**: tests start no LLM and use no fixed port

## Approach

The text is the constant `agentInstructions` in a new file `instructions.go`. `New` passes
`&mcp.ServerOptions{Instructions: agentInstructions}` in place of `nil`. No new option and no config
key: the text is the same for each client. The size limit is a constant in the test file, because
only the test uses it.

The card generation does not get the text: `claude-cli` runs with `--strict-mcp-config` and
`codex-cli` runs with `--ignore-user-config`, so these calls load no MCP server of the user.

## Files

| File | Change |
|------|--------|
| `internal/mcpserver/instructions.go` | the constant `agentInstructions` |
| `internal/mcpserver/instructions_test.go` | the field reaches the client, the size, the tool names |
| `internal/mcpserver/server.go` | `ServerOptions` in `New` |
| `internal/app/mcp_stdio_test.go` | the field in the answer of the real command |
| `docs/agent-install.md`, `docs/mcp-setup.md`, `CHANGELOG.md` | the description |
