package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// summaryEnv is the agent fixture behind a client whose clock is the fixture clock.
type summaryEnv struct {
	st *store.Store
	fx agentFixture
	cs *mcp.ClientSession
}

// newSummaryEnv seeds the agent fixture and connects a client with its clock.
//
// @created-by T012
func newSummaryEnv(t *testing.T) *summaryEnv {
	t.Helper()
	st := newStore(t)
	fx := seedAgentFixture(t, st)
	cs := connectWith(t, st, WithClock(func() time.Time { return fx.Clock }))
	return &summaryEnv{st: st, fx: fx, cs: cs}
}

// summary calls get_project_summary and returns the text and the decoded answer.
//
// @created-by T012
func (e *summaryEnv) summary(t *testing.T, project string) (string, ProjectSummaryAnswer) {
	t.Helper()
	res := callTool(t, e.cs, "get_project_summary", map[string]any{"project": project})
	if res.IsError {
		t.Fatalf("get_project_summary %q: isError; text %q", project, resultText(t, res))
	}
	var ans ProjectSummaryAnswer
	decodeStructured(t, res, &ans)
	return resultText(t, res), ans
}

// cardTitles returns the titles of short cards in order.
//
// @created-by T012
func cardTitles(cards []ShortCard) []string {
	out := make([]string, 0, len(cards))
	for _, c := range cards {
		out = append(out, c.Title)
	}
	return out
}

// TestProjectSummaryStargazer checks the text and the structured answer of a
// project with cards in the last 30 days.
//
// @created-by T012
// @spec FR-010
// @spec FR-011
func TestProjectSummaryStargazer(t *testing.T) {
	e := newSummaryEnv(t)
	text, ans := e.summary(t, "stargazer")

	if ans.Project != (ProjectRef{Slug: "stargazer", Name: "stargazer", Path: `C:\Projects\stargazer`}) {
		t.Errorf("project = %+v", ans.Project)
	}
	if ans.FirstActivity != "2026-07-05" || ans.LastActivity != "2026-11-10" || ans.Cards != 6 {
		t.Errorf("activity = %s … %s, cards %d; want 2026-07-05 … 2026-11-10, 6", ans.FirstActivity, ans.LastActivity, ans.Cards)
	}
	if want := []string{"flutter", "firebase", "sqlite"}; !slices.Equal(ans.Technologies, want) {
		t.Errorf("technologies = %v; want %v", ans.Technologies, want)
	}
	// The pinned card comes first, then the newest decision cards.
	if want := []string{"Daily stargazer cache", "Use Firebase auth"}; !slices.Equal(cardTitles(ans.Agreements), want) {
		t.Errorf("agreements = %v; want %v", cardTitles(ans.Agreements), want)
	}
	// Latest work: the last 30 days, newest first.
	if want := []string{"Release build run", "Daily stargazer cache"}; !slices.Equal(cardTitles(ans.LatestWork), want) {
		t.Errorf("latest_work = %v; want %v", cardTitles(ans.LatestWork), want)
	}
	if ans.LastKnown != nil {
		t.Errorf("last_known = %+v; want nil when latest_work is not empty", ans.LastKnown)
	}

	for _, want := range []string{
		"Project stargazer (stargazer) · C:\\Projects\\stargazer\n",
		"Active 2026-07-05 … 2026-11-10 · 6 cards\n",
		"Technologies: flutter, firebase, sqlite\n",
		"Agreements:\n#",
		"Latest work (30 days):\n#",
		" · stargazer · 2026-11-10 · Release build run\n   Ran the release build and the smoke test.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q; text:\n%s", want, text)
		}
	}
	if strings.Contains(text, "last known") {
		t.Errorf("text has the last-known header for an active project:\n%s", text)
	}
	if strings.Index(text, "Agreements:") > strings.Index(text, "Latest work") {
		t.Errorf("Agreements must come before Latest work:\n%s", text)
	}
}

// TestProjectSummaryCaseInsensitive checks that the slug is case-insensitive.
//
// @created-by T012
// @spec FR-010
func TestProjectSummaryCaseInsensitive(t *testing.T) {
	e := newSummaryEnv(t)
	_, ans := e.summary(t, "Stargazer")
	if ans.Project.Slug != "stargazer" || ans.Cards != 6 {
		t.Errorf("Stargazer gave project %+v, cards %d; want stargazer, 6", ans.Project, ans.Cards)
	}
}

// TestProjectSummaryLastKnown checks the header and the card of a project with
// no card in the last 30 days.
//
// @created-by T012
// @spec FR-011
func TestProjectSummaryLastKnown(t *testing.T) {
	e := newSummaryEnv(t)
	text, ans := e.summary(t, "tripbot")

	if len(ans.LatestWork) != 0 {
		t.Errorf("latest_work = %v; want empty", cardTitles(ans.LatestWork))
	}
	if ans.LastKnown == nil || ans.LastKnown.Title != "Export run" || ans.LastKnown.Date != "2026-09-20" {
		t.Fatalf("last_known = %+v; want the Export run card of 2026-09-20", ans.LastKnown)
	}
	if !strings.Contains(text, "Latest work (last known):\n#") || strings.Contains(text, "Latest work (30 days)") {
		t.Errorf("text has the wrong latest-work header:\n%s", text)
	}
	if !strings.Contains(text, " · tripbot · 2026-09-20 · Export run\n") {
		t.Errorf("text lacks the last known card:\n%s", text)
	}
}

// TestProjectSummaryUnknown checks the error for an unknown slug: the known
// slugs, the closest first.
//
// @created-by T012
// @spec FR-012
func TestProjectSummaryUnknown(t *testing.T) {
	e := newSummaryEnv(t)
	res := callTool(t, e.cs, "get_project_summary", map[string]any{"project": "stargazr"})
	if !res.IsError {
		t.Fatalf("unknown project: isError = false; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), `unknown project "stargazr"; known projects: stargazer, scribe, tripbot`; got != want {
		t.Errorf("error text = %q; want %q", got, want)
	}
}

// TestProjectSummaryUnknownMaxFive checks that the error lists at most 5 slugs,
// ordered by Levenshtein distance, ties by slug.
//
// @created-by T012
// @spec FR-012
func TestProjectSummaryUnknownMaxFive(t *testing.T) {
	st := newStore(t)
	slugs := []string{"alpha", "alphb", "alpxx", "zeta", "beta", "gamma", "delta"}
	cards := make([]store.Card, len(slugs))
	for i := range cards {
		cards[i] = store.Card{
			Namespace: "personal", Type: "note", Title: "card " + slugs[i], Summary: "summary",
			Importance: 2, OccurredAt: agentFixtureClock.Add(-24 * time.Hour),
		}
	}
	seedCards(t, st, cards, slugs...)
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))
	res := callTool(t, cs, "get_project_summary", map[string]any{"project": "alpha1"})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	// Distances to "alpha1": alpha 1, alphb 2, alpxx 3, beta 4, delta 4, gamma 4, zeta 5.
	want := `unknown project "alpha1"; known projects: alpha, alphb, alpxx, beta, delta`
	if got := resultText(t, res); got != want {
		t.Errorf("error text = %q; want %q", got, want)
	}
}

// TestProjectSummaryNoProjects checks the error when the database has no project.
//
// @created-by T012
// @spec FR-012
func TestProjectSummaryNoProjects(t *testing.T) {
	st := newStore(t)
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))
	res := callTool(t, cs, "get_project_summary", map[string]any{"project": "stargazer"})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	got := resultText(t, res)
	if !strings.HasPrefix(got, `unknown project "stargazer"`) || !strings.Contains(got, "no projects yet") {
		t.Errorf("error text = %q; want the unknown project error with %q", got, "no projects yet")
	}
}
