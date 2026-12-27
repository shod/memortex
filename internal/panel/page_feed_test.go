package panel

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/panel/web"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the feed page "/feed" and the part "/parts/feed-top" (spec US3
// scenarios 1-4; FR-040, FR-041, FR-042; contracts/routes.md and live.md;
// research R9).
//
// The tests rely on this markup: every day heading is an <h2> that holds the
// local day (YYYY-MM-DD); the link to older cards is an <a> whose text starts
// with "Older cards"; the live part is the element with id="feed-top".
//
// @created-by T028
// @modified-by T029
// @spec FR-040, FR-041, FR-042, FR-072, FR-083

// cardsRecorder wraps a fakeBackend and keeps every Cards call.
type cardsRecorder struct {
	*fakeBackend
	rmu   sync.Mutex
	calls []apiproto.CardParams
}

// Cards implements Backend and records the parameters.
func (r *cardsRecorder) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	r.rmu.Lock()
	r.calls = append(r.calls, p)
	r.rmu.Unlock()
	return r.fakeBackend.Cards(ctx, p)
}

// params returns a copy of the recorded Cards calls.
func (r *cardsRecorder) params() []apiproto.CardParams {
	r.rmu.Lock()
	defer r.rmu.Unlock()
	return append([]apiproto.CardParams(nil), r.calls...)
}

// hasCall reports whether a recorded call has the project, the limit and the cursor.
func (r *cardsRecorder) hasCall(project string, limit int, cursor string) bool {
	for _, p := range r.params() {
		if p.Project == project && p.Limit == limit && p.Cursor == cursor {
			return true
		}
	}
	return false
}

// feedPage1 is the first page: three cards on two local days (CET) and a cursor.
func feedPage1() apiproto.CardPage {
	return apiproto.CardPage{
		Cards: []apiproto.ShortCard{
			feedCard(10, "Feed new A", time.Date(2026, 3, 10, 9, 0, 0, 0, time.UTC)),
			// 23:30 UTC is already 2026-03-10 in Warsaw.
			feedCard(9, "Feed new B", time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC)),
			feedCard(8, "Feed mid C", time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)),
		},
		NextCursor: "cur-2",
	}
}

// feedPage2 is the older page: it continues 2026-03-09 and starts 2026-03-08.
func feedPage2() apiproto.CardPage {
	return apiproto.CardPage{Cards: []apiproto.ShortCard{
		feedCard(7, "Feed old D", time.Date(2026, 3, 9, 8, 0, 0, 0, time.UTC)),
		feedCard(6, "Feed old E", time.Date(2026, 3, 8, 10, 0, 0, 0, time.UTC)),
	}}
}

// newFeedPanel starts a logged-in panel over a recorder with page 1.
func newFeedPanel(t *testing.T) (*cardsRecorder, *httptest.Server, *http.Client) {
	t.Helper()
	fb := newFakeBackend()
	fb.OnCards.V = feedPage1()
	rec := &cardsRecorder{fakeBackend: fb}
	srv, client := newTestPanel(t, rec)
	login(t, srv, client)
	return rec, srv, client
}

// getFeed sends GET path with the headers and returns the status and body.
func getFeed(t *testing.T, srv *httptest.Server, client *http.Client, path string, headers map[string]string) (int, string) {
	t.Helper()
	status, _, body := getFeedFull(t, srv, client, path, headers)
	return status, body
}

// getFeedFull is getFeed that also returns the response headers.
func getFeedFull(t *testing.T, srv *httptest.Server, client *http.Client, path string, headers map[string]string) (int, http.Header, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+path, nil)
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
	return resp.StatusCode, resp.Header, string(b)
}

// dayHeadings counts the <h2> headings of the local day in body.
func dayHeadings(body, day string) int {
	return len(regexp.MustCompile(`(?s)<h2[^>]*>[^<]*`+regexp.QuoteMeta(day)).FindAllString(body, -1))
}

// olderLink returns the address of the "Older cards" link, or "" without one.
func olderLink(body string) string {
	m := regexp.MustCompile(`(?is)<a\s[^>]*href="([^"]*)"[^>]*>\s*Older cards`).FindStringSubmatch(body)
	if m == nil {
		return ""
	}
	return html.UnescapeString(m[1])
}

// before reports whether a is in body before b; both must be there.
func before(t *testing.T, body, a, b string) bool {
	t.Helper()
	ia, ib := strings.Index(body, a), strings.Index(body, b)
	if ia < 0 || ib < 0 {
		t.Errorf("page must contain %q and %q", a, b)
		return false
	}
	return ia < ib
}

func TestFeedGroupsCardsByLocalDay(t *testing.T) {
	_, srv, client := newFeedPanel(t)
	status, body := getFeed(t, srv, client, "/feed", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Feed new A", "Feed new B", "Feed mid C", `href="/cards/10"`)
	// 23:30 UTC joins the local day 2026-03-10: one heading per day.
	if n := dayHeadings(body, "2026-03-10"); n != 1 {
		t.Errorf("heading 2026-03-10 appears %d times, want 1", n)
	}
	if n := dayHeadings(body, "2026-03-09"); n != 1 {
		t.Errorf("heading 2026-03-09 appears %d times, want 1", n)
	}
	// Newest day first, newest card first in a day.
	if !before(t, body, "2026-03-10", "2026-03-09") {
		t.Error("day 2026-03-10 must come before 2026-03-09")
	}
	if !before(t, body, "Feed new A", "Feed new B") || !before(t, body, "Feed new B", "Feed mid C") {
		t.Error("cards are not newest first")
	}
	// The feed is the active nav link.
	mustMatch(t, body, `<a href="/feed" aria-current="page">`)
}

func TestFeedProjectFilterCallsAPI(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	status, body := getFeed(t, srv, client, "/feed?project=x", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !rec.hasCall("x", 20, "") {
		t.Errorf("Cards calls = %+v, want one with project x and limit 20", rec.params())
	}
	// The filter is part of the page address and the project list has it.
	block := selectBlock(t, body, "project")
	if !contains(optionValues(block), "x") {
		t.Errorf("project select options = %v, want x among them", optionValues(block))
	}
	mustMatch(t, body, `<option[^>]*value="x"[^>]*selected`)
}

func TestFeedOlderCardsLinkAndPartial(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	_, body := getFeed(t, srv, client, "/feed?project=x", nil)
	link := olderLink(body)
	if link == "" {
		t.Fatal("no Older cards link, want one because the page has a next cursor")
	}
	mustContain(t, link, "cursor=cur-2", "project=x")
	if !strings.HasPrefix(link, "/feed") {
		t.Errorf("link = %q, want an address of /feed", link)
	}

	// The user asks for older cards: htmx sends only HX-Request.
	rec.OnCards.V = feedPage2()
	status, part := getFeed(t, srv, client, link, map[string]string{"HX-Request": "true"})
	if status != http.StatusOK {
		t.Fatalf("partial status = %d, want 200", status)
	}
	if !rec.hasCall("x", 20, "cur-2") {
		t.Errorf("Cards calls = %+v, want one with project x, limit 20 and cursor cur-2", rec.params())
	}
	mustContain(t, part, "Feed old D", "Feed old E", `href="/cards/7"`)
	for _, s := range []string{"Feed new A", "Feed mid C", "<html", "<nav", "<!doctype"} {
		if hasFold(part, s) {
			t.Errorf("partial contains %q, want only the next days", s)
		}
	}
	// 2026-03-09 was started by the previous page: no second heading.
	if n := dayHeadings(part, "2026-03-09"); n != 0 {
		t.Errorf("partial repeats the heading 2026-03-09 %d times, want 0", n)
	}
	if n := dayHeadings(part, "2026-03-08"); n != 1 {
		t.Errorf("partial has heading 2026-03-08 %d times, want 1", n)
	}
	// The last page has no further link.
	if olderLink(part) != "" {
		t.Error("partial has an Older cards link, want none at the last page")
	}
}

func TestFeedNoOlderLinkAtLastPage(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	rec.OnCards.V = feedPage2() // no next cursor
	_, body := getFeed(t, srv, client, "/feed", nil)
	if l := olderLink(body); l != "" {
		t.Errorf("Older cards link = %q, want none", l)
	}
}

func TestFeedOlderCardsFullPageForBoostAndHistory(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string]string
	}{
		{"no htmx", nil},
		{"boosted", map[string]string{"HX-Request": "true", "HX-Boosted": "true"}},
		{"history restore", map[string]string{"HX-Request": "true", "HX-History-Restore-Request": "true"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec, srv, client := newFeedPanel(t)
			rec.OnCards.V = feedPage2()
			// The link has day=, but a full page must still show its first heading.
			status, body := getFeed(t, srv, client, "/feed?cursor=cur-2&day=2026-03-09", c.headers)
			if status != http.StatusOK {
				t.Fatalf("status = %d, want 200", status)
			}
			mustContain(t, body, "<!doctype html>", "<nav", "Feed old D")
			if n := dayHeadings(body, "2026-03-09"); n != 1 {
				t.Errorf("heading 2026-03-09 appears %d times, want 1 (first day of a full page)", n)
			}
			if !before(t, body, "2026-03-09", "Feed old D") {
				t.Error("the first day heading must come before the first card")
			}
		})
	}
}

func TestFeedVaryHeader(t *testing.T) {
	_, srv, client := newFeedPanel(t)
	_, header, _ := getFeedFull(t, srv, client, "/feed", nil)
	vary := header.Get("Vary")
	for _, h := range []string{"HX-Request", "HX-Boosted", "HX-History-Restore-Request"} {
		if !strings.Contains(vary, h) {
			t.Errorf("Vary = %q, want it to name %s", vary, h)
		}
	}
}

func TestFeedLivePartReloadsOnCardCreated(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	_, body := getFeed(t, srv, client, "/feed?project=x", nil)
	m := regexp.MustCompile(`(?s)<[a-z]+\s[^>]*id="feed-top"[^>]*>`).FindString(body)
	if m == "" {
		t.Fatal(`page has no element with id="feed-top"`)
	}
	// live.js sends brain:feed-card to the part only for a card of its project;
	// brain:card.created from the body would reload it for every project.
	mustContain(t, m, "brain:feed-card", "brain:reload", `data-project="x"`)
	if strings.Contains(m, "brain:card.created") {
		t.Errorf("feed-top listens to brain:card.created of every project: %s", m)
	}
	href := regexp.MustCompile(`hx-get="([^"]*)"`).FindStringSubmatch(m)
	if href == nil {
		t.Fatalf("feed-top has no hx-get: %s", m)
	}
	part := html.UnescapeString(href[1])
	mustContain(t, part, "/parts/feed-top", "project=x")

	// A new card that matches the filter arrives; the part shows it on top.
	page := feedPage1()
	page.Cards = append([]apiproto.ShortCard{
		feedCard(11, "Feed brand new Z", time.Date(2026, 3, 10, 11, 0, 0, 0, time.UTC)),
	}, page.Cards...)
	rec.OnCards.V = page
	status, got := getFeed(t, srv, client, part, map[string]string{"HX-Request": "true"})
	if status != http.StatusOK {
		t.Fatalf("part status = %d, want 200", status)
	}
	if !rec.hasCall("x", 20, "") {
		t.Errorf("Cards calls = %+v, want one with project x, limit 20 and no cursor", rec.params())
	}
	mustContain(t, got, "Feed brand new Z", "Feed new A", `id="feed-top"`)
	if !before(t, got, "Feed brand new Z", "Feed new A") {
		t.Error("the new card must be above the older cards")
	}
	if n := dayHeadings(got, "2026-03-10"); n != 1 {
		t.Errorf("heading 2026-03-10 appears %d times, want 1", n)
	}
	if hasFold(got, "<html") {
		t.Error("part contains a full page, want only the feed top")
	}
	if olderLink(got) != "" {
		t.Error("part has the Older cards link, want it outside the part")
	}
}

// feedTopElement returns the element with id="feed-top" in body, from its
// start tag to its end tag.
func feedTopElement(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<section\s[^>]*id="feed-top".*?</section>`).FindString(body)
	if m == "" {
		t.Fatalf(`page has no <section id="feed-top">: %s`, body)
	}
	return m
}

func TestFeedLivePartKeepsOlderPages(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	_, body := getFeed(t, srv, client, "/feed?project=x", nil)
	top := feedTopElement(t, body)

	// The "Older cards" link, which older pages replace, is outside the part,
	// in the container feed-older after it.
	if olderLink(top) != "" {
		t.Errorf("feed-top holds the Older cards link; a reload would drop older pages: %s", top)
	}
	older := regexp.MustCompile(`(?s)<div id="feed-older">(.*?)</div>`).FindStringSubmatch(body)
	if older == nil {
		t.Fatal(`page has no <div id="feed-older">`)
	}
	link := olderLink(older[1])
	if link == "" {
		t.Fatal("feed-older has no Older cards link")
	}
	if !before(t, body, `id="feed-top"`, `id="feed-older"`) {
		t.Error("older pages must come after the live part")
	}
	if strings.Contains(top, `id="feed-older"`) {
		t.Error("feed-older is inside feed-top")
	}

	// The user loads page 2; the partial goes into feed-older.
	rec.OnCards.V = feedPage2()
	_, part := getFeed(t, srv, client, link, map[string]string{"HX-Request": "true"})
	mustContain(t, part, "Feed old D")

	// A card arrives and the live part reloads: it holds only the newest
	// page, so the swap does not touch page 2.
	rec.OnCards.V = feedPage1()
	href := regexp.MustCompile(`hx-get="([^"]*)"`).FindStringSubmatch(top)
	if href == nil {
		t.Fatalf("feed-top has no hx-get: %s", top)
	}
	_, got := getFeed(t, srv, client, html.UnescapeString(href[1]), map[string]string{"HX-Request": "true"})
	gotTop := feedTopElement(t, got)
	mustContain(t, gotTop, "Feed new A")
	for _, s := range []string{"Feed old D", "Feed old E", "Older cards", "feed-older"} {
		if strings.Contains(got, s) {
			t.Errorf("live part contains %q, want only the newest page", s)
		}
	}
}

func TestFeedLivePartFiltersByProject(t *testing.T) {
	_, srv, client := newFeedPanel(t)
	cases := []struct{ path, want string }{
		{"/feed?project=x", `data-project="x"`},
		{"/feed", `data-project=""`},
	}
	for _, c := range cases {
		_, body := getFeed(t, srv, client, c.path, nil)
		start := regexp.MustCompile(`<section\s[^>]*id="feed-top"[^>]*>`).FindString(body)
		mustContain(t, start, c.want, `hx-trigger="brain:feed-card, brain:reload from:body"`)
	}

	// live.js sends brain:feed-card only to parts whose data-project is empty
	// or equals the project of the card, and sends no card text.
	js, err := web.Files.ReadFile("static/live.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(js)
	mustContain(t, src,
		"name === 'card.created'",
		"querySelectorAll('[data-project]')",
		"want === '' || want === project",
		"'brain:feed-card', { id: data.id, project: project }",
	)
	for _, s := range []string{"eval(", "new Function", "title", "summary"} {
		if strings.Contains(src, s) {
			t.Errorf("live.js contains %q", s)
		}
	}
}

func TestFeedOlderPageMarksStaleData(t *testing.T) {
	rec, srv, client := newFeedPanel(t)
	rec.OnCards.V = feedPage2()
	path := "/feed?cursor=cur-2&day=2026-03-09"
	hx := map[string]string{"HX-Request": "true"}
	_, part := getFeed(t, srv, client, path, hx)
	if strings.Contains(part, "possibly old") {
		t.Error("a fresh older page is marked as old data")
	}

	// The daemon goes away: the partial comes from the cache and says so.
	rec.OnCards.Err = apiclient.ErrNotRunning
	status, part := getFeed(t, srv, client, path, hx)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, part, "possibly old", "Feed old D")
}

func TestFeedPageGolden(t *testing.T) {
	_, srv, client := newFeedPanel(t)
	status, body := getFeed(t, srv, client, "/feed?project=alpha", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "feed", body)
}

// TestFeedPageFixtureGolden renders the whole feed page with the fixture cards:
// the nine types, the unknown type, the emoji and CJK title, the long summary.
//
// @spec FR-023
func TestFeedPageFixtureGolden(t *testing.T) {
	fb := newFakeBackend()
	fb.useFixtureCards("")
	srv, client := newTestPanel(t, &cardsRecorder{fakeBackend: fb})
	login(t, srv, client)
	status, body := getFeed(t, srv, client, "/feed", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "feed-fixture", body)
}

// completeProjects returns the slugs p01..p12 in order.
//
// @created-by T010
func completeProjects() []string {
	out := make([]string, 0, 12)
	for i := 1; i <= 12; i++ {
		out = append(out, "p"+strconv.Itoa(i/10)+strconv.Itoa(i%10))
	}
	return out
}

// filteringBackend is a fakeBackend whose Cards honors the Project filter.
//
// @created-by T010
type filteringBackend struct {
	*fakeBackend
	cards []apiproto.ShortCard
}

// Cards implements Backend and returns only the cards of p.Project, if set.
func (b *filteringBackend) Cards(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
	_, _ = b.fakeBackend.Cards(ctx, p)
	var out []apiproto.ShortCard
	for _, c := range b.cards {
		if p.Project == "" || c.Project == p.Project {
			out = append(out, c)
		}
	}
	return apiproto.CardPage{Cards: out}, nil
}

// newCompleteListBackend has 12 projects in ProjectsList, but cards of only 4.
//
// @created-by T010
func newCompleteListBackend() *filteringBackend {
	fb := newFakeBackend()
	fb.ProjectsList = completeProjects()
	var cards []apiproto.ShortCard
	for i, p := range []string{"p01", "p04", "p09", "p12"} {
		c := feedCard(int64(50+i), "Only card of "+p, time.Date(2026, 3, 10, 9, i, 0, 0, time.UTC))
		c.Project = p
		cards = append(cards, c)
	}
	return &filteringBackend{fakeBackend: fb, cards: cards}
}

// wantProjectOptions fails unless the project select is "all projects" and then the 12 slugs.
//
// @created-by T010
func wantProjectOptions(t *testing.T, body string) {
	t.Helper()
	block := selectBlock(t, body, "project")
	want := append([]string{""}, completeProjects()...)
	if got := optionValues(block); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("project options = %q, want %q", got, want)
	}
	mustContain(t, block, "all projects")
}

// @created-by T010
// @spec FR-002, FR-003, FR-005
func TestFeedProjectSelectListsCompleteList(t *testing.T) {
	fb := newCompleteListBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getFeed(t, srv, client, "/feed", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	wantProjectOptions(t, body)
}

// @created-by T010
// @spec FR-002, FR-003
func TestFeedSelectedProjectShowsOnlyItsCards(t *testing.T) {
	fb := newCompleteListBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getFeed(t, srv, client, "/feed?project=p09", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Only card of p09")
	for _, s := range []string{"Only card of p01", "Only card of p04", "Only card of p12"} {
		if hasFold(body, s) {
			t.Errorf("page contains %q, want only cards of p09", s)
		}
	}
	mustMatch(t, body, `<option[^>]*value="p09"[^>]*selected`)
	wantProjectOptions(t, body)
}

// @created-by T010
// @spec FR-005
func TestFeedPartRequestDoesNotCallProjects(t *testing.T) {
	fb := newCompleteListBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, _ := getFeed(t, srv, client, "/feed?cursor=cur-2", map[string]string{"HX-Request": "true"})
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if n := fb.Count("Projects"); n != 0 {
		t.Errorf("Projects called %d times by a feed part request, want 0", n)
	}
}

// wantOptionsExactly fails unless the project select is "all projects" and then exactly want.
//
// @created-by T015
func wantOptionsExactly(t *testing.T, body string, want ...string) {
	t.Helper()
	block := selectBlock(t, body, "project")
	got := optionValues(block)
	w := append([]string{""}, want...)
	if strings.Join(got, ",") != strings.Join(w, ",") {
		t.Errorf("project options = %q, want %q", got, w)
	}
}

// refusedProjects is a Projects failure that is not a daemon-down error.
//
// @created-by T015
func refusedProjects() error {
	return &apiproto.APIError{Code: "internal", Message: "projects failed"}
}

// @created-by T015
// @spec FR-006
func TestFeedSelectedProjectNotInListIsListedAndSelected(t *testing.T) {
	fb := newCompleteListBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getFeed(t, srv, client, "/feed?project=zz-gone", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	wantOptionsExactly(t, body, append(completeProjects(), "zz-gone")...)
	mustMatch(t, body, `<option[^>]*value="zz-gone"[^>]*selected`)
}

// @created-by T015
// @spec FR-006, FR-008
func TestFeedProjectsFailAfterSuccessKeepsCardsAndLastList(t *testing.T) {
	fb := newCompleteListBackend()
	extra := feedCard(70, "Card of zz-new", time.Date(2026, 3, 10, 9, 30, 0, 0, time.UTC))
	extra.Project = "zz-new"
	fb.cards = append(fb.cards, extra)
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	// First read succeeds and teaches the view the complete list.
	if status, _ := getFeed(t, srv, client, "/feed?project=p01", nil); status != http.StatusOK {
		t.Fatalf("first status = %d, want 200", status)
	}

	// A different URL has no cached page, so Projects is really called again.
	fb.ProjectsErr = refusedProjects()
	status, body := getFeed(t, srv, client, "/feed", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Only card of p01", "Only card of p12", "Card of zz-new")
	if hasFold(body, "possibly old") {
		t.Error("page has the stale note, want the fresh cards without it")
	}
	wantOptionsExactly(t, body, append(completeProjects(), "zz-new")...)
}

// @created-by T015
// @spec FR-006, FR-008
func TestFeedProjectsFailWithoutSuccessUsesCardsAndSelected(t *testing.T) {
	fb := newCompleteListBackend()
	fb.ProjectsErr = refusedProjects()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	status, body := getFeed(t, srv, client, "/feed", nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, "Only card of p01", "Only card of p04")
	wantOptionsExactly(t, body, "p01", "p04", "p09", "p12")

	// The selected project has no cards, but it stays in the filter and selected.
	status, body = getFeed(t, srv, client, "/feed?project=zz-gone", nil)
	if status != http.StatusOK {
		t.Fatalf("selected status = %d, want 200", status)
	}
	wantOptionsExactly(t, body, "zz-gone")
	mustMatch(t, body, `<option[^>]*value="zz-gone"[^>]*selected`)
}
