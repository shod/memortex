package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T016
//
// Tests of the card screen (spec US1 scenarios 3 to 5; FR-014, FR-015;
// data-model.md "CardState"; contracts/cli.md "Card view"; research R10).
//
// Assumptions the tests make, which T019 must follow:
//   - cardMsg for a card id fills the card of the card screen; the screen is
//     set by enter on a hit or on a related card, not by cardMsg;
//   - the scroll keys are up/down, pgup/pgdown, home and end;
//   - the view shows the scroll position as a percent, such as "42%";
//   - the pinned flag shows the word "pinned" only for a pinned card;
//   - a not_found answer goes back to the result list and the list screen
//     shows "Card not found.";
//   - esc and backspace both go back.

// cardDay is the card date; it is 2026-11-06 in the test location.
var cardDay = apiproto.Time{Time: time.Date(2026, 11, 5, 23, 30, 0, 0, time.UTC)}

// fullCard builds a card with every field set. Related cards have the ids
// id*10+1 and id*10+2.
//
// @created-by T016
func fullCard(id int64) apiproto.FullCard {
	rel := func(n int64) apiproto.ShortCard {
		return apiproto.ShortCard{
			ID: id*10 + n, Title: fmt.Sprintf("Related %d-%d", id, n),
			Summary: "rel summary", Type: "note", Project: "alpha", Date: cardDay,
		}
	}
	return apiproto.FullCard{
		ShortCard: apiproto.ShortCard{
			ID: id, Title: fmt.Sprintf("Title %d", id), Summary: "Summary text of the card",
			Type: "decision", Project: "alpha", Date: cardDay,
		},
		Atoms: []apiproto.Atom{
			{Type: "command", Text: "go test ./..."},
			{Type: "decision", Text: "use SQLite FTS5"},
		},
		Keywords:   []string{"sqlite", "search"},
		Importance: 4,
		Pinned:     true,
		Entities:   []apiproto.EntityRef{{Kind: "tool", Name: "SQLite"}, {Kind: "person", Name: "Alex"}},
		Related:    []apiproto.ShortCard{rel(1), rel(2)},
		Source: apiproto.CardSource{
			Name: "claude-code", RecordKind: "session", ExternalID: "ext-abc-123",
			RecordTitle: "Work session", PathOrURL: "C:/work/proj/session.jsonl:42",
		},
	}
}

// cardBackend returns a connected fake whose Card answers with fullCard(id).
//
// @created-by T016
func cardBackend() *fakeBackend {
	fb := searchBackend()
	fb.OnCard = func(_ context.Context, id int64) (apiproto.FullCard, error) {
		return fullCard(id), nil
	}
	return fb
}

// cardScreen returns a model on the card screen with c shown. The result list
// holds five hits and the third one is selected, as if the card was opened
// from it.
//
// @created-by T016
func cardScreen(t testing.TB, fb *fakeBackend, c apiproto.FullCard) Model {
	t.Helper()
	m := connectedModel(t, fb)
	m.search.hits = makeHits("Card", 5)
	m.search.selected = 2
	m.screen = screenCard
	m, _ = send(m, cardMsg{id: c.ID, card: c})
	return m
}

// longCard returns a card with n atoms, which is longer than the window.
//
// @created-by T016
func longCard(n int) apiproto.FullCard {
	c := fullCard(7)
	c.Atoms = nil
	for i := 1; i <= n; i++ {
		c.Atoms = append(c.Atoms, apiproto.Atom{Type: "note", Text: fmt.Sprintf("atom number %03d", i)})
	}
	return c
}

// hasLine reports whether one line of v holds all the parts.
//
// @created-by T016
func hasLine(v string, parts ...string) bool {
	for _, l := range strings.Split(v, "\n") {
		ok := true
		for _, p := range parts {
			if !strings.Contains(l, p) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// percentOf returns the scroll percent shown in the help position of the view
// (the last line): "top" is 0, "end" is 100, "NN%" is NN. It returns -1 when
// there is no position.
//
// @created-by T016
// @modified-by T024
func percentOf(v string) int {
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	for _, w := range strings.Fields(lines[len(lines)-1]) {
		var n int
		switch {
		case w == "top":
			return 0
		case w == "end":
			return 100
		case strings.HasSuffix(w, "%"):
			if _, err := fmt.Sscanf(w, "%d%%", &n); err == nil {
				return n
			}
		}
	}
	return -1
}

func TestCardEnterOnHitCallsCardAndShowsIt(t *testing.T) {
	fb := cardBackend()
	m := focusList(doSearch(connectedModel(t, fb), "card"))
	m, _ = send(m, key("down"), key("down"), key("enter"))
	calls := fb.CallsOf("Card")
	if len(calls) != 1 || calls[0].Params != int64(3) {
		t.Fatalf("Card calls = %+v, want one call for id 3", calls)
	}
	if m.screen != screenCard {
		t.Fatalf("screen = %v, want the card screen", m.screen)
	}
	if v := viewText(m); !strings.Contains(v, "Title 3") {
		t.Fatalf("the card is not shown:\n%s", v)
	}
}

func TestCardShowsAllFields(t *testing.T) {
	m := cardScreen(t, cardBackend(), fullCard(5))
	v := viewText(m)
	for _, part := range []string{
		"Title 5", "Summary text of the card", "decision", "alpha", "2026-11-06",
		"sqlite", "search", "SQLite", "Alex", "Related 5-1", "Related 5-2",
		"claude-code", "C:/work/proj/session.jsonl:42", "ext-abc-123",
	} {
		if !strings.Contains(v, part) {
			t.Errorf("view lacks %q:\n%s", part, v)
		}
	}
	// Atoms show with their types.
	if !hasLine(v, "command", "go test ./...") {
		t.Errorf("no line with the atom type command and its text:\n%s", v)
	}
	if !hasLine(v, "decision", "use SQLite FTS5") {
		t.Errorf("no line with the atom type decision and its text:\n%s", v)
	}
	if !hasLine(strings.ToLower(v), "importance", "■■■■□") {
		t.Errorf("importance 4 is not shown:\n%s", v)
	}
	if !strings.Contains(strings.ToLower(v), "pinned") {
		t.Errorf("pinned flag is not shown for a pinned card:\n%s", v)
	}
}

func TestCardUnpinnedHasNoPinnedFlag(t *testing.T) {
	c := fullCard(5)
	c.Pinned = false
	v := viewText(cardScreen(t, cardBackend(), c))
	if !strings.Contains(v, "Title 5") {
		t.Fatalf("the card is not shown:\n%s", v)
	}
	if strings.Contains(strings.ToLower(v), "pinned") {
		t.Errorf("pinned flag shown for an unpinned card:\n%s", v)
	}
}

func TestCardScrollsWithPgdnAndEnd(t *testing.T) {
	m := cardScreen(t, cardBackend(), longCard(80))
	v := viewText(m)
	if !strings.Contains(v, "atom number 001") {
		t.Fatalf("top of the card is not shown:\n%s", v)
	}
	if strings.Contains(v, "atom number 080") {
		t.Fatalf("the last atom is shown without scrolling:\n%s", v)
	}
	if p := percentOf(v); p != 0 {
		t.Fatalf("scroll percent at the top = %d, want 0:\n%s", p, v)
	}

	m, _ = send(m, key("pgdown"))
	v = viewText(m)
	if p := percentOf(v); p <= 0 || p >= 100 {
		t.Fatalf("scroll percent after pgdown = %d, want between 1 and 99:\n%s", p, v)
	}
	if strings.Contains(v, "atom number 001") {
		t.Errorf("the first atom is still shown after pgdown:\n%s", v)
	}

	m, _ = send(m, key("end"))
	v = viewText(m)
	if !strings.Contains(v, "atom number 080") {
		t.Errorf("the last atom is not shown after end:\n%s", v)
	}
	if p := percentOf(v); p != 100 {
		t.Errorf("scroll percent after end = %d, want 100", p)
	}

	m, _ = send(m, key("home"))
	if p := percentOf(viewText(m)); p != 0 {
		t.Errorf("scroll percent after home = %d, want 0", p)
	}
}

func TestCardTabMovesThroughRelatedCards(t *testing.T) {
	m := cardScreen(t, cardBackend(), fullCard(5))
	if m.card.related != 0 {
		t.Fatalf("related selection = %d, want 0", m.card.related)
	}
	m, _ = send(m, key("tab"))
	if m.card.related != 1 {
		t.Fatalf("related selection after tab = %d, want 1", m.card.related)
	}
	m, _ = send(m, key("tab"))
	if m.card.related != 0 {
		t.Fatalf("related selection after a second tab = %d, want 0 (wraps)", m.card.related)
	}
}

func TestCardEnterOpensSelectedRelatedCard(t *testing.T) {
	fb := cardBackend()
	m := cardScreen(t, fb, fullCard(5))
	m, _ = send(m, key("tab"), key("enter"))
	calls := fb.CallsOf("Card")
	if len(calls) != 1 || calls[0].Params != int64(52) {
		t.Fatalf("Card calls = %+v, want one call for id 52", calls)
	}
	if v := viewText(m); !strings.Contains(v, "Title 52") {
		t.Fatalf("the related card is not shown:\n%s", v)
	}
	if len(m.card.history) != 1 {
		t.Fatalf("history length = %d, want 1", len(m.card.history))
	}
	if h := m.card.history[0]; h.cardID != 5 || h.screen != screenCard || h.selection != 2 || h.scroll != 0 {
		t.Fatalf("history entry = %+v, want card 5 on the card screen, selection 2, scroll 0", h)
	}
}

func TestCardEscGoesBackToPreviousCardThenToList(t *testing.T) {
	for _, back := range []string{"esc", "backspace"} {
		t.Run(back, func(t *testing.T) {
			fb := cardBackend()
			m := cardScreen(t, fb, fullCard(5))
			m, _ = send(m, key("enter")) // opens Related 5-1 (id 51)
			if v := viewText(m); !strings.Contains(v, "Title 51") {
				t.Fatalf("the related card is not shown:\n%s", v)
			}

			m, _ = send(m, key(back))
			if m.screen != screenCard {
				t.Fatalf("screen after the first %s = %v, want the card screen", back, m.screen)
			}
			if v := viewText(m); !hasLine(v, "Title 5") || strings.Contains(v, "Title 51") {
				t.Fatalf("the previous card is not shown after %s:\n%s", back, v)
			}

			m, _ = send(m, key(back))
			if m.screen != screenSearch {
				t.Fatalf("screen after the second %s = %v, want the result list", back, m.screen)
			}
			if m.search.selected != 2 {
				t.Fatalf("selection = %d, want 2 (the same as before)", m.search.selected)
			}
			if v := viewText(m); !strings.Contains(v, "Card 03") {
				t.Fatalf("the result list is not shown:\n%s", v)
			}
			if len(m.card.history) != 0 {
				t.Fatalf("history length = %d, want 0", len(m.card.history))
			}
		})
	}
}

func TestCardEscFromFirstCardGoesToListWithSameSelection(t *testing.T) {
	fb := cardBackend()
	m := focusList(doSearch(connectedModel(t, fb), "card"))
	m, _ = send(m, key("down"), key("down"), key("down"), key("enter"))
	if m.screen != screenCard {
		t.Fatalf("screen = %v, want the card screen", m.screen)
	}
	m, _ = send(m, key("esc"))
	if m.screen != screenSearch {
		t.Fatalf("screen after esc = %v, want the result list", m.screen)
	}
	if m.search.selected != 3 {
		t.Fatalf("selection = %d, want 3", m.search.selected)
	}
}

func TestCardNotFoundShowsMessageAndReturnsToList(t *testing.T) {
	fb := cardBackend()
	fb.OnCard = func(context.Context, int64) (apiproto.FullCard, error) {
		return apiproto.FullCard{}, &apiproto.APIError{Code: apiproto.CodeNotFound, Message: "no such card"}
	}
	m := focusList(doSearch(connectedModel(t, fb), "card"))
	m, _ = send(m, key("enter"))
	if m.screen != screenSearch {
		t.Fatalf("screen = %v, want the result list after not_found", m.screen)
	}
	v := viewText(m)
	if !strings.Contains(v, "Card not found.") {
		t.Fatalf("no not-found message:\n%s", v)
	}
	if !strings.Contains(v, "Card 01") {
		t.Fatalf("the result list is not shown after not_found:\n%s", v)
	}
}

func TestCardLongLinesWrapToWindowWidth(t *testing.T) {
	word := strings.Repeat("é", 300)
	long := strings.Repeat("This is a very long line of text without any end. ", 12)
	c := fullCard(9)
	c.Title = "Long title " + strings.Repeat("word ", 30)
	c.Summary = long + word
	c.Atoms = []apiproto.Atom{{Type: "note", Text: word}, {Type: "note", Text: long}}
	c.Keywords = []string{word}
	c.Source.PathOrURL = "C:/" + strings.Repeat("folder/", 40) + word
	m := cardScreen(t, cardBackend(), c)

	check := func(label string, wantText bool) {
		t.Helper()
		v := viewText(m)
		if wantText && (!strings.Contains(v, "Long") || !strings.Contains(v, strings.Repeat("é", 20))) {
			t.Fatalf("%s: the card is not shown:\n%s", label, v)
		}
		for i, l := range strings.Split(v, "\n") {
			if w := lipgloss.Width(l); w > m.width {
				t.Fatalf("%s: line %d is %d cells wide, window is %d: %q", label, i, w, m.width, l)
			}
		}
	}
	check("top", true)
	m, _ = send(m, key("pgdown"))
	check("after pgdown", false)
	m, _ = send(m, key("end"))
	check("at the end", false)
}

func TestCardNotFoundFromMessageReturnsToList(t *testing.T) {
	m := connectedModel(t, cardBackend())
	m.search.hits = makeHits("Card", 5)
	m.search.selected = 1
	m.screen = screenCard
	m, _ = send(m, cardMsg{id: 9, err: &apiproto.APIError{Code: apiproto.CodeNotFound}})
	if m.screen != screenSearch {
		t.Fatalf("screen = %v, want the result list", m.screen)
	}
	if m.search.selected != 1 {
		t.Fatalf("selection = %d, want 1", m.search.selected)
	}
	if v := viewText(m); !strings.Contains(v, "Card not found.") {
		t.Fatalf("no not-found message:\n%s", v)
	}
}

func TestCardStateAfterGoodAnswer(t *testing.T) {
	m := cardScreen(t, cardBackend(), longCard(80))
	if m.card.card == nil || m.card.card.ID != 7 {
		t.Fatalf("card = %+v, want card 7", m.card.card)
	}
	if m.card.notFound {
		t.Error("notFound is set after a good answer")
	}
	if p := m.card.viewport.ScrollPercent(); p != 0 {
		t.Errorf("viewport scroll = %v at the top, want 0", p)
	}
	m, _ = send(m, key("end"))
	if p := m.card.viewport.ScrollPercent(); p != 1 {
		t.Errorf("viewport scroll = %v after end, want 1", p)
	}
}

// TestCardOriginLine checks FR-017: the card view has an "origin <name>" row only for a
// card of another instance.
//
// @created-by T044
// @spec FR-017
func TestCardOriginLine(t *testing.T) {
	foreign := fullCard(5)
	foreign.Origin = apiproto.CardOrigin{ID: "01J0000000000000000000C9", Name: "cloudpc"}
	if v := viewText(cardScreen(t, cardBackend(), foreign)); !hasLine(v, "origin", "cloudpc") {
		t.Errorf("foreign card has no Origin line: %s", v)
	}
	own := fullCard(5)
	own.Origin = apiproto.CardOrigin{ID: "01J0000000000000000000A1", Own: true}
	if v := viewText(cardScreen(t, cardBackend(), own)); hasLine(v, "origin") {
		t.Errorf("own card has an Origin line: %s", v)
	}
}

// @created-by T029
// @spec FR-012
func TestCardShowsMarkLines(t *testing.T) {
	c := fullCard(5)
	c.SupersededBy = []int64{1290}
	c.ConflictsWith = []int64{1301, 1302}
	v := viewText(cardScreen(t, cardBackend(), c))
	if !hasLine(v, "Superseded by #1290") {
		t.Errorf("no superseded line: %s", v)
	}
	if !hasLine(v, "Conflicts with #1301, #1302") {
		t.Errorf("no conflicts line: %s", v)
	}
}

// @created-by T029
// @spec FR-012
func TestCardWithoutMarksHasNoMarkLines(t *testing.T) {
	v := viewText(cardScreen(t, cardBackend(), fullCard(5)))
	if strings.Contains(v, "Superseded by") || strings.Contains(v, "Conflicts with") {
		t.Errorf("unmarked card shows mark lines: %s", v)
	}
}

// @created-by T029
// @spec FR-012
func TestCardEnterOpensMarkedCard(t *testing.T) {
	fb := cardBackend()
	c := fullCard(5)
	c.SupersededBy = []int64{1290}
	c.ConflictsWith = []int64{1301}
	m := cardScreen(t, fb, c)
	// Related 51, Related 52, then the marked cards 1290 and 1301.
	m, _ = send(m, key("tab"), key("tab"), key("tab"), key("enter"))
	calls := fb.CallsOf("Card")
	if len(calls) != 1 || calls[0].Params != int64(1301) {
		t.Fatalf("Card calls = %+v, want one call for id 1301", calls)
	}
	if len(m.card.history) != 1 || m.card.history[0].cardID != 5 {
		t.Fatalf("history = %+v, want card 5", m.card.history)
	}
}

// @created-by T029
// @spec FR-012
func TestCardMarkedCardAlsoRelatedIsListedOnce(t *testing.T) {
	c := fullCard(5)
	c.SupersededBy = []int64{51}
	c.ConflictsWith = []int64{51, 1301}
	if got := cardLinkCount(&c); got != 3 {
		t.Fatalf("link count = %d, want 3 (51, 52, 1301)", got)
	}
	m := cardScreen(t, cardBackend(), c)
	m, _ = send(m, key("tab"), key("tab"), key("tab"))
	if m.card.related != 0 {
		t.Fatalf("selection = %d, want 0 after wrapping over 3 cards", m.card.related)
	}
}

// TestCardShowsMarkedWrongLine checks the feedback line (T050, FR-008).
//
// @created-by T050
// @spec FR-008
func TestCardShowsMarkedWrongLine(t *testing.T) {
	c := fullCard(5)
	c.Feedback = &apiproto.Feedback{Useful: 1, Wrong: 3, MarkedWrong: true}
	v := viewText(cardScreen(t, cardBackend(), c))
	if !strings.Contains(v, "Marked wrong by feedback (useful 1, wrong 3).") {
		t.Errorf("view lacks the marked wrong line:\n%s", v)
	}
}

// TestCardWithoutMarkHasNoMarkedWrongLine checks that counts alone show no line.
//
// @created-by T050
func TestCardWithoutMarkHasNoMarkedWrongLine(t *testing.T) {
	for name, f := range map[string]*apiproto.Feedback{
		"nil":       nil,
		"not wrong": {Useful: 2, Wrong: 1},
	} {
		c := fullCard(5)
		c.Feedback = f
		if v := viewText(cardScreen(t, cardBackend(), c)); strings.Contains(v, "Marked wrong") {
			t.Errorf("%s: view shows the marked wrong line:\n%s", name, v)
		}
	}
}
