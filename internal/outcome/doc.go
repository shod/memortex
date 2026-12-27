// Package outcome validates, masks, hashes and builds cards from agent
// outcomes.
//
// An agent outcome is a result that an agent reports through the MCP tools.
// This package checks the input, masks secrets, computes the content hash and
// builds the search card that is stored. The rules are in
// specs/018-mcp-agent-tools/research.md, decisions R2 to R5.
//
// @created-by T001
package outcome
