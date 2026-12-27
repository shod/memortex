package panel

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// No-JavaScript test (FR-083): a browser with no JavaScript sends plain
// requests without the HX-Request header. Every page of the flows of US2-US5
// must answer with a full HTML document, and every form action must answer
// 303 to a page that is full HTML again.
//
// @created-by T039
// @spec FR-083

// fullPageMarkers are the texts that only a full page has: the document
// shell, the layout parts and the six navigation links.
var fullPageMarkers = []string{
	"<!doctype html>", "<html", "</html>", "<head>", "<body", "<main>", "<h1>",
	`<nav class="nav">`, `id="status-banner"`,
	`href="/"`, `href="/search"`, `href="/feed"`, `href="/sources"`, `href="/queue"`, `href="/settings"`,
}

// mustBeFullPage fails the test unless body is a full HTML page.
func mustBeFullPage(t *testing.T, what, body string) {
	t.Helper()
	for _, m := range fullPageMarkers {
		if !strings.Contains(body, m) {
			t.Errorf("%s: answer is not a full page, missing %q", what, m)
		}
	}
}

// plainGet sends a GET with no HX-* header and checks for 200 and a full page.
func plainGet(t *testing.T, srv *httptest.Server, client *http.Client, path string) string {
	t.Helper()
	status, body := getBody(t, srv, client, path)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status %d, want 200", path, status)
	}
	mustBeFullPage(t, "GET "+path, body)
	return body
}

// plainAction posts a form with no HX-* header, checks for 303 and follows
// the Location to a full page.
func plainAction(t *testing.T, srv *httptest.Server, client *http.Client, path string, form url.Values) string {
	t.Helper()
	r := doPost(t, srv, client, path, form, nil)
	if r.Status != http.StatusSeeOther {
		t.Fatalf("POST %s: status %d, want 303", path, r.Status)
	}
	if r.Location == "" || !strings.HasPrefix(r.Location, "/") {
		t.Fatalf("POST %s: Location %q, want a local path", path, r.Location)
	}
	return plainGet(t, srv, client, r.Location)
}

func TestNoJSPagesAnswerFullHTML(t *testing.T) {
	fb := searchBackend()
	card := cardBackend()
	fb.OnCard = card.OnCard
	src := sourcesBackend()
	fb.OnSources, fb.OnStatus = src.OnSources, src.OnStatus
	q := queueBackend()
	fb.OnQueue, fb.OnCosts = q.OnQueue, q.OnCosts
	fb.OnSettings = settingsBackend().OnSettings
	fb.OnCards.V = feedPage1()

	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	for _, path := range []string{
		"/", "/search", "/search?q=sqlite", "/feed", "/cards/512",
		"/sources", "/queue", "/settings",
	} {
		t.Run(path, func(t *testing.T) { plainGet(t, srv, client, path) })
	}
}

// sideStatusDaemonRe and sideStatusSyncRe match the side status block of the
// shell: a Daemon and a Sync label, each with a state badge that carries a word.
var (
	sideStatusDaemonRe = regexp.MustCompile(`(?s)<aside id="side-status"[^>]*>.*?Daemon: <span class="state state-[a-z]+">([^<]+)</span>`)
	sideStatusSyncRe   = regexp.MustCompile(`(?s)<aside id="side-status"[^>]*>.*?Sync: <span class="state state-[a-z]+">([^<]+)</span>`)
)

// Every full page has the side status block with a Daemon and a Sync badge and
// a word, rendered on the server with no JavaScript.
//
// @created-by T016
// @spec FR-041 FR-012
func TestNoJSEveryPageHasSideStatus(t *testing.T) {
	fb := searchBackend()
	card := cardBackend()
	fb.OnCard = card.OnCard
	src := sourcesBackend()
	fb.OnSources, fb.OnStatus = src.OnSources, src.OnStatus
	q := queueBackend()
	fb.OnQueue, fb.OnCosts = q.OnQueue, q.OnCosts
	fb.OnSettings = settingsBackend().OnSettings
	fb.OnCards.V = feedPage1()

	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	for _, path := range []string{
		"/", "/search", "/feed", "/cards/512", "/sources", "/queue", "/settings",
	} {
		t.Run(path, func(t *testing.T) {
			body := plainGet(t, srv, client, path)
			for what, re := range map[string]*regexp.Regexp{
				"Daemon": sideStatusDaemonRe,
				"Sync":   sideStatusSyncRe,
			} {
				m := re.FindStringSubmatch(body)
				if m == nil {
					t.Errorf("GET %s: side status has no %s badge", path, what)
					continue
				}
				if strings.TrimSpace(html.UnescapeString(m[1])) == "" {
					t.Errorf("GET %s: side status %s badge has no word", path, what)
				}
			}
		})
	}
}

func TestNoJSFormActionsRedirectToFullPages(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSettings = settingsBackend().OnSettings
	fb.OnSettings.V[1].Value = 8.0 // carder.workers, default 2: a reset is a change
	fb.OnUpdate.V = shownSettings()

	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	save := formOfShown(fb.OnSettings.V)
	save.Set("carder.workers", "4")
	reset := formOfShown(fb.OnSettings.V)
	reset.Set("reset", "carder.workers")

	for name, c := range map[string]struct {
		path string
		form url.Values
	}{
		"sync all":       {"/sync", url.Values{"source": {""}}},
		"sync one":       {"/sync", url.Values{"source": {"claude-code"}}},
		"pause":          {"/pause", url.Values{}},
		"resume":         {"/resume", url.Values{}},
		"settings save":  {"/settings", save},
		"settings reset": {"/settings", reset},
	} {
		t.Run(name, func(t *testing.T) { plainAction(t, srv, client, c.path, c.form) })
	}
}

// moreLinkRe finds the plain link of the "Older cards" paging.
var moreLinkRe = regexp.MustCompile(`<a href="([^"]+)"[^>]*>Older cards</a>`)

// A save with no change answers 200 with the full page itself, not a redirect.
func TestNoJSSettingsNoChangeIsAFullPage(t *testing.T) {
	fb := settingsBackend()
	r, _, _ := postForm(t, fb, "/settings", formOfShown(fb.OnSettings.V), nil)
	if r.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.Status)
	}
	mustBeFullPage(t, "POST /settings with no change", r.Body)
}

func TestNoJSOlderCardsLinkLeadsToAFullPage(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards.V = feedPage1()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	body := plainGet(t, srv, client, "/feed")
	m := moreLinkRe.FindStringSubmatch(body)
	if m == nil {
		t.Fatal("feed page has no Older cards link")
	}
	plainGet(t, srv, client, html.UnescapeString(m[1]))
}
