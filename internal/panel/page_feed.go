package panel

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// feedPageLimit is the number of cards of one feed page (research R9).
const feedPageLimit = 20

// feedData is the feed view model (data-model.md, Feed).
//
// @created-by T029
// @spec FR-040, FR-041
type feedData struct {
	Project  string
	Projects []string
	// Days are the cards of the page grouped by local day, newest first.
	Days []dayGroup
	// Continue is the day the previous page ended with. The first group of
	// this page, when it has that day, gets no second heading.
	Continue string
	// Next is the link to older cards. Empty at the last page.
	Next string
	// TopURL is the address of the live part feed-top.
	TopURL string
}

// feedPage is what the feed template gets: the view and the view model.
type feedPage struct {
	PageView
	Data feedData
}

// feedInput is the parsed query string of the feed.
type feedInput struct {
	project, cursor, day string
	// withProjects asks for the project list, which only a full page needs.
	withProjects bool
}

// feedView reads one page of cards and, for a full page, the project list.
// A failed call fails the view, so the cache keeps the last good page. The
// cache key has withProjects, so a stale full page keeps its project list.
//
// @created-by T029
// @modified-by T011
// @modified-by T016
// @spec FR-040, FR-041, FR-072, FR-002, FR-003, FR-005, FR-008
func (v *views) feedView(ctx context.Context, in feedInput) PageView {
	key := "feed?" + url.Values{
		"project": {in.project}, "cursor": {in.cursor}, "day": {in.day},
		"projects": {strconv.FormatBool(in.withProjects)},
	}.Encode()
	return loadView(v, key, func() (feedData, error) {
		d := feedData{Project: in.project, Continue: in.day, TopURL: feedTopURL(in.project)}
		page, err := v.be.Cards(ctx, apiproto.CardParams{Project: in.project, Limit: feedPageLimit, Cursor: in.cursor})
		if err != nil {
			return d, err
		}
		d.Days = groupByDay(page.Cards, time.Local)
		if in.withProjects {
			// A Projects error does not fail the view (FR-008).
			list, _ := v.projectList(ctx)
			d.Projects = projectsFrom(list, page.Cards, in.project)
		}
		if page.NextCursor != "" && len(d.Days) > 0 {
			q := url.Values{"cursor": {page.NextCursor}, "day": {d.Days[len(d.Days)-1].Day}}
			if in.project != "" {
				q.Set("project", in.project)
			}
			d.Next = "/feed?" + q.Encode()
		}
		return d, nil
	})
}

// feedHandler serves the feed page "/feed". A request of htmx that is not a
// boosted link gets only the next days. Only that partial uses the day
// parameter: a full page (no JavaScript, boosted link, history restore)
// always shows the heading of its first day.
//
// @created-by T028
// @modified-by T029
// @spec FR-040, FR-041, FR-083
func feedHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		partial := isPartialRequest(r)
		in := feedInput{project: q.Get("project"), cursor: q.Get("cursor"), withProjects: !partial}
		if partial && validDay(q.Get("day")) {
			in.day = q.Get("day")
		}
		pv := vs.feedView(r.Context(), in)
		d := feedDataOf(pv, in.project)
		fp := feedPage{pv, d}
		// The answer depends on these headers, so caches must keep them apart.
		w.Header().Set("Vary", "HX-Request, HX-Boosted, HX-History-Restore-Request")
		if partial {
			rend.renderPart(w, "feed.html", "feed-page", fp)
			return
		}
		rend.render(w, "feed.html", Page{Title: "Feed", Active: "feed", Header: headerProjectFilter, Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: fp})
	}
}

// feedTopPart renders the part feed-top: the newest page of the feed. The
// "Older cards" link and the older pages are outside the part, so a reload
// keeps them. live.js triggers the part only for cards of its project.
//
// @created-by T029
// @spec FR-042
func feedTopPart(w http.ResponseWriter, r *http.Request, rend *renderer, vs *views) {
	project := r.URL.Query().Get("project")
	pv := vs.feedView(r.Context(), feedInput{project: project})
	rend.renderPart(w, "feed.html", "feed-top", feedPage{pv, feedDataOf(pv, project)})
}

// feedTopURL is the address of the live part feed-top for a project filter.
//
// @created-by T050
// @spec FR-042
func feedTopURL(project string) string {
	if project == "" {
		return "/parts/feed-top"
	}
	return "/parts/feed-top?" + url.Values{"project": {project}}.Encode()
}

// feedDataOf takes the feed data of a view. A view without data (the daemon
// is down and nothing is cached) still gets the project and the feed-top
// address, so the section reloads when the daemon is back.
//
// @created-by T050
// @spec FR-042
func feedDataOf(pv PageView, project string) feedData {
	d, _ := pv.Data.(feedData)
	if d.TopURL == "" {
		d.Project = project
		d.TopURL = feedTopURL(project)
	}
	return d
}
