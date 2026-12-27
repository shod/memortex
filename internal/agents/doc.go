// Package agents finds the AI agents installed on this machine and reads their
// MCP entry, hook and instruction file. The detection is shared by `memortex doctor`
// and `memortex init`. The package only reads: it never changes an agent configuration.
package agents
