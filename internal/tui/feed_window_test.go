package tui

import (
	"context"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/shod/memortex/pkg/apiproto"
)

// Tests for the feed list window and the reload of a stale feed (FR-008,
// FR-020). They go beyond the T026 tests.

// TestFeedWindowKeepsSelectionVisible checks that the list scrolls with the
// selection, fits 80×24 and keeps the selected card on screen.
//
// @created-by T028
func TestFeedWindowKeepsSelectionVisible(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(100, 50, "alpha", ""), nil
	}
	m := openFeed(t, fb)
	m = goldenWindow(m)

	for i := 1; i <= 40; i++ {
		m, _ = send(m, key("down"))
		out := viewText(m)
		lines := strings.Split(out, "\n")
		if len(lines) != goldenHeight {
			t.Fatalf("step %d: view has %d lines, want %d", i, len(lines), goldenHeight)
		}
		for _, l := range lines {
			if w := lipgloss.Width(l); w > goldenWidth {
				t.Fatalf("step %d: line is %d cells wide: %q", i, w, l)
			}
		}
		want := "▌ " + m.feed.cards[m.feed.selected].Title
		if !strings.Contains(out, want) {
			t.Fatalf("step %d: the selected card %q is not visible:\n%s", i, want, out)
		}
	}
}

// TestFeedStaleReloadLoadsFirstPageWithSameProject checks that a reconnect on
// the feed reloads the first page with the project filter (FR-008).
//
// @created-by T028
func TestFeedStaleReloadLoadsFirstPageWithSameProject(t *testing.T) {
	fb := newFakeBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(30, 3, "alpha", "c1"), nil
	}
	m := openFeed(t, fb)
	m.feed.project = "alpha"
	m, _ = send(m, key("down"), key("down")) // the last card loads the next page
	before := len(feedCardsCalls(fb))

	if !m.hasData() {
		t.Fatal("hasData = false with feed cards on screen")
	}
	m.stale = true
	cmd := m.reconnected()
	if cmd == nil {
		t.Fatal("reconnected returned no reload command for the feed")
	}
	m, _ = send(m, runCmd(cmd)...)

	calls := feedCardsCalls(fb)
	if len(calls) != before+1 {
		t.Fatalf("Cards calls = %d, want %d", len(calls), before+1)
	}
	if got, want := calls[before], (apiproto.CardParams{Project: "alpha", Limit: feedPageSize}); got != want {
		t.Fatalf("reload params = %+v, want %+v", got, want)
	}
	if got, want := feedIDs(m), []int64{30, 29, 28}; !sameIDs(got, want) {
		t.Fatalf("feed ids = %v, want %v", got, want)
	}
	if m.feed.selected != 0 || m.stale {
		t.Fatalf("selected %d stale %v, want 0 and false", m.feed.selected, m.stale)
	}
}
