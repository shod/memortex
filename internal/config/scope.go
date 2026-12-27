package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Scope values of instance.mode, mcp.default_scope and the profile keys.
const (
	instanceModeNormal   = "normal"
	instanceModeTeamOnly = "team-only"
	scopePersonal        = "personal"
	scopeTeam            = "team"
	scopeAll             = "all"
)

// reservedProfileName is the name of the built-in profile.
//
// @created-by T004
// @spec FR-011
const reservedProfileName = "default"

// profileNameRe is the rule for the name of an [mcp.profiles.<name>] table.
//
// @created-by T004
// @spec FR-011
var profileNameRe = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)

// rawMCP is the [mcp] table.
//
// @created-by T004
// @spec FR-011
type rawMCP struct {
	DefaultScope *string `toml:"default_scope"`
	// Profiles is the [mcp.profiles] table. It has no toml tag on purpose:
	// go-toml matches the key "profiles" by field name, and the template key
	// test lists only tagged fields, because the keys of this table are user
	// names.
	Profiles map[string]rawMCPProfile
}

// rawMCPProfile is one [mcp.profiles.<name>] table. The keys are pointers so a
// missing key is told from an empty value.
//
// @created-by T004
// @spec FR-011
type rawMCPProfile struct {
	MaxScope     *string `toml:"max_scope"`
	DefaultScope *string `toml:"default_scope"`
}

// validScope reports whether s is personal, team or all.
//
// @created-by T004
// @spec FR-011
func validScope(s string) bool {
	return s == scopePersonal || s == scopeTeam || s == scopeAll
}

// scopeWithin reports whether the scope def fits inside the ceiling limit.
// personal and team are not ordered; all is wider than both.
//
// @created-by T004
// @spec FR-011
func scopeWithin(def, limit string) bool {
	return limit == scopeAll || def == limit
}

// applyScopeKeys checks instance.mode, mcp.default_scope and the MCP profiles,
// and sets the fields of f. A bad mode or default scope fails the load; a bad
// profile only sets its Problem.
//
// @created-by T004
// @spec FR-011
// @spec FR-023
func applyScopeKeys(path string, data []byte, raw rawFile, f *File) error {
	if raw.Instance != nil && raw.Instance.Mode != nil {
		mode := *raw.Instance.Mode
		if mode != instanceModeNormal && mode != instanceModeTeamOnly {
			line, col := tableKeyPosition(data, "instance", "mode")
			return &Error{Path: path, Line: line, Column: col, Msg: fmt.Sprintf("instance.mode: must be normal or team-only, got %q", mode)}
		}
		f.InstanceMode = mode
	}
	if raw.MCP == nil {
		return nil
	}
	if v := raw.MCP.DefaultScope; v != nil {
		if !validScope(*v) {
			line, col := tableKeyPosition(data, "mcp", "default_scope")
			return &Error{Path: path, Line: line, Column: col, Msg: fmt.Sprintf("mcp.default_scope: must be personal, team or all, got %q", *v)}
		}
		f.MCPDefaultScope = *v
	}
	names := make([]string, 0, len(raw.MCP.Profiles))
	for name := range raw.MCP.Profiles {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !profileNameRe.MatchString(name) || name == reservedProfileName {
			line, col := profileHeaderPosition(data, name)
			return &Error{Path: path, Line: line, Column: col, Msg: fmt.Sprintf("mcp.profiles: bad profile name %q (use 1..40 characters of a-z, 0-9, _ or -; %q is reserved)", name, reservedProfileName)}
		}
		if f.MCPProfiles == nil {
			f.MCPProfiles = map[string]MCPProfile{}
		}
		f.MCPProfiles[name] = buildMCPProfile(raw.MCP.Profiles[name])
	}
	return nil
}

// buildMCPProfile converts one raw profile. A problem is written to Problem and
// names the key.
//
// @created-by T004
// @spec FR-011
func buildMCPProfile(r rawMCPProfile) MCPProfile {
	var p MCPProfile
	if r.MaxScope != nil {
		p.MaxScope = *r.MaxScope
	}
	if r.DefaultScope != nil {
		p.DefaultScope = *r.DefaultScope
	}
	switch {
	case r.MaxScope == nil:
		p.Problem = "max_scope is required"
	case !validScope(p.MaxScope):
		p.Problem = fmt.Sprintf("max_scope must be personal, team or all, got %q", p.MaxScope)
	case r.DefaultScope == nil:
		p.Problem = "default_scope is required"
	case !validScope(p.DefaultScope):
		p.Problem = fmt.Sprintf("default_scope must be personal, team or all, got %q", p.DefaultScope)
	case !scopeWithin(p.DefaultScope, p.MaxScope):
		p.Problem = fmt.Sprintf("default_scope %q is outside max_scope %q", p.DefaultScope, p.MaxScope)
	}
	return p
}

// profileHeaderPosition finds the 1-based line and column of the header of the
// profile table name. It returns 0, 0 when the header is not found, so the
// error omits the position.
//
// @created-by T004
// @spec FR-011
func profileHeaderPosition(data []byte, name string) (line, col int) {
	for i, l := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimLeft(l, " \t")
		if strings.HasPrefix(trimmed, "[mcp.profiles.") && strings.Contains(trimmed, name) {
			return i + 1, len(l) - len(trimmed) + 1
		}
	}
	return 0, 0
}
