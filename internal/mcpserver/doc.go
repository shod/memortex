// Package mcpserver exposes four read-only MCP tools to agents over stdio.
// It never writes to stdout except through the SDK transport and never logs
// card text. It depends only on the search and store packages. The tool
// contracts are described in specs/006-mcp-server/contracts/mcp-tools.md.
package mcpserver
