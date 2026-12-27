package api

import (
	"net/http"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// handleQuality serves GET /quality. It reads the card quality report of the
// store, optionally limited by the project and namespace query parameters. An
// unknown project gives 200 with zero counts.
//
// @created-by T019
// @spec FR-001
func (s *Server) handleQuality(w http.ResponseWriter, r *http.Request) {
	if !s.storeOrUnavailable(w) {
		return
	}
	p := newParams(r)
	project, namespace := p.text("project"), p.text("namespace")
	if tooLong(project) || tooLong(namespace) {
		writeError(w, apiproto.CodeTooLarge)
		return
	}
	if hidden, ok := s.hidesAll(w, r); !ok {
		return
	} else if hidden {
		// FR-025: no card titles and no counts of hidden items. The report is empty.
		writeJSON(w, http.StatusOK, qualityReportDTO(store.Report{
			Status: "never", Filter: store.QualityFilter{Project: project, Namespace: namespace},
		}))
		return
	}
	rep, err := s.deps.Store.QualityReport(r.Context(), store.QualityFilter{Project: project, Namespace: namespace})
	if err != nil {
		writeError(w, apiproto.CodeInternal)
		return
	}
	writeJSON(w, http.StatusOK, qualityReportDTO(rep))
}

// handleQualityRebuild serves POST /quality/rebuild. It queues one build and
// answers 202 at once.
//
// @created-by T019
// @spec FR-001
func (s *Server) handleQualityRebuild(w http.ResponseWriter, _ *http.Request) {
	if s.deps.Quality == nil {
		writeError(w, apiproto.CodeUnavailable)
		return
	}
	s.deps.Quality.RequestRebuild()
	writeJSON(w, http.StatusAccepted, apiproto.QualityRebuildAnswer{Queued: true})
}

// qualityReportDTO maps the store report to the wire type. The lists and the
// origin map are never nil, so the JSON has [] and {} and not null.
//
// @created-by T019
// @spec FR-001
func qualityReportDTO(r store.Report) apiproto.QualityReport {
	out := apiproto.QualityReport{
		Status:     r.Status,
		Filter:     apiproto.QualityFilter{Project: r.Filter.Project, Namespace: r.Filter.Namespace},
		Total:      r.Total,
		NotChecked: r.NotChecked,
		Thin:       r.Thin,
		DupGroups:  r.DupGroups,
		DupCards:   r.DupCards,
		Unused:     r.Unused,
		Useful:     r.Useful,
		Wrong:      r.Wrong,
		UnusedDays: r.UnusedDays,
		ByOrigin:   make(map[string]apiproto.QualityCounts, len(r.ByOrigin)),
		Worst:      make([]apiproto.QualityWorstCard, 0, len(r.Worst)),
		Groups:     make([]apiproto.QualityDupGroup, 0, len(r.Groups)),
	}
	if r.BuiltAt != nil {
		out.BuiltAt = &apiproto.Time{Time: *r.BuiltAt}
	}
	for k, c := range r.ByOrigin {
		out.ByOrigin[k] = apiproto.QualityCounts{Total: c.Total, Thin: c.Thin, DupCards: c.DupCards, Unused: c.Unused, Wrong: c.Wrong}
	}
	for _, c := range r.Worst {
		reasons := c.Reasons
		if reasons == nil {
			reasons = []string{}
		}
		out.Worst = append(out.Worst, apiproto.QualityWorstCard{
			ID: c.ID, Title: c.Title, Project: c.Project, Type: c.Type, Date: apiproto.Time{Time: c.Date},
			Origin: c.Origin, Reasons: reasons, Useful: c.Useful, Wrong: c.Wrong,
		})
	}
	for _, g := range r.Groups {
		cards := make([]apiproto.QualityDupCard, 0, len(g.Cards))
		for _, c := range g.Cards {
			cards = append(cards, apiproto.QualityDupCard{
				ID: c.ID, Title: c.Title, Project: c.Project, Type: c.Type,
				Date: apiproto.Time{Time: c.Date}, Supersedes: c.Supersedes,
			})
		}
		out.Groups = append(out.Groups, apiproto.QualityDupGroup{Group: g.Group, Score: g.Score, Cards: cards})
	}
	return out
}
