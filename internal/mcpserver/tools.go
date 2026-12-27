package mcpserver

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
)

// defaultNamespace is the only namespace the tools read.
const defaultNamespace = "personal"

// About_me window and size limits (contracts/mcp-tools.md).
const (
	aboutMeDays      = 30
	aboutMeProjects  = 10
	aboutMeLatestPer = 3
)

// getCardRelated is the most related cards get_card shows.
const getCardRelated = 5

// getCardRelatedFetch is how many related candidates get_card reads. It is more than
// getCardRelated, so hiding marked cards still leaves up to five (research R9).
const getCardRelatedFetch = 25

// searchTool is the body of the search tool: check the input, run the ranked
// search and answer with short cards as text and as structured content.
//
// @created-by T014
// @modified-by T012
// @spec FR-001
// @spec FR-005
func (s *Server) searchTool(ctx context.Context, st *store.Store, in searchInput) (*mcp.CallToolResult, any, error) {
	query, err := checkQuery(in.Query)
	if err != nil {
		return nil, nil, err
	}
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if err := checkType(in.Type, s.derivedTypes); err != nil {
		return nil, nil, err
	}
	// Limit 0 tells the search package to use the search.top_k setting.
	limit, err := checkLimit(in.Limit, 0)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no item (FR-025, T032).
		ans := SearchAnswer{scopeFields: sc.fields(), Query: query, Cards: []ShortCard{}}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatSearchText(ans), sc.Effective)}},
		}, ans, nil
	}
	results, err := search.New(st).Search(ctx, search.Query{
		Text:         query,
		Namespace:    defaultNamespace,
		Scope:        sc.Effective,
		Project:      in.Project,
		Type:         in.Type,
		Limit:        limit,
		ExcludeStale: in.IncludeStale != nil && !*in.IncludeStale,
	})
	if err != nil {
		return nil, nil, err
	}
	cards := make([]ShortCard, 0, len(results))
	for _, r := range results {
		c := toShortCard(store.ShortCardRow{
			ID: r.CardID, Title: r.Title, Summary: r.Summary,
			Type: r.Type, Project: r.Project, OccurredAt: r.OccurredAt, Scope: r.Scope,
		})
		c.Path, c.Section, c.Source = r.Path, r.Section, r.SourceName
		if r.StaleSince != nil {
			c.StaleSince = staleText(r.StaleSince)
		}
		cards = append(cards, c)
	}
	if err := addMarks(ctx, st, sc.Effective, cards); err != nil {
		return nil, nil, err
	}
	ans := SearchAnswer{scopeFields: sc.fields(), Query: query, Count: len(cards), Cards: cards}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatSearchText(ans), sc.Effective)}},
	}, ans, nil
}

// addMarks sets the marks of the cards with one LinkMarks call and the feedback marks with
// one FeedbackMarksFor call.
//
// @created-by T022
// @modified-by T037, T012
// @spec FR-009
func addMarks(ctx context.Context, st *store.Store, scope string, cards []ShortCard) error {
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
	for i := range cards {
		cards[i].setMarks(marks[cards[i].ID])
		cards[i].setFeedback(fb[cards[i].ID])
	}
	return nil
}

// formatSearchText renders the text block of the search answer.
//
// @created-by T014
// @spec FR-001
func formatSearchText(a SearchAnswer) string {
	if a.Count == 0 {
		return emptySearchText(a.Query)
	}
	lines := make([]string, 0, len(a.Cards))
	for _, c := range a.Cards {
		lines = append(lines, formatShortCard(c))
	}
	return fmt.Sprintf("Found %d cards for %q:\n%s", a.Count, a.Query, strings.Join(lines, "\n"))
}

// aboutMeTool is the body of the about_me tool: the profile cards in order and
// the projects active in the last 30 days.
//
// @created-by T022
// @modified-by T012
// @spec FR-004
// @spec FR-015
func (s *Server) aboutMeTool(ctx context.Context, st *store.Store, in aboutMeInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no profile, no project (FR-025, T032).
		ans := AboutMeAnswer{scopeFields: sc.fields(), Profile: []ProfileEntry{}, Projects: []ActiveProject{}}
		text := ans
		text.EffectiveScope = scopeTeam // no profile hint, as under the scope team
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatAboutMeText(text), sc.Effective)}},
		}, ans, nil
	}
	path := s.profilePath
	if s.profileFn != nil {
		path = s.profileFn(ctx, st)
	}
	// Profile cards are personal, so a scope without personal has no profile entry (FR-015).
	var cards []store.Card
	if sc.Effective != scopeTeam {
		cards, err = st.ProfileCards(ctx)
		if err != nil {
			return nil, nil, err
		}
	}
	since := s.now().AddDate(0, 0, -aboutMeDays)
	rows, err := st.ActiveProjects(ctx, defaultNamespace, sc.Effective, since, aboutMeProjects, aboutMeLatestPer)
	if err != nil {
		return nil, nil, err
	}
	ans := AboutMeAnswer{
		scopeFields: sc.fields(),
		ProfilePath: path,
		Profile:     make([]ProfileEntry, 0, len(cards)),
		Projects:    make([]ActiveProject, 0, len(rows)),
	}
	if sc.Effective == scopeTeam {
		// No profile entry and no profile hint under team (FR-015).
		ans.ProfilePath = ""
	}
	for _, c := range cards {
		ans.Profile = append(ans.Profile, ProfileEntry{ID: c.ID, Title: c.Title, Text: c.Summary})
	}
	for _, r := range rows {
		ap := ActiveProject{
			Slug: r.Slug, Name: r.Name, Cards30d: r.Cards,
			LastDate: r.LastAt.UTC().Format(time.DateOnly),
			Latest:   make([]LatestCard, 0, len(r.Latest)),
		}
		for _, l := range r.Latest {
			ap.Latest = append(ap.Latest, LatestCard{ID: l.ID, Title: l.Title, Scope: l.Scope})
		}
		ans.Projects = append(ans.Projects, ap)
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatAboutMeText(ans), sc.Effective)}},
	}, ans, nil
}

// formatAboutMeText renders the text block of the about_me answer.
//
// @created-by T022
// @modified-by T013
// @spec FR-004
func formatAboutMeText(a AboutMeAnswer) string {
	var b strings.Builder
	switch {
	case a.EffectiveScope == scopeTeam:
		// A team scope has no profile (FR-015): no entry and no hint.
	case len(a.Profile) == 0:
		fmt.Fprintf(&b, "Profile: none. Create %s with \"## \" sections; the daemon reads it within 15 minutes.\n", a.ProfilePath)
	default:
		b.WriteString("Profile:\n")
		for _, e := range a.Profile {
			fmt.Fprintf(&b, "## %s\n%s\n", e.Title, e.Text)
		}
		b.WriteString("\n")
	}
	if len(a.Projects) == 0 {
		b.WriteString("Active projects (last 30 days): none.")
		return b.String()
	}
	b.WriteString("Active projects (last 30 days):")
	for _, p := range a.Projects {
		fmt.Fprintf(&b, "\n- %s (%s): %d cards, last %s", p.Slug, p.Name, p.Cards30d, p.LastDate)
		titles := make([]string, 0, len(p.Latest))
		for _, l := range p.Latest {
			titles = append(titles, fmt.Sprintf("#%d %s", l.ID, l.Title))
		}
		if len(titles) > 0 {
			b.WriteString("\n  " + strings.Join(titles, " · "))
		}
	}
	return b.String()
}

// getCardTool is the body of the get_card tool: one card in full with atoms,
// entities, up to 5 related cards and its source.
//
// @created-by T024
// @modified-by T012
// @spec FR-002
// @spec FR-005
func (s *Server) getCardTool(ctx context.Context, st *store.Store, in getCardInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: every card reads as missing (FR-025, T032).
		if err := checkID(in.ID); err != nil {
			return nil, nil, err
		}
		return nil, nil, userError(fmt.Sprintf("card not found: %d", in.ID))
	}
	card, text, err := s.card(ctx, sc.Effective, in.ID)
	if err != nil {
		return nil, nil, err
	}
	card.scopeFields = sc.fields()
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, card, nil
}

// parseAtoms decodes the atoms of a card. Malformed atoms_json gives an empty
// list; only the card id is logged, never card text.
//
// @created-by T024
// @spec FR-002
func (s *Server) parseAtoms(c store.Card) []Atom {
	atoms, ok := decodeAtoms(c.AtomsJSON)
	if !ok {
		s.log.Warn("mcp get_card: malformed atoms_json", "card_id", c.ID, "error_kind", "json_syntax")
	}
	return atoms
}

// Defaults of the recent tool (contracts/mcp-tools.md).
const (
	recentDefaultDays  = 7
	recentDefaultLimit = 8
)

// recentTool is the body of the recent tool: the newest cards of the last N
// days, optionally of one project.
//
// @created-by T026
// @modified-by T012
// @spec FR-003
func (s *Server) recentTool(ctx context.Context, st *store.Store, in recentInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no card (FR-025, T032).
		days, err := checkDays(in.Days, recentDefaultDays)
		if err != nil {
			return nil, nil, err
		}
		if _, err := checkLimit(in.Limit, recentDefaultLimit); err != nil {
			return nil, nil, err
		}
		ans := RecentAnswer{scopeFields: sc.fields(), Days: days, Project: in.Project, Cards: []ShortCard{}}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatRecentText(ans), sc.Effective)}},
		}, ans, nil
	}
	in.Scope = sc.Effective
	ans, text, err := s.Recent(ctx, RecentArgs(in))
	if err != nil {
		return nil, nil, err
	}
	ans.scopeFields = sc.fields()
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}

// dueInput is the argument set of the list_due tool.
//
// @created-by T016
type dueInput struct {
	Scope string `json:"scope,omitempty" jsonschema:"personal, team or all"`
	Owner string `json:"owner,omitempty" jsonschema:"owner name, 1-200 characters; the match ignores case"`
	Days  *int   `json:"days,omitempty" jsonschema:"window in days, 0-365; default is the [due].days setting (7)"`
	Limit *int   `json:"limit,omitempty" jsonschema:"number of items, 1-100; default 20"`
}

// dueTool is the body of the list_due tool: the due items of the markdown notes.
//
// @created-by T016
// @modified-by T012
// @spec FR-018
func (s *Server) dueTool(ctx context.Context, st *store.Store, in dueInput) (*mcp.CallToolResult, any, error) {
	sc, err := s.resolveScope(ctx, st, in.Scope)
	if err != nil {
		return nil, nil, err
	}
	in.Scope = sc.Effective
	if sc.HideAll {
		// Team-only mode without a valid allowlist: no note, no count (FR-025, T032).
		ans, err := SelectDue(nil, s.due, DueArgs(in), s.now())
		if err != nil {
			return nil, nil, userError(err.Error())
		}
		ans.scopeFields = sc.fields()
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(formatDueText(ans), sc.Effective)}},
		}, ans, nil
	}
	ans, text, err := s.Due(ctx, DueArgs(in))
	if err != nil {
		return nil, nil, err
	}
	ans.scopeFields = sc.fields()
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: withScopeSuffix(text, sc.Effective)}}}, ans, nil
}

// formatRecentText renders the text block of the recent answer.
//
// @created-by T026
// @spec FR-003
func formatRecentText(a RecentAnswer) string {
	if a.Count == 0 {
		return emptyRecentText(a.Days, a.Project)
	}
	lines := make([]string, 0, len(a.Cards))
	for _, c := range a.Cards {
		lines = append(lines, formatShortCard(c))
	}
	return fmt.Sprintf("Newest %d cards in the last %d days%s:\n%s",
		a.Count, a.Days, projectSuffix(a.Project), strings.Join(lines, "\n"))
}
