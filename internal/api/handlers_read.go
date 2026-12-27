package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shod/memortex/internal/queue"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// personalNamespace is the card namespace every read endpoint serves.
const personalNamespace = "personal"

// handleStatus answers GET /status from the StatusSource of the daemon.
//
// A source error becomes 503 "unavailable" with the fixed message; the error
// text is never sent to the client.
//
// @created-by T014
// @spec FR-010
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if s.deps.Status == nil {
		writeErrorStatus(w, apiproto.StatusFor(apiproto.CodeUnavailable), apiproto.CodeUnavailable)
		return
	}
	st, err := s.deps.Status.Status(r.Context())
	if err != nil {
		writeErrorStatus(w, apiproto.StatusFor(apiproto.CodeUnavailable), apiproto.CodeUnavailable)
		return
	}
	// Send "warnings": [] and not null when there are no warnings.
	if st.Warnings == nil {
		st.Warnings = []apiproto.WarningDTO{}
	}
	writeJSON(w, http.StatusOK, st)
}

// fullCardRelated is how many related cards /cards/{id} shows (as get_card does).
const fullCardRelated = 5

// shortCard converts a store row to the wire type.
func shortCard(r store.ShortCardRow) apiproto.ShortCard {
	return apiproto.ShortCard{
		ID: r.ID, Title: r.Title, Summary: r.Summary, Type: r.Type,
		Project: r.Project, Date: apiproto.Time{Time: r.OccurredAt},
	}
}

// storeOrUnavailable answers 503 and reports false when no store is injected.
func (s *Server) storeOrUnavailable(w http.ResponseWriter) bool {
	if s.deps.Store == nil {
		writeError(w, apiproto.CodeUnavailable)
		return false
	}
	return true
}

// writeStoreError maps a store error to an answer: ErrNotFound is 404, a write to a
// card of another instance is 409 foreign_card with the ForeignCardError message
// (it holds only the instance name), any other error is a 500 with the fixed
// message (the error text is not sent).
//
// @modified-by T040
// @spec FR-016
func writeStoreError(w http.ResponseWriter, err error) {
	var fe *store.ForeignCardError
	if errors.As(err, &fe) {
		writeJSON(w, apiproto.StatusFor(apiproto.CodeForeignCard), apiproto.ErrorBody{Error: apiproto.APIError{
			Code:    apiproto.CodeForeignCard,
			Message: fe.Error(),
		}})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, apiproto.CodeNotFound)
		return
	}
	writeError(w, apiproto.CodeInternal)
}

// hidesAll reports whether the read endpoints hide every item: the instance is in team-only mode
// and the allowlist state is not ok. A missing allowlist counts as not ok (FR-025). It writes a
// 500 answer and returns false and ok=false when the state cannot be read (fail closed).
//
// @created-by T032
// @spec FR-025
func (s *Server) hidesAll(w http.ResponseWriter, r *http.Request) (hidden, ok bool) {
	if !s.teamOnly {
		return false, true
	}
	state, err := s.deps.Store.ScopeState(r.Context())
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return false, false
	}
	return state.BundleState != "ok", true
}

// handleSearch answers GET /search through the ranked search of feature 006.
//
// @created-by T021
// @spec FR-011, FR-012, FR-019, FR-024
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	p := newParams(r)
	text := p.text("q")
	if tooLong(text) {
		writeError(w, apiproto.CodeTooLarge)
		return
	}
	if text == "" {
		p.fail("q", "is required")
	}
	typ := p.cardType()
	from, to := p.period()
	// Limit 0 lets the search read the setting search.top_k.
	limit := p.limit(0, maxSearchLimit)
	if len(p.problems) > 0 {
		writeError(w, apiproto.CodeBadRequest, p.problems...)
		return
	}

	hidden, ok := s.hidesAll(w, r)
	if !ok {
		return
	}
	if hidden {
		writeJSON(w, http.StatusOK, apiproto.SearchAnswer{Query: text, Hits: []apiproto.SearchHit{}})
		return
	}
	res, err := search.New(s.deps.Store).Search(r.Context(), search.Query{
		Text: text, Namespace: personalNamespace, Project: p.text("project"),
		Type: typ, From: from, To: to, Limit: limit,
	})
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	ids := make([]int64, 0, len(res))
	for _, h := range res {
		ids = append(ids, h.CardID)
	}
	marks, err := s.deps.Store.LinkMarks(r.Context(), "", ids)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	fb, err := s.deps.Store.FeedbackMarksFor(r.Context(), ids)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	hits := make([]apiproto.SearchHit, 0, len(res))
	for _, h := range res {
		hits = append(hits, apiproto.SearchHit{
			ShortCard: apiproto.ShortCard{
				ID: h.CardID, Title: h.Title, Summary: h.Summary, Type: h.Type,
				Project: h.Project, Date: apiproto.Time{Time: h.OccurredAt},
				Feedback: apiFeedback(fb[h.CardID]),
				Path:     h.Path, Section: h.Section, StaleSince: staleSinceText(h.StaleSince),
			},
			Score: h.Score, BM25: h.BM25, AgeDays: h.AgeDays,
			SupersededBy: marks[h.CardID].SupersededBy, ConflictsWith: marks[h.CardID].ConflictsWith,
			Source: h.SourceName,
		})
	}
	writeJSON(w, http.StatusOK, apiproto.SearchAnswer{Query: text, Hits: hits})
}

// handleCards answers GET /cards: one page of cards, newest first.
//
// @created-by T021
// @spec FR-013, FR-019, FR-024
func (s *Server) handleCards(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	p := newParams(r)
	typ := p.cardType()
	from, to := p.period()
	limit := p.limit(defaultCardsLimit, maxCardsLimit)
	after := p.cursor()
	if len(p.problems) > 0 {
		writeError(w, apiproto.CodeBadRequest, p.problems...)
		return
	}

	hidden, ok := s.hidesAll(w, r)
	if !ok {
		return
	}
	if hidden {
		writeJSON(w, http.StatusOK, apiproto.CardPage{Cards: []apiproto.ShortCard{}})
		return
	}
	rows, next, err := s.deps.Store.CardPage(r.Context(), store.CardPageQuery{
		Namespace: personalNamespace, Project: p.text("project"), Type: typ,
		From: from, To: to, Limit: limit, After: after,
	})
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	fb, err := s.deps.Store.FeedbackMarksFor(r.Context(), ids)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	page := apiproto.CardPage{Cards: make([]apiproto.ShortCard, 0, len(rows))}
	for _, row := range rows {
		c := shortCard(row)
		c.Feedback = apiFeedback(fb[row.ID])
		page.Cards = append(page.Cards, c)
	}
	if next != nil {
		page.NextCursor = encodeCursor(*next)
	}
	writeJSON(w, http.StatusOK, page)
}

// handleCard answers GET /cards/{id} with the full card.
//
// @created-by T021
// @spec FR-014
// @spec FR-019
func (s *Server) handleCard(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	id, ok := positiveID(r.PathValue("id"))
	if !ok {
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "id", Problem: "must be a positive integer"})
		return
	}
	if hidden, ok := s.hidesAll(w, r); !ok {
		return
	} else if hidden {
		writeError(w, apiproto.CodeNotFound)
		return
	}
	d, err := s.deps.Store.CardDetail(r.Context(), "", id, fullCardRelated)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	marks, err := s.deps.Store.LinkMarks(r.Context(), "", []int64{id})
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	fbIDs := []int64{id}
	for _, rel := range d.Related {
		fbIDs = append(fbIDs, rel.ID)
	}
	fb, err := s.deps.Store.FeedbackMarksFor(r.Context(), fbIDs)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	md, err := s.deps.Store.MarkdownFieldsByID(r.Context(), []int64{id})
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	card := apiproto.FullCard{
		ShortCard: apiproto.ShortCard{
			ID: d.Card.ID, Title: d.Card.Title, Summary: d.Card.Summary, Type: d.Card.Type,
			Project: d.Project, Date: apiproto.Time{Time: d.Card.OccurredAt},
			Feedback: apiFeedback(fb[id]),
			Path:     md[id].Path, Section: md[id].Section, StaleSince: staleSinceText(md[id].StaleAt),
		},
		Atoms:      decodeAtoms(d.Card.AtomsJSON),
		Keywords:   splitKeywords(d.Card.Keywords),
		Importance: d.Card.Importance,
		Pinned:     d.Card.Pinned,
		Entities:   make([]apiproto.EntityRef, 0, len(d.Entities)),
		Related:    make([]apiproto.ShortCard, 0, len(d.Related)),
		Source: apiproto.CardSource{
			Name: d.Source.SourceName, RecordKind: d.Source.RecordKind, ExternalID: d.Source.RecordID,
			RecordTitle: d.Source.RecordTitle, PathOrURL: d.Source.Location,
		},
		Origin:        apiproto.CardOrigin{ID: d.Origin.ID, Name: d.Origin.Name, Own: d.Origin.Own},
		SupersededBy:  marks[id].SupersededBy,
		ConflictsWith: marks[id].ConflictsWith,
		Frontmatter:   d.Frontmatter,
	}
	for _, e := range d.Entities {
		card.Entities = append(card.Entities, apiproto.EntityRef{Kind: e.Kind, Name: entityLabel(e)})
	}
	for _, rel := range d.Related {
		c := shortCard(rel)
		c.Feedback = apiFeedback(fb[rel.ID])
		card.Related = append(card.Related, c)
	}
	writeJSON(w, http.StatusOK, card)
}

// handleGraph answers GET /graph: a card, its entities and its linked cards.
//
// @created-by T021
// @spec FR-015
// @spec FR-019
func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	id, ok := positiveID(r.URL.Query().Get("card"))
	if !ok {
		writeError(w, apiproto.CodeBadRequest, apiproto.FieldProblem{Name: "card", Problem: "must be a positive integer"})
		return
	}
	if hidden, ok := s.hidesAll(w, r); !ok {
		return
	} else if hidden {
		writeError(w, apiproto.CodeNotFound)
		return
	}
	g, err := s.deps.Store.CardGraph(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	center := cardNodeID(g.Card.ID)
	out := apiproto.Graph{
		Nodes: []apiproto.GraphNode{cardNode(g.Card)},
		Edges: []apiproto.GraphEdge{},
	}
	for _, e := range g.Entities {
		nid := "entity:" + strconv.FormatInt(e.ID, 10)
		out.Nodes = append(out.Nodes, apiproto.GraphNode{ID: nid, Kind: apiproto.NodeEntity, Label: entityLabel(e), Type: e.Kind})
		out.Edges = append(out.Edges, apiproto.GraphEdge{From: center, To: nid, Kind: apiproto.EdgeMentions})
	}
	seen := map[int64]bool{g.Card.ID: true}
	for _, l := range g.Linked {
		if !seen[l.ID] {
			seen[l.ID] = true
			out.Nodes = append(out.Nodes, cardNode(l.ShortCardRow))
		}
		out.Edges = append(out.Edges, apiproto.GraphEdge{From: center, To: cardNodeID(l.ID), Kind: l.Kind})
	}
	writeJSON(w, http.StatusOK, out)
}

// cardNodeID is the graph node id of a card.
func cardNodeID(id int64) string { return "card:" + strconv.FormatInt(id, 10) }

// cardNode is the graph node of a card.
func cardNode(r store.ShortCardRow) apiproto.GraphNode {
	return apiproto.GraphNode{ID: cardNodeID(r.ID), Kind: apiproto.NodeCard, Label: r.Title, Type: r.Type}
}

// entityLabel is the display name of an entity, or its name when none is set.
func entityLabel(e store.Entity) string {
	if e.DisplayName != "" {
		return e.DisplayName
	}
	return e.Name
}

// splitKeywords splits the comma-separated keywords of a card. It never returns nil.
func splitKeywords(raw string) []string {
	out := []string{}
	for _, k := range strings.Split(raw, ",") {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

// Overview endpoint constants.
//
// @created-by T041
const (
	// queueFailedLimit is how many failed segments /queue lists.
	queueFailedLimit = 20
	// costDays is how many budget days /costs lists.
	costDays = 30
)

// clockNow returns the current time of the server clock.
//
// @created-by T041
func (s *Server) clockNow() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// location returns the time zone of the budget days.
//
// @created-by T041
func (s *Server) location() *time.Location {
	if s.loc != nil {
		return s.loc
	}
	return time.Local
}

// handleSources answers GET /sources: every source with its last sync and warnings.
// A source of an off kind is marked and shows no failed state, and the answer lists
// the stored counts of each off kind.
//
// @created-by T041
// @modified-by T022
// @modified-by T002
// @spec FR-016
// @spec 042-agent-collector-switch/FR-009
// @spec tiny/261207-internal-sources
func (s *Server) handleSources(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	ctx := r.Context()
	sources, err := s.deps.Store.ListSources(ctx)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	runs, err := s.deps.Store.LastSyncRuns(ctx)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	warnings, err := s.deps.Store.ListWarnings(ctx)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	counts, err := s.deps.Store.CollectorCounts(ctx, s.deps.OffKinds)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	writes, err := s.deps.Store.InternalSourceWrites(ctx, s.deps.DerivedKinds...)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	hidden, ok := s.hidesAll(w, r)
	if !ok {
		return
	}
	names := make(map[int64]string, len(sources))
	for _, src := range sources {
		names[src.ID] = src.Name
	}
	bySource := map[int64][]apiproto.WarningDTO{}
	for _, wr := range warnings {
		bySource[wr.SourceID] = append(bySource[wr.SourceID], apiproto.WarningDTO{
			Source: names[wr.SourceID], Kind: wr.Kind, Message: wr.Message,
			RaisedAt: apiproto.Time{Time: wr.RaisedAt},
		})
	}

	list := apiproto.SourceList{Sources: make([]apiproto.Source, 0, len(sources))}
	for _, src := range sources {
		out := apiproto.Source{
			ID: src.ID, Name: src.Name, Kind: src.Kind, Enabled: src.Enabled,
			IntervalS: src.SyncIntervalS, Warnings: []apiproto.WarningDTO{},
		}
		if ws := bySource[src.ID]; ws != nil {
			out.Warnings = ws
		}
		if run, ok := runs[src.ID]; ok {
			info := &apiproto.SyncInfo{
				StartedAt: apiproto.Time{Time: run.StartedAt}, Status: run.Status,
				ItemsNew: run.ItemsNew, SegmentsNew: run.SegmentsNew,
				CardsCreated: run.CardsCreated, ParseErrors: run.ParseErrors, Error: run.Error,
			}
			if run.FinishedAt != nil {
				info.FinishedAt = &apiproto.Time{Time: *run.FinishedAt}
			}
			out.LastSync = info
		}
		if slices.Contains(s.deps.OffKinds, src.Kind) {
			hideOffSource(&out)
		}
		if store.IsInternalSourceOf(src.Kind, src.Name, s.deps.DerivedKinds) {
			out.Internal = true
			if sw, ok := writes[src.ID]; ok && !hidden {
				out.Cards = sw.Cards
				if sw.LastWriteAt != nil {
					out.LastWriteAt = &apiproto.Time{Time: *sw.LastWriteAt}
				}
			}
		}
		list.Sources = append(list.Sources, out)
	}
	for _, c := range counts {
		off := apiproto.CollectorOff(c)
		if hidden {
			off = hideOffCounts(off)
		}
		list.CollectorsOff = append(list.CollectorsOff, off)
	}
	writeJSON(w, http.StatusOK, list)
}

// hideOffCounts leaves only the kind and the number of its sources, which the source list shows
// anyway. It applies when the read endpoints hide every item (fail closed).
//
// @spec FR-025
// @spec 042-agent-collector-switch/FR-009
func hideOffCounts(c apiproto.CollectorOff) apiproto.CollectorOff {
	return apiproto.CollectorOff{Kind: c.Kind, Sources: c.Sources}
}

// hideOffSource marks a source of an off collector and leaves out the fields that
// would show it as failed: the warnings and the status and error of the last sync.
// The times and the counters of the last sync stay. The stored rows do not change.
// It is the rule of the status report (internal/app) for the API type.
//
// @created-by T022
// @spec 042-agent-collector-switch/FR-009
func hideOffSource(s *apiproto.Source) {
	s.DisabledByConfig = true
	s.Warnings = []apiproto.WarningDTO{}
	if s.LastSync != nil {
		s.LastSync.Status = ""
		s.LastSync.Error = ""
	}
}

// handleProjects answers GET /projects: the slugs of the projects that have cards.
// The list is never null; an empty store gives {"projects": []}.
//
// @created-by T006
// @spec FR-001, FR-009
func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	if hidden, ok := s.hidesAll(w, r); !ok {
		return
	} else if hidden {
		writeJSON(w, http.StatusOK, apiproto.ProjectList{Projects: []string{}})
		return
	}
	slugs, err := s.deps.Store.ProjectsWithCards(r.Context(), personalNamespace)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	if slugs == nil {
		slugs = []string{}
	}
	writeJSON(w, http.StatusOK, apiproto.ProjectList{Projects: slugs})
}

// handleQueue answers GET /queue: segment counts and the newest failed segments.
//
// @created-by T041
// @spec FR-017
func (s *Server) handleQueue(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	if hidden, ok := s.hidesAll(w, r); !ok {
		return
	} else if hidden {
		// FR-025: no counts and no item titles of hidden items.
		writeJSON(w, http.StatusOK, apiproto.QueueSummary{Failed: []apiproto.FailedSegment{}})
		return
	}
	sum, err := s.deps.Store.QueueSummary(r.Context(), queueFailedLimit)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	out := apiproto.QueueSummary{
		Counts: apiproto.QueueCounts{
			Open: sum.Counts.Open, Pending: sum.Counts.Pending, Processing: sum.Counts.Processing,
			Carded: sum.Counts.Carded, Skipped: sum.Counts.Skipped, Failed: sum.Counts.Failed,
		},
		Failed: make([]apiproto.FailedSegment, 0, len(sum.Failed)),
	}
	for _, f := range sum.Failed {
		out.Failed = append(out.Failed, apiproto.FailedSegment{
			SegmentID: f.SegmentID, Source: f.Source, ItemTitle: f.ItemTitle,
			Attempts: f.Attempts, LastError: f.LastError, UpdatedAt: apiproto.Time{Time: f.UpdatedAt},
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleCosts answers GET /costs: today, the month so far, 30 days and the limits.
// Days follow queue.BudgetDay in the configured zone.
//
// @created-by T041
// @spec FR-018
// @spec FR-019
func (s *Server) handleCosts(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	ctx := r.Context()
	today := queue.BudgetDay(s.clockNow(), s.location())
	monthStart := today[:len("2006-01")] + "-01"
	sum, err := s.deps.Store.CostSummary(ctx, today, monthStart, costDays)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	limits, err := s.costLimits(ctx)
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	out := apiproto.CostSummary{
		Today:  apiproto.CostDay{Day: sum.Today.Day, USD: sum.Today.USD, Cards: sum.Today.Cards},
		Month:  apiproto.CostMonth{FromDay: sum.Month.FromDay, USD: sum.Month.USD, Cards: sum.Month.Cards},
		Limits: limits,
		Days:   make([]apiproto.CostDay, 0, len(sum.Days)),
	}
	for _, d := range sum.Days {
		out.Days = append(out.Days, apiproto.CostDay{Day: d.Day, USD: d.USD, Cards: d.Cards})
	}
	writeJSON(w, http.StatusOK, out)
}

// costLimits reads the budget limits with queue.ReadLimits, the same parser,
// defaults and ranges as the carder. A missing or invalid value gives the
// default.
//
// @created-by T041
// @modified-by T041
// @spec FR-018
func (s *Server) costLimits(ctx context.Context) (apiproto.CostLimits, error) {
	l, err := queue.ReadLimits(func(key string) (string, bool, error) {
		return s.deps.Store.GetSetting(ctx, key)
	})
	return apiproto.CostLimits{DailyUSD: l.USD, DailyCards: l.Cards}, err
}

// decodeAtoms reads atoms_json. A broken or empty value gives no atoms.
func decodeAtoms(raw string) []apiproto.Atom {
	out := []apiproto.Atom{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var list []apiproto.Atom
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return out
	}
	return append(out, list...)
}

// apiFeedback converts the store counters to the API object; a card without marks gives nil.
//
// @created-by T037
func apiFeedback(m store.FeedbackMarks) *apiproto.Feedback {
	if m.Useful == 0 && m.Wrong == 0 {
		return nil
	}
	return &apiproto.Feedback{Useful: m.Useful, Wrong: m.Wrong, MarkedWrong: m.MarkedWrong}
}

// staleSinceText formats the stale time of a card as UTC RFC 3339. A nil time (an active card)
// gives "", so the JSON field is left out.
//
// @created-by T031
// @spec FR-016
func staleSinceText(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
