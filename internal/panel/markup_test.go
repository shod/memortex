package panel

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiproto"
)

// Markup test (research R10, FR-043, SC-001): every page and every live part
// must carry no inline style and must not reach another host. The panel
// serves its own CSS and scripts only.
//
// Rules checked on every body:
//   - no style attribute and no <style element (case-insensitive);
//   - no "http://" and no "https://" anywhere in the body. This is the strict
//     rule of R10 (the whole body, not only attributes). The fixtures hold no
//     URL as data, so the strict rule is safe here;
//   - every URL attribute (src, srcset, href, xlink:href, action, formaction,
//     poster; quoted or not) starts with "/", "#" or "?", and not with "//";
//     every hx-get, hx-post, hx-put, hx-delete and hx-patch value starts with "/";
//   - every <script> element has a src of /static/htmx.min.js or
//     /static/live.js, and no inline code.
//
// @created-by T050
// @spec FR-043

var (
	markupStyleAttrRe = regexp.MustCompile(`(?i)[\s"']style\s*=`)
	markupStyleElemRe = regexp.MustCompile(`(?i)<style\b`)
	markupURLRe       = regexp.MustCompile(`(?i)https?://`)
	// markupRefRe finds every URL attribute with a double-quoted, single-quoted
	// or unquoted value. Group 1 is the name, group 2 the value with its quotes.
	markupRefRe = regexp.MustCompile(
		`(?i)(?:^|[\s"'])(srcset|src|href|xlink:href|action|formaction|poster|hx-get|hx-post|hx-put|hx-delete|hx-patch)\s*=\s*("[^"]*"|'[^']*'|[^\s>"']+)`)
	markupScriptRe    = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	markupScriptOpen  = regexp.MustCompile(`(?i)<script\b`)
	markupScriptSrcRe = regexp.MustCompile(`(?i)\ssrc\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>"']+))`)
)

// markupUnquote removes one pair of quotes from an attribute value.
func markupUnquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// markupURLOK reports whether u is a local reference: it starts with "/", "#"
// or "?", but not with "//". An hx-* attribute must start with "/" only.
func markupURLOK(name, u string) bool {
	if u == "" || strings.HasPrefix(u, "//") {
		return false
	}
	allowed := "/#?"
	if strings.HasPrefix(strings.ToLower(name), "hx-") {
		allowed = "/"
	}
	return strings.ContainsAny(u[:1], allowed)
}

// markupRefURLs returns the URLs of one attribute value. A srcset holds a list.
func markupRefURLs(name, v string) []string {
	if !strings.EqualFold(name, "srcset") {
		return []string{v}
	}
	var out []string
	for _, item := range strings.Split(v, ",") {
		if f := strings.Fields(item); len(f) > 0 {
			out = append(out, f[0])
		} else {
			out = append(out, "")
		}
	}
	return out
}

// markupScriptSrc returns the src value of a script tag, or "" and false.
func markupScriptSrc(attrs string) (string, bool) {
	m := markupScriptSrcRe.FindStringSubmatch(attrs)
	if m == nil {
		return "", false
	}
	for _, g := range m[1:] {
		if g != "" {
			return g, true
		}
	}
	return "", true
}

// markupSnippet returns the text around position i of body, for messages.
func markupSnippet(body string, i int) string {
	from, to := max(i-40, 0), min(i+80, len(body))
	return strings.ReplaceAll(body[from:to], "\n", " ")
}

// markupProblems returns one text for every rule that body breaks.
func markupProblems(body string) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	if body == "" {
		return []string{"empty body"}
	}
	if loc := markupStyleAttrRe.FindStringIndex(body); loc != nil {
		add("style attribute: ...%s...", markupSnippet(body, loc[0]))
	}
	if loc := markupStyleElemRe.FindStringIndex(body); loc != nil {
		add("<style element: ...%s...", markupSnippet(body, loc[0]))
	}
	if loc := markupURLRe.FindStringIndex(body); loc != nil {
		add("absolute URL: ...%s...", markupSnippet(body, loc[0]))
	}
	for _, m := range markupRefRe.FindAllStringSubmatchIndex(body, -1) {
		name := body[m[2]:m[3]]
		v := html.UnescapeString(markupUnquote(body[m[4]:m[5]]))
		for _, u := range markupRefURLs(name, v) {
			if !markupURLOK(name, u) {
				add("%s value %q does not start with /, # or ? (hx-*: /), or starts with //: ...%s...", name, u, markupSnippet(body, m[2]))
			}
		}
	}
	scripts := markupScriptRe.FindAllStringSubmatch(body, -1)
	if open := len(markupScriptOpen.FindAllString(body, -1)); open != len(scripts) {
		add("found %d <script> tags but %d complete script elements", open, len(scripts))
	}
	for _, s := range scripts {
		src, ok := markupScriptSrc(s[1])
		switch {
		case !ok:
			add("inline <script>: %q", strings.TrimSpace(s[2]))
		case src != "/static/htmx.min.js" && src != "/static/live.js":
			add("unexpected script src %q", src)
		case strings.TrimSpace(s[2]) != "":
			add("script with src %q has inline code", src)
		}
	}
	return out
}

// checkMarkup fails the test for every rule that body breaks.
func checkMarkup(t *testing.T, body string) {
	t.Helper()
	for _, p := range markupProblems(body) {
		t.Error(p)
	}
}

// markupBackend returns a fake with data for all seven pages and all parts.
func markupBackend() *fakeBackend {
	fb := searchBackend()
	card := cardBackend()
	fb.OnCard = card.OnCard
	src := sourcesBackend()
	fb.OnSources, fb.OnStatus = src.OnSources, src.OnStatus
	q := queueBackend()
	fb.OnQueue, fb.OnCosts = q.OnQueue, q.OnCosts
	fb.OnSettings = settingsBackend().OnSettings
	fb.OnCards.V = feedPage1()
	return fb
}

// markupDown makes every call of the fake fail, like a daemon that is down.
func markupDown(fb *fakeBackend) {
	down := errors.New("connection refused")
	fb.OnStatus.Err = down
	fb.OnSources.Err = down
	fb.OnQueue.Err = down
	fb.OnCosts.Err = down
	fb.OnSearch.Err = down
	fb.OnCards.Err = down
	fb.OnCard.Err = down
	fb.OnSettings.Err = down
}

var (
	markupPages = []string{
		"/", "/search", "/search?q=sqlite", "/feed", "/cards/512",
		"/sources", "/queue", "/settings",
	}
	markupParts = []string{
		"summary-sources", "summary-cards", "summary-cost", "feed-top",
		"sources-list", "queue-counts", "cost", "side-status", "status-banner",
	}
)

// markupName builds a subtest name such as "paused/settings".
func markupName(state, path string) string {
	n := strings.NewReplacer("?", "-", "=", "-", "/parts/", "part-").Replace(strings.TrimPrefix(path, "/"))
	if n == "" {
		n = "summary"
	}
	return state + "/" + strings.ReplaceAll(n, "/", "-")
}

// Stable markers of the three states. The banner element is always present;
// it carries the attribute "hidden" unless the daemon is down.
const (
	markupPausedText   = "Syncing is paused."
	markupSyncBar      = `class="notice sync-bar"`
	markupBannerHidden = `hx-swap="outerHTML" hidden>`
	markupDownText     = "The daemon is not running."
)

type markupState struct {
	name  string
	setup func(*fakeBackend)
	// paused and down tell which marker the pages must carry.
	paused, down bool
}

var markupStates = []markupState{
	{name: "running", setup: func(*fakeBackend) {}},
	{name: "paused", setup: func(fb *fakeBackend) { fb.OnStatus.V.Paused = true }, paused: true},
	{name: "down", setup: markupDown, down: true},
}

// checkMarkupState asserts one exact marker per state, so that the three
// states cannot silently become the same.
func checkMarkupState(t *testing.T, st markupState, srv *httptest.Server, client *http.Client) {
	t.Helper()
	get := func(p string) string {
		t.Helper()
		status, body := getBody(t, srv, client, p)
		if status != http.StatusOK {
			t.Fatalf("GET %s: status %d, want 200", p, status)
		}
		return body
	}
	summary, sources, banner := get("/"), get("/sources"), get("/parts/status-banner")
	if got := strings.Contains(summary, markupPausedText); got != st.paused {
		t.Errorf("summary has the paused notice = %v, want %v", got, st.paused)
	}
	if got := strings.Contains(sources, markupSyncBar) && strings.Contains(sources, markupPausedText); got != st.paused {
		t.Errorf("sources page has the paused sync bar = %v, want %v", got, st.paused)
	}
	for name, body := range map[string]string{"summary": summary, "sources": sources, "banner part": banner} {
		if got := strings.Contains(body, markupDownText); got != st.down {
			t.Errorf("%s has the daemon-down text = %v, want %v", name, got, st.down)
		}
	}
	if got := !strings.Contains(banner, markupBannerHidden); got != st.down {
		t.Errorf("banner part is visible = %v, want %v", got, st.down)
	}
}

// checkPage runs the markup rules on one body and fails on every problem.
func checkPage(t *testing.T, body string) {
	t.Helper()
	for _, p := range markupProblems(body) {
		t.Error(p)
	}
}

func TestMarkupHasNoInlineStyleNoForeignHostNoInlineScript(t *testing.T) {
	for _, st := range markupStates {
		fb := markupBackend()
		st.setup(fb)
		srv, client := newTestPanel(t, fb)
		login(t, srv, client)

		t.Run(st.name+"/markers", func(t *testing.T) { checkMarkupState(t, st, srv, client) })

		for _, p := range markupPages {
			t.Run(markupName(st.name, p), func(t *testing.T) {
				status, body := getBody(t, srv, client, p)
				if status != http.StatusOK {
					t.Fatalf("GET %s: status %d, want 200", p, status)
				}
				checkPage(t, body)
			})
		}
		for _, name := range markupParts {
			p := "/parts/" + name
			t.Run(markupName(st.name, p), func(t *testing.T) {
				status, body := getBody(t, srv, client, p)
				if status != http.StatusOK {
					t.Fatalf("GET %s: status %d, want 200", p, status)
				}
				checkPage(t, body)
			})
		}
	}
}

// The other HTML answers: error pages and htmx partials (research R10).
func TestMarkupOtherResponses(t *testing.T) {
	hx := map[string]string{"HX-Request": "true"}
	for _, st := range markupStates {
		t.Run(st.name, func(t *testing.T) {
			newPanel := func(setup func(*fakeBackend)) (*httptest.Server, *http.Client, *fakeBackend) {
				fb := markupBackend()
				st.setup(fb)
				if setup != nil {
					setup(fb)
				}
				srv, client := newTestPanel(t, fb)
				login(t, srv, client)
				return srv, client, fb
			}
			notFound := func(fb *fakeBackend) {
				fb.OnCard.Err = &apiproto.APIError{Code: apiproto.CodeNotFound, Message: "no such card"}
			}
			check := func(t *testing.T, status, want int, body string, contains ...string) {
				t.Helper()
				if status != want {
					t.Fatalf("status %d, want %d", status, want)
				}
				mustContain(t, body, contains...)
				checkMarkup(t, body)
			}

			t.Run("card-bad-id", func(t *testing.T) {
				srv, client, _ := newPanel(nil)
				status, body := getBody(t, srv, client, "/cards/abc")
				check(t, status, http.StatusNotFound, body, "Card not found")
			})
			t.Run("card-unknown-id", func(t *testing.T) {
				srv, client, _ := newPanel(notFound)
				status, body := getBody(t, srv, client, "/cards/999")
				check(t, status, http.StatusNotFound, body, "Card not found")
			})
			t.Run("settings-422", func(t *testing.T) {
				srv, client, fb := newPanel(func(fb *fakeBackend) {
					fb.OnUpdate.Err = &apiproto.APIError{
						Code: apiproto.CodeInvalidSettings, Message: "some settings are not valid",
						Fields: []apiproto.FieldProblem{{Name: "budget.daily_usd", Problem: "must be at most 100"}},
					}
				})
				form := formOfShown(fb.OnSettings.V)
				form.Set("budget.daily_usd", "250")
				r := doPost(t, srv, client, "/settings", form, nil)
				if st.down {
					// A daemon that is down answers 503, not 422 (the fake fails the read first).
					check(t, r.Status, http.StatusServiceUnavailable, r.Body)
					return
				}
				check(t, r.Status, http.StatusUnprocessableEntity, r.Body, "must be at most 100")
			})
			for _, p := range []string{"/search?q=sqlite", "/feed"} {
				t.Run("hx-"+markupName("", p)[1:], func(t *testing.T) {
					srv, client, _ := newPanel(nil)
					status, body := getFeed(t, srv, client, p, hx)
					if st.down && body == "" {
						// A down daemon gives an empty partial: nothing to render.
						if status != http.StatusOK {
							t.Fatalf("status %d, want 200", status)
						}
						return
					}
					check(t, status, http.StatusOK, body)
					if hasFold(body, "<html") {
						t.Errorf("partial of %s is a full page", p)
					}
				})
			}
			for _, p := range []string{"/sync", "/pause", "/resume"} {
				t.Run("hx-post-"+p[1:], func(t *testing.T) {
					srv, client, _ := newPanel(nil)
					r := doPost(t, srv, client, p, url.Values{"source": {"claude-code"}}, hx)
					check(t, r.Status, http.StatusOK, r.Body, `id="sources-list"`)
				})
			}
		})
	}
}

// The checker itself must catch each broken rule.
func TestMarkupCheckerCatchesViolations(t *testing.T) {
	for name, body := range map[string]string{
		"style attr":           `<p style="color:red">x</p>`,
		"style attr single":    `<p style='color:red'>x</p>`,
		"style attr upper":     `<p STYLE="color:red">x</p>`,
		"style elem":           `<STYLE>p{}</STYLE>`,
		"http":                 `<p>see http://x.test</p>`,
		"https":                `<p>see https://x.test</p>`,
		"link https":           `<link rel="stylesheet" href="https://x.test/a.css">`,
		"relative src":         `<img src="logo.png">`,
		"abs href":             `<a href="//x.test/">x</a>`,
		"single quoted href":   `<a href='//x.test/'>x</a>`,
		"single quoted rel":    `<img src='logo.png'>`,
		"unquoted src":         `<img src=//cdn/x>`,
		"unquoted link href":   `<link rel=stylesheet href=//cdn/a.css>`,
		"srcset foreign":       `<img srcset="/a.png 1x, //cdn/b.png 2x">`,
		"srcset relative":      `<img srcset='a.png 1x'>`,
		"action https":         `<form action="https://x.test/p" method="post"></form>`,
		"action protocol-rel":  `<form action="//x.test/p" method="post"></form>`,
		"formaction":           `<button formaction="//x.test/p">x</button>`,
		"formaction relative":  `<button formaction="p">x</button>`,
		"poster":               `<video poster="p.png"></video>`,
		"xlink href":           `<svg><use xlink:href="//x.test/s.svg#a"></use></svg>`,
		"hx-get https":         `<div hx-get="https://x.test/p"></div>`,
		"hx-post protocol-rel": `<div hx-post="//x.test/p"></div>`,
		"hx-get fragment":      `<div hx-get="#a"></div>`,
		"hx-delete relative":   `<div hx-delete="p"></div>`,
		"inline js":            `<script>alert(1)</script>`,
		"other js":             `<script src="/static/other.js"></script>`,
		"other js single":      `<script src='/static/other.js'></script>`,
		"foreign js unquoted":  `<script src=//cdn/x.js></script>`,
	} {
		t.Run(name, func(t *testing.T) {
			if len(markupProblems(body)) == 0 {
				t.Errorf("checker accepted %q", body)
			}
		})
	}
}

// Allowed markup must pass, so the checker does not raise false alarms.
func TestMarkupCheckerAcceptsAllowedMarkup(t *testing.T) {
	for name, body := range map[string]string{
		"links":         `<a href="/sources">x</a> <a href='#top'>y</a> <a href="?q=1">z</a>`,
		"link css":      `<link rel="stylesheet" href="/static/app.css">`,
		"img":           `<img src="/static/logo.png" srcset="/a.png 1x, /b.png 2x">`,
		"form":          `<form action="/settings" method="post"><button formaction="/sync">x</button></form>`,
		"htmx":          `<div hx-get="/parts/cost" hx-post='/sync' hx-trigger="load"></div>`,
		"script":        `<script src="/static/htmx.min.js"></script><script src="/static/live.js"></script>`,
		"script single": `<script src='/static/live.js'></script>`,
		"data attr":     `<div data-src="x" class="srcset">ok</div>`,
	} {
		t.Run(name, func(t *testing.T) {
			if p := markupProblems(body); len(p) != 0 {
				t.Errorf("checker rejected %q: %v", body, p)
			}
		})
	}
}
