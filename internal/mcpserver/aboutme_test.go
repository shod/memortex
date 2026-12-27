package mcpserver

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// aboutMeNow is the injected clock of the about_me tests.
var aboutMeNow = time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)

// aboutMeEnv is a store with a client whose clock is fixed at aboutMeNow.
type aboutMeEnv struct {
	st          *store.Store
	cs          *mcp.ClientSession
	profilePath string
}

// newAboutMeEnv opens a store and connects a client with the injected clock and
// a profile path.
//
// @created-by T017
func newAboutMeEnv(t *testing.T) *aboutMeEnv {
	t.Helper()
	st := newStore(t)
	path := filepath.Join(t.TempDir(), "profile.md")
	cs := connectWith(t, st,
		WithProfilePath(path),
		WithClock(func() time.Time { return aboutMeNow }))
	return &aboutMeEnv{st: st, cs: cs, profilePath: path}
}

// seedProfile writes the profile cards through the store API.
func (e *aboutMeEnv) seedProfile(t *testing.T, sections []store.ProfileSection) {
	t.Helper()
	srcID, err := e.st.UpsertSource(t.Context(), store.Source{Kind: "manual", Name: "profile", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	if _, err := e.st.ReplaceProfileCards(t.Context(), srcID, e.profilePath, aboutMeNow, sections); err != nil {
		t.Fatalf("ReplaceProfileCards: %v", err)
	}
}

// seedProject creates a project with a name and one card per age (days before
// aboutMeNow). It returns the cards in the order of ages.
func (e *aboutMeEnv) seedProject(t *testing.T, slug, name string, ages ...int) []store.Card {
	t.Helper()
	pid, err := e.st.UpsertProject(t.Context(), store.Project{Slug: slug, Name: name})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	cards := make([]store.Card, 0, len(ages))
	for i, age := range ages {
		cards = append(cards, store.Card{
			Namespace: "personal", Type: "note", Title: fmt.Sprintf("%s card %c", slug, 'A'+i),
			Summary: "summary", Importance: 2, ProjectID: &pid,
			OccurredAt: aboutMeNow.AddDate(0, 0, -age),
		})
	}
	return seedCards(t, e.st, cards)
}

// TestClockOption checks that WithClock replaces the default clock.
//
// @created-by T017
func TestClockOption(t *testing.T) {
	srv := New(nil, "brain.sqlite", "test", WithClock(func() time.Time { return aboutMeNow }))
	if got := srv.now(); !got.Equal(aboutMeNow) {
		t.Fatalf("now() = %v; want %v", got, aboutMeNow)
	}
}

// TestAboutMeFull checks the whole answer: profile in seq order with full text,
// active projects with counts, last date and the newest titles; the project
// whose last card is 40 days old is absent.
//
// @created-by T017
// @spec FR-004
func TestAboutMeFull(t *testing.T) {
	e := newAboutMeEnv(t)
	e.seedProfile(t, []store.ProfileSection{
		{Title: "Who I am", Summary: "A Go developer in Warsaw.\nI like small tools.", Keywords: "developer"},
		{Title: "Tools", Summary: "Neovim, mise, Claude Code.", Keywords: "tools"},
	})
	a := e.seedProject(t, "alpha", "Alpha Project", 1, 2, 3, 4) // 4 cards, newest first
	b := e.seedProject(t, "beta", "Beta", 10)
	e.seedProject(t, "stale", "Stale", 40)

	res := callTool(t, e.cs, "about_me", nil)
	if res.IsError {
		t.Fatalf("about_me returned an error: %s", resultText(t, res))
	}
	want := "Profile:\n" +
		"## Who I am\nA Go developer in Warsaw.\nI like small tools.\n" +
		"## Tools\nNeovim, mise, Claude Code.\n" +
		"\n" +
		"Active projects (last 30 days):\n" +
		"- alpha (Alpha Project): 4 cards, last 2026-11-06\n" +
		fmt.Sprintf("  #%d alpha card A · #%d alpha card B · #%d alpha card C\n", a[0].ID, a[1].ID, a[2].ID) +
		"- beta (Beta): 1 cards, last 2026-10-28\n" +
		fmt.Sprintf("  #%d beta card A", b[0].ID)
	if got := resultText(t, res); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}

	var ans AboutMeAnswer
	decodeStructured(t, res, &ans)
	if ans.ProfilePath != e.profilePath {
		t.Errorf("profile_path = %q; want %q", ans.ProfilePath, e.profilePath)
	}
	if len(ans.Profile) != 2 || ans.Profile[0].Title != "Who I am" || ans.Profile[1].Title != "Tools" ||
		ans.Profile[0].Text != "A Go developer in Warsaw.\nI like small tools." {
		t.Errorf("profile = %+v", ans.Profile)
	}
	wantProjects := []ActiveProject{
		{Slug: "alpha", Name: "Alpha Project", Cards30d: 4, LastDate: "2026-11-06", Latest: []LatestCard{
			{ID: a[0].ID, Title: "alpha card A", Scope: "personal"},
			{ID: a[1].ID, Title: "alpha card B", Scope: "personal"},
			{ID: a[2].ID, Title: "alpha card C", Scope: "personal"},
		}},
		{Slug: "beta", Name: "Beta", Cards30d: 1, LastDate: "2026-10-28", Latest: []LatestCard{
			{ID: b[0].ID, Title: "beta card A", Scope: "personal"},
		}},
	}
	if !reflect.DeepEqual(ans.Projects, wantProjects) {
		t.Errorf("projects = %+v; want %+v", ans.Projects, wantProjects)
	}
}

// TestAboutMeNoProfile checks the text when there are no profile cards.
//
// @created-by T017
// @spec FR-004
func TestAboutMeNoProfile(t *testing.T) {
	e := newAboutMeEnv(t)
	e.seedProject(t, "alpha", "Alpha", 1)

	res := callTool(t, e.cs, "about_me", nil)
	text := resultText(t, res)
	want := "Profile: none. Create " + e.profilePath + ` with "## " sections; the daemon reads it within 15 minutes.` + "\n"
	if !strings.HasPrefix(text, want) {
		t.Errorf("text = %q; want prefix %q", text, want)
	}
	var ans AboutMeAnswer
	decodeStructured(t, res, &ans)
	if ans.ProfilePath != e.profilePath || len(ans.Profile) != 0 {
		t.Errorf("answer = %+v", ans)
	}
}

// TestAboutMeNoProjects checks the text when no project is active.
//
// @created-by T017
// @spec FR-004
func TestAboutMeNoProjects(t *testing.T) {
	e := newAboutMeEnv(t)
	e.seedProfile(t, []store.ProfileSection{{Title: "Who I am", Summary: "A developer.", Keywords: "dev"}})
	e.seedProject(t, "stale", "Stale", 40)

	res := callTool(t, e.cs, "about_me", nil)
	want := "Profile:\n## Who I am\nA developer.\n\nActive projects (last 30 days): none."
	if got := resultText(t, res); got != want {
		t.Errorf("text:\n%q\nwant:\n%q", got, want)
	}
	var ans AboutMeAnswer
	decodeStructured(t, res, &ans)
	if len(ans.Projects) != 0 {
		t.Errorf("projects = %+v; want none", ans.Projects)
	}
}
