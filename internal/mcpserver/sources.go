package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// Limits and texts of list_sources.
const (
	sourcesDefaultLimit = 50
	sourcesMaxLimit     = 200
	sourcesDescription  = "List the sources (repositories and folders) of the memory with their scope and the " +
		"rule that gave it, team sources first. Use it to see which sources are team and which are personal. " +
		scopeDescription
)

// sourcesInput is the argument set of the list_sources tool.
//
// @created-by T039
// @spec FR-028
type sourcesInput struct {
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
	Kind  string `json:"kind,omitempty" jsonschema:"repo or folder; default both"`
	Limit *int   `json:"limit,omitempty" jsonschema:"number of sources, 1-200; default 50"`
}

// SourceItem is one source row of the list_sources reply.
//
// @created-by T039
// @spec FR-028
type SourceItem struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	Rule      string `json:"rule"`
	Items     int    `json:"items"`
	Cards     int    `json:"cards"`
	CheckedAt string `json:"checked_at,omitempty"`
}

// AllowlistInfo is the allowlist block of the list_sources reply.
//
// @created-by T039
// @spec FR-028
type AllowlistInfo struct {
	State        string `json:"state"`
	LastOKReadAt string `json:"last_ok_read_at,omitempty"`
}

// SourcesAnswer is the list_sources reply.
//
// @created-by T039
// @spec FR-028
type SourcesAnswer struct {
	scopeFields
	Sources   []SourceItem  `json:"sources"`
	Total     int           `json:"total"`
	Truncated bool          `json:"truncated"`
	Allowlist AllowlistInfo `json:"allowlist"`
}

// sourcesTool is the body of the list_sources tool. Sources outside the effective scope appear
// neither in the rows nor in the total (FR-028).
//
// @created-by T039
// @spec FR-028
func (s *Server) sourcesTool(ctx context.Context, st *store.Store, in sourcesInput) (*mcp.CallToolResult, any, error) {
	limit := sourcesDefaultLimit
	if in.Limit != nil {
		if *in.Limit < 1 || *in.Limit > sourcesMaxLimit {
			return nil, nil, userError("invalid limit: must be 1-200")
		}
		limit = *in.Limit
	}
	if in.Kind != "" && in.Kind != "repo" && in.Kind != "folder" {
		return nil, nil, userError("invalid kind: must be repo or folder")
	}
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	state, err := st.ScopeState(ctx)
	if err != nil {
		return nil, nil, err
	}
	ans := SourcesAnswer{scopeFields: sc.fields(), Sources: []SourceItem{}, Allowlist: AllowlistInfo{State: state.BundleState}}
	if state.LastOKReadAt != nil {
		ans.Allowlist.LastOKReadAt = state.LastOKReadAt.UTC().Format("2006-01-02T15:04:05Z")
	}
	if !sc.HideAll {
		list, err := st.ListScopeSources(ctx, sc.Effective, in.Kind, limit)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range list.Sources {
			ans.Sources = append(ans.Sources, SourceItem{
				Kind: r.Kind, Name: r.Name, Scope: r.Scope, Rule: r.Rule,
				Items: r.Items, Cards: r.Cards, CheckedAt: r.CheckedAt,
			})
		}
		ans.Total = list.Total
		ans.Truncated = list.Total > len(ans.Sources)
	}
	text := fmt.Sprintf("%d sources (%d shown).", ans.Total, len(ans.Sources))
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}
