package panel

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api/apitest"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Secret test (SC-004, FR-003, FR-082): the flows of US1-US5 run against a
// fake backend whose errors carry the daemon test token, and against the real
// apiBackend over a real internal/api server (good token, daemon down, wrong
// token). Every page body, header,
// cookie, /live message and the panel log are scanned. The token, a used login
// code and the panel secret must not appear anywhere. A sample query text and
// a sample card text must not appear in the log.
//
// @created-by T037
// @spec SC-004, FR-003, FR-082

// seen is one answer of the panel kept for the scan.
type seen struct {
	path string
	text string // status line, headers and body
}

// recorder is a RoundTripper that keeps every answer as text and hands the
// body on unchanged.
type recorder struct {
	next http.RoundTripper
	mu   sync.Mutex
	all  []seen
}

// RoundTrip implements http.RoundTripper.
func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := r.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	r.keep(req.URL.Path, resp.Status, resp.Header, body)
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// keep stores one answer as text.
func (r *recorder) keep(path, status string, h http.Header, body []byte) {
	var b strings.Builder
	b.WriteString(status + "\n")
	for k, vs := range h {
		for _, v := range vs {
			b.WriteString(k + ": " + v + "\n")
		}
	}
	b.Write(body)
	r.mu.Lock()
	r.all = append(r.all, seen{path: path, text: b.String()})
	r.mu.Unlock()
}

// secretPanel is a test panel with the request log of serve (withActivity)
// written to a temp file.
type secretPanel struct {
	srv    *httptest.Server
	client *http.Client
	rec    *recorder
	logf   string
}

// newSecretPanel starts the panel handler over be. Requests are logged the way
// serve logs them, to a file in the test temp dir.
func newSecretPanel(t *testing.T, be Backend) *secretPanel {
	t.Helper()
	logFile := filepath.Join(t.TempDir(), "memortex-panel.log")
	f, err := os.Create(logFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	log := logging.New(f, slog.LevelDebug) // the most the real log could hold

	clock := &testClock{t: fixedNow}
	auth := newAuthStore(clock.Now)
	ph := newHub(hubOptions{Backend: be})
	t.Cleanup(ph.Close)
	h := withActivity(Handler(Deps{Backend: be, Now: clock.Now, Secret: testPanelSecret, Auth: auth, Hub: ph}),
		newActivity(clock.Now), log)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{next: http.DefaultTransport}
	client := &http.Client{
		Jar:           jar,
		Transport:     rec,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	envs.Store(client, &testEnv{auth: auth, clock: clock})
	t.Cleanup(func() { envs.Delete(client) })
	return &secretPanel{srv: srv, client: client, rec: rec, logf: logFile}
}

// secretWorld holds the values that must stay out of the output.
type secretWorld struct {
	token  string
	query  string
	cardA  string // title of the open card
	cardB  string // summary of the open card
	cardC  string // title of a search hit
	cardD  string // title of a feed card
	used   string // a login code that was used
	cookie string // the session cookie value
}

// healthyBackend returns a fake with data for every page of US1-US5.
func healthyBackend(w *secretWorld) *fakeBackend {
	fb := cardBackend()
	fb.OnSources = summaryBackend().OnSources
	q := queueBackend()
	fb.OnCosts, fb.OnQueue = q.OnCosts, q.OnQueue
	s := searchBackend()
	fb.OnSearch, fb.OnCards = s.OnSearch, s.OnCards
	fb.OnSettings.V = shownSettings()
	fb.OnUpdate.V = shownSettings()
	fb.OnStatus.V = apiproto.Status{State: "running"}
	fb.Token = w.token

	fb.OnCard.V.Title = w.cardA
	fb.OnCard.V.Summary = w.cardB
	hits := append([]apiproto.SearchHit(nil), fb.OnSearch.V.Hits...)
	hits[0].Title = w.cardC
	fb.OnSearch.V.Hits = hits
	cards := append([]apiproto.ShortCard(nil), fb.OnCards.V.Cards...)
	cards[0].Title = w.cardD
	fb.OnCards.V.Cards = cards
	return fb
}

// failingBackend returns a fake whose every call fails with err.
func failingBackend(err error) *fakeBackend {
	fb := newFakeBackend()
	fb.OnStatus.Err, fb.OnSources.Err, fb.OnQueue.Err, fb.OnCosts.Err = err, err, err, err
	fb.OnSearch.Err, fb.OnCards.Err, fb.OnCard.Err = err, err, err
	fb.OnSettings.Err, fb.OnUpdate.Err = err, err
	fb.OnSync.Err, fb.OnPause.Err, fb.OnResume.Err = err, err, err
	fb.RediscoverErr, fb.EventsErr = err, err
	return fb
}

// liveFeed sends events to the upstream stream of the panel hub. When want is
// true, at least one event must reach /live, so the /live scan is not empty.
type liveFeed struct {
	emit func()
	want bool
}

// fakeFeed sends card events through the fake stream. It never blocks, so a
// stream that nobody reads cannot hang the test.
func fakeFeed(fb *fakeBackend) liveFeed {
	return liveFeed{
		emit: func() {
			select {
			case fb.stream.ch <- apiproto.Event{Name: apiproto.EventCardCreated, Data: []byte(`{"card_id":1,"project":"alpha"}`)}:
			default:
			}
		},
		want: fb.EventsErr == nil,
	}
}

// runFlows walks the pages and the actions of US1-US5, then reads /live.
func runFlows(t *testing.T, p *secretPanel, live liveFeed, w *secretWorld) {
	t.Helper()
	login(t, p.srv, p.client)
	for _, c := range p.client.Jar.Cookies(mustParse(t, p.srv.URL)) {
		if c.Name == sessionCookie {
			w.cookie = c.Value
		}
	}
	// A code works once: the second use is refused.
	w.used = envOf(t, p.client).auth.NewCode()
	if status, _ := getBody(t, p.srv, p.client, "/login?c="+url.QueryEscape(w.used)); status != http.StatusSeeOther {
		t.Fatalf("first use of a login code: status %d, want 303", status)
	}
	if status, _ := getBody(t, p.srv, p.client, "/login?c="+url.QueryEscape(w.used)); status == http.StatusSeeOther {
		t.Fatal("second use of a login code: status 303, want a refusal")
	}

	paths := []string{
		"/", "/search", "/search?q=" + url.QueryEscape(w.query), "/feed", "/feed?project=alpha",
		"/cards/512", "/cards/999999", "/sources", "/queue", "/settings", "/settings?saved=1",
		"/parts/summary-sources", "/parts/summary-cards", "/parts/summary-cost", "/parts/feed-top",
		"/parts/sources-list", "/parts/queue-counts", "/parts/cost", "/parts/status-banner",
		"/static/live.js", "/static/panel.css", "/static/VENDOR.md", "/nothing-here",
	}
	for _, path := range paths {
		getBody(t, p.srv, p.client, path)
	}

	form := formOfShown(shownSettings())
	form.Set("carder.workers", "4")
	posts := []struct {
		path string
		form url.Values
	}{
		{"/sync", url.Values{"source": {""}}},
		{"/sync", url.Values{"source": {"claude-code"}}},
		{"/pause", url.Values{}},
		{"/resume", url.Values{}},
		{"/settings", form},
	}
	for _, post := range posts {
		r := doPost(t, p.srv, p.client, post.path, post.form, nil)
		if r.Location != "" {
			getBody(t, p.srv, p.client, r.Location)
		}
	}

	// Wrong and right panel secret on the secret routes.
	for _, bearer := range []string{"Bearer wrong-" + w.token, "Bearer " + testPanelSecret} {
		for _, rt := range []struct{ method, path string }{{http.MethodPost, "/_login-code"}, {http.MethodGet, "/_ping"}} {
			req, err := http.NewRequestWithContext(context.Background(), rt.method, p.srv.URL+rt.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", bearer)
			resp, err := (&http.Client{Transport: p.rec}).Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
		}
	}

	readLive(t, p, live)
}

// readLive opens /live, sends events and keeps what arrives. When live.want
// is true it waits up to 3 s for the first card event and fails without one;
// otherwise it reads for 400 ms.
func readLive(t *testing.T, p *secretPanel, live liveFeed) {
	t.Helper()
	wait := 400 * time.Millisecond
	if live.want {
		wait = 3 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.srv.URL+"/live", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Jar: p.client.Jar}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()

	var (
		mu   sync.Mutex
		body bytes.Buffer
	)
	got := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		sc := bufio.NewScanner(resp.Body)
		seen := false
		for sc.Scan() {
			mu.Lock()
			body.WriteString(sc.Text() + "\n")
			mu.Unlock()
			if !seen && sc.Text() == "event: "+apiproto.EventCardCreated {
				seen = true
				close(got)
			}
		}
	}()
	// The hub keeps no history, so send until an event arrives or time is up.
	deadline := time.After(wait)
	tick := time.NewTicker(15 * time.Millisecond)
	defer tick.Stop()
	arrived := false
	for !arrived {
		live.emit()
		select {
		case <-got:
			arrived = true
		case <-tick.C:
		case <-deadline:
			if live.want {
				t.Fatalf("no card event reached /live within %v; the /live scan would prove nothing", wait)
			}
			arrived = true // the wait is over; keep what came
		}
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	p.rec.keep("/live", resp.Status, resp.Header, body.Bytes())
}

func mustParse(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// scan checks one pass: the secrets in every answer and the log.
func scan(t *testing.T, p *secretPanel, w *secretWorld) {
	t.Helper()
	logBytes, err := os.ReadFile(p.logf)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "request") {
		t.Fatalf("the panel log has no request lines; the scan would prove nothing:\n%s", logText)
	}

	everywhere := map[string]string{
		"daemon token": w.token,
		"panel secret": testPanelSecret,
		"used code":    w.used,
	}
	p.rec.mu.Lock()
	answers := append([]seen(nil), p.rec.all...)
	p.rec.mu.Unlock()
	if len(answers) < 20 {
		t.Fatalf("only %d answers were recorded; the flows did not run", len(answers))
	}
	for name, needle := range everywhere {
		if len(needle) < 8 {
			t.Fatalf("%s is too short to scan for", name)
		}
		for _, a := range answers {
			if strings.Contains(a.text, needle) {
				t.Errorf("%s leaked in the answer of %s", name, a.path)
			}
		}
		if strings.Contains(logText, needle) {
			t.Errorf("%s leaked in the panel log", name)
		}
	}
	inLogOnly := map[string]string{
		"query text":     w.query,
		"card title":     w.cardA,
		"card summary":   w.cardB,
		"hit title":      w.cardC,
		"feed card":      w.cardD,
		"session cookie": w.cookie,
	}
	for name, needle := range inLogOnly {
		if len(needle) < 8 {
			t.Fatalf("%s is too short to scan for", name)
		}
		if strings.Contains(logText, needle) {
			t.Errorf("%s leaked in the panel log", name)
		}
	}
}

func TestNoSecretLeaksInAnyOutput(t *testing.T) {
	newWorld := func() *secretWorld {
		return &secretWorld{
			token: testSecret(43),
			query: "needle-" + testSecret(12),
			cardA: "cardtitle-" + testSecret(12),
			cardB: "cardsummary-" + testSecret(12),
			cardC: "hittitle-" + testSecret(12),
			cardD: "feedtitle-" + testSecret(12),
		}
	}
	bearer := func(w *secretWorld) string { return "Authorization: Bearer " + w.token }

	cases := []struct {
		name string
		make func(w *secretWorld) *fakeBackend
	}{
		{"healthy daemon", healthyBackend},
		{"daemon down with token in error", func(w *secretWorld) *fakeBackend {
			return failingBackend(fmt.Errorf("dial %s: %w", bearer(w), apiclient.ErrNotRunning))
		}},
		{"daemon refuses with token in message", func(w *secretWorld) *fakeBackend {
			return failingBackend(&apiproto.APIError{Code: "internal", Message: "bad " + bearer(w)})
		}},
		{"unauthorized with token in error", func(w *secretWorld) *fakeBackend {
			return failingBackend(fmt.Errorf("%s: %w", bearer(w), apiclient.ErrUnauthorized))
		}},
		{"invalid settings with token in message", func(w *secretWorld) *fakeBackend {
			fb := healthyBackend(w)
			fb.OnUpdate.Err = &apiproto.APIError{Code: apiproto.CodeInvalidSettings, Message: "bad " + bearer(w)}
			fb.OnSync.Err = &apiproto.APIError{Code: "conflict", Message: "busy " + bearer(w)}
			return fb
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld()
			fb := tc.make(w)
			p := newSecretPanel(t, fb)
			runFlows(t, p, fakeFeed(fb), w)
			scan(t, p, w)
		})
	}
}

// TestNoSecretLeaksThroughTheRealAPIBackend runs the same flows and scan with
// the production apiBackend over a real internal/api server. The scanned token
// is the one in api.token, which apiBackend reads and sends as Authorization.
//
// @created-by T037
// @spec SC-004, FR-003
func TestNoSecretLeaksThroughTheRealAPIBackend(t *testing.T) {
	cases := []struct {
		name      string
		wrongFile bool // api.token holds a token the server refuses
		down      bool // the server stops before the flows
	}{
		{name: "good token"},
		{name: "daemon down", down: true},
		{name: "wrong api token", wrongFile: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := apitest.Start(t, 600) // /cards/512 exists
			token := srv.Token
			if tc.wrongFile {
				token = testSecret(43)
			}
			be := newAPIBackend(writeDiscovery(t, srv.Addr, token), func(string) string { return "" })
			if tc.down {
				srv.Close()
			}
			w := &secretWorld{
				token: token,
				query: "needle-" + testSecret(12),
				cardA: "cardtitle-" + testSecret(12),
				cardB: "cardsummary-" + testSecret(12),
				cardC: "hittitle-" + testSecret(12),
				cardD: "feedtitle-" + testSecret(12),
			}
			healthy := !tc.down && !tc.wrongFile
			live := liveFeed{
				emit: func() {
					srv.Events.Publish(apiproto.Event{Name: apiproto.EventCardCreated, Data: []byte(`{"card_id":1,"project":"perf-0"}`)})
				},
				want: healthy,
			}
			p := newSecretPanel(t, be)
			runFlows(t, p, live, w)
			scan(t, p, w)
			if tc.wrongFile && srv.Token == token {
				t.Fatal("the wrong token equals the server token")
			}
			// The real path ran: a healthy run shows cards, a failed one the banner.
			_, body := getBody(t, p.srv, p.client, "/search?q="+url.QueryEscape(apitest.PerfQueries()[0]))
			if why := searchPageFailure(body); healthy != (why == "") {
				t.Errorf("search page over the real backend: healthy=%v, failure=%q", healthy, why)
			}
		})
	}
}
