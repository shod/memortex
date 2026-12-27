package panel

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests of the quality page "/quality" and the action "POST /quality/rebuild"
// (spec 028 US5; contracts/ui.md, section "Panel page /quality").
//
// The golden files are created by T046 with -update after review; until then
// the golden tests fail on purpose.
//
// @created-by T045
// @spec FR-091

// qualityHxTrigger is the live trigger of the quality parts (contracts/ui.md).
const qualityHxTrigger = `hx-trigger="brain:quality.built from:body, brain:feedback.recorded from:body, brain:reload from:body"`

// qualityTime builds an API time.
func qualityTime(t time.Time) apiproto.Time { return apiproto.Time{Time: t} }

// qualityReportFixture is a built report with every block filled.
func qualityReportFixture() apiproto.QualityReport {
	built := qualityTime(fixedNow.Add(-2 * time.Hour))
	return apiproto.QualityReport{
		BuiltAt: &built, Status: "ok",
		Total: 120, NotChecked: 0, Thin: 18, DupGroups: 2, DupCards: 5,
		Unused: 31, Useful: 7, Wrong: 4, UnusedDays: 60,
		ByOrigin: map[string]apiproto.QualityCounts{
			"llm":      {Total: 90, Thin: 12, DupCards: 4, Unused: 20, Wrong: 3},
			"own":      {Total: 25, Thin: 5, DupCards: 1, Unused: 10, Wrong: 1},
			"imported": {Total: 5, Thin: 1},
		},
		Worst: []apiproto.QualityWorstCard{
			{
				ID: 41, Title: "Worst card alpha", Project: "alpha", Type: "decision",
				Date: qualityTime(time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)), Origin: "llm",
				Reasons: []string{"wrong", "thin"}, Wrong: 2,
			},
			{
				ID: 42, Title: "Worst card beta", Project: "beta", Type: "fact",
				Date: qualityTime(time.Date(2026, 2, 20, 9, 0, 0, 0, time.UTC)), Origin: "own",
				Reasons: []string{"unused"},
			},
		},
		Groups: []apiproto.QualityDupGroup{
			{Group: 1, Score: 92, Cards: []apiproto.QualityDupCard{
				{
					ID: 51, Title: "Dup card newer", Project: "alpha", Type: "decision",
					Date: qualityTime(time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)), Supersedes: 52,
				},
				{
					ID: 52, Title: "Dup card older", Project: "alpha", Type: "decision",
					Date: qualityTime(time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)),
				},
			}},
			{Group: 2, Score: 88, Cards: []apiproto.QualityDupCard{
				{
					ID: 61, Title: "Dup card three", Project: "beta", Type: "fact",
					Date: qualityTime(time.Date(2026, 3, 4, 9, 0, 0, 0, time.UTC)),
				},
				{
					ID: 62, Title: "Dup card four", Project: "beta", Type: "fact",
					Date: qualityTime(time.Date(2026, 3, 3, 9, 0, 0, 0, time.UTC)),
				},
			}},
		},
	}
}

// newQualityPanel starts a logged-in panel over a fake with the report.
func newQualityPanel(t *testing.T, rep apiproto.QualityReport) (*fakeBackend, *httptest.Server, *http.Client) {
	t.Helper()
	fb := newFakeBackend()
	fb.OnQuality.V = rep
	fb.ProjectsList = []string{"alpha", "beta"}
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	return fb, srv, client
}

// getQuality fetches path and requires status 200.
func getQuality(t *testing.T, srv *httptest.Server, client *http.Client, path string) string {
	t.Helper()
	status, body := getBody(t, srv, client, path)
	if status != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200", path, status)
	}
	return body
}

func TestQualityPageShowsTilesAndOrigins(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "Quality", "Total", "120", "Thin", "18", "15%",
		"Duplicate groups", "Unused", "31", "Marked wrong", "By origin",
		"llm", "own", "imported", "Built ", "Rebuild now")
	if strings.Contains(body, "Not built yet") {
		t.Error(`a built report must not say "Not built yet"`)
	}
}

func TestQualityPageWorstCardsWithReasonChips(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "Worst cards", `href="/cards/41"`, "Worst card alpha",
		`href="/cards/42"`, "Worst card beta", "decision", "alpha")
	// Reason chips: the first card is wrong and thin, the second is unused.
	i := strings.Index(body, "Worst card alpha")
	j := strings.Index(body, "Worst card beta")
	if i < 0 || j < i {
		t.Fatalf("worst cards are not in order (alpha at %d, beta at %d)", i, j)
	}
	first, second := body[i:j], body[j:]
	for _, want := range []string{"wrong", "thin"} {
		if !strings.Contains(first, want) {
			t.Errorf("first worst card misses the %q chip", want)
		}
	}
	if !strings.Contains(second, "unused") {
		t.Error(`second worst card misses the "unused" chip`)
	}
}

func TestQualityPageDuplicateGroupsShowSupersedes(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "Duplicate groups", "92", "88",
		`href="/cards/51"`, "Dup card newer", `href="/cards/52"`, "Dup card older",
		`href="/cards/61"`, `href="/cards/62"`, "supersedes")
	if n := strings.Count(body, "supersedes"); n != 1 {
		t.Errorf("the supersedes note appears %d times, want 1 (one card has a supersedes link)", n)
	}
}

func TestQualityPageHasLiveTrigger(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, qualityHxTrigger)
}

func TestQualityPageRebuildForm(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, `action="/quality/rebuild"`, "Rebuild now")
	if !strings.Contains(strings.ToLower(body), `method="post"`) {
		t.Error("the Rebuild now form must use method=post")
	}
}

func TestQualityFiltersStayInURL(t *testing.T) {
	fb, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality?project=alpha&namespace=work")
	fb.mu.Lock()
	got := fb.lastQuality
	fb.mu.Unlock()
	if got.Project != "alpha" || got.Namespace != "work" {
		t.Fatalf("Quality filter = %+v, want project alpha, namespace work", got)
	}
	// The live part keeps the filter, so a reload shows the same slice.
	mustContain(t, body, "project=alpha", "namespace=work")
	// The project select lists the projects.
	mustContain(t, body, `name="project"`, `value="beta"`)
}

func TestQualityRebuildPostsAndRedirects(t *testing.T) {
	fb := newFakeBackend()
	fb.OnQuality.V = qualityReportFixture()
	fb.OnRebuild.V = apiproto.QualityRebuildAnswer{Queued: true}
	r, _, _ := postForm(t, fb, "/quality/rebuild", url.Values{}, nil)
	if r.Status != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", r.Status)
	}
	if r.Location != "/quality" && !strings.HasPrefix(r.Location, "/quality?") {
		t.Fatalf("Location = %q, want /quality", r.Location)
	}
	if n := fb.Count("RebuildQuality"); n != 1 {
		t.Errorf("RebuildQuality calls = %d, want 1", n)
	}
}

func TestQualityNeverBuilt(t *testing.T) {
	_, srv, client := newQualityPanel(t, apiproto.QualityReport{
		Status: "never", ByOrigin: map[string]apiproto.QualityCounts{},
	})
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "Not built yet", "Rebuild now")
	golden(t, "quality-never", body)
}

func TestQualityEmptyDatabase(t *testing.T) {
	built := qualityTime(fixedNow.Add(-time.Hour))
	_, srv, client := newQualityPanel(t, apiproto.QualityReport{
		BuiltAt: &built, Status: "ok", UnusedDays: 60,
		ByOrigin: map[string]apiproto.QualityCounts{},
	})
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "No cards yet.")
	golden(t, "quality-empty", body)
}

func TestQualityPageGolden(t *testing.T) {
	_, srv, client := newQualityPanel(t, qualityReportFixture())
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "Worst card alpha", "Dup card newer")
	golden(t, "quality", body)
}

func TestQualityFilteredGolden(t *testing.T) {
	rep := qualityReportFixture()
	rep.Filter = apiproto.QualityFilter{Project: "alpha", Namespace: "work"}
	_, srv, client := newQualityPanel(t, rep)
	body := getQuality(t, srv, client, "/quality?project=alpha&namespace=work")
	mustContain(t, body, "project=alpha")
	golden(t, "quality-filtered", body)
}

func TestQualityThinPercentIsRounded(t *testing.T) {
	// 2 of 3 is 66.67: the store rounds it to 67, so the panel must not show 66.
	built := qualityTime(fixedNow.Add(-time.Hour))
	_, srv, client := newQualityPanel(t, apiproto.QualityReport{
		BuiltAt: &built, Status: "ok", Total: 3, Thin: 2, UnusedDays: 60,
		ByOrigin: map[string]apiproto.QualityCounts{},
	})
	body := getQuality(t, srv, client, "/quality")
	mustContain(t, body, "67% of cards")
	if strings.Contains(body, "66% of cards") {
		t.Error("thin percent is truncated to 66, want rounded 67")
	}
}

func TestQualityDaemonDownShowsUnavailableState(t *testing.T) {
	fb := newFakeBackend()
	fb.OnQuality.Err = errors.New("connection refused")
	srv, client := newTestPanel(t, fb)
	login(t, srv, client)
	for _, path := range []string{"/quality", "/parts/quality"} {
		body := getQuality(t, srv, client, path)
		mustContain(t, body, "not available")
		for _, bad := range []string{"Not built yet", "No cards yet.", "Rebuild now", "/quality/rebuild", "By origin"} {
			if strings.Contains(body, bad) {
				t.Errorf("GET %s: unavailable state must not contain %q", path, bad)
			}
		}
	}
	// The page keeps the live part, so it recovers when the daemon returns.
	mustContain(t, getQuality(t, srv, client, "/quality"), qualityHxTrigger, bannerTexts[bannerDaemonDown][:20])
}
