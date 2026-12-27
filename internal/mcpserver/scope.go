package mcpserver

import (
	"errors"
	"fmt"
)

// Scope values of items, profiles and calls.
const (
	scopePersonal = "personal"
	scopeTeam     = "team"
	scopeAll      = "all"
)

// scopeWarningAllowlist is the fixed warning text of research R11. It never carries
// text from a collected or synced file.
const scopeWarningAllowlist = "allowlist not valid: team items are hidden"

// ScopeWarningAllowlist is the exported copy of the fixed allowlist warning for the CLI, so that
// the CLI and the MCP tools show the same text.
//
// @created-by T032
const ScopeWarningAllowlist = scopeWarningAllowlist

// defaultProfileName is the name of the built-in profile.
const defaultProfileName = "default"

// Profile is a client profile: the scope ceiling and the default scope of one MCP client.
//
// @created-by T005
// @modified-by T006
type Profile struct {
	Name         string
	MaxScope     string
	DefaultScope string
}

// DefaultProfile returns the built-in profile `default`: no ceiling (max_scope = all) and
// the instance default as the default scope.
//
// @created-by T006
func DefaultProfile(instanceDefault string) Profile {
	return Profile{Name: defaultProfileName, MaxScope: scopeAll, DefaultScope: instanceDefault}
}

// scopeResult is the outcome of the effective scope rule for one call.
//
// @created-by T005
type scopeResult struct {
	Effective string
	Warning   string
	HideAll   bool
}

// scopeFields are the scope fields that every tool reply carries.
//
// @created-by T006
type scopeFields struct {
	EffectiveScope string `json:"effective_scope"`
	ScopeWarning   string `json:"scope_warning,omitempty"`
}

// fields converts the result into the reply fields.
//
// @created-by T006
func (r scopeResult) fields() scopeFields {
	return scopeFields{EffectiveScope: r.Effective, ScopeWarning: r.Warning}
}

// ScopeWarningText returns the scope warning of the answer. The CLI prints it on stderr.
//
// @created-by T032
func (f scopeFields) ScopeWarningText() string { return f.ScopeWarning }

// defaultScopeFields returns the scope fields for a caller that has no resolved scope, such as
// the CLI: an empty scope reads as all. The tool bodies replace it with the resolved fields.
//
// @created-by T013
func defaultScopeFields(scope string) scopeFields {
	if scope == "" {
		scope = scopeAll
	}
	return scopeFields{EffectiveScope: scope}
}

// ErrScopeOutsideCeiling reports that the requested scope is outside the ceiling of the profile.
//
// @created-by T005
var ErrScopeOutsideCeiling = errors.New("scope is outside the ceiling of this client")

// ErrInvalidScope reports a scope value that is not personal, team or all.
//
// @created-by T005
var ErrInvalidScope = errors.New("scope must be personal, team or all")

// scopeSet returns the set of base scopes that a scope value covers.
func scopeSet(scope string) (personal, team bool, ok bool) {
	switch scope {
	case scopePersonal:
		return true, false, true
	case scopeTeam:
		return false, true, true
	case scopeAll:
		return true, true, true
	default:
		return false, false, false
	}
}

// effectiveScope applies the rule of data-model.md: the requested scope (or the profile
// default) is cut by the profile ceiling. An empty cut is an error. When the allowlist is
// not valid and team is in the result, the warning is set; in team-only mode all items
// are hidden. The effective scope itself never changes with the allowlist state.
//
// @created-by T005
// @modified-by T006
func effectiveScope(requested string, p Profile, allowlistOK bool, teamOnly bool) (scopeResult, error) {
	if requested == "" {
		requested = p.DefaultScope
	}
	reqPersonal, reqTeam, ok := scopeSet(requested)
	if !ok {
		return scopeResult{}, ErrInvalidScope
	}
	maxPersonal, maxTeam, ok := scopeSet(p.MaxScope)
	if !ok {
		// Fail closed: an unknown ceiling allows nothing.
		return scopeResult{}, outsideCeiling(requested, p.MaxScope)
	}
	personal := reqPersonal && maxPersonal
	team := reqTeam && maxTeam
	var res scopeResult
	switch {
	case personal && team:
		res.Effective = scopeAll
	case personal:
		res.Effective = scopePersonal
	case team:
		res.Effective = scopeTeam
	default:
		return scopeResult{}, outsideCeiling(requested, p.MaxScope)
	}
	if team && !allowlistOK {
		res.Warning = scopeWarningAllowlist
		res.HideAll = teamOnly
	}
	return res, nil
}

// ceilingError is the error for a scope outside the ceiling. Its text names both scopes
// and it matches ErrScopeOutsideCeiling with errors.Is.
type ceilingError struct {
	requested string
	ceiling   string
}

// Error returns the fixed text of the contract.
func (e *ceilingError) Error() string {
	return fmt.Sprintf("scope %s is outside the ceiling %s of this client", e.requested, e.ceiling)
}

// Is matches the sentinel ErrScopeOutsideCeiling.
func (e *ceilingError) Is(target error) bool { return target == ErrScopeOutsideCeiling }

// outsideCeiling builds the error that names the requested scope and the ceiling.
func outsideCeiling(requested, ceiling string) error {
	return &ceilingError{requested: requested, ceiling: ceiling}
}

// hiddenScopeFields returns the scope fields of an answer that team-only mode hides: the
// allowlist warning is set (FR-025).
//
// @created-by T032
func hiddenScopeFields(scope string) scopeFields {
	f := defaultScopeFields(scope)
	f.ScopeWarning = scopeWarningAllowlist
	return f
}
