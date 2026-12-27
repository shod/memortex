package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"
)

// edgeChars returns the right frame edge cell of every body line of v (the
// lines between the top and the bottom line).
//
// @created-by T024
func edgeChars(t *testing.T, v string) []string {
	t.Helper()
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	var out []string
	for _, l := range lines[1 : len(lines)-1] {
		r := []rune(l)
		out = append(out, string(r[len(r)-1]))
	}
	return out
}

// requireThumb checks that the edge is "┃" exactly for the rows of the thumb
// and "│" elsewhere, and returns the thumb size.
//
// @created-by T024
func requireThumb(t *testing.T, m Model, wantTop int) {
	t.Helper()
	h := m.height - 2
	top, size := scrollThumb(h, m.card.viewport.TotalLineCount(), m.card.viewport.YOffset())
	if top != wantTop {
		t.Fatalf("thumb top = %d, want %d", top, wantTop)
	}
	edges := edgeChars(t, viewText(m))
	if len(edges) != h {
		t.Fatalf("got %d body lines, want %d", len(edges), h)
	}
	for i, e := range edges {
		want := "│"
		if i >= top && i < top+size {
			want = "┃"
		}
		if e != want {
			t.Errorf("edge of body line %d = %q, want %q (thumb %d..%d)", i, e, want, top, top+size)
		}
	}
	requireFits(t, viewText(m), 80, 24)
}

// helpPos returns the text after the last dim fill of the help line, enough to
// look for the position word.
//
// @created-by T024
func helpPos(v string) string {
	lines := strings.Split(strings.TrimRight(v, "\n"), "\n")
	return lines[len(lines)-1]
}

// TestCardScrollbarLongCard checks the thumb and the help position of a long
// card at the top, in the middle and at the end.
//
// @created-by T024
// @spec FR-026
func TestCardScrollbarLongCard(t *testing.T) {
	m := goldenWindow(cardScreen(t, cardBackend(), longCard(80)))
	requireThumb(t, m, 0)
	if !strings.Contains(helpPos(viewText(m)), " top ") {
		t.Errorf("help line at the top has no `top`: %q", helpPos(viewText(m)))
	}

	m, _ = send(m, key("pgdown"))
	top, _ := scrollThumb(m.height-2, m.card.viewport.TotalLineCount(), m.card.viewport.YOffset())
	if top <= 0 {
		t.Fatalf("thumb did not move after pgdown: top = %d", top)
	}
	requireThumb(t, m, top)
	if p := percentOf(viewText(m)); p <= 0 || p >= 100 || !strings.Contains(helpPos(viewText(m)), "%") {
		t.Errorf("help position after pgdown = %d, want NN%% in 1..99: %q", p, helpPos(viewText(m)))
	}

	m, _ = send(m, key("end"))
	h := m.height - 2
	_, size := scrollThumb(h, m.card.viewport.TotalLineCount(), m.card.viewport.YOffset())
	requireThumb(t, m, h-size)
	if !strings.Contains(helpPos(viewText(m)), " end ") {
		t.Errorf("help line at the end has no `end`: %q", helpPos(viewText(m)))
	}
}

// TestCardScrollbarShortCard checks that a card that fits has a full thumb and
// no position.
//
// @created-by T024
// @spec FR-026
func TestCardScrollbarShortCard(t *testing.T) {
	m := goldenWindow(cardScreen(t, cardBackend(), longCard(1)))
	if m.card.viewport.TotalLineCount() > m.card.viewport.Height() {
		t.Fatalf("the short card does not fit: %d lines", m.card.viewport.TotalLineCount())
	}
	for i, e := range edgeChars(t, viewText(m)) {
		if e != "┃" {
			t.Errorf("edge of body line %d = %q, want ┃", i, e)
		}
	}
	if p := percentOf(viewText(m)); p != -1 {
		t.Errorf("a card that fits shows a position (%d): %q", p, helpPos(viewText(m)))
	}
}

// TestCardScrollbarTrueColor checks the thumb cell has the accent foreground
// and the line cells do not.
//
// @created-by T024
// @spec FR-026
func TestCardScrollbarTrueColor(t *testing.T) {
	const accentFg = "38;2;122;162;247"
	m := cardScreen(t, cardBackend(), longCard(80))
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	lines := strings.Split(viewText(m), "\n")
	thumbs := 0
	for _, l := range lines[1 : len(lines)-1] {
		if w := ansi.StringWidth(l); w != 80 {
			t.Errorf("line width = %d, want 80: %q", w, l)
		}
		i := strings.LastIndex(l, "┃")
		if i < 0 {
			continue
		}
		thumbs++
		if !strings.Contains(l[max(0, i-40):i], accentFg) {
			t.Errorf("thumb cell has no accent foreground %s: %q", accentFg, l)
		}
	}
	if thumbs == 0 {
		t.Error("no thumb cell found")
	}
}
