package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestScopeToolsTeamOnlyHidesAll calls the nine data tools of a team-only server. While the
// allowlist state is not ok (a missing allowlist included) no tool returns an item. With the
// state ok the team items come back and there is no warning.
//
// @created-by T032
// @spec FR-017
// @spec FR-025
func TestScopeToolsTeamOnlyHidesAll(t *testing.T) {
	for _, state := range []string{"ok", "none", "invalid"} {
		st := newStore(t)
		fx := seedScopeFixture(t, st)
		seedScopeProjectCards(t, st, fx)
		setScopeBundleState(t, st, state)
		cs := connectWith(t, st, WithClock(func() time.Time { return fx.Clock }), WithTeamOnly(true))
		for _, c := range scopeToolCases() {
			for _, scope := range []string{"team", "all"} {
				t.Run(state+"/"+c.tool+"/"+scope, func(t *testing.T) {
					args := c.args(fx)
					args["scope"] = scope
					res := callTool(t, cs, c.tool, args)
					if state == "ok" {
						if res.IsError {
							t.Fatalf("state ok: isError; text %q", resultText(t, res))
						}
						var got scopeFields
						decodeStructured(t, res, &got)
						if got.ScopeWarning != "" {
							t.Errorf("state ok: scope_warning = %q; want none", got.ScopeWarning)
						}
						return
					}
					if res.IsError {
						// get_card and get_project_summary read as missing.
						if text := resultText(t, res); strings.Contains(strings.ToLower(text), "deploy kit") {
							t.Errorf("error text %q names an item", text)
						}
						return
					}
					var generic map[string]any
					decodeStructured(t, res, &generic)
					if got := generic["scope_warning"]; got != scopeWarningAllowlist {
						t.Errorf("scope_warning = %v; want %q", got, scopeWarningAllowlist)
					}
					if got := generic["effective_scope"]; got != scope {
						t.Errorf("effective_scope = %v; want %q", got, scope)
					}
					// list_due echoes the requested scope in a top-level field; it is not an item.
					delete(generic, "scope")
					if scopes := collectScopes(generic); len(scopes) != 0 {
						t.Errorf("items with a scope field %v; want no item", scopes)
					}
					raw, err := json.Marshal(generic)
					if err != nil {
						t.Fatalf("marshal: %v", err)
					}
					if strings.Contains(strings.ToLower(string(raw)), "deploy kit") {
						t.Errorf("answer names an item: %s", raw)
					}
					for _, key := range []string{"cards", "items", "profile", "projects", "groups"} {
						if list, ok := generic[key].([]any); ok && len(list) != 0 {
							t.Errorf("%s has %d entries; want none", key, len(list))
						}
					}
				})
			}
		}
	}
}

// TestScopeToolsNormalModeUnchanged checks that a normal-mode server with the state none still
// returns its team items: only team-only mode hides them.
//
// @created-by T032
// @spec FR-017
func TestScopeToolsNormalModeUnchanged(t *testing.T) {
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	setScopeBundleState(t, st, "none")
	cs := connectWith(t, st, WithClock(func() time.Time { return fx.Clock }))
	args := map[string]any{"query": "deploy retry", "scope": "team"}
	requireTeamOnly(t, "search", callTool(t, cs, "search", args))
}
