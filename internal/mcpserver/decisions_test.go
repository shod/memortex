package mcpserver

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// callDecisions calls get_decisions and returns the result.
//
// @created-by T024
func callDecisions(t *testing.T, cs *mcp.ClientSession, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	return callTool(t, cs, "get_decisions", args)
}

// decisionsOK calls get_decisions, requires success and decodes the answer.
//
// @created-by T024
func decisionsOK(t *testing.T, cs *mcp.ClientSession, args map[string]any) (string, DecisionsAnswer) {
	t.Helper()
	res := callDecisions(t, cs, args)
	if res.IsError {
		t.Fatalf("get_decisions %v: isError; text %q", args, resultText(t, res))
	}
	var ans DecisionsAnswer
	decodeStructured(t, res, &ans)
	return resultText(t, res), ans
}

// decisionTexts returns the texts of decision items in order.
//
// @created-by T024
func decisionTexts(items []DecisionItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Text)
	}
	return out
}

// TestGetDecisionsText checks the text and the structured answer of a project
// with a decision atom and a decision card, newest first.
//
// @created-by T024
// @spec FR-020
// @spec FR-021
func TestGetDecisionsText(t *testing.T) {
	e := newSummaryEnv(t)
	text, ans := decisionsOK(t, e.cs, map[string]any{"project": "stargazer"})

	if ans.Project != "stargazer" || ans.Module != "" {
		t.Errorf("project = %q, module = %q; want stargazer, empty", ans.Project, ans.Module)
	}
	if len(ans.Items) != 2 {
		t.Fatalf("items = %d; want 2: %+v", len(ans.Items), ans.Items)
	}
	payments, firebase := ans.Items[0], ans.Items[1]
	if payments.Date != "2026-10-02" || payments.Project != "stargazer" ||
		payments.Text != "module payments starts with one-time purchases" ||
		payments.Reason != "subscriptions need a backend" ||
		payments.Rejected == nil || len(payments.Rejected) != 0 || payments.Source != "session" {
		t.Errorf("first item = %+v; want the payments decision atom", payments)
	}
	if firebase.Date != "2026-09-15" || firebase.Text != "Use Firebase auth" ||
		firebase.Reason != "no own server to maintain" ||
		!slices.Equal(firebase.Rejected, []string{"custom JWT server"}) || firebase.Source != "session" {
		t.Errorf("second item = %+v; want the Use Firebase auth decision card", firebase)
	}
	if !slices.Contains(e.fx.DecisionCardIDs, payments.CardID) || !slices.Contains(e.fx.DecisionCardIDs, firebase.CardID) ||
		payments.CardID == firebase.CardID {
		t.Errorf("card ids = %d, %d; want two different fixture decision cards", payments.CardID, firebase.CardID)
	}

	for _, want := range []string{
		"Decisions of stargazer, newest first:\n",
		"#" + strconv.FormatInt(payments.CardID, 10) + " session · 2026-10-02 · module payments starts with one-time purchases\n   Reason: subscriptions need a backend\n",
		"#" + strconv.FormatInt(firebase.CardID, 10) + " session · 2026-09-15 · Use Firebase auth\n   Reason: no own server to maintain\n   Rejected: custom JWT server",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q; text:\n%s", want, text)
		}
	}
	if strings.Contains(text, "(module") {
		t.Errorf("text names a module without a module argument:\n%s", text)
	}
}

// TestGetDecisionsCaseInsensitive checks that the project slug is case-insensitive.
//
// @created-by T024
// @spec FR-020
func TestGetDecisionsCaseInsensitive(t *testing.T) {
	e := newSummaryEnv(t)
	_, ans := decisionsOK(t, e.cs, map[string]any{"project": "Stargazer"})
	if ans.Project != "stargazer" || len(ans.Items) != 2 {
		t.Errorf("Stargazer gave project %q with %d items; want stargazer, 2", ans.Project, len(ans.Items))
	}
}

// TestGetDecisionsModule checks that a module keeps only the items that name
// it in the title, keywords, entities or atom text, as a whole word.
//
// @created-by T024
// @spec FR-022
func TestGetDecisionsModule(t *testing.T) {
	e := newSummaryEnv(t)
	cases := []struct {
		name, project, module string
		want                  []string
	}{
		{"title and keywords", "stargazer", "auth", []string{"Use Firebase auth"}},
		{"atom text of a note", "stargazer", "payments", []string{"module payments starts with one-time purchases"}},
		{"atom text of a decision card", "tripbot", "auth", []string{"Store tours in SQLite"}},
		{"entity name", "scribe", "riverpod", []string{"Use Riverpod for state"}},
		{"case-insensitive", "stargazer", "AUTH", []string{"Use Firebase auth"}},
		{"non-ASCII note", "scribe", "auth", []string{"módulo auth uses Firebase"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			text, ans := decisionsOK(t, e.cs, map[string]any{"project": c.project, "module": c.module})
			if ans.Module != c.module {
				t.Errorf("module = %q; want %q", ans.Module, c.module)
			}
			if got := decisionTexts(ans.Items); !slices.Equal(got, c.want) {
				t.Errorf("texts = %v; want %v", got, c.want)
			}
			if want := "Decisions of " + c.project + " (module " + c.module + "), newest first:\n"; !strings.HasPrefix(text, want) {
				t.Errorf("text = %q; want the prefix %q", text, want)
			}
		})
	}

	// "aut" is only a part of a word, so it matches nothing.
	_, ans := decisionsOK(t, e.cs, map[string]any{"project": "stargazer", "module": "aut"})
	if len(ans.Items) != 0 {
		t.Errorf("module aut: items = %+v; want none (whole-word match)", ans.Items)
	}
}

// TestGetDecisionsSourceKinds checks the source label of an item: session for
// claude_code and the raw kind for others. The mapping of git and outcome is
// checked by TestSourceLabel, because the store has no such source kind yet.
//
// @created-by T024
// @spec FR-021
func TestGetDecisionsSourceKinds(t *testing.T) {
	st := newStore(t)
	sources := []store.Source{
		{Kind: "claude_code", Name: "decisions-claude", Enabled: true},
		{Kind: "github", Name: "decisions-github", Enabled: true},
	}
	day := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	for i, src := range sources {
		seedCardFrom(t, st, src,
			store.Item{ExternalID: "decisions-src-" + strconv.Itoa(i), Kind: "note", Title: "x"},
			store.Card{Type: "decision", Title: "Decision from " + src.Kind, Summary: "s", Importance: 3, OccurredAt: day.Add(time.Duration(-i) * time.Hour)},
			"kinds")
	}
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))
	_, ans := decisionsOK(t, cs, map[string]any{"project": "kinds"})
	got := map[string]string{}
	for _, it := range ans.Items {
		got[it.Text] = it.Source
	}
	if len(got) != 2 || got["Decision from claude_code"] != "session" || got["Decision from github"] != "github" {
		t.Errorf("sources = %v; want claude_code -> session, github -> github", got)
	}
}

// TestGetDecisionsModuleKeywordsOnly checks that a module named only in the card
// keywords (not in title, entities or atoms) still matches.
//
// @created-by T024
// @spec FR-022
func TestGetDecisionsModuleKeywordsOnly(t *testing.T) {
	st := newStore(t)
	day := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	seedCardFrom(t, st, store.Source{Kind: "claude_code", Name: "decisions-kw", Enabled: true},
		store.Item{ExternalID: "decisions-kw-1", Kind: "note", Title: "x"},
		store.Card{Type: "decision", Title: "Pick a database", Summary: "s", Keywords: "storage, billing", Importance: 3, OccurredAt: day},
		"kwproj")
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))
	_, ans := decisionsOK(t, cs, map[string]any{"project": "kwproj", "module": "billing"})
	if got := decisionTexts(ans.Items); !slices.Equal(got, []string{"Pick a database"}) {
		t.Errorf("texts = %v; want [Pick a database]", got)
	}
}

// TestSourceLabel checks the mapping of a source kind to the item source.
//
// @created-by T024
// @spec FR-021
func TestSourceLabel(t *testing.T) {
	cases := map[string]string{
		"claude_code": "session",
		"codex":       "codex", // @created-by T036 @spec FR-024
		"git":         "git",
		"outcome":     "outcome",
		"github":      "github",
		"manual":      "manual",
	}
	for kind, want := range cases {
		if got := sourceLabel(kind); got != want {
			t.Errorf("sourceLabel(%q) = %q; want %q", kind, got, want)
		}
	}
}

// TestGetDecisionsLimit checks the default limit 7 and an explicit limit.
//
// @created-by T024
// @spec FR-020
func TestGetDecisionsLimit(t *testing.T) {
	st := newStore(t)
	cards := make([]store.Card, 9)
	slugs := make([]string, 9)
	for i := range cards {
		cards[i] = store.Card{
			Type: "decision", Title: "Decision " + strconv.Itoa(i), Summary: "s", Importance: 3,
			OccurredAt: time.Date(2026, 10, 1+i, 10, 0, 0, 0, time.UTC),
		}
		slugs[i] = "many"
	}
	seedCards(t, st, cards, slugs...)
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))

	_, ans := decisionsOK(t, cs, map[string]any{"project": "many"})
	if len(ans.Items) != 7 || ans.Items[0].Text != "Decision 8" || ans.Items[6].Text != "Decision 2" {
		t.Errorf("default limit: %d items %v; want 7, Decision 8 to Decision 2", len(ans.Items), decisionTexts(ans.Items))
	}
	_, ans = decisionsOK(t, cs, map[string]any{"project": "many", "limit": 50})
	if len(ans.Items) != 9 {
		t.Errorf("limit 50: %d items; want 9", len(ans.Items))
	}
	_, ans = decisionsOK(t, cs, map[string]any{"project": "many", "limit": 1})
	if len(ans.Items) != 1 || ans.Items[0].Text != "Decision 8" {
		t.Errorf("limit 1: %v; want Decision 8", decisionTexts(ans.Items))
	}
}

// TestGetDecisionsInvalidInput checks the errors for a limit outside 1-50 and
// for a module outside 1-100 characters.
//
// @created-by T024
// @spec FR-020
func TestGetDecisionsInvalidInput(t *testing.T) {
	e := newSummaryEnv(t)
	for _, limit := range []int{0, 51} {
		res := callDecisions(t, e.cs, map[string]any{"project": "stargazer", "limit": limit})
		if !res.IsError {
			t.Errorf("limit %d: want isError", limit)
			continue
		}
		if got, want := resultText(t, res), "invalid limit: must be 1–50"; got != want {
			t.Errorf("limit %d: text = %q; want %q", limit, got, want)
		}
	}
	res := callDecisions(t, e.cs, map[string]any{"project": "stargazer", "module": strings.Repeat("a", 101)})
	if !res.IsError {
		t.Fatalf("module of 101 chars: want isError; text %q", resultText(t, res))
	}
	if got := resultText(t, res); !strings.Contains(got, "module") {
		t.Errorf("module error = %q; want it to name the module", got)
	}
	// A module of exactly 100 characters is valid.
	if res := callDecisions(t, e.cs, map[string]any{"project": "stargazer", "module": strings.Repeat("a", 100)}); res.IsError {
		t.Errorf("module of 100 chars: isError; text %q", resultText(t, res))
	}
}

// TestGetDecisionsUnknownProject checks that an unknown project gives the error
// of get_project_summary.
//
// @created-by T024
// @spec FR-020
func TestGetDecisionsUnknownProject(t *testing.T) {
	e := newSummaryEnv(t)
	res := callDecisions(t, e.cs, map[string]any{"project": "stargazr"})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), `unknown project "stargazr"; known projects: stargazer, scribe, tripbot`; got != want {
		t.Errorf("error text = %q; want %q", got, want)
	}
}

// TestGetDecisionsNone checks the answer for a project with no decision and for
// a module with no match: a text, not an error.
//
// @created-by T024
// @spec FR-022
func TestGetDecisionsNone(t *testing.T) {
	st := newStore(t)
	seedCards(t, st, []store.Card{{
		Type: "note", Title: "Plain note", Summary: "s", Importance: 1,
		OccurredAt: agentFixtureClock.Add(-24 * time.Hour),
	}}, "quiet")
	cs := connectWith(t, st, WithClock(func() time.Time { return agentFixtureClock }))

	text, ans := decisionsOK(t, cs, map[string]any{"project": "quiet"})
	if text != "no recorded decisions for quiet" || len(ans.Items) != 0 {
		t.Errorf("text = %q, items = %d; want the no-decisions text and no items", text, len(ans.Items))
	}

	e := newSummaryEnv(t)
	text, ans = decisionsOK(t, e.cs, map[string]any{"project": "stargazer", "module": "kafka"})
	if text != "no recorded decisions for stargazer, module kafka" || len(ans.Items) != 0 {
		t.Errorf("text = %q, items = %d; want the no-match text and no items", text, len(ans.Items))
	}
}
