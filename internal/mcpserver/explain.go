package mcpserver

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// Limits and fixed texts of explain_scope.
const (
	maxExplainInputRunes = 1024
	hiddenMessage        = "not in team scope"
	cardReason           = "strictest scope of its sources"
	ruleNoMatch          = "no match"
	explainDescription   = "Explain why a source or a card has its scope (personal or team). Give exactly one of " +
		"path (a local folder or file), url (a repository URL) or card_id. The reply names the origin, the " +
		"rule that gave the scope and, for a card, its sources. " + scopeDescription
)

// explainInput is the argument set of the explain_scope tool: exactly one of path, url, card_id.
//
// @created-by T039
// @spec FR-026
type explainInput struct {
	Path   *string `json:"path,omitempty" jsonschema:"a local folder or file, 1-1024 characters"`
	URL    *string `json:"url,omitempty" jsonschema:"a repository URL, 1-1024 characters"`
	CardID *int64  `json:"card_id,omitempty" jsonschema:"a card id, at least 1"`
	Scope  string  `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// ExplainSource is one source of a card in the explain_scope reply.
//
// @created-by T039
// @spec FR-027
type ExplainSource struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Scope string `json:"scope"`
}

// ExplainAnswer is the explain_scope reply for a repository, a folder or a card.
//
// @created-by T039
// @spec FR-026
type ExplainAnswer struct {
	scopeFields
	Kind      string          `json:"kind"`
	Scope     string          `json:"scope"`
	Indexed   *bool           `json:"indexed,omitempty"`
	Origin    string          `json:"origin,omitempty"`
	Rule      string          `json:"rule,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	CheckedAt string          `json:"checked_at,omitempty"`
	Sources   []ExplainSource `json:"sources,omitempty"`
}

// HiddenAnswer is the one reply for everything that is not in the team scope (FR-027). It holds
// no other field, so it does not tell a personal item from a missing one.
//
// @created-by T039
// @spec FR-027
type HiddenAnswer struct {
	EffectiveScope string `json:"effective_scope"`
	Kind           string `json:"kind"`
	Message        string `json:"message"`
}

// checkExplainInput requires exactly one input and checks its range.
//
// @created-by T039
// @spec FR-026
func checkExplainInput(in explainInput) error {
	n := 0
	if in.Path != nil {
		n++
	}
	if in.URL != nil {
		n++
	}
	if in.CardID != nil {
		n++
	}
	if n != 1 {
		return userError("give exactly one of path, url or card_id")
	}
	for _, v := range []*string{in.Path, in.URL} {
		if v != nil {
			if c := utf8.RuneCountInString(*v); c < 1 || c > maxExplainInputRunes {
				return userError("invalid path or url: must be 1-1024 characters")
			}
		}
	}
	if in.CardID != nil {
		return checkID(*in.CardID)
	}
	return nil
}

// hiddenResult builds the hidden reply of the effective scope team (FR-027).
//
// @created-by T039
// @spec FR-027
func hiddenResult(effective string) (*mcp.CallToolResult, any, error) {
	ans := HiddenAnswer{EffectiveScope: effective, Kind: "hidden", Message: hiddenMessage}
	text := withScopeSuffix(hiddenMessage, effective)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}, ans, nil
}

// explainTool is the body of the explain_scope tool. It fails closed: a source that cannot be
// resolved is personal, and under the ceiling team a personal source, a personal card and a
// missing card give the same hidden reply.
//
// @created-by T039
// @spec FR-026
// @spec FR-027
func (s *Server) explainTool(ctx context.Context, st *store.Store, in explainInput) (*mcp.CallToolResult, any, error) {
	if err := checkExplainInput(in); err != nil {
		return nil, nil, err
	}
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		return hiddenResult(sc.Effective)
	}
	if in.CardID != nil {
		return s.explainCard(ctx, st, sc, *in.CardID)
	}
	return s.explainSource(ctx, st, sc, in)
}

// explainCard explains the scope of one card: the strictest scope of its sources.
//
// @created-by T039
// @spec FR-027
func (s *Server) explainCard(ctx context.Context, st *store.Store, sc scopeResult, id int64) (*mcp.CallToolResult, any, error) {
	rows, err := st.ShortCardsByID(ctx, sc.Effective, []int64{id})
	if err != nil {
		return nil, nil, err
	}
	if len(rows) == 0 {
		if sc.Effective == scopeTeam {
			return hiddenResult(sc.Effective)
		}
		return nil, nil, userError(fmt.Sprintf("card not found: %d", id))
	}
	sources, err := st.CardScopeSources(ctx, id, sc.Effective)
	if err != nil {
		return nil, nil, err
	}
	ans := ExplainAnswer{
		scopeFields: sc.fields(), Kind: "item", Scope: rows[0].Scope, Reason: cardReason,
		Sources: make([]ExplainSource, 0, len(sources)),
	}
	for _, r := range sources {
		ans.Sources = append(ans.Sources, ExplainSource{Kind: r.Kind, Name: r.Name, Scope: r.Scope})
	}
	text := fmt.Sprintf("Card %d has scope %s: %s.", id, ans.Scope, cardReason)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}

// explainSource explains the scope of a path or a URL. The stored fact wins; a source that the
// daemon has not seen gets the live allowlist match (research R9).
//
// @created-by T039
// @spec FR-026
func (s *Server) explainSource(ctx context.Context, st *store.Store, sc scopeResult, in explainInput) (*mcp.CallToolResult, any, error) {
	var root, origin string
	resolved := false
	switch {
	case in.Path != nil && s.resolveSource != nil:
		root, origin, resolved = s.resolveSource(*in.Path)
	case in.URL != nil && s.normalizeOrigin != nil:
		origin = s.normalizeOrigin(*in.URL)
		resolved = origin != ""
	}
	indexed := false
	ans := ExplainAnswer{scopeFields: sc.fields(), Kind: "folder", Scope: scopePersonal, Rule: ruleNoMatch}
	if in.URL != nil {
		// A URL that is not a repository URL stays a personal source that no rule matches.
		ans.Kind = "repo"
	}
	if resolved {
		e, err := st.ExplainScopeSource(ctx, root, origin)
		if err != nil {
			return nil, nil, err
		}
		if origin != "" {
			ans.Kind, ans.Origin = "repo", origin
		}
		if e.Indexed {
			indexed = true
			ans.Kind, ans.Scope, ans.Rule, ans.CheckedAt = e.Kind, e.Scope, e.Reason, e.CheckedAt
			if e.Origin != "" {
				ans.Origin = e.Origin
			}
		} else if err := s.liveMatch(ctx, st, &ans, origin); err != nil {
			return nil, nil, err
		}
	}
	if ans.Scope != scopeTeam {
		ans.Scope = scopePersonal
	}
	if ans.Scope == scopePersonal && sc.Effective == scopeTeam {
		return hiddenResult(sc.Effective)
	}
	ans.Indexed = &indexed
	text := fmt.Sprintf("Source has scope %s (rule: %s).", ans.Scope, ans.Rule)
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}

// liveMatch sets the scope and the rule of a source that the daemon has not seen from the
// allowlist matcher. A missing matcher or an allowlist that is not usable gives personal
// (fail closed).
//
// @created-by T039
// @spec FR-017
func (s *Server) liveMatch(ctx context.Context, st *store.Store, ans *ExplainAnswer, origin string) error {
	state, err := st.ScopeState(ctx)
	if err != nil {
		return err
	}
	if s.matchAllowlist == nil || !allowlistUsable(state.BundleState) {
		return nil
	}
	scope, rule := s.matchAllowlist(origin)
	if scope == scopeTeam {
		ans.Scope, ans.Rule = scopeTeam, rule
	} else if rule != "" {
		ans.Rule = rule
	}
	return nil
}
