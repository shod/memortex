package mcpserver

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// recentNow is the injected clock of the recent tests.
var recentNow = time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)

const hour = time.Hour

// recentEnv is a store with a client whose clock is fixed at recentNow.
type recentEnv struct {
	st *store.Store
	cs *mcp.ClientSession
}

// newRecentEnv opens a store and connects a client with the injected clock.
//
// @created-by T025
func newRecentEnv(t *testing.T) *recentEnv {
	t.Helper()
	st := newStore(t)
	cs := connectWith(t, st, WithClock(func() time.Time { return recentNow }))
	return &recentEnv{st: st, cs: cs}
}

// seed creates one card per age (time before recentNow) in the project slug
// and returns the cards in the order of ages.
//
// @created-by T025
func (e *recentEnv) seed(t *testing.T, slug string, ages ...time.Duration) []store.Card {
	t.Helper()
	cards := make([]store.Card, 0, len(ages))
	slugs := make([]string, 0, len(ages))
	for i, age := range ages {
		cards = append(cards, store.Card{
			Namespace: "personal", Type: "note", Title: fmt.Sprintf("%s card %d", slug, i),
			Summary: "summary", Importance: 2, OccurredAt: recentNow.Add(-age),
		})
		slugs = append(slugs, slug)
	}
	return seedCards(t, e.st, cards, slugs...)
}

// recent calls the recent tool and returns the text and the decoded answer.
//
// @created-by T025
func (e *recentEnv) recent(t *testing.T, args map[string]any) (string, RecentAnswer) {
	t.Helper()
	res := callTool(t, e.cs, "recent", args)
	if res.IsError {
		t.Fatalf("recent %v: isError; text %q", args, resultText(t, res))
	}
	var ans RecentAnswer
	decodeStructured(t, res, &ans)
	return resultText(t, res), ans
}

// TestRecentDefaults checks the defaults: the last 7 days, newest first, at
// most 8 cards. Cards older than 7 days are absent.
//
// @created-by T025
// @spec FR-003
func TestRecentDefaults(t *testing.T) {
	e := newRecentEnv(t)
	// Ten cards inside 7 days (given oldest first on purpose) and two outside.
	var ages []time.Duration
	for i := 10; i >= 1; i-- {
		ages = append(ages, time.Duration(i)*12*hour)
	}
	ages = append(ages, 8*24*hour, 30*24*hour)
	cards := e.seed(t, "alpha", ages...)

	text, ans := e.recent(t, nil)
	if ans.Days != 7 || ans.Project != "" || ans.Count != 8 || len(ans.Cards) != 8 {
		t.Fatalf("answer = days %d project %q count %d cards %d; want 7, \"\", 8, 8",
			ans.Days, ans.Project, ans.Count, len(ans.Cards))
	}
	// cards[9] is 12h old (newest); cards[2] is 96h old (the 8th newest).
	var want []int64
	for i := 9; i >= 2; i-- {
		want = append(want, cards[i].ID)
	}
	if got := ids(ans.Cards); !slices.Equal(got, want) {
		t.Errorf("ids = %v; want %v (newest first)", got, want)
	}
	header, _, _ := strings.Cut(text, "\n")
	if header != "Newest 8 cards in the last 7 days:" {
		t.Errorf("header = %q", header)
	}
	if first := formatShortCard(ans.Cards[0]); !strings.Contains(text, first) {
		t.Errorf("text lacks the newest card %q:\n%s", first, text)
	}
}

// TestRecentProjectAndDays checks that project and days narrow the answer to
// one project inside the longer window.
//
// @created-by T025
// @spec FR-003
func TestRecentProjectAndDays(t *testing.T) {
	e := newRecentEnv(t)
	a := e.seed(t, "alpha", 24*hour, 10*24*hour, 20*24*hour) // 20 days is outside 14
	e.seed(t, "beta", 2*24*hour)

	text, ans := e.recent(t, map[string]any{"project": "alpha", "days": 14})
	if ans.Days != 14 || ans.Project != "alpha" || ans.Count != 2 {
		t.Fatalf("answer = days %d project %q count %d; want 14, alpha, 2", ans.Days, ans.Project, ans.Count)
	}
	if got, want := ids(ans.Cards), []int64{a[0].ID, a[1].ID}; !slices.Equal(got, want) {
		t.Errorf("ids = %v; want %v", got, want)
	}
	for _, c := range ans.Cards {
		if c.Project != "alpha" {
			t.Errorf("card %d project = %q; want alpha", c.ID, c.Project)
		}
	}
	header, _, _ := strings.Cut(text, "\n")
	if header != "Newest 2 cards in the last 14 days in project alpha:" {
		t.Errorf("header = %q", header)
	}
}

// TestRecentEmpty checks the text and the structured content when nothing matches.
//
// @created-by T025
// @spec FR-003
func TestRecentEmpty(t *testing.T) {
	e := newRecentEnv(t)
	e.seed(t, "alpha", 20*24*hour)

	tests := []struct {
		name string
		args map[string]any
		text string
		days int
		proj string
	}{
		{"default", nil, "No cards in the last 7 days.", 7, ""},
		{"days", map[string]any{"days": 3}, "No cards in the last 3 days.", 3, ""},
		{"project", map[string]any{"project": "alpha"}, "No cards in the last 7 days in project alpha.", 7, "alpha"},
		{
			"unknown project",
			map[string]any{"project": "nope", "days": 365},
			"No cards in the last 365 days in project nope.", 365, "nope",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, ans := e.recent(t, tc.args)
			if text != tc.text {
				t.Errorf("text = %q; want %q", text, tc.text)
			}
			if ans.Days != tc.days || ans.Project != tc.proj || ans.Count != 0 {
				t.Errorf("answer = days %d project %q count %d", ans.Days, ans.Project, ans.Count)
			}
			if ans.Cards == nil || len(ans.Cards) != 0 {
				t.Errorf("cards = %#v; want an empty non-nil list", ans.Cards)
			}
		})
	}
}

// TestRecentDaysRange checks that days outside 1–365 is an input error, and
// that the bounds 1 and 365 are accepted.
//
// @created-by T025
// @spec FR-005
func TestRecentDaysRange(t *testing.T) {
	e := newRecentEnv(t)
	for _, days := range []int{0, -1, 366} {
		t.Run(fmt.Sprintf("days %d", days), func(t *testing.T) {
			res := callTool(t, e.cs, "recent", map[string]any{"days": days})
			if !res.IsError {
				t.Fatalf("days %d: want isError; text %q", days, resultText(t, res))
			}
			if text := resultText(t, res); !strings.Contains(text, "1–365") {
				t.Errorf("text = %q; want the range 1–365", text)
			}
		})
	}
	for _, days := range []int{1, 365} {
		if _, ans := e.recent(t, map[string]any{"days": days}); ans.Days != days {
			t.Errorf("days %d: answer days = %d", days, ans.Days)
		}
	}
}

// TestRecentLimit checks the default limit 8, the range 1–50 and an explicit limit.
//
// @created-by T025
// @spec FR-005
func TestRecentLimit(t *testing.T) {
	e := newRecentEnv(t)
	ages := make([]time.Duration, 0, 55)
	for i := 1; i <= 55; i++ {
		ages = append(ages, time.Duration(i)*hour)
	}
	e.seed(t, "alpha", ages...)

	if _, ans := e.recent(t, nil); ans.Count != 8 {
		t.Errorf("default limit: count = %d; want 8", ans.Count)
	}
	if _, ans := e.recent(t, map[string]any{"limit": 3}); ans.Count != 3 {
		t.Errorf("limit 3: count = %d; want 3", ans.Count)
	}
	if _, ans := e.recent(t, map[string]any{"limit": 50}); ans.Count != 50 {
		t.Errorf("limit 50: count = %d; want 50", ans.Count)
	}
	for _, limit := range []int{0, -1, 51} {
		res := callTool(t, e.cs, "recent", map[string]any{"limit": limit})
		if !res.IsError {
			t.Errorf("limit %d: want isError; text %q", limit, resultText(t, res))
			continue
		}
		if text := resultText(t, res); !strings.Contains(text, "1–50") {
			t.Errorf("limit %d: text = %q; want the range 1–50", limit, text)
		}
	}
}

// TestRecentStructured checks the structured content fields and the card shape.
//
// @created-by T025
// @spec FR-003
func TestRecentStructured(t *testing.T) {
	e := newRecentEnv(t)
	cards := e.seed(t, "alpha", 36*hour)

	_, ans := e.recent(t, map[string]any{"project": "alpha", "days": 2, "limit": 5})
	want := ShortCard{
		ID: cards[0].ID, Title: "alpha card 0", Summary: "summary", Type: "note",
		Project: "alpha", Date: "2026-11-06", Scope: "personal",
	}
	if ans.Days != 2 || ans.Project != "alpha" || ans.Count != 1 || len(ans.Cards) != 1 || !reflect.DeepEqual(ans.Cards[0], want) {
		t.Errorf("answer = %+v; want one card %+v", ans, want)
	}
}
