package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
)

// claudeCode reads the Claude Code configuration under a home folder.
// It only reads files.
//
// @created-by T007
// @modified-by T008
type claudeCode struct {
	home string
}

// mcpServer is one entry of an mcpServers map.
//
// @created-by T008
type mcpServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// claudeJSON is the part of ~/.claude.json that memortex reads.
//
// @created-by T008
type claudeJSON struct {
	MCPServers map[string]mcpServer `json:"mcpServers"`
	Projects   map[string]struct {
		MCPServers map[string]mcpServer `json:"mcpServers"`
	} `json:"projects"`
}

// mcpJSON is the part of .mcp.json that memortex reads.
//
// @created-by T008
type mcpJSON struct {
	MCPServers map[string]mcpServer `json:"mcpServers"`
}

// settingsJSON is the part of settings.json that memortex reads.
//
// @created-by T008
type settingsJSON struct {
	Hooks struct {
		SessionStart []struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"SessionStart"`
	} `json:"hooks"`
}

const serverName = "memortex"

// newClaudeCode returns the Claude Code agent for the given home folder.
//
// @created-by T007
func newClaudeCode(home string) *claudeCode {
	return &claudeCode{home: home}
}

// Name returns the agent name.
//
// @created-by T007
// @modified-by T008
func (c *claudeCode) Name() string { return "claude-code" }

// Installed reports whether Claude Code is installed: the ~/.claude folder
// or the ~/.claude.json file exists.
//
// @created-by T007
// @modified-by T008
func (c *claudeCode) Installed() bool {
	return exists(join(c.home, ".claude")) || exists(c.claudeJSONPath())
}

// claudeJSONPath returns the path of ~/.claude.json.
//
// @created-by T008
func (c *claudeCode) claudeJSONPath() string { return join(c.home, ".claude.json") }

// SettingsPath returns the path of settings.json.
//
// @created-by T007
// @modified-by T008
func (c *claudeCode) SettingsPath() string { return join(c.home, ".claude", "settings.json") }

// MCPEntry returns the memortex MCP entry. It checks the user scope first,
// then the project scopes in ~/.claude.json, then .mcp.json of the working folder.
//
// @created-by T007
// @modified-by T008
func (c *claudeCode) MCPEntry() (MCPEntry, error) {
	path := c.claudeJSONPath()
	var cfg claudeJSON
	ok, err := readJSON(path, &cfg)
	if err != nil {
		return MCPEntry{}, err
	}
	if ok {
		if s, has := cfg.MCPServers[serverName]; has {
			return entryFrom(s, ScopeUser, path), nil
		}
		keys := make([]string, 0, len(cfg.Projects))
		for k := range cfg.Projects {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if s, has := cfg.Projects[k].MCPServers[serverName]; has {
				return entryFrom(s, ScopeProject, path), nil
			}
		}
	}

	wd, wdErr := os.Getwd()
	if wdErr != nil {
		return MCPEntry{}, nil
	}
	local := join(wd, ".mcp.json")
	var m mcpJSON
	ok, err = readJSON(local, &m)
	if err != nil {
		return MCPEntry{}, err
	}
	if ok {
		if s, has := m.MCPServers[serverName]; has {
			return entryFrom(s, ScopeLocalFile, local), nil
		}
	}
	return MCPEntry{}, nil
}

// Hook returns the first SessionStart hook command that contains "memortex".
//
// @created-by T007
// @modified-by T008
func (c *claudeCode) Hook() (Hook, error) {
	path := c.SettingsPath()
	var s settingsJSON
	ok, err := readJSON(path, &s)
	if err != nil || !ok {
		return Hook{}, err
	}
	for _, group := range s.Hooks.SessionStart {
		for _, h := range group.Hooks {
			if strings.Contains(h.Command, serverName) {
				return Hook{Found: true, Command: h.Command, Source: path}, nil
			}
		}
	}
	return Hook{}, nil
}

// entryFrom builds a found MCPEntry.
//
// @created-by T008
func entryFrom(s mcpServer, scope, source string) MCPEntry {
	return MCPEntry{Found: true, Scope: scope, Command: s.Command, Args: s.Args, Source: source}
}

// readJSON reads a JSON file into v. A missing file returns ok=false and no
// error. An invalid file returns an error that names the path and never
// contains file content.
//
// @created-by T008
func readJSON(path string, v any) (ok bool, err error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is a fixed agent config file under the user home
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read %s: %w", path, errors.Unwrap(err))
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if err := json.Unmarshal(data, v); err != nil {
		// json errors can quote file content, so build a safe message.
		return false, fmt.Errorf("parse JSON in %s: %s", path, safeJSONKind(err))
	}
	return true, nil
}

// safeJSONKind describes a JSON error without any file content.
//
// @created-by T008
func safeJSONKind(err error) string {
	var syn *json.SyntaxError
	if errors.As(err, &syn) {
		return fmt.Sprintf("syntax error at byte %d", syn.Offset)
	}
	var typ *json.UnmarshalTypeError
	if errors.As(err, &typ) {
		return fmt.Sprintf("unexpected type at byte %d", typ.Offset)
	}
	return "invalid JSON"
}
