package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// Limits of the find_similar_features tool (contracts/mcp-tools.md).
const (
	similarDefaultLimit = 7
	similarMaxLimit     = 20
	similarOverfetch    = 3
)

// similarTypes are the card types find_similar_features looks at.
var similarTypes = []string{"task", "error_fix", "decision", "run", "outcome"}

// unknownProjectSlugs is the most slugs the unknown-project error names.
const unknownProjectSlugs = 5

// projectSummaryInput is the argument set of the get_project_summary tool.
//
// @created-by T018
type projectSummaryInput struct {
	Project string `json:"project" jsonschema:"project slug, case-insensitive"`
	// Scope is the common scope argument (T012).
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// getProjectSummaryTool is the body of the get_project_summary tool: one project
// in depth. "Now" comes from the server clock.
//
// @created-by T018
// @modified-by T012
// @spec FR-010
// @spec FR-011
// @spec FR-012
// @spec FR-016
func (s *Server) getProjectSummaryTool(ctx context.Context, st *store.Store, in projectSummaryInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no project is known (FR-025, T032).
		return nil, nil, userError(fmt.Sprintf("unknown project %q; no projects yet", in.Project))
	}
	slug := strings.TrimSpace(in.Project)
	p, err := st.ProjectBySlugFold(ctx, sc.Effective, slug)
	if err == nil && p.Namespace != defaultNamespace {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, s.unknownProjectError(ctx, st, sc.Effective, in.Project)
	}
	if err != nil {
		return nil, nil, err
	}
	row, err := st.ProjectSummary(ctx, defaultNamespace, sc.Effective, p.ID, s.now())
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, s.unknownProjectError(ctx, st, sc.Effective, in.Project)
	}
	if err != nil {
		return nil, nil, err
	}
	ans := ProjectSummaryAnswer{
		scopeFields:  sc.fields(),
		Project:      ProjectRef{Slug: row.Project.Slug, Name: row.Project.Name, Path: row.Project.LocalPath},
		Cards:        row.Cards,
		Technologies: row.Technologies,
		Agreements:   toShortCards(row.Agreements),
		LatestWork:   toShortCards(row.LatestWork),
	}
	if ans.Technologies == nil {
		ans.Technologies = []string{}
	}
	if row.Cards > 0 {
		ans.FirstActivity = row.FirstActivity.UTC().Format(time.DateOnly)
		ans.LastActivity = row.LastActivity.UTC().Format(time.DateOnly)
	}
	if row.LastKnown != nil {
		c := toShortCard(*row.LastKnown)
		ans.LastKnown = &c
	}
	if err := addSummaryMarks(ctx, st, sc.Effective, &ans); err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatProjectSummaryText(ans), sc.Effective)}},
	}, ans, nil
}

// addSummaryMarks sets the marks of all cards of a project summary with one LinkMarks call.
//
// @created-by T022
// @modified-by T012
// @spec FR-009
func addSummaryMarks(ctx context.Context, st *store.Store, scope string, ans *ProjectSummaryAnswer) error {
	ptrs := make([]*ShortCard, 0, len(ans.Agreements)+len(ans.LatestWork)+1)
	for i := range ans.Agreements {
		ptrs = append(ptrs, &ans.Agreements[i])
	}
	for i := range ans.LatestWork {
		ptrs = append(ptrs, &ans.LatestWork[i])
	}
	if ans.LastKnown != nil {
		ptrs = append(ptrs, ans.LastKnown)
	}
	return setMarksOf(ctx, st, scope, ptrs)
}

// setMarksOf sets the marks of the cards with one LinkMarks call and the feedback marks with
// one FeedbackMarksFor call.
//
// @created-by T022
// @modified-by T037, T012
func setMarksOf(ctx context.Context, st *store.Store, scope string, cards []*ShortCard) error {
	ids := make([]int64, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	marks, err := st.LinkMarks(ctx, scope, ids)
	if err != nil {
		return err
	}
	fb, err := st.FeedbackMarksFor(ctx, ids)
	if err != nil {
		return err
	}
	for _, c := range cards {
		c.setMarks(marks[c.ID])
		c.setFeedback(fb[c.ID])
	}
	return nil
}

// unknownProjectError builds the userError for a slug that matches no project.
// It names up to five known slugs, the closest first. Only projects with a card in the scope
// are named, so the error does not leak the name of a hidden project (FR-016).
//
// @created-by T018
// @modified-by T012
// @spec FR-012
// @spec FR-016
func (s *Server) unknownProjectError(ctx context.Context, st *store.Store, scope, input string) error {
	projects, err := st.ListProjectsInScope(ctx, scope)
	if err != nil {
		return err
	}
	slugs := make([]string, 0, len(projects))
	for _, p := range projects {
		if p.Namespace == defaultNamespace {
			slugs = append(slugs, p.Slug)
		}
	}
	known := "no projects yet"
	if len(slugs) > 0 {
		known = "known projects: " + strings.Join(closestSlugs(input, slugs, unknownProjectSlugs), ", ")
	}
	return userError(fmt.Sprintf("unknown project %q; %s", input, known))
}

// toShortCards converts store rows to short cards. The result is never nil.
//
// @created-by T018
func toShortCards(rows []store.ShortCardRow) []ShortCard {
	out := make([]ShortCard, 0, len(rows))
	for _, r := range rows {
		out = append(out, toShortCard(r))
	}
	return out
}

// findSimilarTool is the body of the find_similar_features tool: ranked search
// over work cards of other projects, grouped by project. The explicit
// exclude_project wins; an empty one means the current project.
//
// @created-by T020
// @modified-by T012
// @spec FR-030
// @spec FR-031
// @spec FR-032
// @spec FR-033
func (s *Server) findSimilarTool(ctx context.Context, st *store.Store, in similarInput) (*mcp.CallToolResult, any, error) {
	query, err := checkQuery(in.Query)
	if err != nil {
		return nil, nil, err
	}
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	limit := similarDefaultLimit
	if in.Limit != nil {
		limit = *in.Limit
		if limit < minLimit || limit > similarMaxLimit {
			return nil, nil, userError("invalid limit: must be 1-20")
		}
	}
	excluded := strings.TrimSpace(in.ExcludeProject)
	if excluded == "" {
		excluded = s.curProject
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no card (FR-025, T032).
		ans := SimilarAnswer{scopeFields: sc.fields(), Query: query, Excluded: excluded, Groups: []ProjectGroup{}}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatSimilarText(ans), sc.Effective)}},
		}, ans, nil
	}
	results, err := search.New(st).Search(ctx, search.Query{
		Text:           query,
		Namespace:      defaultNamespace,
		Scope:          sc.Effective,
		Types:          similarTypes,
		ExcludeProject: excluded,
		Limit:          limit * similarOverfetch,
	})
	if err != nil {
		return nil, nil, err
	}
	// Cards with no project cannot be grouped by project (FR-030, FR-033), so
	// drop them here; the limit then counts only the kept cards.
	kept := make([]search.Result, 0, len(results))
	for _, r := range results {
		if r.Project != "" {
			kept = append(kept, r)
		}
	}
	if len(kept) > limit {
		kept = kept[:limit]
	}
	ans := SimilarAnswer{scopeFields: sc.fields(), Query: query, Excluded: excluded, Groups: []ProjectGroup{}}
	index := map[string]int{}
	for _, r := range kept {
		c := toShortCard(store.ShortCardRow{
			ID: r.CardID, Title: r.Title, Summary: r.Summary,
			Type: r.Type, Project: r.Project, OccurredAt: r.OccurredAt, Scope: r.Scope,
		})
		i, ok := index[r.Project]
		if !ok {
			i = len(ans.Groups)
			index[r.Project] = i
			ans.Groups = append(ans.Groups, ProjectGroup{Project: r.Project})
		}
		ans.Groups[i].Cards = append(ans.Groups[i].Cards, c)
	}
	var ptrs []*ShortCard
	for gi := range ans.Groups {
		for ci := range ans.Groups[gi].Cards {
			ptrs = append(ptrs, &ans.Groups[gi].Cards[ci])
		}
	}
	if err := setMarksOf(ctx, st, sc.Effective, ptrs); err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatSimilarText(ans), sc.Effective)}},
	}, ans, nil
}

// Limits of the get_decisions tool (contracts/mcp-tools.md).
const (
	decisionsDefaultLimit = 7
	decisionsFetchRows    = 2000
	maxModuleRunes        = 100
)

// decisionsInput is the argument set of the get_decisions tool.
//
// @created-by T027
type decisionsInput struct {
	Project string `json:"project" jsonschema:"project slug, case-insensitive"`
	Module  string `json:"module,omitempty" jsonschema:"module name, 1-100 characters; whole-word match"`
	Limit   *int   `json:"limit,omitempty" jsonschema:"number of decisions, 1-50"`
	// Scope is the common scope argument (T012).
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
}

// getDecisionsTool is the body of the get_decisions tool: the decisions of a
// project (or one module), newest first, with reasons and rejected options.
//
// @created-by T027
// @modified-by T012
// @spec FR-020
// @spec FR-021
// @spec FR-022
func (s *Server) getDecisionsTool(ctx context.Context, st *store.Store, in decisionsInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no decision (FR-025, T032).
		if _, err := checkLimit(in.Limit, decisionsDefaultLimit); err != nil {
			return nil, nil, err
		}
		ans := DecisionsAnswer{
			scopeFields: sc.fields(), Project: strings.TrimSpace(in.Project),
			Module: strings.TrimSpace(in.Module), Items: []DecisionItem{},
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatDecisionsText(ans), sc.Effective)}},
		}, ans, nil
	}
	in.Scope = sc.Effective
	ans, text, err := s.Decisions(ctx, DecisionsArgs(in))
	if err != nil {
		return nil, nil, err
	}
	ans.scopeFields = sc.fields()
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}

// decisionMatchesModule reports whether a decision row names the module as a
// whole word in its title, keywords, entity names or atom text. The atom
// texts come with the row, so no per-card query is needed.
//
// @created-by T027
// @spec FR-022
func decisionMatchesModule(module string, r store.DecisionRow) bool {
	fields := append([]string{r.Title, r.Keywords, r.Text}, r.Entities...)
	fields = append(fields, r.AtomTexts...)
	return matchesModule(module, fields...)
}

// sourceLabel maps a source kind to the label of a decision item: claude_code
// becomes "session", any other kind stays as it is.
//
// @created-by T024
// @modified-by T027
// @spec FR-021
func sourceLabel(kind string) string {
	if kind == "claude_code" {
		return "session"
	}
	return kind
}
