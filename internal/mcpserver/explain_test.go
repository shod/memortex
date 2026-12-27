package mcpserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// Fake resolver inputs of the explain_scope tests. The resolver and the normalizer are fakes:
// the tests never run git and never touch the disk.
const (
	explainTeamPath     = "/w/kb/docs/plan.md"
	explainPersonalPath = "/w/private-notes/journal.md"
	explainTeamURL      = "https://github.com/acme/kb.git"
	explainPersonalURL  = "git@github.com:acme/private-notes.git"
	explainUnknownPath  = "/w/elsewhere/file.md"
)

// fakeSourceResolver maps the fixture paths to the stored root and origin of their repository.
// A path outside the fixture repositories is not resolved.
//
// @created-by T035
func fakeSourceResolver(path string) (root, origin string, ok bool) {
	switch {
	case strings.HasPrefix(path, scopeFixtureTeamRoot+"/"):
		return scopeFixtureTeamRoot, scopeFixtureTeamOrigin, true
	case strings.HasPrefix(path, scopeFixturePersonalRoot+"/"):
		return scopeFixturePersonalRoot, scopeFixturePersonalOrigin, true
	default:
		return "", "", false
	}
}

// fakeOriginNormalizer maps the fixture URLs to the normalized origin.
//
// @created-by T035
func fakeOriginNormalizer(url string) string {
	switch url {
	case explainTeamURL:
		return scopeFixtureTeamOrigin
	case explainPersonalURL:
		return scopeFixturePersonalOrigin
	default:
		return ""
	}
}

// fakeAllowlistMatcher is the live allowlist match for a source that the daemon has not seen.
// It matches nothing, so the explanation says "no match".
//
// @created-by T035
func fakeAllowlistMatcher(string) (scope, rule string) { return "personal", "no match" }

// newExplainEnv seeds the scope fixture and starts a server with the three source options and
// the given extra options.
//
// @created-by T035
func newExplainEnv(t *testing.T, opts ...Option) (*mcp.ClientSession, scopeFixture, *store.Store) {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	all := append([]Option{
		WithClock(func() time.Time { return fx.Clock }),
		WithSourceResolver(fakeSourceResolver),
		WithOriginNormalizer(fakeOriginNormalizer),
		WithAllowlistMatcher(fakeAllowlistMatcher),
	}, opts...)
	return connectWith(t, st, all...), fx, st
}

// callRejected calls a tool and requires that it rejects the arguments, either as a tool error
// or as a protocol error. A missing tool does not count as a rejection.
//
// @created-by T035
func callRejected(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unknown tool") {
			t.Fatalf("%s %v: the tool is not registered: %v", name, args, err)
		}
		return
	}
	if !res.IsError {
		t.Fatalf("%s %v: accepted; want an error. Reply: %v", name, args, res.StructuredContent)
	}
	if res.StructuredContent != nil {
		t.Errorf("%s %v: error reply has structured content %v", name, args, res.StructuredContent)
	}
}

// explainReply is the decoded structured reply of explain_scope.
//
// @created-by T035
type explainReply struct {
	EffectiveScope string `json:"effective_scope"`
	ScopeWarning   string `json:"scope_warning"`
	Kind           string `json:"kind"`
	Scope          string `json:"scope"`
	Indexed        *bool  `json:"indexed"`
	Origin         string `json:"origin"`
	Rule           string `json:"rule"`
	Reason         string `json:"reason"`
	CheckedAt      string `json:"checked_at"`
	Message        string `json:"message"`
	Sources        []struct {
		Kind  string `json:"kind"`
		Name  string `json:"name"`
		Scope string `json:"scope"`
	} `json:"sources"`
}

// explain calls explain_scope and decodes a successful reply.
//
// @created-by T035
func explain(t *testing.T, cs *mcp.ClientSession, args map[string]any) explainReply {
	t.Helper()
	res := callTool(t, cs, "explain_scope", args)
	if res.IsError {
		t.Fatalf("explain_scope %v: error %q", args, resultText(t, res))
	}
	var out explainReply
	decodeStructured(t, res, &out)
	return out
}

// requireHidden checks the FR-027 reply: kind hidden, the fixed message and no other field than
// the effective scope. The raw reply must not name any personal source.
//
// @created-by T035
// @spec FR-027
func requireHidden(t *testing.T, label string, res *mcp.CallToolResult) {
	t.Helper()
	if res.IsError {
		t.Fatalf("%s: isError; text %q; want the hidden reply", label, resultText(t, res))
	}
	var generic map[string]any
	decodeStructured(t, res, &generic)
	if generic["kind"] != "hidden" || generic["message"] != "not in team scope" {
		t.Errorf("%s: reply %v; want kind hidden and message %q", label, generic, "not in team scope")
	}
	for key := range generic {
		switch key {
		case "kind", "message", "effective_scope":
		default:
			t.Errorf("%s: hidden reply has the field %q; want kind, message and effective_scope only", label, key)
		}
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("%s: marshal: %v", label, err)
	}
	text := resultText(t, res)
	for _, leak := range []string{"private", "journal", "personal"} {
		if strings.Contains(string(raw), leak) || strings.Contains(text, leak) {
			t.Errorf("%s: reply holds %q: %s / %s", label, leak, raw, text)
		}
	}
}

// TestExplainScopeInputRules checks that exactly one of path, url and card_id is accepted and
// that each field keeps its range: path and url 1-1024 characters, card_id above 0.
//
// @created-by T035
// @spec FR-026
func TestExplainScopeInputRules(t *testing.T) {
	cs, fx, _ := newExplainEnv(t)
	long := strings.Repeat("a", 1025)
	rejected := map[string]map[string]any{
		"none":              {},
		"path and url":      {"path": explainTeamPath, "url": explainTeamURL},
		"path and card":     {"path": explainTeamPath, "card_id": fx.TeamCardID},
		"url and card":      {"url": explainTeamURL, "card_id": fx.TeamCardID},
		"all three":         {"path": explainTeamPath, "url": explainTeamURL, "card_id": fx.TeamCardID},
		"empty path":        {"path": ""},
		"path 1025 chars":   {"path": long},
		"empty url":         {"url": ""},
		"url 1025 chars":    {"url": long},
		"card id zero":      {"card_id": 0},
		"card id negative":  {"card_id": -1},
		"invalid scope arg": {"path": explainTeamPath, "scope": "everything"},
	}
	for name, args := range rejected {
		t.Run("reject/"+name, func(t *testing.T) { callRejected(t, cs, "explain_scope", args) })
	}
	accepted := map[string]map[string]any{
		"path":            {"path": explainTeamPath},
		"path 1024 chars": {"path": strings.Repeat("a", 1024)},
		"url":             {"url": explainTeamURL},
		"url 1024 chars":  {"url": strings.Repeat("a", 1024)},
		"card":            {"card_id": fx.TeamCardID},
	}
	for name, args := range accepted {
		t.Run("accept/"+name, func(t *testing.T) {
			res := callTool(t, cs, "explain_scope", args)
			if res.IsError {
				t.Fatalf("explain_scope %s: error %q; want a reply", name, resultText(t, res))
			}
		})
	}
}

// TestExplainScopeTeamPath checks that a path inside the team repository gives scope team, the
// origin and the matched rule.
//
// @created-by T035
// @spec FR-026
func TestExplainScopeTeamPath(t *testing.T) {
	cs, _, _ := newExplainEnv(t)
	got := explain(t, cs, map[string]any{"path": explainTeamPath})
	if got.Kind != "repo" || got.Scope != "team" || got.Origin != scopeFixtureTeamOrigin {
		t.Errorf("reply = %+v; want kind repo, scope team, origin %q", got, scopeFixtureTeamOrigin)
	}
	if got.Rule != "pattern github.com/acme/kb" {
		t.Errorf("rule = %q; want %q", got.Rule, "pattern github.com/acme/kb")
	}
	if got.Indexed == nil || !*got.Indexed || got.CheckedAt == "" {
		t.Errorf("indexed = %v, checked_at = %q; want an indexed source with a check time", got.Indexed, got.CheckedAt)
	}
	if got.EffectiveScope != "all" {
		t.Errorf("effective_scope = %q; want all", got.EffectiveScope)
	}
}

// TestExplainScopePersonalPath checks that a personal path under the ceiling all gives scope
// personal and the rule no match.
//
// @created-by T035
// @spec FR-026
func TestExplainScopePersonalPath(t *testing.T) {
	cs, _, _ := newExplainEnv(t)
	got := explain(t, cs, map[string]any{"path": explainPersonalPath})
	if got.Kind != "repo" || got.Scope != "personal" || got.Rule != "no match" {
		t.Errorf("reply = %+v; want kind repo, scope personal, rule %q", got, "no match")
	}
	if got.Origin != scopeFixturePersonalOrigin {
		t.Errorf("origin = %q; want %q", got.Origin, scopeFixturePersonalOrigin)
	}
}

// TestExplainScopeURL checks that a URL is normalized and gives the same explanation as the
// path of the same repository.
//
// @created-by T035
// @spec FR-026
func TestExplainScopeURL(t *testing.T) {
	cs, _, _ := newExplainEnv(t)
	team := explain(t, cs, map[string]any{"url": explainTeamURL})
	if team.Scope != "team" || team.Origin != scopeFixtureTeamOrigin || team.Rule != "pattern github.com/acme/kb" {
		t.Errorf("team url reply = %+v", team)
	}
	personal := explain(t, cs, map[string]any{"url": explainPersonalURL})
	if personal.Scope != "personal" || personal.Rule != "no match" {
		t.Errorf("personal url reply = %+v", personal)
	}
}

// TestExplainScopeUnindexedPath checks that a source the daemon has not seen gives
// indexed false and the live match of the allowlist (research R9).
//
// @created-by T035
// @spec FR-026
func TestExplainScopeUnindexedPath(t *testing.T) {
	cs, _, _ := newExplainEnv(t)
	got := explain(t, cs, map[string]any{"path": explainUnknownPath})
	if got.Indexed == nil || *got.Indexed {
		t.Errorf("indexed = %v; want false for an unknown path", got.Indexed)
	}
	if got.Scope != "personal" || got.Rule != "no match" {
		t.Errorf("reply = %+v; want the live match: scope personal, rule %q", got, "no match")
	}
}

// TestExplainScopeCard checks that a card gives the strictest scope of its sources, with the
// sources inside the effective scope.
//
// @created-by T035
// @spec FR-026
func TestExplainScopeCard(t *testing.T) {
	cs, fx, _ := newExplainEnv(t)
	cases := []struct {
		name   string
		id     int64
		scope  string
		source string
	}{
		{"team card", fx.TeamCardID, "team", scopeFixtureTeamOrigin},
		{"personal card", fx.PersonalCardID, "personal", scopeFixturePersonalOrigin},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := explain(t, cs, map[string]any{"card_id": c.id})
			if got.Kind != "item" || got.Scope != c.scope || got.Reason != "strictest scope of its sources" {
				t.Errorf("reply = %+v; want kind item, scope %s, reason %q", got, c.scope, "strictest scope of its sources")
			}
			if len(got.Sources) != 1 || got.Sources[0].Name != c.source {
				t.Errorf("sources = %+v; want the one source %q", got.Sources, c.source)
			}
		})
	}
}

// TestExplainScopeMissingCardUnderAll checks that a missing card gives the not found error
// under a ceiling wider than team (the hidden reply is for the ceiling team only).
//
// @created-by T035
// @spec FR-027
func TestExplainScopeMissingCardUnderAll(t *testing.T) {
	cs, _, _ := newExplainEnv(t)
	res := callTool(t, cs, "explain_scope", map[string]any{"card_id": 999999})
	if !res.IsError {
		t.Fatalf("missing card: isError = false; reply %v; want the not found error", res.StructuredContent)
	}
	if text := strings.ToLower(resultText(t, res)); !strings.Contains(text, "not found") {
		t.Errorf("text = %q; want the not found text", text)
	}
}

// TestExplainScopeTeamCeilingHidesPersonal checks FR-027: under the ceiling team every personal
// path, URL, card and a missing card gives only kind hidden and the message not in team scope.
// The team sources are still explained.
//
// @created-by T035
// @spec FR-027
func TestExplainScopeTeamCeilingHidesPersonal(t *testing.T) {
	cs, fx, _ := newExplainEnv(t, WithProfile(teamCeilingProfile))
	hidden := map[string]map[string]any{
		"personal path":        {"path": explainPersonalPath},
		"personal url":         {"url": explainPersonalURL},
		"personal card":        {"card_id": fx.PersonalCardID},
		"second personal card": {"card_id": fx.PersonalOtherCardID},
		"profile card":         {"card_id": fx.ProfileCardID},
		"missing card":         {"card_id": 999999},
		"unknown path":         {"path": explainUnknownPath},
	}
	for name, args := range hidden {
		t.Run(name, func(t *testing.T) {
			requireHidden(t, name, callTool(t, cs, "explain_scope", args))
		})
	}
	got := explain(t, cs, map[string]any{"path": explainTeamPath})
	if got.Kind != "repo" || got.Scope != "team" || got.EffectiveScope != "team" {
		t.Errorf("team path under the ceiling team = %+v; want kind repo, scope team", got)
	}
	card := explain(t, cs, map[string]any{"card_id": fx.TeamCardID})
	if card.Kind != "item" || card.Scope != "team" {
		t.Errorf("team card under the ceiling team = %+v; want kind item, scope team", card)
	}
}

// TestExplainScopeInvalidAllowlist checks that with an invalid allowlist the stored scope of
// every source is personal and the reply carries the fixed warning.
//
// @created-by T035
// @spec FR-017
func TestExplainScopeInvalidAllowlist(t *testing.T) {
	cs, _, st := newExplainEnv(t)
	setScopeBundleState(t, st, "invalid")
	for name, args := range map[string]map[string]any{
		"team path":     {"path": explainTeamPath},
		"personal path": {"path": explainPersonalPath},
		"team url":      {"url": explainTeamURL},
	} {
		t.Run(name, func(t *testing.T) {
			got := explain(t, cs, args)
			if got.Scope != "personal" {
				t.Errorf("scope = %q; want personal under an invalid allowlist", got.Scope)
			}
			if got.ScopeWarning != scopeWarningAllowlist {
				t.Errorf("scope_warning = %q; want %q", got.ScopeWarning, scopeWarningAllowlist)
			}
		})
	}
}
