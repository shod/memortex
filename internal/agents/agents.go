package agents

import (
	"os"
	"path/filepath"
)

// MCPEntry describes where and how an agent starts the memortex MCP server.
//
// @created-by T007
// @modified-by T008
type MCPEntry struct {
	Found   bool
	Scope   string // ScopeUser, ScopeProject or ScopeLocalFile
	Command string
	Args    []string
	Source  string // file the entry was read from
}

// Scope values of an MCPEntry.
//
// @created-by T008
const (
	// ScopeUser is the user-level entry in ~/.claude.json.
	ScopeUser = "user"
	// ScopeProject is a projects.<path> entry in ~/.claude.json.
	ScopeProject = "project"
	// ScopeLocalFile is an entry in .mcp.json of the working folder.
	ScopeLocalFile = "local-file"
)

// Hook describes the SessionStart command that contains "memortex".
//
// @created-by T007
type Hook struct {
	Found   bool
	Command string
	Source  string // file the command was read from
}

// Agent is one AI agent installed on this machine. Methods only read files.
// Errors never contain file content.
//
// @created-by T007
type Agent interface {
	Name() string
	Installed() bool
	MCPEntry() (MCPEntry, error)
	Hook() (Hook, error)
	SettingsPath() string
}

// Registry is the list of agents known to memortex.
//
// @created-by T007
type Registry []Agent

// Detect returns the installed agents for the given home folder.
//
// @created-by T007
// @modified-by T008
func Detect(home string) []Agent {
	var found []Agent
	if cc := newClaudeCode(home); cc.Installed() {
		found = append(found, cc)
	}
	return found
}

// exists reports whether a path exists.
//
// @created-by T008
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// join is a short alias for filepath.Join.
//
// @created-by T008
func join(parts ...string) string { return filepath.Join(parts...) }
