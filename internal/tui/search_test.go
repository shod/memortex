package tui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T015
//
// Tests of the search screen (spec US1 scenarios 1, 2, 6, 7; FR-010 to FR-013;
// data-model.md "SearchState"; research R7, R8, R10).
//
// Assumptions the tests make, which T018 must follow:
//   - the picker keys are up/down (or k/j) to move, enter to choose, esc to close;
//   - choosing in a picker only sets the filter; the next enter in the query
//     field searches with it;
//   - a hit line shows the title, project, type, local date (YYYY-MM-DD) and the
//     score with two decimals;
//   - while a search runs the body shows the word "Searching".

// allTypes is the type picker list of research R8, after "all types".
var allTypes = []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run"}

// connectedModel returns a model that has finished the connect step against fb, so
// the project list holds the projects of the first /cards page (alpha, zeta).
//
// @created-by T015
func connectedModel(t testing.TB, fb *fakeBackend) Model {
	t.Helper()
	m := newTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)
	return m
}

// makeHits builds n hits with falling scores. Hit i has the title
// "<prefix> %02d", the score 0.90 - 0.01 i, and the day 2026-11-05 23:30 UTC,
// which is 2026-11-06 in the test location.
//
// @created-by T015
func makeHits(prefix string, n int) []apiproto.SearchHit {
	day := apiproto.Time{Time: time.Date(2026, 11, 5, 23, 30, 0, 0, time.UTC)}
	hits := make([]apiproto.SearchHit, n)
	for i := range hits {
		hits[i] = apiproto.SearchHit{
			ShortCard: apiproto.ShortCard{
				ID: int64(i + 1), Title: fmt.Sprintf("%s %02d", prefix, i+1),
				Summary: "summary", Type: "decision", Project: "alpha", Date: day,
			},
			Score: 0.90 - 0.01*float64(i),
		}
	}
	return hits
}

// searchBackend returns a connected fake whose Search answers with ten hits.
//
// @created-by T015
func searchBackend() *fakeBackend {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("Card", 10)}, nil
	}
	return fb
}

// typeText focuses the query field with "/" and types s into it.
//
// @created-by T015
func typeText(m Model, s string) Model {
	msgs := []tea.Msg{key("/")}
	for _, r := range s {
		msgs = append(msgs, key(string(r)))
	}
	m, _ = send(m, msgs...)
	return m
}

// startSearch sets the query text, focuses the field and presses enter. It
// returns the model and the search command without running it.
//
// @created-by T015
func startSearch(m Model, q string) (Model, tea.Cmd) {
	m.search.input.SetValue(q)
	m.search.input.Focus()
	next, cmd := m.Update(key("enter"))
	return next.(Model), cmd
}

// doSearch searches for q and delivers the answer.
//
// @created-by T015
func doSearch(m Model, q string) Model {
	m, cmd := startSearch(m, q)
	m, _ = send(m, runCmd(cmd)...)
	return m
}

// focusList moves the focus to the result list, whatever has the focus now.
//
// @created-by T015
func focusList(m Model) Model {
	if m.search.input.Focused() {
		m, _ = send(m, key("tab"))
	}
	return m
}

// lastSearch returns the parameters of the latest Search call.
//
// @created-by T015
func lastSearch(t testing.TB, fb *fakeBackend) apiproto.SearchParams {
	t.Helper()
	calls := fb.CallsOf("Search")
	if len(calls) == 0 {
		t.Fatal("Search was not called")
	}
	return calls[len(calls)-1].Params.(apiproto.SearchParams)
}

func TestSearchTypingDoesNotCallSearch(t *testing.T) {
	fb := searchBackend()
	m := typeText(connectedModel(t, fb), "why SQLite")
	if got := m.search.input.Value(); got != "why SQLite" {
		t.Fatalf("query = %q", got)
	}
	if n := len(fb.CallsOf("Search")); n != 0 {
		t.Fatalf("Search calls while typing = %d, want 0", n)
	}
	if v := viewText(m); strings.Contains(v, "No cards found.") {
		t.Fatalf("empty-result text before any search:\n%s", v)
	}
}

func TestSearchEnterCallsSearchOnce(t *testing.T) {
	fb := searchBackend()
	m := typeText(connectedModel(t, fb), "sqlite")
	m, _ = send(m, key("enter"))
	calls := fb.CallsOf("Search")
	if len(calls) != 1 {
		t.Fatalf("Search calls = %d, want 1", len(calls))
	}
	want := apiproto.SearchParams{Query: "sqlite", Limit: 8}
	if got := calls[0].Params; !reflect.DeepEqual(got, want) {
		t.Fatalf("Search params = %+v, want %+v", got, want)
	}
	if m.search.limit != 8 {
		t.Fatalf("limit = %d, want 8", m.search.limit)
	}
}

func TestSearchListShowsEightBestFirst(t *testing.T) {
	fb := searchBackend()
	m := doSearch(connectedModel(t, fb), "card")
	view := viewText(m)
	lines := strings.Split(view, "\n")
	find := func(title string) string {
		for _, l := range lines {
			if strings.Contains(l, title) {
				return l
			}
		}
		return ""
	}
	prev := -1
	for i := 1; i <= 8; i++ {
		title := fmt.Sprintf("Card %02d", i)
		line := find(title)
		if line == "" {
			t.Fatalf("title %q not in the view:\n%s", title, view)
		}
		score := fmt.Sprintf("%.2f", 0.90-0.01*float64(i-1))
		for _, part := range []string{"alpha", "decision", "2026-11-06", score} {
			if !strings.Contains(line, part) {
				t.Errorf("line of %q lacks %q: %q", title, part, line)
			}
		}
		pos := strings.Index(view, title)
		if pos < prev {
			t.Errorf("%q is not after the previous hit", title)
		}
		prev = pos
	}
	for _, extra := range []string{"Card 09", "Card 10"} {
		if strings.Contains(view, extra) {
			t.Errorf("view shows %q, but at most 8 hits fit the default limit", extra)
		}
	}
	if m.search.searching {
		t.Error("searching is still set after the answer")
	}
	if m.search.selected != 0 {
		t.Errorf("selected = %d, want 0 (the best hit)", m.search.selected)
	}
}

func TestSearchProjectPickerLists(t *testing.T) {
	m := focusList(doSearch(connectedModel(t, searchBackend()), "x"))
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	if c := m.search.picker.cursor; c != 0 {
		t.Fatalf("picker cursor = %d, want 0 (all projects)", c)
	}
	want := []string{"all projects", "alpha", "zeta"}
	if got := m.search.picker.options; !reflect.DeepEqual(got, want) {
		t.Fatalf("project options = %v, want %v", got, want)
	}
	view := viewText(m)
	last := -1
	for _, o := range want {
		pos := strings.Index(view, o)
		if pos < 0 || pos < last {
			t.Fatalf("option %q is missing or out of order in the view:\n%s", o, view)
		}
		last = pos
	}
}

func TestSearchTypePickerLists(t *testing.T) {
	m := focusList(doSearch(connectedModel(t, searchBackend()), "x"))
	m, _ = send(m, key("t"))
	if m.search.picker == nil {
		t.Fatal("t did not open the type picker")
	}
	want := append([]string{"all types"}, allTypes...)
	if got := m.search.picker.options; !reflect.DeepEqual(got, want) {
		t.Fatalf("type options = %v, want %v", got, want)
	}
}

func TestSearchChosenFiltersGoIntoNextSearch(t *testing.T) {
	fb := searchBackend()
	m := focusList(doSearch(connectedModel(t, fb), "sqlite"))
	m, _ = send(m, key("p"), key("down"), key("enter"))
	if m.search.picker != nil {
		t.Fatal("the picker is still open after enter")
	}
	if m.search.project != "alpha" {
		t.Fatalf("project = %q, want alpha", m.search.project)
	}
	m, _ = send(m, key("t"), key("down"), key("down"), key("enter"))
	if m.search.typ != "decision" {
		t.Fatalf("type = %q, want decision", m.search.typ)
	}
	m = doSearch(m, "sqlite")
	want := apiproto.SearchParams{Query: "sqlite", Project: "alpha", Type: "decision", Limit: 8}
	if got := lastSearch(t, fb); got != want {
		t.Fatalf("Search params = %+v, want %+v", got, want)
	}
	// "all projects" is the first option and clears the filter.
	m = focusList(m)
	m, _ = send(m, key("p"), key("up"), key("enter"))
	if m.search.project != "" {
		t.Fatalf("project = %q after choosing all projects, want empty", m.search.project)
	}
}

func TestSearchPlusRaisesLimit(t *testing.T) {
	fb := searchBackend()
	m := focusList(doSearch(connectedModel(t, fb), "sqlite"))
	for _, want := range []int{20, 50} {
		before := len(fb.CallsOf("Search"))
		m, _ = send(m, key("+"))
		if got := len(fb.CallsOf("Search")); got != before+1 {
			t.Fatalf("Search calls after + = %d, want %d", got, before+1)
		}
		p := lastSearch(t, fb)
		if p.Limit != want || p.Query != "sqlite" {
			t.Fatalf("Search params = %+v, want query sqlite and limit %d", p, want)
		}
		if m.search.limit != want {
			t.Fatalf("limit = %d, want %d", m.search.limit, want)
		}
	}
	m, _ = send(m, key("+"))
	if m.search.limit != 50 {
		t.Fatalf("limit = %d after a third +, want 50 (the API maximum)", m.search.limit)
	}
}

func TestSearchLatestAnswerWinsWhenFirstArrivesLast(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("hit for "+p.Query, 1)}, nil
	}
	m := connectedModel(t, fb)
	m, cmd1 := startSearch(m, "first")
	m, cmd2 := startSearch(m, "second")

	// The second answer comes first, the first answer comes last.
	second := runCmd(cmd2)
	first := runCmd(cmd1)
	if len(first) == 0 || len(second) == 0 {
		t.Fatalf("search commands produced no message: first %v, second %v", first, second)
	}

	var firstCtx, secondCtx context.Context
	for _, c := range fb.CallsOf("Search") {
		switch c.Params.(apiproto.SearchParams).Query {
		case "first":
			firstCtx = c.Ctx
		case "second":
			secondCtx = c.Ctx
		}
	}
	if firstCtx == nil || secondCtx == nil {
		t.Fatal("both searches should have called the backend")
	}
	if firstCtx.Err() == nil {
		t.Error("the context of the first search is not canceled after the second started (R7)")
	}

	m, _ = send(m, second...)
	m, _ = send(m, first...)
	view := viewText(m)
	if !strings.Contains(view, "hit for second 01") {
		t.Errorf("the answer of the second search is not shown:\n%s", view)
	}
	if strings.Contains(view, "hit for first") {
		t.Errorf("the stale answer of the first search is shown:\n%s", view)
	}
	if len(m.search.hits) != 1 || m.search.hits[0].Title != "hit for second 01" {
		t.Errorf("hits = %+v, want only the second answer", m.search.hits)
	}
}

func TestSearchStaleAnswerKeepsSpinner(t *testing.T) {
	fb := searchBackend()
	m := connectedModel(t, fb)
	m, cmd1 := startSearch(m, "first")
	m, cmd2 := startSearch(m, "second")
	stale := runCmd(cmd1)
	m, _ = send(m, stale...)
	if !m.search.searching {
		t.Error("a stale answer ended the searching state")
	}
	if len(m.search.hits) != 0 {
		t.Errorf("a stale answer filled the list: %+v", m.search.hits)
	}
	m, _ = send(m, runCmd(cmd2)...)
	if m.search.searching {
		t.Error("searching is still set after the latest answer")
	}
}

func TestSearchShowsSpinnerWhileRunning(t *testing.T) {
	fb := searchBackend()
	m := connectedModel(t, fb)
	m, cmd := startSearch(m, "sqlite")
	if !m.search.searching {
		t.Fatal("searching is not set after enter")
	}
	if v := viewText(m); !strings.Contains(v, "Searching") {
		t.Fatalf("no spinner text while the search runs:\n%s", v)
	}
	m, _ = send(m, runCmd(cmd)...)
	if m.search.searching {
		t.Fatal("searching is still set after the answer")
	}
	if v := viewText(m); strings.Contains(v, "Searching") {
		t.Fatalf("spinner text stays after the answer:\n%s", v)
	}
}

func TestSearchEmptyAnswerKeepsQueryAndFilters(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query}, nil
	}
	m := connectedModel(t, fb)
	m.search.project, m.search.typ = "alpha", "decision"
	m = doSearch(m, "nothing here")
	view := viewText(m)
	if !strings.Contains(view, "No cards found.") {
		t.Fatalf("no empty-result text:\n%s", view)
	}
	if got := m.search.input.Value(); got != "nothing here" {
		t.Errorf("query = %q, want it kept", got)
	}
	if m.search.project != "alpha" || m.search.typ != "decision" {
		t.Errorf("filters = %q, %q, want them kept", m.search.project, m.search.typ)
	}
	for _, part := range []string{"nothing here", "alpha", "decision"} {
		if !strings.Contains(view, part) {
			t.Errorf("view lacks %q:\n%s", part, view)
		}
	}
}

func TestSearchSpecialCharactersShowNoCardsNotError(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query}, nil
	}
	m := doSearch(connectedModel(t, fb), `"*^(!@#)"`)
	view := viewText(m)
	if !strings.Contains(view, "No cards found.") {
		t.Fatalf("no empty-result text:\n%s", view)
	}
	if m.conn.phase != phaseConnected || strings.Contains(view, "API error") {
		t.Fatalf("a query of special characters is shown as an error (phase %v):\n%s", m.conn.phase, view)
	}
}

func TestSearchHitProjectsJoinProjectList(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		hits := makeHits("Card", 3)
		hits[0].Project, hits[1].Project, hits[2].Project = "gamma", "beta", ""
		return apiproto.SearchAnswer{Query: p.Query, Hits: hits}, nil
	}
	m := doSearch(connectedModel(t, fb), "x")
	want := []string{"alpha", "beta", "gamma", "zeta"}
	if !reflect.DeepEqual(m.projects, want) {
		t.Fatalf("projects = %v, want %v", m.projects, want)
	}
	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil || !reflect.DeepEqual(m.search.picker.options, append([]string{"all projects"}, want...)) {
		t.Fatalf("picker = %+v, want all projects and %v", m.search.picker, want)
	}
}

func TestSearchHitTextIsSanitized(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		hits := makeHits("Card", 2)
		hits[0].Title = "Bad \x1b[31mred\x1b[0m title"
		hits[0].Project = "pro\x1bj"
		hits[1].Type = "ty\x07pe"
		return apiproto.SearchAnswer{Query: p.Query, Hits: hits}, nil
	}
	m := doSearch(connectedModel(t, fb), "x")
	view := viewText(m)
	if !strings.Contains(view, "Bad") {
		t.Fatalf("the hit title is not shown:\n%s", view)
	}
	if strings.ContainsAny(view, "\x1b\x07") {
		t.Errorf("the view holds a control character: %q", view)
	}
	for _, h := range m.search.hits {
		for _, s := range []string{h.Title, h.Project, h.Type} {
			if strings.ContainsAny(s, "\x1b\x07") {
				t.Errorf("a stored hit field holds a control character: %q", s)
			}
		}
	}
	for _, p := range m.projects {
		if strings.ContainsRune(p, '\x1b') {
			t.Errorf("a project slug holds ESC: %q", p)
		}
	}
}

func TestSearchDropsAnswerWithOldSequenceNumber(t *testing.T) {
	m := doSearch(connectedModel(t, searchBackend()), "card")
	seq := m.search.seq
	if seq < 1 {
		t.Fatalf("seq = %d after a search, want at least 1", seq)
	}
	m = doSearch(m, "card")
	if m.search.seq <= seq {
		t.Fatalf("seq = %d after a second search, want more than %d", m.search.seq, seq)
	}
	stale := searchMsg{seq: seq, answer: apiproto.SearchAnswer{Hits: makeHits("stale", 1)}}
	canceled := searchMsg{seq: seq, err: context.Canceled}
	m, _ = send(m, stale, canceled)
	view := viewText(m)
	if strings.Contains(view, "stale 01") {
		t.Error("an answer with an old sequence number is shown")
	}
	if m.conn.phase != phaseConnected || strings.Contains(view, "API error") {
		t.Errorf("a canceled old search changed the connection state (phase %v)", m.conn.phase)
	}
}

// projectPickerFixture returns a running fake whose Projects answer holds the
// 12 slugs of projectSlugs.
//
// @created-by T013
func projectPickerFixture() *fakeBackend {
	fb := searchBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: projectSlugs}
	return fb
}

// wantProjectOptions is "all projects" followed by the 12 slugs in order.
var wantProjectOptions = []string{
	"all projects", "p01", "p02", "p03", "p04", "p05", "p06",
	"p07", "p08", "p09", "p10", "p11", "p12",
}

// TestSearchProjectPickerListsAllProjectsBeforeAnySearch checks that the picker
// opened before any search lists "all projects" and then the 12 slugs in
// alphabetical order (US2 scenario 1, FR-004, FR-005).
//
// @created-by T013
// @spec FR-004, FR-005
func TestSearchProjectPickerListsAllProjectsBeforeAnySearch(t *testing.T) {
	m := connectedModel(t, projectPickerFixture())
	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	if got := m.search.picker.options; !reflect.DeepEqual(got, wantProjectOptions) {
		t.Fatalf("project options = %v, want %v", got, wantProjectOptions)
	}
}

// TestFeedProjectPickerListsAllProjects checks that the feed picker lists the
// same entries as the search picker (US2 scenario 2, FR-004, FR-005).
//
// @created-by T013
// @spec FR-004, FR-005
func TestFeedProjectPickerListsAllProjects(t *testing.T) {
	m := connectedModel(t, projectPickerFixture())
	m, _ = send(m, key("2"))
	if m.screen != screenFeed {
		t.Fatalf("screen = %v, want the feed", m.screen)
	}
	m, _ = send(m, key("p"))
	if m.feed.picker == nil || m.feed.picker.kind != pickProject {
		t.Fatalf("picker = %+v, want a project picker", m.feed.picker)
	}
	if got := m.feed.picker.options; !reflect.DeepEqual(got, wantProjectOptions) {
		t.Fatalf("feed project options = %v, want %v", got, wantProjectOptions)
	}
}

// TestSearchPickerKeepsSelectedProjectMissingFromList checks that the project
// that is selected on the search screen stays in the picker when the refreshed
// list does not hold it (US3 scenario 1, FR-006).
//
// @created-by T018
// @spec FR-006
func TestSearchPickerKeepsSelectedProjectMissingFromList(t *testing.T) {
	m := connectedModel(t, projectPickerFixture())
	m.search.project = "ghost"
	m, _ = send(m, projectsMsg{list: apiproto.ProjectList{Projects: []string{"p02", "p01"}}})

	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	want := []string{"all projects", "ghost", "p01", "p02"}
	if got := m.search.picker.options; !reflect.DeepEqual(got, want) {
		t.Fatalf("picker options = %v, want %v", got, want)
	}
}

// TestSearchFailedProjectsMsgKeepsListAndHitProjects checks that a failed
// Projects answer keeps the earlier list and the projects of loaded hits
// (FR-008).
//
// @created-by T018
// @spec FR-008
func TestSearchFailedProjectsMsgKeepsListAndHitProjects(t *testing.T) {
	fb := searchBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: []string{"p01", "p02"}}
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		hits := makeHits("Card", 1)
		hits[0].Project = "hitproj"
		return apiproto.SearchAnswer{Query: p.Query, Hits: hits}, nil
	}
	m := doSearch(connectedModel(t, fb), "x")
	m, _ = send(m, projectsMsg{err: errors.New("boom")})

	want := []string{"hitproj", "p01", "p02"}
	if !reflect.DeepEqual(m.projects, want) {
		t.Fatalf("projects = %v, want %v", m.projects, want)
	}
	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil || !reflect.DeepEqual(m.search.picker.options, append([]string{"all projects"}, want...)) {
		t.Fatalf("picker = %+v, want all projects and %v", m.search.picker, want)
	}
}

// TestSearchPickerWithNoProjectHasOnlyAllProjects checks that a store with no
// project gives a picker with the "all projects" entry only (Edge Cases).
//
// @created-by T018
func TestSearchPickerWithNoProjectHasOnlyAllProjects(t *testing.T) {
	fb := searchBackend()
	fb.ProjectsList = apiproto.ProjectList{}
	m := connectedModel(t, fb)
	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	if got := m.search.picker.options; !reflect.DeepEqual(got, []string{"all projects"}) {
		t.Fatalf("picker options = %v, want only all projects", got)
	}
}

// TestSearchPickerShowsSanitizedProjectName checks that a project name with
// control characters is drawn without them in the picker (Edge Cases).
//
// @created-by T018
func TestSearchPickerShowsSanitizedProjectName(t *testing.T) {
	fb := searchBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: []string{"bad\x1b[31mred\x1b[0m\x07name"}}
	m := connectedModel(t, fb)
	m = focusList(m)
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	view := viewText(m)
	if strings.ContainsAny(view, "\x1b\x07") {
		t.Fatalf("the picker view holds a control character: %q", view)
	}
	if !strings.Contains(view, "badrednam") {
		t.Fatalf("the picker view does not show the sanitized name:\n%s", view)
	}
}
