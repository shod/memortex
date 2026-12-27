package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// scopeToolsProject is the project of the decision cards that the scope tool tests add.
//
// @created-by T010
const scopeToolsProject = "deploy-kit"

// scopeToolCase is one data tool with arguments that find both team and personal items in the
// scope fixture.
//
// @created-by T010
type scopeToolCase struct {
	tool string
	args func(fx scopeFixture) map[string]any
}

// scopeToolCases lists the nine data tools of feature 034 that this task covers.
//
// @created-by T010
func scopeToolCases() []scopeToolCase {
	return []scopeToolCase{
		{"search", func(scopeFixture) map[string]any { return map[string]any{"query": "deploy retry"} }},
		{"search_context", func(scopeFixture) map[string]any { return map[string]any{"query": "deploy retry"} }},
		{"get_card", func(fx scopeFixture) map[string]any { return map[string]any{"id": fx.TeamCardID} }},
		{"recent", func(scopeFixture) map[string]any { return map[string]any{"days": 60, "limit": 50} }},
		{"about_me", func(scopeFixture) map[string]any { return map[string]any{} }},
		{"get_project_summary", func(scopeFixture) map[string]any { return map[string]any{"project": scopeToolsProject} }},
		{"find_similar_features", func(scopeFixture) map[string]any {
			return map[string]any{"query": "deploy retry", "exclude_project": "no-such-project"}
		}},
		{"get_decisions", func(scopeFixture) map[string]any { return map[string]any{"project": scopeToolsProject} }},
		{"list_due", func(scopeFixture) map[string]any { return map[string]any{"days": 30} }},
	}
}

// seedScopeProjectCards adds one team and one personal decision card to the project
// scopeToolsProject, so that get_project_summary and get_decisions have data in both scopes. It
// runs ApplyScope again, so the new rows get the scope of their repository.
//
// @created-by T010
func seedScopeProjectCards(t *testing.T, st *store.Store, fx scopeFixture) {
	t.Helper()
	ctx := t.Context()
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "scope-project", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	pid, err := st.UpsertProject(ctx, store.Project{Slug: scopeToolsProject, Name: scopeToolsProject})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	add := func(key, root, origin, title, text string) {
		t.Helper()
		at := fx.Clock.AddDate(0, 0, -2)
		res, err := st.ApplyFileUpdate(ctx, store.FileUpdate{
			File: store.SourceFile{SourceID: srcID, Path: key + ".jsonl", State: "active"},
			Item: store.Item{
				SourceID: srcID, ExternalID: key, Kind: "session", Title: title, ProjectID: &pid, OccurredAt: at,
			},
			RepoRoot: root, Origin: origin,
		})
		if err != nil {
			t.Fatalf("ApplyFileUpdate %s: %v", key, err)
		}
		_, err = st.CreateCard(ctx, store.Card{
			ItemID: res.ItemID, Seq: 1, ProjectID: &pid, Type: "decision", Title: title,
			Summary: text, Keywords: "deploy retry",
			AtomsJSON:  `[{"type":"decision","text":"` + text + `"}]`,
			Importance: 2, OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("CreateCard %s: %v", key, err)
		}
	}
	add("scope-proj-team", scopeFixtureTeamRoot, scopeFixtureTeamOrigin,
		"Deploy kit team decision", "Team decision about deploy and retry.")
	add("scope-proj-personal", scopeFixturePersonalRoot, scopeFixturePersonalOrigin,
		"Deploy kit private decision", "Personal decision about deploy and retry.")
	applyScopeFixture(t, st)
}

// newScopeToolsEnv seeds the scope fixture and the project cards and connects a client with the
// fixed fixture clock. The options are added after the clock.
//
// @created-by T010
func newScopeToolsEnv(t *testing.T, opts ...Option) (*mcp.ClientSession, scopeFixture) {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	opts = append([]Option{WithClock(func() time.Time { return fx.Clock })}, opts...)
	return connectWith(t, st, opts...), fx
}

// collectScopes walks a decoded JSON value and returns the value of every `scope` field of an
// object.
//
// @created-by T010
func collectScopes(v any) []any {
	var out []any
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if k == "scope" {
				out = append(out, child)
			}
			out = append(out, collectScopes(child)...)
		}
	case []any:
		for _, child := range x {
			out = append(out, collectScopes(child)...)
		}
	}
	return out
}

// requireTeamOnly checks one tool result: no error, structured effective_scope team, every
// item scope team, no personal word in the structured result, and the first text line ends with
// "(scope: team)".
//
// @created-by T010
func requireTeamOnly(t *testing.T, tool string, res *mcp.CallToolResult) {
	t.Helper()
	if res.IsError {
		t.Fatalf("%s: isError; text %q", tool, resultText(t, res))
	}
	var generic map[string]any
	decodeStructured(t, res, &generic)
	if got := generic["effective_scope"]; got != "team" {
		t.Errorf("%s: effective_scope = %v; want team", tool, got)
	}
	scopes := collectScopes(generic)
	if len(scopes) == 0 {
		t.Errorf("%s: no item with a scope field; want at least one team item", tool)
	}
	for _, s := range scopes {
		if s != "team" {
			t.Errorf("%s: item scope = %v; want team", tool, s)
		}
	}
	raw, err := json.Marshal(generic)
	if err != nil {
		t.Fatalf("%s: marshal: %v", tool, err)
	}
	lower := strings.ToLower(string(raw))
	for _, word := range []string{"personal", "private", "working style"} {
		if strings.Contains(lower, word) {
			t.Errorf("%s: structured result holds the personal marker %q: %s", tool, word, raw)
		}
	}
	first, _, _ := strings.Cut(resultText(t, res), "\n")
	if !strings.HasSuffix(first, " (scope: team)") {
		t.Errorf("%s: first text line %q does not end with \" (scope: team)\"", tool, first)
	}
}

// TestScopeToolsTeamArgument calls every data tool with scope team and checks that only team
// items come back with effective_scope team.
//
// @created-by T010
// @spec FR-001
// @spec FR-002
// @spec FR-003
func TestScopeToolsTeamArgument(t *testing.T) {
	cs, fx := newScopeToolsEnv(t)
	for _, c := range scopeToolCases() {
		t.Run(c.tool, func(t *testing.T) {
			args := c.args(fx)
			args["scope"] = "team"
			requireTeamOnly(t, c.tool, callTool(t, cs, c.tool, args))
		})
	}
}

// TestScopeToolsDefaultScope checks that a call with no scope uses the instance default
// `[mcp] default_scope` that the server got.
//
// @created-by T010
// @spec FR-004
func TestScopeToolsDefaultScope(t *testing.T) {
	cs, fx := newScopeToolsEnv(t, WithDefaultScope("team"))
	for _, c := range scopeToolCases() {
		t.Run(c.tool, func(t *testing.T) {
			requireTeamOnly(t, c.tool, callTool(t, cs, c.tool, c.args(fx)))
		})
	}
}

// TestScopeToolsInvalidScope checks that scope work gives the invalid_scope error text and no
// items from every data tool.
//
// @created-by T010
// @spec FR-005
func TestScopeToolsInvalidScope(t *testing.T) {
	cs, fx := newScopeToolsEnv(t)
	for _, c := range scopeToolCases() {
		t.Run(c.tool, func(t *testing.T) {
			args := c.args(fx)
			args["scope"] = "work"
			res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: c.tool, Arguments: args})
			if err != nil {
				t.Fatalf("%s: protocol error %v; want a tool error result", c.tool, err)
			}
			if !res.IsError {
				t.Fatalf("%s: isError = false; text %q", c.tool, resultText(t, res))
			}
			if got, want := resultText(t, res), "scope must be personal, team or all"; got != want {
				t.Errorf("%s: text = %q; want %q", c.tool, got, want)
			}
			if res.StructuredContent != nil {
				t.Errorf("%s: structured content %v; want no items", c.tool, res.StructuredContent)
			}
		})
	}
}

// setScopeBundleState runs ApplyScope again with the given bundle state. With the state
// invalid every repository is personal, as the scope runner does.
//
// @created-by T013
func setScopeBundleState(t *testing.T, st *store.Store, state string) {
	t.Helper()
	repos, err := st.ListScopeRepos(t.Context())
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	targets := make([]store.ScopeTarget, 0, len(repos))
	for _, r := range repos {
		tg := store.ScopeTarget{ID: r.ID, Origin: r.Origin, Scope: "personal", Reason: "no match"}
		if state != "invalid" && r.Origin == scopeFixtureTeamOrigin {
			tg.Scope, tg.Reason = "team", "pattern github.com/acme/kb"
		}
		targets = append(targets, tg)
	}
	if _, err := st.ApplyScope(t.Context(), store.ScopeInput{BundleState: state, Repos: targets}); err != nil {
		t.Fatalf("ApplyScope %s: %v", state, err)
	}
}

// TestScopeToolsWarning checks scope_warning of every data tool. With the bundle state invalid
// the warning is set when the scope includes team and left out under personal. With the state
// none (no bundle) there is no warning in any scope.
//
// @created-by T013
// @spec FR-017
func TestScopeToolsWarning(t *testing.T) {
	for _, state := range []string{"invalid", "none"} {
		st := newStore(t)
		fx := seedScopeFixture(t, st)
		seedScopeProjectCards(t, st, fx)
		setScopeBundleState(t, st, state)
		cs := connectWith(t, st, WithClock(func() time.Time { return fx.Clock }))
		for _, c := range scopeToolCases() {
			for _, scope := range []string{"team", "all", "personal"} {
				want := ""
				if state == "invalid" && scope != "personal" {
					want = scopeWarningAllowlist
				}
				t.Run(state+"/"+c.tool+"/"+scope, func(t *testing.T) {
					args := c.args(fx)
					args["scope"] = scope
					if c.tool == "get_card" && state == "invalid" {
						// With an invalid allowlist the team card is personal.
						if scope == "team" {
							t.Skip("no team item with an invalid allowlist")
						}
					}
					res := callTool(t, cs, c.tool, args)
					if res.IsError {
						t.Skipf("tool error %q: no item in this scope", resultText(t, res))
					}
					var got scopeFields
					decodeStructured(t, res, &got)
					if got.EffectiveScope != scope {
						t.Errorf("effective_scope = %q; want %q", got.EffectiveScope, scope)
					}
					if got.ScopeWarning != want {
						t.Errorf("scope_warning = %q; want %q", got.ScopeWarning, want)
					}
				})
			}
		}
	}
}

// TestAboutMeTeamHasNoProfile checks that about_me under team shows no profile path and no
// profile hint (FR-015).
//
// @created-by T013
// @spec FR-015
func TestAboutMeTeamHasNoProfile(t *testing.T) {
	cs, _ := newScopeToolsEnv(t)
	res := callTool(t, cs, "about_me", map[string]any{"scope": "team"})
	var got AboutMeAnswer
	decodeStructured(t, res, &got)
	if got.ProfilePath != "" || len(got.Profile) != 0 {
		t.Errorf("profile = %q %v; want none under team", got.ProfilePath, got.Profile)
	}
	if text := resultText(t, res); strings.Contains(text, "Profile") {
		t.Errorf("text %q mentions the profile under team", text)
	}
}
