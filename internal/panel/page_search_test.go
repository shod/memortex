package panel

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the search page "/search" (spec US2 scenarios 1-3 and 6;
// data-model.md Search; research R9).
//
// @created-by T024
// @spec FR-073

// searchBackend returns a fake backend with ten hits, best first, and a
// first card page with known projects.
func searchBackend() *fakeBackend {
	fb := newFakeBackend()
	hits := make([]apiproto.SearchHit, 0, 10)
	for i := range 10 {
		hits = append(hits, apiproto.SearchHit{
			ShortCard: apiproto.ShortCard{
				ID:      int64(300 - i),
				Title:   "Hit title " + string(rune('A'+i)),
				Summary: "Hit summary " + string(rune('A'+i)),
				Type:    "decision",
				Project: "alpha",
				// 23:30 UTC is already the next day in the local zone (CET).
				Date: apiproto.Time{Time: time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC).Add(-time.Duration(i) * 24 * time.Hour)},
			},
			Score: 0.9 - float64(i)*0.05,
		})
	}
	fb.OnSearch.V = apiproto.SearchAnswer{Query: "sqlite", Hits: hits}
	fb.ProjectsList = []string{"alpha", "beta", "zeta"}
	fb.OnCards.V = apiproto.CardPage{Cards: []apiproto.ShortCard{
		{ID: 1, Title: "c1", Type: "note", Project: "zeta", Date: apiproto.Time{Time: time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)}},
		{ID: 2, Title: "c2", Type: "note", Project: "beta", Date: apiproto.Time{Time: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}},
		{ID: 3, Title: "c3", Type: "note", Project: "beta", Date: apiproto.Time{Time: time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)}},
	}}
	return fb
}

// selectBlock returns the HTML of the <select> with the given name.
func selectBlock(t *testing.T, body, name string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<select[^>]*name="` + name + `"[^>]*>.*?</select>`)
	m := re.FindString(body)
	if m == "" {
		t.Fatalf("page has no <select name=%q>", name)
	}
	return m
}

// optionValues returns the value attributes of the options in a select block.
func optionValues(block string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`<option[^>]*value="([^"]*)"`).FindAllStringSubmatch(block, -1) {
		out = append(out, m[1])
	}
	return out
}

// hasFold reports whether s contains sub, ignoring case.
func hasFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}

// getSearch logs in and sends GET /search?query. hx adds HX-Request: true.
func getSearch(t *testing.T, fb *fakeBackend, query string, hx bool) (int, string) {
	t.Helper()
	if hx {
		return getSearchHeaders(t, fb, query, map[string]string{"HX-Request": "true"})
	}
	return getSearchHeaders(t, fb, query, nil)
}

// getSearchHeaders logs in and sends GET /search?query with extra headers.
func getSearchHeaders(t *testing.T, fb *fakeBackend, query string, headers map[string]string) (int, string) {
	t.Helper()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/search?"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func TestSearchCallsAPIWithFilters(t *testing.T) {
	fb := searchBackend()
	q := url.Values{"q": {"why sqlite"}, "project": {"alpha"}, "type": {"decision"}, "from": {"2026-03-01"}, "to": {"2026-03-10"}}
	status, _ := getSearch(t, fb, q.Encode(), false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if n := fb.Count("Search"); n != 1 {
		t.Fatalf("Search called %d times, want 1", n)
	}
	fb.mu.Lock()
	got := fb.lastSearch
	fb.mu.Unlock()
	want := apiproto.SearchParams{Query: "why sqlite", Project: "alpha", Type: "decision", From: "2026-03-01", To: "2026-03-10", Limit: 8}
	if got != want {
		t.Errorf("Search params = %+v, want %+v", got, want)
	}
}

func TestSearchListShowsEightBestHits(t *testing.T) {
	fb := searchBackend()
	_, body := getSearch(t, fb, "q=sqlite", false)
	for i := range 8 {
		mustContain(t, body, "Hit title "+string(rune('A'+i)))
	}
	for i := 8; i < 10; i++ {
		if strings.Contains(body, "Hit title "+string(rune('A'+i))) {
			t.Errorf("hit %d is shown, want at most 8", i)
		}
	}
	// Best first: the order of the titles follows the order of the hits.
	if strings.Index(body, "Hit title A") > strings.Index(body, "Hit title B") {
		t.Error("hits are not in the answer order (best first)")
	}
	// Project, type, local date (23:30 UTC is the next day in CET) and score.
	mustContain(t, body, "alpha", "decision", "2026-03-10", "0.90", `href="/cards/300"`)
}

func TestSearchMoreResultsLinks(t *testing.T) {
	cases := []struct {
		query    string
		wantLink string // "" means no more link
	}{
		{"q=sqlite", "limit=20"},
		{"q=sqlite&limit=20", "limit=50"},
		{"q=sqlite&limit=50", ""},
	}
	for _, c := range cases {
		t.Run(c.query, func(t *testing.T) {
			fb := searchBackend()
			_, body := getSearch(t, fb, c.query, false)
			if c.wantLink == "" {
				if hasFold(body, "more results") {
					t.Error("more results link shown at the maximum limit")
				}
				return
			}
			mustContain(t, body, c.wantLink)
			if !hasFold(body, "more results") {
				t.Error("no more results link")
			}
			mustMatch(t, body, `href="[^"]*q=sqlite[^"]*`+c.wantLink)
		})
	}
}

func TestSearchLimitSentToAPI(t *testing.T) {
	for _, limit := range []int{20, 50} {
		fb := searchBackend()
		getSearch(t, fb, "q=sqlite&limit="+strconv.Itoa(limit), false)
		fb.mu.Lock()
		got := fb.lastSearch.Limit
		fb.mu.Unlock()
		if got != limit {
			t.Errorf("Search limit = %d, want %d", got, limit)
		}
	}
}

func TestSearchQueryTooLong(t *testing.T) {
	fb := searchBackend()
	status, body := getSearch(t, fb, "q="+strings.Repeat("a", 1001), false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !hasFold(body, "query too long") {
		t.Error("no query too long message")
	}
	if n := fb.Count("Search"); n != 0 {
		t.Errorf("Search called %d times, want 0", n)
	}
	// 1 000 characters are still allowed.
	fb = searchBackend()
	getSearch(t, fb, "q="+strings.Repeat("a", 1000), false)
	if n := fb.Count("Search"); n != 1 {
		t.Errorf("Search called %d times for 1000 characters, want 1", n)
	}
}

func TestSearchMultiByteQueryCountsCharacters(t *testing.T) {
	// 1000 two-byte letters are 2000 bytes but still allowed.
	fb := searchBackend()
	status, body := getSearch(t, fb, "q="+url.QueryEscape(strings.Repeat("é", 1000)), false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if n := fb.Count("Search"); n != 1 {
		t.Errorf("Search called %d times for 1000 two-byte characters, want 1", n)
	}
	if hasFold(body, "query too long") {
		t.Error("1000 characters must not give the too long message")
	}
	fb = searchBackend()
	getSearch(t, fb, "q="+url.QueryEscape(strings.Repeat("é", 1001)), false)
	if n := fb.Count("Search"); n != 0 {
		t.Errorf("Search called %d times for 1001 two-byte characters, want 0", n)
	}
}

func TestSearchBlankQueryDoesNotSearch(t *testing.T) {
	fb := searchBackend()
	_, body := getSearch(t, fb, "q="+url.QueryEscape("   "), false)
	if n := fb.Count("Search"); n != 0 {
		t.Errorf("Search called %d times for a blank query, want 0", n)
	}
	mustContain(t, body, "<form")
}

func TestSearchHXHeaders(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
		full    bool
	}{
		{"plain request", nil, true},
		{"htmx request", map[string]string{"HX-Request": "true"}, false},
		{"boosted", map[string]string{"HX-Request": "true", "HX-Boosted": "true"}, true},
		{"history restore", map[string]string{"HX-Request": "true", "HX-History-Restore-Request": "true"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, body := getSearchHeaders(t, searchBackend(), "q=sqlite", c.headers)
			mustContain(t, body, "Hit title A")
			for _, s := range []string{"<html", "<form", "<nav"} {
				if got := hasFold(body, s); got != c.full {
					t.Errorf("contains %q = %v, want %v", s, got, c.full)
				}
			}
		})
	}
}

func TestSearchUnknownTypeIgnored(t *testing.T) {
	fb := searchBackend()
	status, body := getSearch(t, fb, "q=sqlite&type=bogus", false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !hasFold(body, "unknown type") {
		t.Error("no unknown type message")
	}
	fb.mu.Lock()
	got := fb.lastSearch
	fb.mu.Unlock()
	if got.Type != "" {
		t.Errorf("Search type = %q, want empty", got.Type)
	}
	if n := fb.Count("Search"); n != 1 {
		t.Errorf("Search called %d times, want 1", n)
	}
}

func TestSearchEmptyAnswerKeepsForm(t *testing.T) {
	fb := searchBackend()
	fb.OnSearch.V = apiproto.SearchAnswer{Query: "nothing", Hits: []apiproto.SearchHit{}}
	q := url.Values{"q": {"nothing here"}, "project": {"beta"}, "type": {"idea"}, "from": {"2026-03-01"}, "to": {"2026-03-10"}}
	_, body := getSearch(t, fb, q.Encode(), false)
	mustContain(t, body, "No cards found")
	mustMatch(t, body,
		`<input[^>]*name="q"[^>]*value="nothing here"`,
		`<input[^>]*name="from"[^>]*value="2026-03-01"`,
		`<input[^>]*name="to"[^>]*value="2026-03-10"`,
		`<option[^>]*value="beta"[^>]*selected`,
		`<option[^>]*value="idea"[^>]*selected`,
		`<form[^>]*method="get"`,
	)
}

func TestSearchSelects(t *testing.T) {
	fb := searchBackend()
	// The project list comes from Projects, not from a card page (T011).
	fb.ProjectsList = []string{"alpha", "beta", "gamma", "zeta"}
	_, body := getSearch(t, fb, "q=sqlite", false)

	if n := fb.Count("Projects"); n != 1 {
		t.Errorf("Projects calls = %d, want 1", n)
	}

	projectSel := selectBlock(t, body, "project")
	projects := optionValues(projectSel)
	wantProjects := []string{"", "alpha", "beta", "gamma", "zeta"}
	if strings.Join(projects, ",") != strings.Join(wantProjects, ",") {
		t.Errorf("project options = %q, want %q", projects, wantProjects)
	}
	mustContain(t, projectSel, "all projects")

	typeSel := selectBlock(t, body, "type")
	types := optionValues(typeSel)
	wantTypes := []string{"", "note", "decision", "task", "error_fix", "howto", "person", "idea", "run", "outcome"}
	if len(types) != len(wantTypes) {
		t.Fatalf("type options = %q, want %d (all types + 9)", types, len(wantTypes))
	}
	for _, w := range wantTypes {
		found := false
		for _, g := range types {
			found = found || g == w
		}
		if !found {
			t.Errorf("type option %q is missing", w)
		}
	}
	mustContain(t, typeSel, "all types")
}

func TestSearchHXReturnsOnlyList(t *testing.T) {
	fb := searchBackend()
	status, body := getSearch(t, fb, "q=sqlite", true)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Hit title A")
	for _, s := range []string{"<html", "<form", "<nav"} {
		if hasFold(body, s) {
			t.Errorf("partial contains %q, want the result list only", s)
		}
	}
}

func TestSearchGolden(t *testing.T) {
	fb := searchBackend()
	q := url.Values{"q": {"why sqlite"}, "project": {"alpha"}, "type": {"decision"}, "from": {"2026-03-01"}, "to": {"2026-03-10"}}
	status, body := getSearch(t, fb, q.Encode(), false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// The golden file is created with -update by T026, when the page exists;
	// until then this test fails because the file is missing.
	golden(t, "search", body)
}

// TestSearchFixtureGolden renders the whole search page with the fixture cards.
//
// @spec FR-023
func TestSearchFixtureGolden(t *testing.T) {
	fb := newFakeBackend()
	fb.useFixtureCards("deploy")
	status, body := getSearch(t, fb, "q=deploy&limit=20", false)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "search-fixture", body)
}

// @created-by T010
// @spec FR-002, FR-003, FR-005
func TestSearchProjectSelectListsCompleteList(t *testing.T) {
	for _, query := range []string{"", "q=sqlite"} {
		t.Run("query="+query, func(t *testing.T) {
			fb := newCompleteListBackend()
			fb.OnSearch.V = searchBackend().OnSearch.V
			_, body := getSearch(t, fb.fakeBackend, query, false)
			wantProjectOptions(t, body)
		})
	}
}

// getSearchOn sends GET /search?query on a logged-in panel that the caller keeps.
//
// @created-by T015
func getSearchOn(t *testing.T, srv *httptest.Server, client *http.Client, query string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/search?"+query, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

// searchBackendWithGamma is searchBackend with one more hit of project "gamma".
//
// @created-by T015
func searchBackendWithGamma() *fakeBackend {
	fb := searchBackend()
	ans := fb.OnSearch.V
	ans.Hits = append([]apiproto.SearchHit{{
		ShortCard: apiproto.ShortCard{
			ID: 400, Title: "Gamma hit", Type: "decision", Project: "gamma",
			Date: apiproto.Time{Time: time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)},
		},
		Score: 0.99,
	}}, ans.Hits...)
	fb.OnSearch.V = ans
	return fb
}

// @created-by T015
// @spec FR-006
func TestSearchSelectedProjectNotInListIsListedAndSelected(t *testing.T) {
	fb := searchBackend()
	_, body := getSearch(t, fb, "q=sqlite&project=zz-gone", false)
	wantOptionsExactly(t, body, "alpha", "beta", "zeta", "zz-gone")
	mustMatch(t, body, `<option[^>]*value="zz-gone"[^>]*selected`)
}

// @created-by T015
// @spec FR-006, FR-008
func TestSearchProjectsFailAfterSuccessKeepsHitsAndLastList(t *testing.T) {
	fb := searchBackendWithGamma()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	if status, _ := getSearchOn(t, srv, client, ""); status != http.StatusOK {
		t.Fatalf("first status = %d, want 200", status)
	}

	// A different URL has no cached page, so Projects is really called again.
	fb.ProjectsErr = refusedProjects()
	status, body := getSearchOn(t, srv, client, "q=sqlite")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Gamma hit", "Hit title A")
	if hasFold(body, "possibly old") {
		t.Error("page has the stale note, want the fresh hits without it")
	}
	wantOptionsExactly(t, body, "alpha", "beta", "gamma", "zeta")
}

// @created-by T015
// @spec FR-006, FR-008
func TestSearchProjectsFailWithoutSuccessUsesHitsAndSelected(t *testing.T) {
	fb := searchBackendWithGamma()
	fb.ProjectsErr = refusedProjects()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	status, body := getSearchOn(t, srv, client, "q=sqlite")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Gamma hit")
	wantOptionsExactly(t, body, "alpha", "gamma")

	status, body = getSearchOn(t, srv, client, "q=sqlite&project=zz-gone")
	if status != http.StatusOK {
		t.Fatalf("selected status = %d, want 200", status)
	}
	wantOptionsExactly(t, body, "alpha", "gamma", "zz-gone")
	mustMatch(t, body, `<option[^>]*value="zz-gone"[^>]*selected`)
}

// searchDataFor runs the search view for a query string and returns its model.
func searchDataFor(t *testing.T, fb *fakeBackend, query string) searchData {
	t.Helper()
	vs := newViews(fb, func() time.Time { return fixedNow })
	in := searchInput(mustParseQuery(t, query))
	d, ok := vs.searchView(context.Background(), in).Data.(searchData)
	if !ok {
		t.Fatal("search view data is not searchData")
	}
	return d
}

// mustParseQuery parses a query string.
func mustParseQuery(t *testing.T, q string) url.Values {
	t.Helper()
	v, err := url.ParseQuery(q)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// @created-by T024
// @spec FR-032
func TestSearchTopScoreIsLargestScore(t *testing.T) {
	fb := searchBackend()
	// The best hit is not first, so the test does not rely on the order.
	hits := fb.OnSearch.V.Hits
	hits[0].Score, hits[4].Score = 0.3, 0.97
	d := searchDataFor(t, fb, "q=sqlite")
	if d.TopScore != 0.97 {
		t.Errorf("TopScore = %v, want 0.97", d.TopScore)
	}
	if got := d.MeterMax(); got != 0.97 {
		t.Errorf("MeterMax = %v, want 0.97 (TopScore)", got)
	}
}

// @created-by T024
// @spec FR-032
func TestSearchMeterMaxIsOneWhenAllScoresAreZero(t *testing.T) {
	fb := searchBackend()
	for i := range fb.OnSearch.V.Hits {
		fb.OnSearch.V.Hits[i].Score = 0
	}
	d := searchDataFor(t, fb, "q=sqlite")
	if d.TopScore != 0 {
		t.Errorf("TopScore = %v, want 0", d.TopScore)
	}
	if got := d.MeterMax(); got != 1 {
		t.Errorf("MeterMax = %v, want 1 for zero scores", got)
	}
	if len(d.Hits) == 0 {
		t.Error("zero scores gave no hits, want the hits without error")
	}
}

// @created-by T024
// @spec FR-032
func TestSearchRankIsPositionOnPage(t *testing.T) {
	fb := searchBackend()
	d := searchDataFor(t, fb, "q=sqlite")
	if len(d.Hits) != 8 {
		t.Fatalf("got %d hits, want 8", len(d.Hits))
	}
	for i, h := range d.Hits {
		if h.Rank != i+1 {
			t.Errorf("hit %d: Rank = %d, want %d", i, h.Rank, i+1)
		}
	}
}

// The "More results" part (larger limit) has its own TopScore and its ranks
// start again from 1 (there is no offset: the list grows from the top).
//
// @created-by T024
// @spec FR-032
func TestSearchMoreResultsComputesOwnTopScore(t *testing.T) {
	fb := searchBackend()
	hits := fb.OnSearch.V.Hits
	// The best score sits at index 9: only the larger page contains it.
	hits[9].Score = 0.99
	first := searchDataFor(t, fb, "q=sqlite")
	more := searchDataFor(t, fb, "q=sqlite&limit=20")
	if first.TopScore != 0.9 {
		t.Errorf("first page TopScore = %v, want 0.9", first.TopScore)
	}
	if more.TopScore != 0.99 {
		t.Errorf("more results TopScore = %v, want 0.99", more.TopScore)
	}
	if len(more.Hits) != 10 || more.Hits[9].Rank != 10 {
		t.Errorf("more results: %d hits, last rank %d, want 10 hits, rank 10", len(more.Hits), more.Hits[len(more.Hits)-1].Rank)
	}
}
