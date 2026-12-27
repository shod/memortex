package mcpserver

import (
	"slices"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// seedZebra adds one card that matches the query "zebra" to the store. An
// empty slug makes a card with no project.
//
// @created-by T014
func seedZebra(t *testing.T, st *store.Store, ext, typ, slug string) {
	t.Helper()
	seedCardFrom(t, st, store.Source{Kind: "manual", Name: "similar-seed", Enabled: true},
		store.Item{ExternalID: ext, Kind: "note", Title: "zebra " + ext},
		store.Card{
			Type: typ, Title: "zebra " + ext, Summary: "zebra work", Importance: 2,
			OccurredAt: agentFixtureClock.Add(-time.Hour),
		}, slug)
}

// newZebraClient connects a client with the fixed clock to a store that has
// only the cards seeded by fill.
//
// @created-by T014
func newZebraClient(t *testing.T, fill func(st *store.Store)) *mcp.ClientSession {
	t.Helper()
	st := newStore(t)
	fill(st)
	return connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))
}

// newSimilarClient seeds the agent fixture and connects a client with the
// fixture clock and the given extra options.
//
// @created-by T014
func newSimilarClient(t *testing.T, opts ...Option) *mcp.ClientSession {
	t.Helper()
	st := newStore(t)
	fx := seedAgentFixture(t, st)
	opts = append([]Option{WithClock(func() time.Time { return fx.Clock })}, opts...)
	return connectWith(t, st, opts...)
}

// callSimilar calls find_similar_features and decodes the structured answer.
//
// @created-by T014
func callSimilar(t *testing.T, cs *mcp.ClientSession, args map[string]any) SimilarAnswer {
	t.Helper()
	res := callTool(t, cs, "find_similar_features", args)
	if res.IsError {
		t.Fatalf("find_similar_features %v: isError; text %q", args, resultText(t, res))
	}
	var ans SimilarAnswer
	decodeStructured(t, res, &ans)
	return ans
}

// similarTotal counts the cards of all groups.
//
// @created-by T014
func similarTotal(ans SimilarAnswer) int {
	n := 0
	for _, g := range ans.Groups {
		n += len(g.Cards)
	}
	return n
}

// groupProjects returns the project slugs of the groups, in order.
//
// @created-by T014
func groupProjects(ans SimilarAnswer) []string {
	var got []string
	for _, g := range ans.Groups {
		got = append(got, g.Project)
	}
	return got
}

// TestFindSimilarOtherProjects checks that the exclusion drops stargazer and
// only the allowed card types are returned.
//
// @created-by T014
// @spec FR-030
// @spec FR-031
func TestFindSimilarOtherProjects(t *testing.T) {
	cs := newSimilarClient(t)
	ans := callSimilar(t, cs, map[string]any{"query": "login", "exclude_project": "stargazer"})
	if ans.Query != "login" || ans.Excluded != "stargazer" {
		t.Errorf("query/excluded = %q/%q; want login/stargazer", ans.Query, ans.Excluded)
	}
	allowed := []string{"task", "error_fix", "decision", "run", "outcome"}
	for _, g := range ans.Groups {
		if len(g.Cards) == 0 {
			t.Errorf("group %q has no cards", g.Project)
		}
		for _, c := range g.Cards {
			if c.Project != g.Project || c.Project == "stargazer" {
				t.Errorf("card %d has project %q in group %q", c.ID, c.Project, g.Project)
			}
			if !slices.Contains(allowed, c.Type) {
				t.Errorf("card %d has type %q; want one of %v", c.ID, c.Type, allowed)
			}
		}
	}
	got := groupProjects(ans)
	slices.Sort(got)
	if want := []string{"scribe", "tripbot"}; !slices.Equal(got, want) {
		t.Errorf("projects = %v; want %v", got, want)
	}
}

// TestFindSimilarGroupOrder checks that groups are ordered by the best card
// score, the same order that search gives for the same query.
//
// @created-by T014
// @spec FR-030
func TestFindSimilarGroupOrder(t *testing.T) {
	cs := newSimilarClient(t)
	res := callTool(t, cs, "search", map[string]any{"query": "login"})
	var found SearchAnswer
	decodeStructured(t, res, &found)
	var want []string
	for _, c := range found.Cards {
		if c.Project != "stargazer" && !slices.Contains(want, c.Project) {
			want = append(want, c.Project)
		}
	}
	ans := callSimilar(t, cs, map[string]any{"query": "login", "exclude_project": "stargazer"})
	if got := groupProjects(ans); !slices.Equal(got, want) || len(got) != 2 {
		t.Errorf("group order = %v; want %v (two projects)", got, want)
	}
}

// TestFindSimilarLimit checks the default and the explicit total limit.
//
// @created-by T014
// @spec FR-032
func TestFindSimilarLimit(t *testing.T) {
	cs := newSimilarClient(t)
	def := callSimilar(t, cs, map[string]any{"query": "login", "exclude_project": "stargazer"})
	if n := similarTotal(def); n < 1 || n > 7 {
		t.Errorf("default total = %d; want 1-7", n)
	}
	one := callSimilar(t, cs, map[string]any{"query": "login", "exclude_project": "stargazer", "limit": 1})
	if n := similarTotal(one); n != 1 {
		t.Errorf("total with limit 1 = %d; want 1", n)
	}
}

// TestFindSimilarInvalidLimit checks that a limit outside 1-20 is an error.
//
// @created-by T014
// @spec FR-032
func TestFindSimilarInvalidLimit(t *testing.T) {
	cs := newSimilarClient(t)
	for _, limit := range []int{0, 21} {
		res := callTool(t, cs, "find_similar_features", map[string]any{"query": "login", "limit": limit})
		if !res.IsError {
			t.Errorf("limit %d: want isError", limit)
			continue
		}
		if got, want := resultText(t, res), "invalid limit: must be 1-20"; got != want {
			t.Errorf("limit %d: text = %q; want %q", limit, got, want)
		}
	}
}

// TestFindSimilarCurrentProject checks the default exclusion by the current
// project, and that an explicit exclude_project wins.
//
// @created-by T014
// @spec FR-031
func TestFindSimilarCurrentProject(t *testing.T) {
	cs := newSimilarClient(t, WithCurrentProject("stargazer"))
	ans := callSimilar(t, cs, map[string]any{"query": "login"})
	if ans.Excluded != "stargazer" {
		t.Errorf("excluded = %q; want stargazer", ans.Excluded)
	}
	if slices.Contains(groupProjects(ans), "stargazer") {
		t.Errorf("group stargazer present; the current project must be excluded")
	}
	if similarTotal(ans) == 0 {
		t.Errorf("no cards; want scribe and tripbot cards")
	}

	ans = callSimilar(t, cs, map[string]any{"query": "login", "exclude_project": "scribe"})
	if ans.Excluded != "scribe" {
		t.Errorf("excluded = %q; want scribe", ans.Excluded)
	}
	got := groupProjects(ans)
	slices.Sort(got)
	if want := []string{"stargazer", "tripbot"}; !slices.Equal(got, want) {
		t.Errorf("projects = %v; want %v", got, want)
	}
}

// TestFindSimilarOnlyExcludedMatches checks the empty text when every match is
// in the excluded project ("splash" is only in a stargazer card).
//
// @created-by T014
// @spec FR-033
func TestFindSimilarOnlyExcludedMatches(t *testing.T) {
	cs := newSimilarClient(t)
	res := callTool(t, cs, "find_similar_features", map[string]any{"query": "splash", "exclude_project": "stargazer"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), `No similar work in other projects for "splash".`; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
}

// TestFindSimilarDropsNoProjectCards checks that a matching card with no
// project is not in the answer, and that it does not use up the limit.
//
// @created-by T014
// @spec FR-030
// @spec FR-033
func TestFindSimilarDropsNoProjectCards(t *testing.T) {
	cs := newZebraClient(t, func(st *store.Store) {
		seedZebra(t, st, "np-1", "task", "")
		seedZebra(t, st, "np-2", "task", "")
		seedZebra(t, st, "ok-1", "task", "scribe")
	})
	ans := callSimilar(t, cs, map[string]any{"query": "zebra", "limit": 1})
	if got, want := groupProjects(ans), []string{"scribe"}; !slices.Equal(got, want) {
		t.Fatalf("projects = %v; want %v", got, want)
	}
	if n := similarTotal(ans); n != 1 {
		t.Errorf("total = %d; want 1", n)
	}
	for _, g := range ans.Groups {
		if g.Project == "" {
			t.Errorf("group with an empty project name")
		}
	}
}

// TestFindSimilarTypeFilter checks that note and idea cards of other projects
// are not in the answer, while a task card is.
//
// @created-by T014
// @spec FR-031
func TestFindSimilarTypeFilter(t *testing.T) {
	cs := newZebraClient(t, func(st *store.Store) {
		seedZebra(t, st, "note-1", "note", "scribe")
		seedZebra(t, st, "idea-1", "idea", "scribe")
		seedZebra(t, st, "task-1", "task", "tripbot")
	})
	ans := callSimilar(t, cs, map[string]any{"query": "zebra"})
	if got, want := groupProjects(ans), []string{"tripbot"}; !slices.Equal(got, want) {
		t.Fatalf("projects = %v; want %v", got, want)
	}
	for _, g := range ans.Groups {
		for _, c := range g.Cards {
			if c.Type != "task" {
				t.Errorf("card %d has type %q; want task", c.ID, c.Type)
			}
		}
	}
}

// TestFindSimilarDefaultLimit checks that without a limit the answer has
// exactly 7 cards when more match.
//
// @created-by T014
// @spec FR-032
func TestFindSimilarDefaultLimit(t *testing.T) {
	cs := newZebraClient(t, func(st *store.Store) {
		slugs := []string{"scribe", "tripbot", "vault"}
		for i := range 9 {
			seedZebra(t, st, "many-"+string(rune('a'+i)), "task", slugs[i%len(slugs)])
		}
	})
	ans := callSimilar(t, cs, map[string]any{"query": "zebra"})
	if n := similarTotal(ans); n != 7 {
		t.Errorf("default total = %d; want 7", n)
	}
}
