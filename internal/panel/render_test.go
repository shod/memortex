package panel

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T014
// @spec FR-080

func renderLayout(t *testing.T, p Page) string {
	t.Helper()
	r, err := newRenderer()
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r.render(rec, "", p)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %q", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// TestBareLayoutThenPage renders the bare layout first and then a page file.
// Before T019 the bare layout ran r.base, and the next Clone failed.
//
// @created-by T019
func TestBareLayoutThenPage(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"", "summary.html", "", "summary.html"} {
		rec := httptest.NewRecorder()
		r.render(rec, file, Page{Title: "Summary", Data: PageView{Data: summaryData{}}})
		if rec.Code != http.StatusOK {
			t.Fatalf("render %q: status = %d, body %q", file, rec.Code, rec.Body.String())
		}
	}
}

func TestLayoutEscapesTitle(t *testing.T) {
	body := renderLayout(t, Page{Title: "<script>alert(1)</script>", Banner: "<b>x</b>"})
	if strings.Contains(body, "<script>alert(1)") || strings.Contains(body, "<b>x</b>") {
		t.Fatalf("unescaped text in page:\n%s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("escaped title missing:\n%s", body)
	}
}

func TestLayoutParts(t *testing.T) {
	body := renderLayout(t, Page{Title: "Summary", Active: "feed"})
	for _, want := range []string{
		`hx-boost="true"`, `/static/htmx.min.js`, `/static/live.js`, `/static/panel.css`,
		`href="/"`, `href="/search"`, `href="/feed" aria-current="page"`,
		`href="/sources"`, `href="/queue"`, `href="/settings"`, `id="status-banner"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("layout lacks %q", want)
		}
	}
	// The CSP forbids inline script and style.
	if regexp.MustCompile(`(?i)<script(\s[^>]*)?>\s*[^<\s]`).MatchString(body) || strings.Contains(body, "style=") {
		t.Errorf("layout has inline script or style:\n%s", body)
	}
}

// shellPages is the seven pages of the panel with the nav link each marks as
// the current page and the form its header carries (design "Shell").
var shellPages = []struct {
	path    string
	current string // href of the one link with aria-current="page"; "" for none
	form    string // "quick" (quick search), "filter" (Feed project filter) or "" (none)
}{
	{"/", "/", "quick"},
	{"/search", "/search", ""},
	{"/feed", "/feed", "filter"},
	{"/cards/512", "", "quick"},
	{"/sources", "/sources", "quick"},
	{"/queue", "/queue", "quick"},
	{"/settings", "/settings", ""},
}

// shellPanelBody fetches every shell page from the test panel.
func shellPanelBody(t *testing.T) map[string]string {
	t.Helper()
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

	bodies := make(map[string]string, len(shellPages))
	for _, p := range shellPages {
		bodies[p.path] = plainGet(t, srv, client, p.path)
	}
	return bodies
}

var currentLinkRe = regexp.MustCompile(`<a href="([^"]*)"[^>]*aria-current="page"`)

// Each page marks exactly one nav link as current; the Card page marks none.
//
// @created-by T018
// @spec FR-080
func TestShellMarksOneCurrentLink(t *testing.T) {
	bodies := shellPanelBody(t)
	for _, p := range shellPages {
		t.Run(p.path, func(t *testing.T) {
			got := currentLinkRe.FindAllStringSubmatch(bodies[p.path], -1)
			if p.current == "" {
				if len(got) != 0 {
					t.Errorf("GET %s: marks %d links with aria-current, want none", p.path, len(got))
				}
				return
			}
			if len(got) != 1 || got[0][1] != p.current {
				t.Errorf("GET %s: aria-current links = %v, want exactly %q", p.path, got, p.current)
			}
		})
	}
}

// pageHead returns the content of the header.page-head element.
func pageHead(t *testing.T, body string) string {
	t.Helper()
	const open = `<header class="page-head">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatalf("page has no %s", open)
	}
	rest := body[i+len(open):]
	j := strings.Index(rest, "</header>")
	if j < 0 {
		t.Fatal("page-head header is not closed")
	}
	return rest[:j]
}

// The page header carries the quick search on Summary, Card, Sources and
// Queue, the project filter on Feed, and no form on Search and Settings.
//
// @created-by T018
// @spec FR-080
func TestShellHeaderForm(t *testing.T) {
	bodies := shellPanelBody(t)
	for _, p := range shellPages {
		t.Run(p.path, func(t *testing.T) {
			head := pageHead(t, bodies[p.path])
			quick := strings.Contains(head, `action="/search"`) && strings.Contains(head, `name="q"`)
			filter := strings.Contains(head, `action="/feed"`) && strings.Contains(head, `name="project"`)
			forms := strings.Count(head, "<form")
			switch p.form {
			case "quick":
				if !quick || forms != 1 {
					t.Errorf("GET %s: header lacks the quick search form (forms=%d)", p.path, forms)
				}
			case "filter":
				if !filter || forms != 1 {
					t.Errorf("GET %s: header lacks the project filter form (forms=%d)", p.path, forms)
				}
			default:
				if forms != 0 {
					t.Errorf("GET %s: header has %d forms, want none", p.path, forms)
				}
			}
		})
	}
}

func TestRenderHelpers(t *testing.T) {
	if got := formatMoney(0); got != "$0.00" {
		t.Errorf("money zero = %q", got)
	}
	if got := formatMoney(1.2); got != "$1.20" {
		t.Errorf("money = %q", got)
	}
	if got := formatScore(0.5); got != "0.50" {
		t.Errorf("score = %q", got)
	}
	if got := formatDate(time.Date(2026, 7, 1, 10, 30, 0, 0, time.UTC)); got != "2026-07-01 12:30" {
		t.Errorf("date = %q (want Europe/Warsaw)", got)
	}
	if got := formatDate(time.Time{}); got != "-" {
		t.Errorf("zero date = %q", got)
	}
}

// TestHHMM checks the feed row time: local 15:04, "-" for the zero time
// (research R8). The test zone is Europe/Warsaw (see helpers_test.go).
//
// @created-by T023
func TestHHMM(t *testing.T) {
	cases := []struct {
		name string
		in   time.Time
		want string
	}{
		{"summer, UTC+2", time.Date(2026, 7, 1, 10, 30, 0, 0, time.UTC), "12:30"},
		{"winter, UTC+1", time.Date(2026, 1, 15, 8, 5, 0, 0, time.UTC), "09:05"},
		{"crosses midnight", time.Date(2026, 3, 9, 23, 30, 0, 0, time.UTC), "00:30"},
		{"zero time", time.Time{}, "-"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := hhmm(c.in); got != c.want {
				t.Errorf("hhmm(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// TestWeekday checks the English weekday name in the local zone (research R8).
//
// @created-by T023
func TestWeekday(t *testing.T) {
	cases := []struct {
		name string
		in   time.Time
		want string
	}{
		// 2026-07-01 is a Wednesday.
		{"same day", time.Date(2026, 7, 1, 10, 30, 0, 0, time.UTC), "Wednesday"},
		// 23:30 UTC on Tuesday is already Wednesday 00:30 in Warsaw.
		{"local day is next", time.Date(2026, 3, 10, 23, 30, 0, 0, time.UTC), "Wednesday"},
		{"monday", time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC), "Monday"},
		{"zero time", time.Time{}, "-"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := weekday(c.in); got != c.want {
				t.Errorf("weekday(%v) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// execCardRow runs the "card-row" sub-template for one card.
func execCardRow(t *testing.T, card apiproto.ShortCard) string {
	t.Helper()
	r, err := newRenderer()
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := r.page("")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, "card-row", card); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// TestCardRow checks the card row of every fixture card: type label, title
// link, project and date in one .card-meta line, summary in .card-summary.
//
// @created-by T027
// @spec FR-025
func TestCardRow(t *testing.T) {
	for _, card := range fixtureCards() {
		t.Run(card.Type, func(t *testing.T) {
			out := execCardRow(t, card)
			wantClass := "type-" + card.Type
			if card.Type == fixtureUnknownType {
				wantClass = "type-unknown"
			}
			meta := regexp.MustCompile(`(?s)<div class="card-meta">(.*?)</div>`).FindStringSubmatch(out)
			if meta == nil {
				t.Fatalf("no .card-meta line:\n%s", out)
			}
			for _, want := range []string{
				`class="type ` + wantClass + `"`,
				`<a href="/cards/` + strconv.FormatInt(card.ID, 10) + `">`,
				"alpha",
				formatDate(card.Date.Time),
			} {
				if !strings.Contains(meta[1], want) {
					t.Errorf(".card-meta lacks %q:\n%s", want, meta[1])
				}
			}
			if !strings.Contains(out, `<p class="card-summary">`) {
				t.Errorf("no .card-summary:\n%s", out)
			}
			if strings.Contains(out, "style=") {
				t.Errorf("card row has a style attribute:\n%s", out)
			}
		})
	}
}

// The title is escaped, and the emoji and CJK characters stay as they are.
//
// @created-by T027
// @spec FR-025
func TestCardRowEscapesTitle(t *testing.T) {
	cards := fixtureCards()
	for _, c := range cards {
		if c.Type == "run" {
			if out := execCardRow(t, c); !strings.Contains(out, ">"+fixtureEmojiCJKTitle+"</a>") {
				t.Errorf("emoji/CJK title changed:\n%s", out)
			}
		}
	}
	bad := cards[0]
	bad.Title = "<b>x</b>"
	bad.Summary = "<i>y</i>"
	out := execCardRow(t, bad)
	if strings.Contains(out, "<b>x") || strings.Contains(out, "<i>y") ||
		!strings.Contains(out, "&lt;b&gt;x&lt;/b&gt;") || !strings.Contains(out, "&lt;i&gt;y&lt;/i&gt;") {
		t.Errorf("title or summary not escaped:\n%s", out)
	}
}

// A card without a project shows no project text, and a card without a
// summary shows no .card-summary.
//
// @created-by T027
// @spec FR-025
func TestCardRowOptionalParts(t *testing.T) {
	c := fixtureCards()[0]
	c.Project, c.Summary = "", ""
	out := execCardRow(t, c)
	if strings.Contains(out, `class="muted"`) || strings.Contains(out, "card-summary") {
		t.Errorf("empty project or summary rendered:\n%s", out)
	}
}

// TestNoRawTemplateHTML fails when a Go file uses template.HTML( with input
// that is not a string literal (research R5).
func TestNoRawTemplateHTML(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	call := regexp.MustCompile(`template\.HTML\(\s*(\S)`)
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllSubmatch(src, -1) {
			if c := m[1][0]; c != '"' && c != '`' {
				t.Errorf("%s: template.HTML( with non-constant input", f)
			}
		}
	}
}
