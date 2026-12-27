package panel

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the sources page "/sources" and its actions "POST /sync",
// "POST /pause" and "POST /resume" (spec US4 scenarios 1-4; FR-050, FR-051,
// FR-052; contracts/routes.md and live.md).
//
// The tests rely on this markup: the live part is the element with
// id="sources-list"; every sync button is a <button> whose text is
// "Sync now" inside a form that posts to /sync with the hidden field
// "source" (empty for all sources); a paused daemon disables every such
// button. The 303 answer of an action goes to "/sources" and may carry a
// "msg" key that the page maps to a fixed text; the tests follow the
// Location header by hand.
//
// @created-by T030
// @spec FR-050, FR-051, FR-052

// Fixed texts of the sources page.
const (
	msgAlreadyRunning = "already running"
	msgPaused         = "The daemon is paused. Resume first."
)

// sourcesBackend returns a fake with three sources: a finished sync with
// numbers and a warning, a source that syncs now and a disabled one.
func sourcesBackend() *fakeBackend {
	fb := newFakeBackend()
	synced := apiproto.Time{Time: time.Date(2026, 3, 10, 11, 50, 0, 0, time.UTC)}
	fb.OnSources.V = apiproto.SourceList{Sources: []apiproto.Source{
		{
			ID: 1, Name: "claude-code", Kind: "claude-code-sessions", Enabled: true, IntervalS: 300,
			LastSync: &apiproto.SyncInfo{
				StartedAt: apiproto.Time{Time: synced.Add(-time.Minute)}, FinishedAt: &synced,
				Status: "partial", ItemsNew: 17, SegmentsNew: 29, CardsCreated: 23, ParseErrors: 41,
				Error: "two files are unreadable",
			},
			Warnings: []apiproto.WarningDTO{{
				Source: "claude-code", Kind: "format", Message: "Unknown record type seen",
				RaisedAt: apiproto.Time{Time: synced.Time},
			}},
		},
		{
			ID: 2, Name: "notes", Kind: "markdown-folder", Enabled: true, IntervalS: 600,
			LastSync: &apiproto.SyncInfo{StartedAt: apiproto.Time{Time: synced.Time}, Status: "running"},
			Warnings: []apiproto.WarningDTO{},
		},
		{ID: 3, Name: "old-wiki", Kind: "wiki-export", Enabled: false, IntervalS: 3600, Warnings: []apiproto.WarningDTO{}},
	}}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

// formReply is the answer to an action request.
type formReply struct {
	Status   int
	Location string
	Body     string
	Header   http.Header
}

// postForm logs in and sends POST path with the form. The request carries the
// panel origin, as a browser does, unless hdr overrides it.
func postForm(t *testing.T, fb *fakeBackend, path string, form url.Values, hdr map[string]string) (formReply, *httptest.Server, *http.Client) {
	t.Helper()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	return doPost(t, srv, client, path, form, hdr), srv, client
}

// doPost sends POST path with the form on an existing test panel.
func doPost(t *testing.T, srv *httptest.Server, client *http.Client, path string, form url.Values, hdr map[string]string) formReply {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, srv.URL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", srv.URL)
	for k, v := range hdr {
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
	return formReply{Status: resp.StatusCode, Location: resp.Header.Get("Location"), Body: string(b), Header: resp.Header}
}

// followSources checks the 303 to /sources and returns the page it leads to.
func followSources(t *testing.T, srv *httptest.Server, client *http.Client, r formReply) string {
	t.Helper()
	if r.Status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", r.Status)
	}
	if r.Location != "/sources" && !strings.HasPrefix(r.Location, "/sources?") {
		t.Fatalf("Location = %q, want /sources", r.Location)
	}
	status, body := getBody(t, srv, client, r.Location)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", r.Location, status)
	}
	return body
}

// syncButtons returns the opening tags of every "Sync now" button.
func syncButtons(body string) []string {
	return regexp.MustCompile(`(?is)<button[^>]*>\s*Sync now`).FindAllString(body, -1)
}

func TestSourcesShowsEachSource(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body,
		"claude-code", "claude-code-sessions", "notes", "markdown-folder", "old-wiki", "wiki-export",
		"partial", "17", "23", "41", "two files are unreadable", "Unknown record type seen",
	)
	// The interval is shown in seconds or in minutes.
	mustMatch(t, body, `300|5 min`, `600|10 min`, `2026-03-10`)
	if !hasFold(body, "disabled") {
		t.Error("the disabled source does not show its flag")
	}
	if !hasFold(body, "enabled") {
		t.Error("the enabled sources do not show their flag")
	}
}

func TestSourcesRunningSourceShowsSyncing(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/sources")
	if n := strings.Count(strings.ToLower(body), "syncing"); n != 1 {
		t.Errorf("\"syncing\" appears %d times, want 1 (only the source without finished_at)", n)
	}
}

func TestSourcesNeverSyncedSource(t *testing.T) {
	// A source with no last sync must render without a failure.
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK || !strings.Contains(body, "old-wiki") {
		t.Fatalf("status = %d, old-wiki shown = %v", status, strings.Contains(body, "old-wiki"))
	}
}

func TestSourcesHasSyncButtons(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/sources")
	buttons := syncButtons(body)
	if len(buttons) < 2 {
		t.Fatalf("found %d Sync now buttons, want one per enabled source and one for all", len(buttons))
	}
	for _, b := range buttons {
		if strings.Contains(strings.ToLower(b), "disabled") {
			t.Errorf("sync button is disabled while the daemon runs: %s", b)
		}
	}
	mustMatch(t, body,
		`(?is)<form[^>]*action="/sync"[^>]*>.*?name="source"[^>]*value="claude-code"`,
		`(?is)<form[^>]*action="/pause"`,
	)
	if !hasFold(body, "Pause") {
		t.Error("page has no Pause button")
	}
}

func TestSourcesSyncOneSource(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{"claude-code"}, Busy: []string{}}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	followSources(t, srv, client, r)
	if got := fb.Count("Sync"); got != 1 {
		t.Fatalf("Sync called %d times, want 1", got)
	}
	if fb.lastSync != "claude-code" {
		t.Errorf("Sync source = %q, want claude-code", fb.lastSync)
	}
}

func TestSourcesSyncAll(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{"claude-code", "notes"}, Busy: []string{}}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {""}}, nil)
	followSources(t, srv, client, r)
	if fb.Count("Sync") != 1 || fb.lastSync != "" {
		t.Errorf("Sync calls = %d, source = %q; want 1 call with an empty source", fb.Count("Sync"), fb.lastSync)
	}
}

func TestSourcesSyncWithoutSourceField(t *testing.T) {
	fb := sourcesBackend()
	r, srv, client := postForm(t, fb, "/sync", url.Values{}, nil)
	followSources(t, srv, client, r)
	if fb.Count("Sync") != 1 || fb.lastSync != "" {
		t.Errorf("Sync calls = %d, source = %q; want 1 call with an empty source", fb.Count("Sync"), fb.lastSync)
	}
}

func TestSourcesSyncBusyIsAMessageNotAnError(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{}, Busy: []string{"claude-code"}}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	body := followSources(t, srv, client, r)
	mustContain(t, body, msgAlreadyRunning)
	if hasFold(body, "daemon refused") || hasFold(body, "error:") {
		t.Error("a busy source is shown as an error")
	}
}

func TestSourcesSyncStartedShowsNoBusyMessage(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{"claude-code"}, Busy: []string{}}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	body := followSources(t, srv, client, r)
	if hasFold(body, msgAlreadyRunning) {
		t.Error("page says \"already running\" after a started sync")
	}
}

func TestSourcesSyncWhilePausedShowsMessage(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.Err = &apiproto.APIError{Code: "paused", Message: "sync is paused"}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	body := followSources(t, srv, client, r)
	mustContain(t, body, msgPaused)
}

func TestSourcesSyncOtherErrorIsNotLost(t *testing.T) {
	// An unknown failure must not look like a started sync or leak details.
	fb := sourcesBackend()
	fb.OnSync.Err = &apiproto.APIError{Code: "internal", Message: "boom secret detail"}
	r, srv, client := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, nil)
	if r.Status >= 500 && r.Status != http.StatusBadGateway && r.Status != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want a handled answer", r.Status)
	}
	if strings.Contains(r.Body, "boom secret detail") {
		t.Error("raw daemon error text leaked into the answer")
	}
	if r.Status == http.StatusSeeOther {
		_, body := getBody(t, srv, client, r.Location)
		if strings.Contains(body, "boom secret detail") {
			t.Error("raw daemon error text leaked into the page")
		}
	}
}

func TestSourcesMessageIsNeverEchoed(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/sources?msg=%3Cscript%3Ealert(1)%3C%2Fscript%3E")
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "alert(1)") {
		t.Error("the msg value is echoed into the page")
	}
	_, body = getBody(t, srv, client, "/sources?msg=not-a-known-key")
	if strings.Contains(body, "not-a-known-key") {
		t.Error("an unknown msg key is echoed into the page")
	}
}

func TestSourcesPause(t *testing.T) {
	fb := sourcesBackend()
	fb.OnPause.V = apiproto.SyncAnswer{Started: []string{}, Busy: []string{}, Paused: true}
	// The fake keeps no state: the page reads the pause from the status.
	fb.OnStatus.V.Paused = true
	r, srv, client := postForm(t, fb, "/pause", url.Values{}, nil)
	body := followSources(t, srv, client, r)
	if fb.Count("Pause") != 1 {
		t.Fatalf("Pause called %d times, want 1", fb.Count("Pause"))
	}
	mustContain(t, body, "Paused", "Resume")
	mustMatch(t, body, `(?is)<form[^>]*action="/resume"`)
	buttons := syncButtons(body)
	if len(buttons) == 0 {
		t.Fatal("no Sync now buttons on the paused page")
	}
	for _, b := range buttons {
		if !strings.Contains(strings.ToLower(b), "disabled") {
			t.Errorf("sync button is not disabled while paused: %s", b)
		}
	}
	if regexp.MustCompile(`(?is)<form[^>]*action="/pause"`).MatchString(body) {
		t.Error("paused page still offers Pause")
	}
}

func TestSourcesResume(t *testing.T) {
	fb := sourcesBackend()
	fb.OnResume.V = apiproto.SyncAnswer{Started: []string{}, Busy: []string{}, Paused: false}
	r, srv, client := postForm(t, fb, "/resume", url.Values{}, nil)
	body := followSources(t, srv, client, r)
	if fb.Count("Resume") != 1 {
		t.Fatalf("Resume called %d times, want 1", fb.Count("Resume"))
	}
	for _, b := range syncButtons(body) {
		if strings.Contains(strings.ToLower(b), "disabled") {
			t.Errorf("sync button is disabled after resume: %s", b)
		}
	}
}

func TestSourcesHXActionsReturnSourcesList(t *testing.T) {
	cases := []struct {
		name string
		path string
		form url.Values
		set  func(*fakeBackend)
		call string
	}{
		{"sync", "/sync", url.Values{"source": {"claude-code"}}, func(fb *fakeBackend) {
			fb.OnSync.V = apiproto.SyncAnswer{Started: []string{"claude-code"}, Busy: []string{}}
		}, "Sync"},
		{"pause", "/pause", url.Values{}, func(fb *fakeBackend) {
			fb.OnPause.V = apiproto.SyncAnswer{Paused: true}
			fb.OnStatus.V.Paused = true
		}, "Pause"},
		{"resume", "/resume", url.Values{}, func(*fakeBackend) {}, "Resume"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := sourcesBackend()
			tc.set(fb)
			r, _, _ := postForm(t, fb, tc.path, tc.form, map[string]string{"HX-Request": "true"})
			if r.Status != http.StatusOK {
				t.Fatalf("status = %d, want 200", r.Status)
			}
			mustContain(t, r.Body, `id="sources-list"`, "claude-code", "notes")
			for _, s := range []string{"<html", "<nav"} {
				if hasFold(r.Body, s) {
					t.Errorf("partial contains %q, want the sources list only", s)
				}
			}
			if fb.Count(tc.call) != 1 {
				t.Errorf("%s called %d times, want 1", tc.call, fb.Count(tc.call))
			}
			if !strings.Contains(r.Header.Get("Vary"), "HX-Request") {
				t.Errorf("Vary = %q, want HX-Request", r.Header.Get("Vary"))
			}
		})
	}
}

func TestSourcesHXBusyShowsMessageInList(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSync.V = apiproto.SyncAnswer{Started: []string{}, Busy: []string{"claude-code"}}
	r, _, _ := postForm(t, fb, "/sync", url.Values{"source": {"claude-code"}}, map[string]string{"HX-Request": "true"})
	if r.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", r.Status)
	}
	mustContain(t, r.Body, msgAlreadyRunning)
}

func TestSourcesBoostedPostGetsRedirect(t *testing.T) {
	// A boosted request needs the full page, so it gets the 303, not the part.
	fb := sourcesBackend()
	r, _, _ := postForm(t, fb, "/pause", url.Values{}, map[string]string{"HX-Request": "true", "HX-Boosted": "true"})
	if r.Status != http.StatusSeeOther {
		t.Errorf("status = %d, want 303", r.Status)
	}
}

func TestSourcesForeignOriginChangesNothing(t *testing.T) {
	for _, path := range []string{"/sync", "/pause", "/resume"} {
		t.Run(path, func(t *testing.T) {
			fb := sourcesBackend()
			r, _, _ := postForm(t, fb, path, url.Values{"source": {"claude-code"}}, map[string]string{"Origin": "http://evil.example"})
			if r.Status != http.StatusForbidden {
				t.Errorf("status = %d, want 403", r.Status)
			}
			if calls := fb.Calls(); len(calls) != 0 {
				t.Errorf("foreign POST reached the backend: %v", calls)
			}
		})
	}
}

func TestSourcesActionsNeedPost(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	for _, path := range []string{"/sync", "/pause", "/resume"} {
		status, _ := getBody(t, srv, client, path)
		if status != http.StatusMethodNotAllowed {
			t.Errorf("GET %s: status = %d, want 405", path, status)
		}
	}
}

func TestSourcesPartSourcesList(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/parts/sources-list")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body, `id="sources-list"`, "claude-code", "notes")
	if hasFold(body, "<html") {
		t.Error("part contains a full page")
	}
}

func TestSourcesDaemonDownShowsBanner(t *testing.T) {
	fb := sourcesBackend()
	fb.OnSources.Err = apiclient.ErrNotRunning
	fb.OnStatus.Err = fb.OnSources.Err
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if strings.Contains(body, "claude-code") {
		t.Error("page shows sources that were never read")
	}
	if !strings.Contains(html.UnescapeString(body), bannerText) {
		t.Errorf("page has no daemon banner %q", bannerText)
	}
}

func TestSourcesGolden(t *testing.T) {
	srv, client := newTestPanel(t, sourcesBackend())
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// The golden file is created with -update by T032, when the page exists;
	// until then this test fails because the file is missing.
	golden(t, "sources", body)
}

// TestSourcesPausedGolden renders the sources page while syncing is paused.
func TestSourcesPausedGolden(t *testing.T) {
	fb := sourcesBackend()
	fb.OnStatus.V.Paused = true
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/sources")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "sources-paused", body)
}

func TestSourcesActionWhileDaemonDownShowsStartCommand(t *testing.T) {
	// A stopped daemon has no log: the notice names the start command.
	cases := []struct {
		name string
		path string
		form url.Values
		set  func(*fakeBackend)
	}{
		{"sync", "/sync", url.Values{"source": {"claude-code"}}, func(fb *fakeBackend) {
			fb.OnSync.Err = apiclient.ErrNotRunning
		}},
		{"pause", "/pause", url.Values{}, func(fb *fakeBackend) {
			fb.OnPause.Err = apiclient.ErrNotRunning
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/plain", func(t *testing.T) {
			fb := sourcesBackend()
			tc.set(fb)
			r, srv, client := postForm(t, fb, tc.path, tc.form, nil)
			if r.Status != http.StatusSeeOther || r.Location != "/sources?msg="+msgKeyDown {
				t.Fatalf("answer = %d %q, want 303 /sources?msg=%s", r.Status, r.Location, msgKeyDown)
			}
			body := html.UnescapeString(followSources(t, srv, client, r))
			mustContain(t, body, bannerText)
			if strings.Contains(body, "See the daemon log") {
				t.Error("a stopped daemon is sent to the daemon log")
			}
		})
		t.Run(tc.name+"/htmx", func(t *testing.T) {
			fb := sourcesBackend()
			tc.set(fb)
			r, _, _ := postForm(t, fb, tc.path, tc.form, map[string]string{"HX-Request": "true"})
			if r.Status != http.StatusOK {
				t.Fatalf("status = %d, want 200", r.Status)
			}
			body := html.UnescapeString(r.Body)
			mustContain(t, body, `id="sources-list"`, bannerText)
			if strings.Contains(body, "See the daemon log") || strings.Contains(body, apiclient.ErrNotRunning.Error()) {
				t.Error("the answer shows the wrong reason or raw error text")
			}
		})
	}
}
