package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// searchEnv is a seeded store with a connected client.
type searchEnv struct {
	st         *store.Store
	cs         *mcp.ClientSession
	decisionID int64
}

// newSearchEnv seeds cards about SQLite and Postgres in two projects and
// connects a client. The SQLite decision card has the search words in its
// title. The filler notes mention sqlite only in the summary, so the decision
// card ranks high. The first filler has a summary longer than 400 runes.
//
// @created-by T013
func newSearchEnv(t *testing.T, fillers int) *searchEnv {
	t.Helper()
	st := newStore(t)
	at := time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC)
	mk := func(typ, title, summary string) store.Card {
		return store.Card{
			Namespace: "personal", Type: typ, Title: title, Summary: summary,
			Keywords: "secretkeyword", Questions: "secretquestion?",
			AtomsJSON: `[{"type":"decision","text":"secretatom"}]`, AtomsText: "secretatom",
			Importance: 2, OccurredAt: at,
		}
	}
	cards := []store.Card{
		mk("decision", "Why SQLite and not Postgres", "One-file database, no server, FTS5 for search."),
		mk("decision", "Postgres for the billing service", "Postgres chosen for billing: needs a server."),
		mk("error_fix", "SQLite database is locked", "Fixed the locked error with WAL mode."),
	}
	slugs := []string{"acme-store", "billing", "acme-store"}
	for i := range fillers {
		summary := fmt.Sprintf("Note %d about sqlite tuning.", i)
		if i == 0 {
			summary = "sqlite " + strings.Repeat("lóngo ", 200)
		}
		cards = append(cards, mk("note", fmt.Sprintf("Tuning note %d", i), summary))
		slugs = append(slugs, "acme-store")
	}
	seeded := seedCards(t, st, cards, slugs...)
	return &searchEnv{st: st, cs: connectStore(t, st), decisionID: seeded[0].ID}
}

// search calls the search tool and returns the result, the text and the decoded answer.
func (e *searchEnv) search(t *testing.T, args map[string]any) (*mcp.CallToolResult, string, SearchAnswer) {
	t.Helper()
	res := callTool(t, e.cs, "search", args)
	if res.IsError {
		t.Fatalf("search %v: isError; text %q", args, resultText(t, res))
	}
	var ans SearchAnswer
	decodeStructured(t, res, &ans)
	return res, resultText(t, res), ans
}

// ids returns the card ids of an answer.
func ids(cards []ShortCard) []int64 {
	out := make([]int64, len(cards))
	for i, c := range cards {
		out[i] = c.ID
	}
	return out
}

// TestSearchDefaultShortCards checks FR-001: at most 8 short cards, the SQLite
// decision card is among them, and summaries are cut.
//
// @created-by T013
// @spec FR-001
func TestSearchDefaultShortCards(t *testing.T) {
	e := newSearchEnv(t, 20)
	_, _, ans := e.search(t, map[string]any{"query": "why SQLite"})
	if ans.Count != len(ans.Cards) || ans.Count == 0 || ans.Count > 8 {
		t.Fatalf("count = %d, cards = %d; want 1..8 and equal", ans.Count, len(ans.Cards))
	}
	if !slices.Contains(ids(ans.Cards), e.decisionID) {
		t.Fatalf("ids = %v; want the SQLite decision card %d", ids(ans.Cards), e.decisionID)
	}
	for _, c := range ans.Cards {
		if n := utf8.RuneCountInString(c.Summary); n > 401 {
			t.Errorf("card %d summary has %d runes; want at most 401", c.ID, n)
		}
	}
}

// TestSearchProjectFilter checks that the project filter keeps one project.
//
// @created-by T013
// @spec FR-001
func TestSearchProjectFilter(t *testing.T) {
	e := newSearchEnv(t, 2)
	_, _, ans := e.search(t, map[string]any{"query": "postgres", "project": "billing"})
	if ans.Count != 1 || ans.Cards[0].Project != "billing" {
		t.Fatalf("answer = %+v; want the one billing card", ans)
	}
	_, _, ans = e.search(t, map[string]any{"query": "postgres", "project": "acme-store"})
	if ans.Count != 1 || ans.Cards[0].ID != e.decisionID {
		t.Fatalf("answer = %+v; want only the acme-store decision card", ans)
	}
}

// TestSearchTypeFilter checks the type filter with error_fix.
//
// @created-by T013
// @spec FR-001
func TestSearchTypeFilter(t *testing.T) {
	e := newSearchEnv(t, 2)
	_, _, ans := e.search(t, map[string]any{"query": "sqlite", "type": "error_fix"})
	if ans.Count != 1 || ans.Cards[0].Type != "error_fix" {
		t.Fatalf("answer = %+v; want the one error_fix card", ans)
	}
}

// TestSearchTypeCaseRefusedWithoutModules checks that the core server refuses the type "case"
// when no module registers it, and accepts it when a module does (T060).
//
// @created-by T060
// @spec FR-005
func TestSearchTypeCaseRefusedWithoutModules(t *testing.T) {
	e := newSearchEnv(t, 0)
	text := requireToolError(t, e.cs, "search", map[string]any{"query": "sqlite", "type": "case"})
	if !strings.Contains(text, "invalid type") {
		t.Fatalf("error = %q, want an invalid type error", text)
	}
	cs := connectWith(t, newStore(t), WithDerivedCardTypes([]string{"case"}))
	if res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "search", Arguments: map[string]any{"query": "sqlite", "type": "case"},
	}); err != nil || res.IsError {
		t.Fatalf("search with the registered type: err = %v, result = %+v", err, res)
	}
}

// TestSearchExplicitLimit checks that limit 3 of 30 matches gives exactly 3.
//
// @created-by T013
// @spec FR-001
func TestSearchExplicitLimit(t *testing.T) {
	e := newSearchEnv(t, 30)
	_, _, ans := e.search(t, map[string]any{"query": "sqlite", "limit": 3})
	if ans.Count != 3 || len(ans.Cards) != 3 {
		t.Fatalf("count = %d, cards = %d; want 3", ans.Count, len(ans.Cards))
	}
}

// TestSearchDefaultLimitFromSetting checks that no limit uses search.top_k.
//
// @created-by T013
// @spec FR-001
func TestSearchDefaultLimitFromSetting(t *testing.T) {
	e := newSearchEnv(t, 30)
	if err := e.st.SetSetting(t.Context(), "search.top_k", "5"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}
	_, _, ans := e.search(t, map[string]any{"query": "sqlite"})
	if ans.Count != 5 {
		t.Fatalf("count = %d; want 5 (search.top_k)", ans.Count)
	}
}

// TestSearchNoSearchableWords checks that a query without words gives the
// empty answer and no error.
//
// @created-by T013
// @spec FR-001
func TestSearchNoSearchableWords(t *testing.T) {
	e := newSearchEnv(t, 2)
	res, text, ans := e.search(t, map[string]any{"query": "(*"})
	if want := `No cards found for "(*".`; text != want {
		t.Fatalf("text = %q; want %q", text, want)
	}
	if ans.Query != "(*" || ans.Count != 0 || len(ans.Cards) != 0 {
		t.Fatalf("answer = %+v; want an empty answer for the query", ans)
	}
	// The empty list is an array, not null.
	raw, _ := json.Marshal(res.StructuredContent)
	if !strings.Contains(string(raw), `"cards":[]`) {
		t.Fatalf("structured content = %s; want cards as an empty array", raw)
	}
}

// TestSearchUnknownProject checks that an unknown project slug is not an error.
//
// @created-by T013
// @spec FR-001
func TestSearchUnknownProject(t *testing.T) {
	e := newSearchEnv(t, 2)
	_, text, ans := e.search(t, map[string]any{"query": "sqlite", "project": "no-such-project"})
	if want := `No cards found for "sqlite".`; text != want {
		t.Fatalf("text = %q; want %q", text, want)
	}
	if ans.Count != 0 || len(ans.Cards) != 0 {
		t.Fatalf("answer = %+v; want empty", ans)
	}
}

// TestSearchStructuredMatchesText checks that the structured content is
// {query, count, cards} and the text shows the same cards.
//
// @created-by T013
// @spec FR-001
func TestSearchStructuredMatchesText(t *testing.T) {
	e := newSearchEnv(t, 3)
	res, text, ans := e.search(t, map[string]any{"query": "sqlite"})
	if ans.Query != "sqlite" || ans.Count < 2 || ans.Count != len(ans.Cards) {
		t.Fatalf("answer = %+v; want query sqlite and count == len(cards) >= 2", ans)
	}
	lines := make([]string, 0, len(ans.Cards))
	for _, c := range ans.Cards {
		lines = append(lines, formatShortCard(c))
	}
	want := fmt.Sprintf("Found %d cards for \"sqlite\":\n%s", ans.Count, strings.Join(lines, "\n"))
	if text != want {
		t.Fatalf("text =\n%s\nwant\n%s", text, want)
	}
	var top map[string]json.RawMessage
	raw, _ := json.Marshal(res.StructuredContent)
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, k := range []string{"query", "count", "cards"} {
		if _, ok := top[k]; !ok {
			t.Errorf("structured content has no %q", k)
		}
	}
	// The scope fields of feature 034 are the only other keys (T013).
	delete(top, "effective_scope")
	delete(top, "scope_warning")
	if len(top) != 3 {
		t.Errorf("structured content keys = %d; want 3", len(top))
	}
}

// TestSearchHidesDetails checks that the result has no atoms, keywords or questions.
//
// @created-by T013
// @spec FR-001
func TestSearchHidesDetails(t *testing.T) {
	e := newSearchEnv(t, 3)
	res, text, _ := e.search(t, map[string]any{"query": "sqlite"})
	raw, _ := json.Marshal(res.StructuredContent)
	for _, secret := range []string{"secretatom", "secretkeyword", "secretquestion"} {
		if strings.Contains(text, secret) || strings.Contains(string(raw), secret) {
			t.Errorf("result contains %q; short cards must not show it", secret)
		}
	}
	var top struct {
		Cards []map[string]json.RawMessage `json:"cards"`
	}
	if err := json.Unmarshal(raw, &top); err != nil || len(top.Cards) == 0 {
		t.Fatalf("decode cards: %v (%d cards)", err, len(top.Cards))
	}
	for _, c := range top.Cards {
		for _, k := range []string{"atoms", "keywords", "questions"} {
			if _, ok := c[k]; ok {
				t.Errorf("card has field %q", k)
			}
		}
	}
}

// TestSearchInputErrors checks that a bad limit gives an input error.
//
// @created-by T013
// @spec FR-005
func TestSearchInputErrors(t *testing.T) {
	e := newSearchEnv(t, 2)
	for _, limit := range []int{0, 51} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			isErr, text := callText(t, e.cs, "search", map[string]any{"query": "sqlite", "limit": limit})
			if !isErr {
				t.Fatalf("isError = false; want true (text %q)", text)
			}
			if want := "invalid limit: must be 1–50"; text != want {
				t.Fatalf("text = %q; want %q", text, want)
			}
		})
	}
}
