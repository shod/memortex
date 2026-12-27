package panel

import (
	"context"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the summary page "/" (spec US1 scenarios 4, 6, 7; data-model.md
// Summary; research R10).
//
// @created-by T015
// @spec FR-072

// bannerText is the banner shown when the daemon is not available (FR-072).
const bannerText = "The daemon is not running. Start it with `memortex run` or from the tray."

// summaryBackend returns a fake backend with known data for the summary.
func summaryBackend() *fakeBackend {
	fb := newFakeBackend()
	synced := apiproto.Time{Time: time.Date(2026, 3, 10, 11, 50, 0, 0, time.UTC)}
	failedAt := apiproto.Time{Time: time.Date(2026, 3, 10, 9, 5, 0, 0, time.UTC)}
	fb.OnSources.V = apiproto.SourceList{Sources: []apiproto.Source{
		{
			ID: 1, Name: "claude-code", Kind: "claude-code", Enabled: true, IntervalS: 300,
			LastSync: &apiproto.SyncInfo{
				StartedAt: apiproto.Time{Time: synced.Add(-time.Minute)}, FinishedAt: &synced,
				Status: "ok", ItemsNew: 7, CardsCreated: 3,
			},
			Warnings: []apiproto.WarningDTO{},
		},
		{
			ID: 2, Name: "notes", Kind: "markdown", Enabled: true, IntervalS: 600,
			LastSync: &apiproto.SyncInfo{
				StartedAt: apiproto.Time{Time: failedAt.Add(-time.Minute)}, FinishedAt: &failedAt,
				Status: "failed", ItemsNew: 1, CardsCreated: 0, Error: "root is missing",
			},
			Warnings: []apiproto.WarningDTO{},
		},
		{ID: 3, Name: "never-synced", Kind: "markdown", Enabled: true, IntervalS: 600, Warnings: []apiproto.WarningDTO{}},
	}}
	cards := make([]apiproto.ShortCard, 0, 10)
	for i := range 10 {
		cards = append(cards, apiproto.ShortCard{
			ID:      int64(520 - i),
			Title:   "Summary card " + string(rune('A'+i)),
			Summary: "Short text " + string(rune('A'+i)),
			Type:    "note",
			Project: "acme-store",
			Date:    apiproto.Time{Time: time.Date(2026, 3, 9, 10, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Hour)},
		})
	}
	fb.OnCards.V = apiproto.CardPage{Cards: cards, NextCursor: "cur-2"}
	fb.OnCosts.V = apiproto.CostSummary{
		Today:  apiproto.CostDay{Day: "2026-03-10", USD: 0.25, Cards: 40},
		Month:  apiproto.CostMonth{FromDay: "2026-03-01", USD: 1.5, Cards: 300},
		Limits: apiproto.CostLimits{DailyUSD: 1.0, DailyCards: 200},
	}
	fb.OnStatus.V = apiproto.Status{State: "running"}
	return fb
}

// getBody sends GET path with the client and returns the status and the body.
func getBody(t *testing.T, srv *httptest.Server, client *http.Client, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+path, nil)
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

// mustContain fails the test (and goes on) for every missing text.
func mustContain(t *testing.T, body string, texts ...string) {
	t.Helper()
	for _, s := range texts {
		if !strings.Contains(body, s) {
			t.Errorf("page does not contain %q", s)
		}
	}
}

// mustMatch fails the test (and goes on) for every pattern with no match.
func mustMatch(t *testing.T, body string, patterns ...string) {
	t.Helper()
	for _, p := range patterns {
		if !regexp.MustCompile(p).MatchString(body) {
			t.Errorf("page has no match for %s", p)
		}
	}
}

func TestSummaryShowsSources(t *testing.T) {
	fb := summaryBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// Name, last sync time (local zone, CET in March), result, new items and cards.
	mustContain(t, body, "claude-code", "2026-03-10 12:50", "ok", "notes", "2026-03-10 10:05", "failed", "never-synced")
	mustMatch(t, body, `\b7\b`, `\b3\b`)
	if strings.Contains(html.UnescapeString(body), bannerText) {
		t.Error("banner shown while the daemon answers")
	}
	if strings.Contains(body, "possibly old") {
		t.Error("page marked old while the daemon answers")
	}
}

func TestSummaryShowsNewestCards(t *testing.T) {
	fb := summaryBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	_, body := getBody(t, srv, client, "/")
	fb.mu.Lock()
	got := fb.lastCards
	fb.mu.Unlock()
	if got.Limit != 10 {
		t.Errorf("Cards limit = %d, want 10", got.Limit)
	}
	for i := range 10 {
		mustContain(t, body, "Summary card "+string(rune('A'+i)))
	}
	mustContain(t, body, `href="/cards/520"`, `href="/cards/511"`)
}

func TestSummaryEscapesCardText(t *testing.T) {
	fb := summaryBackend()
	fb.OnCards.V.Cards[0].Title = "<script>alert(1)</script>"
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	_, body := getBody(t, srv, client, "/")
	if strings.Contains(body, "<script>alert(1)") {
		t.Error("card title is not escaped")
	}
	mustContain(t, body, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestSummaryShowsSpendAgainstLimits(t *testing.T) {
	fb := summaryBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	_, body := getBody(t, srv, client, "/")
	// Today and month spend, and the daily USD limit.
	mustContain(t, body, "$0.25", "$1.50", "$1.00")
	// Today and month card counts, and the daily card limit.
	mustMatch(t, body, `\b40\b`, `\b300\b`, `\b200\b`)
}

func TestSummaryShowsPause(t *testing.T) {
	fb := summaryBackend()
	fb.OnStatus.V.Paused = true
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	_, body := getBody(t, srv, client, "/")
	if !strings.Contains(strings.ToLower(body), "paused") {
		t.Error("page does not say that syncing is paused")
	}
}

func TestSummaryQuickSearchForm(t *testing.T) {
	srv, client := newTestPanel(t, summaryBackend())
	login(t, srv, client)

	_, body := getBody(t, srv, client, "/")
	forms := regexp.MustCompile(`(?s)<form\b[^>]*>`).FindAllString(body, -1)
	found := false
	for _, f := range forms {
		if strings.Contains(f, `action="/search"`) && regexp.MustCompile(`(?i)method="get"`).MatchString(f) {
			found = true
		}
	}
	if !found {
		t.Errorf("no GET form to /search, forms: %q", forms)
	}
	mustMatch(t, body, `<input\b[^>]*name="q"`)
}

func TestSummaryDaemonDownShowsCachedView(t *testing.T) {
	fb := summaryBackend()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	if status, _ := getBody(t, srv, client, "/"); status != http.StatusOK {
		t.Fatalf("first status = %d, want 200", status)
	}
	// The daemon goes away.
	down := apiclient.ErrNotRunning
	fb.OnSources.Err, fb.OnCards.Err, fb.OnCosts.Err, fb.OnStatus.Err = down, down, down, down

	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (the panel works)", status)
	}
	if !strings.Contains(html.UnescapeString(body), bannerText) {
		t.Error("banner is missing")
	}
	mustContain(t, body, "possibly old", "claude-code", "Summary card A", "$0.25")
}

func TestSummaryDaemonDownWithoutCache(t *testing.T) {
	fb := newFakeBackend()
	down := apiclient.ErrNotRunning
	fb.OnSources.Err, fb.OnCards.Err, fb.OnCosts.Err, fb.OnStatus.Err = down, down, down, down
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	if !strings.Contains(html.UnescapeString(body), bannerText) {
		t.Error("banner is missing")
	}
	if strings.Contains(body, "possibly old") {
		t.Error("an empty page is marked as old data")
	}
}

func TestSummaryGolden(t *testing.T) {
	srv, client := newTestPanel(t, summaryBackend())
	login(t, srv, client)

	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	// The golden file is created with -update by T019, when the page exists;
	// until then this test fails because the file is missing.
	golden(t, "summary", body)
}

// TestSummaryPausedGolden renders the summary page while syncing is paused.
func TestSummaryPausedGolden(t *testing.T) {
	fb := summaryBackend()
	fb.OnStatus.V.Paused = true
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "summary-paused", body)
}

// TestSummaryFixtureGolden renders the summary page with the fixture cards in
// the newest-cards list.
//
// @spec FR-023
func TestSummaryFixtureGolden(t *testing.T) {
	fb := summaryBackend()
	fb.useFixtureCards("")
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	golden(t, "summary-fixture", body)
}

// loadStatusFixture reads a status fixture from testdata/api.
func loadStatusFixture(t *testing.T, name string) apiproto.Status {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "api", name))
	if err != nil {
		t.Fatal(err)
	}
	var st apiproto.Status
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

// TestSummaryShowsMCPFailures checks the MCP failures line for the fixtures
// with and without the field, and that the error text is escaped.
//
// @created-by T058
// @spec FR-052
func TestSummaryShowsMCPFailures(t *testing.T) {
	cases := []struct {
		fixture string
		want    []string
		absent  []string
	}{
		{"status.json", []string{"MCP failures (24 h): 0<"}, []string{"last:"}},
		{"status_mcp_failures.json", []string{
			"MCP failures (24 h): 3 · last: search at 2026-03-10 10:05 — daemon &lt;b&gt;down&lt;/b&gt;",
		}, []string{"<b>down</b>"}},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			fb := summaryBackend()
			fb.OnStatus.V = loadStatusFixture(t, tc.fixture)
			srv, client := newTestPanel(t, fb)
			login(t, srv, client)

			status, body := getBody(t, srv, client, "/")
			if status != http.StatusOK {
				t.Fatalf("status = %d, want 200", status)
			}
			mustContain(t, body, tc.want...)
			for _, a := range tc.absent {
				if strings.Contains(body, a) {
					t.Errorf("page contains %q", a)
				}
			}
		})
	}
}

// exchangeStatus builds an exchange block with one run and one warning.
//
// @created-by T058
// @spec FR-017
func exchangeStatus() *apiproto.ExchangeStatus {
	finished := apiproto.Time{Time: time.Date(2026, 3, 10, 9, 5, 0, 0, time.UTC)}
	return &apiproto.ExchangeStatus{
		Enabled:  true,
		Instance: &apiproto.ExchangeInstance{ID: "01JXXXXXYYYYYYYYYYYYYYYYYY", Name: "home-pc"},
		LastRun: &apiproto.ExchangeLastRun{
			FinishedAt: finished, Status: "partial", Trigger: "timer",
			Export: apiproto.ExchangeExport{Written: 3, Updated: 1, Tombstones: 1},
			Import: apiproto.ExchangeImport{Imported: 50, Updated: 2, Deleted: 1, Unchanged: 940, Skipped: 4, Failed: 1},
		},
		Warnings: []apiproto.ExchangeWarning{{
			Folder: "cloudpc--01J0", Path: "cards/a.md", Kind: "partial", Message: "<b>bad</b> file",
		}},
	}
}

// TestSummaryShowsExchangeBlock checks the exchange block: the header, the last
// run, the counts and the warning, with the warning text escaped.
//
// @created-by T058
// @spec FR-017
func TestSummaryShowsExchangeBlock(t *testing.T) {
	fb := summaryBackend()
	fb.OnStatus.V.Exchange = exchangeStatus()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)

	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	mustContain(t, body,
		"Exchange: on (home-pc, 01JXXXXX…)",
		"last run: 2026-03-10 10:05 (timer), partial",
		"export: written 3, updated 1, tombstones 1",
		"import: imported 50, updated 2, deleted 1, unchanged 940, skipped 4, failed 1",
		"warning: cloudpc--01J0/cards/a.md: &lt;b&gt;bad&lt;/b&gt; file",
	)
	if strings.Contains(body, "<b>bad</b>") {
		t.Error("warning text is not escaped")
	}
}

// TestSummaryShowsExchangeOff checks the off line, and that a status without an
// exchange object shows no exchange line.
//
// @created-by T058
// @spec FR-017
func TestSummaryShowsExchangeOff(t *testing.T) {
	fb := summaryBackend()
	fb.OnStatus.V.Exchange = &apiproto.ExchangeStatus{}
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	_, body := getBody(t, srv, client, "/")
	mustContain(t, body, "Exchange: off (sync.dir is not set)")

	fb2 := summaryBackend()
	srv2, client2 := newTestPanel(t, fb2)
	login(t, srv2, client2)
	_, body = getBody(t, srv2, client2, "/")
	if strings.Contains(body, "Exchange:") {
		t.Error("exchange line without an exchange object")
	}
}

// TestNewExchangeBlockState checks the badge of the Exchange row for every
// state of the exchange object.
//
// @created-by T035
// @spec FR-031
func TestNewExchangeBlockState(t *testing.T) {
	if newExchangeBlock(nil) != nil {
		t.Error("nil exchange object: want a nil block")
	}
	withRun := func(status string) *apiproto.ExchangeStatus {
		return &apiproto.ExchangeStatus{Enabled: true, LastRun: &apiproto.ExchangeLastRun{Status: status}}
	}
	cases := []struct {
		name string
		ex   *apiproto.ExchangeStatus
		want StateBadge
	}{
		{"disabled", &apiproto.ExchangeStatus{}, StateBadge{Kind: "none", Word: "off"}},
		{"enabled without a run", &apiproto.ExchangeStatus{Enabled: true}, StateBadge{Kind: "ok", Word: "on"}},
		{"last run ok", withRun("ok"), StateBadge{Kind: "ok", Word: "on"}},
		{"last run partial", withRun("partial"), StateBadge{Kind: "warn", Word: "on"}},
		{"last run failed", withRun("failed"), StateBadge{Kind: "fail", Word: "on"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newExchangeBlock(tc.ex)
			if b == nil {
				t.Fatal("got a nil block")
			}
			if b.State != tc.want {
				t.Errorf("State = %+v, want %+v", b.State, tc.want)
			}
		})
	}
}

// TestSummaryExchangeGolden renders the summary page with an exchange object
// and checks that the Exchange row is the last row of the Sources panel.
//
// @created-by T035
// @spec FR-031
func TestSummaryExchangeGolden(t *testing.T) {
	fb := summaryBackend()
	fb.OnStatus.V.Exchange = exchangeStatus()
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	status, body := getBody(t, srv, client, "/")
	if status != http.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	rows := strings.Split(body, `<div class="source-row`)
	if len(rows) < 2 {
		t.Fatal("no source rows on the page")
	}
	if last := rows[len(rows)-1]; !strings.HasPrefix(last, ` source-exchange"`) {
		t.Errorf("the last source row is not the Exchange row: %.60q", last)
	}
	golden(t, "summary-exchange", body)
}
