package panel

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the card page "/cards/{id}" (spec US2 scenarios 4, 5 and 7;
// data-model.md Card; contracts/routes.md).
//
// @created-by T025
// @spec FR-033, FR-034

// cardBackend returns a fake backend with one full card that has every field.
func cardBackend() *fakeBackend {
	fb := newFakeBackend()
	fb.OnCard.V = apiproto.FullCard{
		ShortCard: apiproto.ShortCard{
			ID:      512,
			Title:   "Fix WAL busy error",
			Summary: "Set busy_timeout on the SQLite handle.\nThen retry the write.",
			Type:    "error_fix",
			Project: "acme-store",
			// 23:30 UTC is already the next day in the local zone (CET).
			Date: apiproto.Time{Time: time.Date(2026, 11, 6, 23, 30, 0, 0, time.UTC)},
		},
		Atoms: []apiproto.Atom{
			{Type: "decision", Text: "Use busy_timeout of 5000 ms."},
			{Type: "command", Text: "PRAGMA busy_timeout = 5000;"},
		},
		Keywords:   []string{"sqlite", "wal"},
		Importance: 4,
		Pinned:     true,
		Entities:   []apiproto.EntityRef{{Kind: "tool", Name: "SQLite"}},
		Related: []apiproto.ShortCard{
			{ID: 300, Title: "SQLite pragmas", Type: "note", Project: "acme-store"},
			{ID: 301, Title: "WAL mode notes", Type: "note", Project: "acme-store"},
		},
		Source: apiproto.CardSource{
			Name:        "claude-code",
			RecordKind:  "session",
			ExternalID:  "abc",
			RecordTitle: "Session abc",
			PathOrURL:   "/tmp/abc.jsonl",
		},
	}
	return fb
}

// getCard logs in and sends GET /cards/<id>.
func getCard(t *testing.T, fb *fakeBackend, id string) (int, string) {
	t.Helper()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/cards/"+id, nil)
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

func TestCardShowsFullCard(t *testing.T) {
	fb := cardBackend()
	status, body := getCard(t, fb, "512")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if n := fb.Count("Card"); n != 1 {
		t.Errorf("Card called %d times, want 1", n)
	}
	mustContain(t, body,
		"Fix WAL busy error",
		"Set busy_timeout on the SQLite handle.",
		// Atoms with their types.
		"decision", "Use busy_timeout of 5000 ms.",
		"command", "PRAGMA busy_timeout = 5000;",
		// Keywords, type, project, importance, entities.
		"sqlite", "wal", "error_fix", "acme-store", "SQLite",
		// Local date: 23:30 UTC is the next day in CET.
		"2026-11-07",
		// Source reference: source, file path, position.
		"claude-code", "/tmp/abc.jsonl", "Session abc",
	)
	mustMatch(t, body, `(?i)importance[^0-9]{0,40}4`, `(?i)pinned`)
}

func TestCardRelatedAreLinks(t *testing.T) {
	_, body := getCard(t, cardBackend(), "512")
	mustMatch(t, body,
		`<a[^>]*href="/cards/300"[^>]*>\s*SQLite pragmas`,
		`<a[^>]*href="/cards/301"[^>]*>\s*WAL mode notes`,
	)
}

func TestCardNotPinnedHasNoPinnedFlag(t *testing.T) {
	fb := cardBackend()
	fb.OnCard.V.Pinned = false
	_, body := getCard(t, fb, "512")
	if hasFold(body, "pinned") {
		t.Error("page shows the pinned flag for a card that is not pinned")
	}
}

func TestCardTextIsEscaped(t *testing.T) {
	fb := cardBackend()
	evil := "<img src=x onerror=alert(1)>"
	fb.OnCard.V.Title = "T " + evil
	fb.OnCard.V.Summary = evil
	fb.OnCard.V.Atoms[0].Text = evil
	_, body := getCard(t, fb, "512")
	if strings.Contains(body, evil) {
		t.Error("card text is not escaped")
	}
	mustContain(t, body, "&lt;img src=x onerror=alert(1)&gt;")
}

func TestCardTextKeepsLineBreaks(t *testing.T) {
	_, body := getCard(t, cardBackend(), "512")
	// The CSS shows .card-text with white-space: pre-wrap, so the raw newline
	// must stay in the HTML.
	re := regexp.MustCompile(`(?s)class="[^"]*\bcard-text\b[^"]*"[^>]*>[^<]*Set busy_timeout on the SQLite handle\.\nThen retry the write\.`)
	if !re.MatchString(body) {
		t.Error("summary does not keep its line break inside an element with class card-text")
	}
}

func TestCardNotFound(t *testing.T) {
	fb := cardBackend()
	fb.OnCard.Err = &apiproto.APIError{Code: apiproto.CodeNotFound, Message: "no such card"}
	status, body := getCard(t, fb, "999")
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", status)
	}
	mustContain(t, body, "Card not found")
	mustMatch(t, body, `<a[^>]*href="/search"`)
}

func TestCardNonNumberID(t *testing.T) {
	fb := cardBackend()
	for _, id := range []string{"abc", "12x", "-"} {
		status, body := getCard(t, fb, id)
		if status != http.StatusNotFound {
			t.Errorf("id %q: status = %d, want 404", id, status)
		}
		mustContain(t, body, "Card not found")
		mustMatch(t, body, `<a[^>]*href="/search"`)
	}
	if n := fb.Count("Card"); n != 0 {
		t.Errorf("Card called %d times for bad ids, want 0", n)
	}
}

// TestCardPagesHaveNoIDInHeader checks that the not-found Card pages show no "#<id>" span in the
// page header.
//
// @spec FR-034
func TestCardPagesHaveNoIDInHeader(t *testing.T) {
	fb := cardBackend()
	fb.OnCard.Err = &apiproto.APIError{Code: apiproto.CodeNotFound, Message: "no such card"}
	for _, id := range []string{"999", "abc"} {
		_, body := getCard(t, fb, id)
		if strings.Contains(body, `<span class="mono faint">#`) {
			t.Errorf("id %q: the not-found page has an id span in the header", id)
		}
	}
}

// TestCardGolden compares the Card page with testdata/card.golden.
// Regenerate the file with -update.
func TestCardGolden(t *testing.T) {
	status, body := getCard(t, cardBackend(), "512")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "card", body)
}

// TestCardOriginLine checks FR-017: the card page has an "Origin" row with the name for a card of
// another instance and no Origin line for an own card or a card without an origin.
//
// @created-by T044
// @spec FR-017
func TestCardOriginLine(t *testing.T) {
	cases := []struct {
		name   string
		origin apiproto.CardOrigin
		want   string // "" means no Origin row
	}{
		{"foreign", apiproto.CardOrigin{ID: "01J0000000000000000000C9", Name: "cloudpc"}, "cloudpc"},
		{"foreign without name", apiproto.CardOrigin{ID: "01J0000000000000000000C9"}, "01J0000000000000000000C9"},
		{"own", apiproto.CardOrigin{ID: "01J0000000000000000000A1", Own: true}, ""},
		{"none", apiproto.CardOrigin{}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := cardBackend()
			fb.OnCard.V.Origin = tc.origin
			_, body := getCard(t, fb, "512")
			// Feature 027 (FR-034): the origin is a row of the Details list.
			if tc.want == "" {
				if regexp.MustCompile(`<dt[^>]*>\s*Origin\s*</dt>`).MatchString(body) {
					t.Errorf("page has an Origin row: %s", body)
				}
				return
			}
			mustMatch(t, body, `<dt[^>]*>\s*Origin\s*</dt>\s*<dd[^>]*>\s*`+tc.want+`\s*</dd>`)
		})
	}
}

// TestCardShowsContradictionMarks checks that the marks show as links and that a
// card without marks has no mark block.
//
// @created-by T028
// @spec FR-012
func TestCardShowsContradictionMarks(t *testing.T) {
	fb := cardBackend()
	fb.OnCard.V.SupersededBy = []int64{1290}
	fb.OnCard.V.ConflictsWith = []int64{1301, 1302}
	_, body := getCard(t, fb, "512")
	mustContain(t, body,
		"Superseded by",
		`<a href="/cards/1290">#1290</a>`,
		"Conflicts with",
		`<a href="/cards/1301">#1301</a>, <a href="/cards/1302">#1302</a>`,
	)

	_, plain := getCard(t, cardBackend(), "512")
	for _, s := range []string{"Superseded by", "Conflicts with"} {
		if strings.Contains(plain, s) {
			t.Errorf("card without marks shows %q", s)
		}
	}
}

// fullRefreshCardBackend returns the card fixture with every field of the refreshed
// Card page (feature 027, US4): atoms, related cards, keywords, entities, importance,
// pinned, superseded-by, conflicts-with and a foreign origin.
//
// @created-by T040
// @spec FR-034
func fullRefreshCardBackend() *fakeBackend {
	fb := cardBackend()
	fb.OnCard.V.SupersededBy = []int64{1290}
	fb.OnCard.V.ConflictsWith = []int64{1301, 1302}
	fb.OnCard.V.Origin = apiproto.CardOrigin{ID: "01J0000000000000000000C9", Name: "cloudpc"}
	return fb
}

// TestCardRefreshHeader checks the page header: "Card" and the id as "#<id>" in a
// mono faint element, inside a two-column layout.
//
// @created-by T040
// @spec FR-034
func TestCardRefreshHeader(t *testing.T) {
	_, body := getCard(t, fullRefreshCardBackend(), "512")
	mustMatch(t, body,
		`<h1[^>]*>\s*Card\s*</h1>`,
		`<span[^>]*class="[^"]*\bmono\b[^"]*\bfaint\b[^"]*"[^>]*>\s*#512\s*</span>`,
		`class="[^"]*\bcols\b`,
		`class="[^"]*\bcol-main\b`,
		`class="[^"]*\bcol-side\b`,
	)
}

// TestCardRefreshPanelCounts checks the panel heads "Atoms" and "Related cards"
// with their counts, and the "Keywords" and "Entities" panels.
//
// @created-by T040
// @spec FR-034
func TestCardRefreshPanelCounts(t *testing.T) {
	_, body := getCard(t, fullRefreshCardBackend(), "512")
	mustMatch(t, body,
		`(?s)class="panel-head"[^>]*>\s*<h2[^>]*>\s*Atoms\s*</h2>\s*<span[^>]*>\s*2\s*</span>`,
		`(?s)class="panel-head"[^>]*>\s*<h2[^>]*>\s*Related cards\s*</h2>\s*<span[^>]*>\s*2\s*</span>`,
		`(?s)class="panel-head"[^>]*>\s*<h2[^>]*>\s*Keywords\s*</h2>`,
		`(?s)class="panel-head"[^>]*>\s*<h2[^>]*>\s*Entities\s*</h2>`,
	)
	// Keywords show as chips.
	mustMatch(t, body,
		`<[a-z]+[^>]*class="[^"]*\bchip\b[^"]*"[^>]*>\s*sqlite\s*<`,
		`<[a-z]+[^>]*class="[^"]*\bchip\b[^"]*"[^>]*>\s*wal\s*<`,
	)
}

// TestCardRefreshDetailsRows checks the "Details" panel: a dl with the labels
// Importance, Source, Record, Path, Superseded by, Conflicts with and Origin, and
// the right values.
//
// @created-by T040
// @spec FR-034
func TestCardRefreshDetailsRows(t *testing.T) {
	_, body := getCard(t, fullRefreshCardBackend(), "512")
	mustMatch(t, body,
		`(?s)class="panel-head"[^>]*>\s*<h2[^>]*>\s*Details\s*</h2>`,
		`<dl[^>]*>`,
		`<dt[^>]*>\s*Importance\s*</dt>\s*<dd[^>]*>[^<]*4`,
		`<dt[^>]*>\s*Pinned\s*</dt>`,
		`<dt[^>]*>\s*Source\s*</dt>\s*<dd[^>]*>[^<]*claude-code`,
		`<dt[^>]*>\s*Record\s*</dt>\s*<dd[^>]*>[^<]*Session abc`,
		`<dt[^>]*>\s*Path\s*</dt>\s*<dd[^>]*>[^<]*/tmp/abc\.jsonl`,
		`<dt[^>]*>\s*Superseded by\s*</dt>\s*<dd[^>]*>\s*<a[^>]*href="/cards/1290"[^>]*>\s*#1290\s*</a>`,
		`<dt[^>]*>\s*Conflicts with\s*</dt>\s*<dd[^>]*>\s*<a[^>]*href="/cards/1301"[^>]*>\s*#1301\s*</a>\s*,?\s*<a[^>]*href="/cards/1302"[^>]*>\s*#1302\s*</a>`,
		`<dt[^>]*>\s*Origin\s*</dt>\s*<dd[^>]*>[^<]*cloudpc`,
	)
}

// TestCardRefreshDetailsOmitsEmptyRows checks that a plain card has no rows for
// Superseded by, Conflicts with, Origin and Pinned.
//
// @created-by T040
// @spec FR-034
func TestCardRefreshDetailsOmitsEmptyRows(t *testing.T) {
	fb := cardBackend()
	fb.OnCard.V.Pinned = false
	_, body := getCard(t, fb, "512")
	mustMatch(t, body, `<dt[^>]*>\s*Importance\s*</dt>`)
	for _, label := range []string{"Pinned", "Superseded by", "Conflicts with", "Origin"} {
		if regexp.MustCompile(`<dt[^>]*>\s*` + label + `\s*</dt>`).MatchString(body) {
			t.Errorf("plain card has a Details row %q", label)
		}
	}
}

// TestCardFullGolden pins the markup of a card with superseded-by, conflicts-with and a
// foreign origin, so the refreshed Details rows are covered by a golden file.
//
// @created-by T043
// @spec FR-034
func TestCardFullGolden(t *testing.T) {
	status, body := getCard(t, fullRefreshCardBackend(), "512")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "card-full", body)
}

// Tests of the feedback block on the card page (feature 028, US5;
// contracts/ui.md "Panel card page"; contracts/http-api.md POST /feedback).

// markedCardBackend returns the card fixture with feedback marks and a scripted answer.
func markedCardBackend() *fakeBackend {
	fb := cardBackend()
	fb.OnCard.V.Feedback = &apiproto.Feedback{Useful: 3, Wrong: 2, MarkedWrong: true}
	fb.OnRate.V = apiproto.FeedbackAnswer{CardID: 512, Useful: 3, Wrong: 3}
	return fb
}

// feedbackBlockRe cuts the feedback block out of a page or a fragment.
var feedbackBlockRe = regexp.MustCompile(`(?s)<section id="card-feedback".*?</section>`)

// TestCardFeedbackBlockShowsCountsAndChip checks the counts, the "Marked wrong"
// chip and the form of the block.
//
// @created-by T047
// @spec FR-091
func TestCardFeedbackBlockShowsCountsAndChip(t *testing.T) {
	_, body := getCard(t, markedCardBackend(), "512")
	mustMatch(t, body,
		`(?s)<section id="card-feedback".*<h2[^>]*>\s*Feedback\s*</h2>`,
		`useful\s+3\s*·\s*wrong\s+2`,
		`<[a-z]+[^>]*class="[^"]*\bchip\b[^"]*"[^>]*>\s*Marked wrong\s*<`,
		`<form[^>]*action="/cards/512/feedback"[^>]*method="post"`,
		`<input[^>]*name="reason"`,
		`<button[^>]*name="verdict"[^>]*value="useful"[^>]*>\s*Useful\s*</button>`,
		`<button[^>]*name="verdict"[^>]*value="wrong"[^>]*>\s*Wrong\s*</button>`,
	)
}

// TestCardFeedbackBlockWithoutMarks checks that a card with no marks shows 0 and 0
// and no chip.
//
// @created-by T047
// @spec FR-091
func TestCardFeedbackBlockWithoutMarks(t *testing.T) {
	_, body := getCard(t, cardBackend(), "512")
	mustMatch(t, body, `useful\s+0\s*·\s*wrong\s+0`)
	if strings.Contains(body, "Marked wrong") {
		t.Error("card without marks shows the Marked wrong chip")
	}
}

// TestCardFeedbackPostCallsBackend checks the call of the daemon and the 303 for a
// request with no JavaScript.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackPostCallsBackend(t *testing.T) {
	fb := markedCardBackend()
	r, _, _ := postForm(t, fb, "/cards/512/feedback", url.Values{"verdict": {"wrong"}, "reason": {"the cache moved"}}, nil)
	if r.Status != http.StatusSeeOther || r.Location != "/cards/512" {
		t.Fatalf("status = %d, location = %q, want 303 to /cards/512", r.Status, r.Location)
	}
	want := apiproto.FeedbackRequest{CardID: 512, Verdict: "wrong", Reason: "the cache moved", Source: "user", Client: "panel"}
	if got := fb.LastRate(); got != want {
		t.Errorf("RateCard request = %+v, want %+v", got, want)
	}
	if n := fb.Count("RateCard"); n != 1 {
		t.Errorf("RateCard called %d times, want 1", n)
	}
}

// TestCardFeedbackPostUsefulWithoutReason checks the "useful" verdict with no reason.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackPostUsefulWithoutReason(t *testing.T) {
	fb := markedCardBackend()
	postForm(t, fb, "/cards/512/feedback", url.Values{"verdict": {"useful"}}, nil)
	want := apiproto.FeedbackRequest{CardID: 512, Verdict: "useful", Source: "user", Client: "panel"}
	if got := fb.LastRate(); got != want {
		t.Errorf("RateCard request = %+v, want %+v", got, want)
	}
}

// TestCardFeedbackPostHTMXRendersBlock checks that a partial htmx request gets
// only the new block, with the counts of the card.
//
// @created-by T047
// @spec FR-091
func TestCardFeedbackPostHTMXRendersBlock(t *testing.T) {
	fb := markedCardBackend()
	fb.OnCard.V.Feedback = &apiproto.Feedback{Useful: 3, Wrong: 3, MarkedWrong: true}
	r, _, _ := postForm(t, fb, "/cards/512/feedback", url.Values{"verdict": {"wrong"}}, map[string]string{"HX-Request": "true"})
	if r.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.Status)
	}
	if strings.Contains(r.Body, "<html") {
		t.Error("partial answer is a full page")
	}
	mustMatch(t, r.Body, `^\s*<section id="card-feedback"`, `useful\s+3\s*·\s*wrong\s+3`, `Marked wrong`)
}

// TestCardFeedbackValidationShownInline checks that a field problem of the daemon
// shows next to the reason field, for a full page and for a fragment, and that the
// text of the reason stays in the field.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackValidationShownInline(t *testing.T) {
	problem := &apiproto.APIError{
		Code: apiproto.CodeBadRequest, Message: "bad input",
		Fields: []apiproto.FieldProblem{{Name: "reason", Problem: "must be at most 500 characters"}},
	}
	form := url.Values{"verdict": {"wrong"}, "reason": {"my long reason"}}
	for _, hdr := range []map[string]string{nil, {"HX-Request": "true"}} {
		fb := markedCardBackend()
		fb.OnRate.Err = problem
		r, _, _ := postForm(t, fb, "/cards/512/feedback", form, hdr)
		wantStatus := http.StatusBadRequest
		if hdr != nil {
			wantStatus = http.StatusOK // htmx does not swap a 4xx answer
		}
		if r.Status != wantStatus {
			t.Fatalf("hdr %v: status = %d, want %d", hdr, r.Status, wantStatus)
		}
		block := feedbackBlockRe.FindString(r.Body)
		if block == "" {
			t.Fatalf("hdr %v: no feedback block in the answer", hdr)
		}
		mustMatch(t, block,
			`<input[^>]*name="reason"[^>]*value="my long reason"`,
			`(?s)name="reason".*?<[a-z]+[^>]*role="alert"[^>]*>\s*must be at most 500 characters`,
		)
	}
}

// TestCardFeedbackUnknownCard checks that a card that does not exist gives the 404 page.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackUnknownCard(t *testing.T) {
	for _, code := range []string{apiproto.CodeCardNotFound, apiproto.CodeNotFound} {
		fb := markedCardBackend()
		fb.OnRate.Err = &apiproto.APIError{Code: code, Message: "no such card"}
		r, _, _ := postForm(t, fb, "/cards/999/feedback", url.Values{"verdict": {"useful"}}, nil)
		if r.Status != http.StatusNotFound {
			t.Fatalf("code %s: status = %d, want 404", code, r.Status)
		}
		mustContain(t, r.Body, "Card not found")
	}
}

// TestCardFeedbackBadInput checks that a bad verdict and a bad id never reach the daemon.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackBadInput(t *testing.T) {
	cases := []struct {
		name, path string
		form       url.Values
		want       int
	}{
		{"unknown verdict", "/cards/512/feedback", url.Values{"verdict": {"great"}}, http.StatusBadRequest},
		{"no verdict", "/cards/512/feedback", url.Values{"reason": {"x"}}, http.StatusBadRequest},
		{"bad id", "/cards/abc/feedback", url.Values{"verdict": {"useful"}}, http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := markedCardBackend()
			r, _, _ := postForm(t, fb, tc.path, tc.form, nil)
			if r.Status != tc.want {
				t.Errorf("status = %d, want %d", r.Status, tc.want)
			}
			if n := fb.Count("RateCard"); n != 0 {
				t.Errorf("RateCard called %d times, want 0", n)
			}
		})
	}
}

// TestCardFeedbackDaemonError checks that another daemon error shows a message in the
// block and keeps the page.
//
// @created-by T047
// @spec FR-001
func TestCardFeedbackDaemonError(t *testing.T) {
	fb := markedCardBackend()
	fb.OnRate.Err = &apiproto.APIError{Code: apiproto.CodeInternal, Message: "boom"}
	r, _, _ := postForm(t, fb, "/cards/512/feedback", url.Values{"verdict": {"useful"}}, nil)
	if r.Status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", r.Status)
	}
	mustMatch(t, feedbackBlockRe.FindString(r.Body), `role="alert"[^>]*>\s*The mark was not saved`)
	mustContain(t, r.Body, "Fix WAL busy error")
}

// TestCardFeedbackGolden pins the markup of the feedback block of a marked card.
//
// @created-by T047
// @spec FR-091
func TestCardFeedbackGolden(t *testing.T) {
	status, body := getCard(t, markedCardBackend(), "512")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "card-feedback", body)
}
