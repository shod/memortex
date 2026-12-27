package panel

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// qualityOrigins are the rows of the table "By origin", in this order. A row
// with no cards still shows, so the table keeps its shape.
var qualityOrigins = []string{"llm", "own", "imported"}

// qualityData is the view model of the quality page (contracts/ui.md).
//
// @created-by T046
// @spec FR-091
type qualityData struct {
	Report   apiproto.QualityReport
	Project  string
	Projects []string
	// Namespace is the namespace filter. The page keeps it in the URL.
	Namespace string
	// PartURL is the address of the live part, with the filter.
	PartURL string
	// Query is the filter as a query string ("" or "?project=...").
	Query string
	// Built is the text of the header line: "Built 2 hours ago" or "Not built yet".
	Built string
	// ThinPct is the share of thin cards in percent, rounded like the store does.
	ThinPct int
	// Origins are the rows of the table "By origin".
	Origins []qualityOriginRow
	// Unavailable is true when the daemon is down and nothing is cached: the
	// page shows no report facts and no "Rebuild now".
	Unavailable bool
	// Notice is the result of the last "Rebuild now": "failed" or "".
	Notice string
}

// qualityOriginRow is one row of the table "By origin".
//
// @created-by T046
type qualityOriginRow struct {
	Name string
	apiproto.QualityCounts
}

// qualityPage is what the quality template gets: the view and the view model.
//
// @created-by T046
type qualityPage struct {
	PageView
	Data qualityData
}

// relativeTime shows how long ago t was, as a short English phrase.
//
// @created-by T046
func relativeTime(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute") + " ago"
	case d < 48*time.Hour:
		return plural(int(d/time.Hour), "hour") + " ago"
	}
	return plural(int(d/(24*time.Hour)), "day") + " ago"
}

// plural writes "1 hour" or "3 hours".
func plural(n int, word string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// qualityQuery builds the query string of the filter.
func qualityQuery(project, namespace string) string {
	q := url.Values{}
	if project != "" {
		q.Set("project", project)
	}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// qualityView reads the report and, for a full page, the project list.
//
// @created-by T046
// @spec FR-091
func (v *views) qualityView(ctx context.Context, project, namespace string, withProjects bool) PageView {
	key := "quality?" + url.Values{
		"project": {project}, "namespace": {namespace}, "projects": {fmt.Sprint(withProjects)},
	}.Encode()
	return loadView(v, key, func() (qualityData, error) {
		rep, err := v.be.Quality(ctx, apiproto.QualityFilter{Project: project, Namespace: namespace})
		if err != nil {
			return qualityData{}, err
		}
		q := qualityQuery(project, namespace)
		d := qualityData{
			Report: rep, Project: project, Namespace: namespace, Query: q,
			PartURL: "/parts/quality" + q, Built: "Not built yet",
		}
		if rep.BuiltAt != nil && rep.Status != "never" {
			d.Built = "Built " + relativeTime(rep.BuiltAt.Time, v.now())
		}
		if rep.Total > 0 {
			d.ThinPct = int(math.Round(float64(rep.Thin) * 100 / float64(rep.Total)))
		}
		for _, name := range qualityOrigins {
			d.Origins = append(d.Origins, qualityOriginRow{Name: name, QualityCounts: rep.ByOrigin[name]})
		}
		if withProjects {
			list, _ := v.projectList(ctx)
			d.Projects = projectsFrom(list, nil, project)
		}
		return d, nil
	})
}

// qualityDataOf takes the data of a view. A view without data (the daemon is
// down and nothing is cached) still keeps the filter and the part address.
//
// @created-by T046
func qualityDataOf(pv PageView, project, namespace string) qualityData {
	d, _ := pv.Data.(qualityData)
	if d.PartURL == "" {
		q := qualityQuery(project, namespace)
		d = qualityData{Project: project, Namespace: namespace, Query: q, PartURL: "/parts/quality" + q, Unavailable: true}
	}
	return d
}

// qualityHandler serves the quality page "GET /quality".
//
// @created-by T046
// @spec FR-091
func qualityHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		project, namespace := q.Get("project"), q.Get("namespace")
		pv := vs.qualityView(r.Context(), project, namespace, true)
		d := qualityDataOf(pv, project, namespace)
		if q.Get("rebuild") == "failed" {
			d.Notice = "failed"
		}
		rend.render(w, "quality.html", Page{
			Title: "Quality", Active: "quality", Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: qualityPage{pv, d},
		})
	}
}

// qualityPart renders the live part "quality".
//
// @created-by T046
// @spec FR-091
func qualityPart(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	q := r.URL.Query()
	project, namespace := q.Get("project"), q.Get("namespace")
	pv := vs.qualityView(r.Context(), project, namespace, false)
	rend.renderPart(w, "quality.html", "quality", qualityPage{pv, qualityDataOf(pv, project, namespace)})
}

// qualityRebuildHandler serves "POST /quality/rebuild": it asks the daemon
// for a new report and answers 303 to the page, with the filter kept (PRG).
//
// @created-by T046
// @spec FR-091
func qualityRebuildHandler(vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		target := "/quality" + qualityQuery(r.PostFormValue("project"), r.PostFormValue("namespace"))
		if _, err := vs.be.RebuildQuality(r.Context()); err != nil {
			sep := "?"
			if target != "/quality" {
				sep = "&"
			}
			target += sep + "rebuild=failed"
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

// qualityRoutes registers the quality page "GET /quality" and the action
// "POST /quality/rebuild". The live part "quality" is served by partsHandler.
//
// @created-by T045
// @modified-by T046
// @spec FR-091
func qualityRoutes(mux *http.ServeMux, rend *renderer, vs *views) {
	mux.HandleFunc("GET /quality", qualityHandler(rend, vs))
	mux.HandleFunc("POST /quality/rebuild", qualityRebuildHandler(vs))
}
