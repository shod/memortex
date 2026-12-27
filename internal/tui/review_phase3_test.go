package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by review-phase-3
//
// Tests for the Phase 3 review findings: scrolling lists, the key help of the
// current screen and the related-card selection on "back" (FR-012, FR-015,
// FR-050, FR-053).

// requireFits fails when the view has not exactly h lines or a line is wider
// than w cells.
func requireFits(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Fatalf("view has %d lines, want %d:\n%s", len(lines), h, v)
	}
	for i, l := range lines {
		if lipgloss.Width(l) > w {
			t.Fatalf("line %d is %d cells wide, want at most %d: %q", i+1, lipgloss.Width(l), w, l)
		}
	}
}

// selectedLine returns the text of the line with the selection marker, or "".
func selectedLine(v string) string {
	for _, l := range strings.Split(v, "\n") {
		if strings.Contains(l, "▌ ") {
			return l
		}
	}
	return ""
}

func TestSearchListScrollsToKeepSelectionVisible(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("Card", 50)}, nil
	}
	m := goldenWindow(focusList(doSearch(connectedModel(t, fb), "x")))
	m, _ = send(m, key("+"), key("+"))
	if len(m.search.hits) != 50 {
		t.Fatalf("hits = %d, want 50", len(m.search.hits))
	}
	for i := 1; i <= 49; i++ {
		m, _ = send(m, key("down"))
		v := viewText(m)
		if l := selectedLine(v); !strings.Contains(l, fmt.Sprintf("Card %02d", i+1)) {
			t.Fatalf("after %d downs the selected hit is not visible; marker line %q:\n%s", i, l, v)
		}
		requireFits(t, v, goldenWidth, goldenHeight)
	}
	v := viewText(m)
	if !strings.Contains(v, "Card 50") || !strings.Contains(v, "50/50") {
		t.Fatalf("the last hit or the position hint is missing:\n%s", v)
	}
	// Going up keeps the window until the selection leaves it.
	m, _ = send(m, key("up"))
	if l := selectedLine(viewText(m)); !strings.Contains(l, "Card 49") {
		t.Fatalf("selected line after up = %q, want Card 49", l)
	}
}

func TestSearchPickerScrollsToKeepCursorVisible(t *testing.T) {
	m := goldenWindow(focusList(doSearch(connectedModel(t, searchBackend()), "x")))
	m.projects = nil
	for i := 1; i <= 40; i++ {
		m.projects = append(m.projects, fmt.Sprintf("proj%02d", i))
	}
	m, _ = send(m, key("p"))
	for i := 1; i <= 40; i++ {
		m, _ = send(m, key("down"))
		v := viewText(m)
		if l := selectedLine(v); !strings.Contains(l, fmt.Sprintf("proj%02d", i)) {
			t.Fatalf("after %d downs the cursor is not visible; marker line %q:\n%s", i, l, v)
		}
		requireFits(t, v, goldenWidth, goldenHeight)
	}
	m, _ = send(m, key("enter"))
	if m.search.project != "proj40" {
		t.Fatalf("project = %q, want proj40", m.search.project)
	}
}

func TestBottomLineShowsKeysOfTheScreen(t *testing.T) {
	bottom := func(m Model) string {
		lines := strings.Split(viewText(m), "\n")
		return lines[len(lines)-1]
	}
	// Search screen, query field focused: only keys that work there.
	m := goldenWindow(connectedModel(t, searchBackend()))
	m, _ = send(m, key("/"))
	if b := bottom(m); !strings.Contains(b, "enter search") || strings.Contains(b, "q quit") {
		t.Fatalf("bottom line with the query focus = %q", b)
	}
	// Search screen, list focused: the line of contracts/cli.md.
	m = focusList(doSearch(m, "x"))
	want := "enter search  tab focus  p project  t type  + more  ? help  q quit"
	if b := bottom(m); !strings.Contains(b, want) {
		t.Fatalf("bottom line = %q, want it to contain %q", b, want)
	}
	// Card screen.
	c := goldenWindow(cardScreen(t, cardBackend(), longCard(60)))
	b := bottom(c)
	for _, part := range []string{"scroll", "tab related", "enter open", "esc back", "? help", "q quit"} {
		if !strings.Contains(b, part) {
			t.Fatalf("card bottom line = %q, missing %q", b, part)
		}
	}
	v := viewText(c)
	if strings.Contains(strings.TrimSuffix(v, b), "enter open") {
		t.Fatalf("the card body repeats the key hints:\n%s", v)
	}
	if percentOf(v) < 0 {
		t.Fatalf("the card view shows no scroll percent:\n%s", v)
	}
	requireFits(t, v, goldenWidth, goldenHeight)
	// Full help on the card screen lists the card keys.
	c, _ = send(c, key("?"))
	hv := viewText(c)
	for _, part := range []string{"esc", "pgup", "pgdn", "home", "end"} {
		if !strings.Contains(hv, part) {
			t.Fatalf("full help lacks %q:\n%s", part, hv)
		}
	}
}

func TestCardEscRestoresRelatedSelection(t *testing.T) {
	fb := cardBackend()
	c := fullCard(5)
	c.Related = append(c.Related, apiproto.ShortCard{ID: 53, Title: "Related 5-3", Type: "note", Project: "alpha", Date: c.Date})
	fb.OnCard = func(_ context.Context, id int64) (apiproto.FullCard, error) {
		if id == 5 {
			return c, nil
		}
		return fullCard(id), nil
	}
	m := cardScreen(t, fb, c)
	m, _ = send(m, key("tab"), key("tab")) // third related card
	if m.card.related != 2 {
		t.Fatalf("related = %d, want 2", m.card.related)
	}
	m, _ = send(m, key("enter"))
	if v := viewText(m); !strings.Contains(v, "Title 53") {
		t.Fatalf("the third related card is not shown:\n%s", v)
	}
	m, _ = send(m, key("esc"))
	if m.card.related != 2 {
		t.Fatalf("related after back = %d, want 2", m.card.related)
	}
	if l := selectedLine(viewText(m)); !strings.Contains(l, "Related 5-3") {
		t.Fatalf("marker line after back = %q, want the third related card", l)
	}
}
