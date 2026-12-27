package panel

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shod/memortex/pkg/apiproto"
)

// Search limits (data-model.md, Search).
const (
	searchMaxQuery     = 1000
	searchDefaultLimit = 8
	searchMaxLimit     = 50
)

// searchLimits are the allowed result limits, in "more results" order.
var searchLimits = []int{8, 20, 50}

// cardTypes are the card types of the type filter (data-model.md, Search).
// @modified-by T005
// @modified-by T071
var cardTypes = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run", "outcome"}

// searchData is the search view model (data-model.md, Search).
//
// @created-by T026
// @spec FR-073
type searchData struct {
	Query    string
	Project  string
	Type     string
	From     string
	To       string
	Limit    int
	Projects []string
	Types    []string
	Hits     []searchHit
	// TopScore is the largest Score of the hits on this page.
	//
	// @created-by T024
	// @spec FR-032
	TopScore float64
	// Searched is true when a search ran, so "No cards found" makes sense.
	Searched bool
	// Messages are the input problems shown above the results.
	Messages []string
	// MoreURL is the link to more results. Empty when Limit is the maximum.
	MoreURL string
}

// searchHit is one hit of the page with its rank.
//
// @created-by T024
// @spec FR-032
type searchHit struct {
	apiproto.SearchHit
	// Rank is the 1-based position of the hit over all pages.
	Rank int
}

// MeterMax is the maximum of the score meters: TopScore if it is above 0,
// else 1.
//
// @created-by T024
// @modified-by T026
// @spec FR-032
func (d searchData) MeterMax() float64 {
	if d.TopScore > 0 {
		return d.TopScore
	}
	return 1
}

// searchPage is what the search template gets: the view and the view model.
type searchPage struct {
	PageView
	Data searchData
}

// searchInput reads and checks the query string. Bad values are dropped and
// described in Messages; the search still runs.
func searchInput(q url.Values) searchData {
	d := searchData{
		Query: q.Get("q"), Project: q.Get("project"), Type: q.Get("type"),
		From: q.Get("from"), To: q.Get("to"), Limit: searchDefaultLimit, Types: cardTypes,
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil {
		for _, l := range searchLimits {
			if n == l {
				d.Limit = n
			}
		}
	}
	if d.Type != "" && !contains(cardTypes, d.Type) {
		d.Messages = append(d.Messages, "Unknown type: it is ignored.")
		d.Type = ""
	}
	if d.From != "" && !validDay(d.From) {
		d.Messages = append(d.Messages, "The from date is not valid (use YYYY-MM-DD): it is ignored.")
		d.From = ""
	}
	if d.To != "" && !validDay(d.To) {
		d.Messages = append(d.Messages, "The to date is not valid (use YYYY-MM-DD): it is ignored.")
		d.To = ""
	}
	return d
}

// queryTooLong reports whether the query has more than searchMaxQuery
// characters (not bytes).
func queryTooLong(q string) bool { return utf8.RuneCountInString(q) > searchMaxQuery }

// contains reports whether list has s.
func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// validDay reports whether s is a date as YYYY-MM-DD.
func validDay(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// moreLink builds the link for the next larger limit. Empty at the maximum.
func (d searchData) moreLink() string {
	next := 0
	for _, l := range searchLimits {
		if l > d.Limit {
			next = l
			break
		}
	}
	if next == 0 {
		return ""
	}
	// The order is fixed, so the link reads the same as the form.
	var parts []string
	for _, kv := range [][2]string{{"q", d.Query}, {"project", d.Project}, {"type", d.Type}, {"from", d.From}, {"to", d.To}, {"limit", strconv.Itoa(next)}} {
		if kv[1] != "" {
			parts = append(parts, kv[0]+"="+url.QueryEscape(kv[1]))
		}
	}
	return "/search?" + strings.Join(parts, "&")
}

// searchView runs the search once and reads the project list. A failed call
// fails the view, so the cache keeps the last good page.
//
// @created-by T026
// @modified-by T011
// @modified-by T016
// @spec FR-073, FR-002, FR-003, FR-005, FR-008
func (v *views) searchView(ctx context.Context, in searchData) PageView {
	key := "search?" + url.Values{
		"q": {in.Query}, "project": {in.Project}, "type": {in.Type},
		"from": {in.From}, "to": {in.To}, "limit": {strconv.Itoa(in.Limit)},
	}.Encode()
	return loadView(v, key, func() (searchData, error) {
		d := in
		var hitCards []apiproto.ShortCard
		if strings.TrimSpace(in.Query) != "" && !queryTooLong(in.Query) {
			ans, err := v.be.Search(ctx, apiproto.SearchParams{
				Query: in.Query, Project: in.Project, Type: in.Type, From: in.From, To: in.To, Limit: in.Limit,
			})
			if err != nil {
				return d, err
			}
			d.Searched = true
			// The search has no offset ("More results" raises the limit),
			// so the rank is the position on the page.
			for i, h := range ans.Hits {
				d.Hits = append(d.Hits, searchHit{SearchHit: h, Rank: i + 1})
			}
			if len(d.Hits) > d.Limit {
				d.Hits = d.Hits[:d.Limit]
			}
			// The top score is the largest score, even if it is not first.
			for _, h := range d.Hits {
				if h.Score > d.TopScore {
					d.TopScore = h.Score
				}
			}
			for _, h := range ans.Hits {
				hitCards = append(hitCards, h.ShortCard)
			}
		}
		// A Projects error does not fail the view (FR-008). The hit
		// projects are the fallback when the list is not fresh.
		list, fresh := v.projectList(ctx)
		if fresh {
			hitCards = nil
		}
		d.Projects = projectsFrom(list, hitCards, in.Project)
		d.MoreURL = d.moreLink()
		return d, nil
	})
}

// searchHandler serves the search page "/search". A request of htmx that is
// not a boosted link gets only the result list.
//
// @created-by T024
// @modified-by T026
// @spec FR-073, FR-080
func searchHandler(rend *renderer, vs *views) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		in := searchInput(r.URL.Query())
		if queryTooLong(in.Query) {
			in.Messages = append(in.Messages, "Query too long: use at most 1000 characters.")
		}
		pv := vs.searchView(r.Context(), in)
		got, _ := pv.Data.(searchData)
		// The form always shows the input; the results come from the view.
		d := in
		d.Projects, d.Hits, d.Searched, d.MoreURL, d.TopScore = got.Projects, got.Hits, got.Searched, got.MoreURL, got.TopScore
		sp := searchPage{pv, d}
		// The answer depends on these headers, so caches must keep them apart.
		w.Header().Set("Vary", "HX-Request, HX-Boosted, HX-History-Restore-Request")
		if isPartialRequest(r) {
			rend.renderPart(w, "search.html", "search-results", sp)
			return
		}
		rend.render(w, "search.html", Page{Title: "Search", Active: "search", Side: vs.side(r.Context()), Banner: pv.BannerText(), Data: sp})
	}
}
