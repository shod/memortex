package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// DecisionsArgs is the argument set of Server.Decisions, the same as the
// get_decisions tool.
//
// @created-by T018
type DecisionsArgs struct {
	Project string
	Module  string
	Limit   *int
	// Scope is the effective scope of the read: "personal", "team", or "all" or "" for both.
	// The get_decisions tool resolves it before the call (T012).
	Scope string
}

// RecentArgs is the argument set of Server.Recent, the same as the recent tool.
//
// @created-by T018
type RecentArgs struct {
	Project string
	Days    *int
	Limit   *int
	// Scope is the effective scope of the read: "personal", "team", or "all" or "" for both.
	// The recent tool resolves it before the call (T012).
	Scope string
}

// Decisions returns the decisions of a project (or one module), newest first,
// with the text of the get_decisions answer. It opens the store with the
// server opener and returns the same errors as the get_decisions tool.
//
// @created-by T018
// @modified-by T020
// @spec FR-020
// @spec FR-021
// @spec FR-022
func (s *Server) Decisions(ctx context.Context, a DecisionsArgs) (DecisionsAnswer, string, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	limit, err := checkLimit(a.Limit, decisionsDefaultLimit)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	hidden, err := s.hidesAll(ctx, st)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	if hidden {
		// Team-only mode without a valid allowlist: no decision (FR-025).
		ans := DecisionsAnswer{scopeFields: hiddenScopeFields(a.Scope), Project: strings.TrimSpace(a.Project), Module: strings.TrimSpace(a.Module), Items: []DecisionItem{}}
		return ans, formatDecisionsText(ans), nil
	}
	module := strings.TrimSpace(a.Module)
	if a.Module != "" {
		if n := utf8.RuneCountInString(module); n < 1 || n > maxModuleRunes {
			return DecisionsAnswer{}, "", userError("invalid module: must be 1–100 characters")
		}
	}
	p, err := st.ProjectBySlugFold(ctx, a.Scope, strings.TrimSpace(a.Project))
	if err == nil && p.Namespace != defaultNamespace {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		return DecisionsAnswer{}, "", s.unknownProjectError(ctx, st, a.Scope, a.Project)
	}
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	fetch := decisionsFetchRows
	if module == "" {
		fetch = limit
	}
	rows, err := st.DecisionRows(ctx, defaultNamespace, a.Scope, p.ID, fetch)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	ans := DecisionsAnswer{scopeFields: defaultScopeFields(a.Scope), Project: p.Slug, Module: module, Items: []DecisionItem{}}
	for _, r := range rows {
		if len(ans.Items) >= limit {
			break
		}
		if module != "" && !decisionMatchesModule(module, r) {
			continue
		}
		rejected := r.Rejected
		if rejected == nil {
			rejected = []string{}
		}
		ans.Items = append(ans.Items, DecisionItem{
			CardID:   r.ID,
			Date:     r.OccurredAt.UTC().Format(time.DateOnly),
			Project:  p.Slug,
			Text:     r.Text,
			Reason:   r.Reason,
			Rejected: rejected,
			Source:   sourceLabel(r.SourceKind),
			Scope:    r.Scope,
		})
	}
	ids := make([]int64, 0, len(ans.Items))
	for _, it := range ans.Items {
		ids = append(ids, it.CardID)
	}
	marks, err := st.LinkMarks(ctx, a.Scope, ids)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	fb, err := st.FeedbackMarksFor(ctx, ids)
	if err != nil {
		return DecisionsAnswer{}, "", err
	}
	for i := range ans.Items {
		m := marks[ans.Items[i].CardID]
		ans.Items[i].SupersededBy, ans.Items[i].ConflictsWith = m.SupersededBy, m.ConflictsWith
		ans.Items[i].Feedback = feedbackOf(fb[ans.Items[i].CardID])
	}
	return ans, formatDecisionsText(ans), nil
}

// Recent returns the newest cards of the last N days, optionally of one
// project, with the text of the recent answer.
//
// @created-by T018
// @modified-by T020
// @spec FR-021
func (s *Server) Recent(ctx context.Context, a RecentArgs) (RecentAnswer, string, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		return RecentAnswer{}, "", err
	}
	days, err := checkDays(a.Days, recentDefaultDays)
	if err != nil {
		return RecentAnswer{}, "", err
	}
	limit, err := checkLimit(a.Limit, recentDefaultLimit)
	if err != nil {
		return RecentAnswer{}, "", err
	}
	hidden, err := s.hidesAll(ctx, st)
	if err != nil {
		return RecentAnswer{}, "", err
	}
	if hidden {
		// Team-only mode without a valid allowlist: no card (FR-025).
		ans := RecentAnswer{scopeFields: hiddenScopeFields(a.Scope), Days: days, Project: a.Project, Cards: []ShortCard{}}
		return ans, formatRecentText(ans), nil
	}
	since := s.now().Add(-time.Duration(days) * 24 * time.Hour)
	rows, err := st.RecentCards(ctx, defaultNamespace, a.Scope, a.Project, since, limit)
	if err != nil {
		return RecentAnswer{}, "", err
	}
	cards := make([]ShortCard, 0, len(rows))
	for _, r := range rows {
		cards = append(cards, toShortCard(r))
	}
	if err := addMarks(ctx, st, a.Scope, cards); err != nil {
		return RecentAnswer{}, "", err
	}
	ans := RecentAnswer{scopeFields: defaultScopeFields(a.Scope), Days: days, Project: a.Project, Count: len(cards), Cards: cards}
	return ans, formatRecentText(ans), nil
}

// Card returns one card in full with atoms, entities, up to 5 related cards
// and its source, with the text of the get_card answer.
//
// @created-by T018
// @modified-by T020
// @spec FR-021
func (s *Server) Card(ctx context.Context, id int64) (FullCard, string, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		return FullCard{}, "", err
	}
	if err := checkID(id); err != nil {
		return FullCard{}, "", err
	}
	hidden, err := s.hidesAll(ctx, st)
	if err != nil {
		return FullCard{}, "", err
	}
	if hidden {
		// Team-only mode without a valid allowlist: every card reads as missing (FR-025).
		return FullCard{}, "", userError(fmt.Sprintf("card not found: %d", id))
	}
	return s.card(ctx, "", id)
}

// card is Card with an effective scope: a card outside the scope is read as missing, and the
// links to cards outside the scope are left out (T012).
//
// @created-by T012
// @spec FR-013
// @spec FR-014
func (s *Server) card(ctx context.Context, scope string, id int64) (FullCard, string, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		return FullCard{}, "", err
	}
	if err := checkID(id); err != nil {
		return FullCard{}, "", err
	}
	d, err := st.CardDetail(ctx, scope, id, getCardRelatedFetch)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return FullCard{}, "", userError(fmt.Sprintf("card not found: %d", id))
		}
		return FullCard{}, "", err
	}
	md, err := st.MarkdownFieldsByID(ctx, []int64{id})
	if err != nil {
		return FullCard{}, "", err
	}
	card := FullCard{
		scopeFields: defaultScopeFields(scope),
		ShortCard: ShortCard{
			ID: d.Card.ID, Title: d.Card.Title, Summary: d.Card.Summary, Type: d.Card.Type,
			Project: d.Project, Date: d.Card.OccurredAt.UTC().Format(time.DateOnly), Scope: d.Scope,
			Path: md[id].Path, Section: md[id].Section, StaleSince: staleText(md[id].StaleAt),
		},
		Atoms:      s.parseAtoms(d.Card),
		Keywords:   d.Card.Keywords,
		Importance: d.Card.Importance,
		Pinned:     d.Card.Pinned,
		Entities:   make([]EntityRef, 0, len(d.Entities)),
		Related:    make([]ShortCard, 0, len(d.Related)),
		Source: SourceRef{
			Source: d.Source.SourceName, RecordKind: d.Source.RecordKind, RecordID: d.Source.RecordID,
			RecordTitle: d.Source.RecordTitle, Location: d.Source.Location,
		},
		Frontmatter: d.Frontmatter,
	}
	if !d.Origin.Own {
		card.Origin = &CardOrigin{ID: d.Origin.ID, Name: d.Origin.Name}
	}
	for _, e := range d.Entities {
		name := e.DisplayName
		if name == "" {
			name = e.Name
		}
		card.Entities = append(card.Entities, EntityRef{Kind: e.Kind, Name: name})
	}
	// One LinkMarks call covers the card and its related candidates.
	ids := make([]int64, 0, 1+len(d.Related))
	ids = append(ids, id)
	for _, r := range d.Related {
		ids = append(ids, r.ID)
	}
	marks, err := st.LinkMarks(ctx, scope, ids)
	if err != nil {
		return FullCard{}, "", err
	}
	fb, err := st.FeedbackMarksFor(ctx, ids)
	if err != nil {
		return FullCard{}, "", err
	}
	own := marks[id]
	card.setMarks(own)
	card.setFeedback(fb[id])
	for _, r := range d.Related {
		if len(card.Related) >= getCardRelated {
			break
		}
		// A marked card is shown once, in the marks. A card that this card supersedes
		// (this card is the newer one) is hidden too (research R9).
		if slices.Contains(own.SupersededBy, r.ID) || slices.Contains(own.ConflictsWith, r.ID) ||
			slices.Contains(marks[r.ID].SupersededBy, id) {
			continue
		}
		rc := toShortCard(r)
		rc.setFeedback(fb[r.ID])
		card.Related = append(card.Related, rc)
	}
	return card, formatCardText(card), nil
}
