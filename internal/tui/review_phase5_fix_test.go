package tui

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by review-phase-5
//
// Tests for the findings of the phase 5 review of feature 026: selected rows
// keep their bold title and type color, cut rows keep a margin, the MCP error
// wraps, the Card scrollbar follows the shown card, and counts have singular
// forms.

var (
	fgTrueColor = regexp.MustCompile(`38;2;\d+;\d+;\d+`)
	bgTrueColor = regexp.MustCompile(`48;2;\d+;\d+;\d+`)
)

// trueColorWindow sends the TrueColor profile and an 80x24 window to m.
func trueColorWindow(m Model) Model {
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

// sgrBefore returns the parameters of the last SGR sequence before text in
// line, or "" when there is none.
func sgrBefore(line, text string) string {
	i := strings.Index(line, text)
	if i < 0 {
		return ""
	}
	all := sgrPattern.FindAllStringSubmatchIndex(line[:i], -1)
	if len(all) == 0 {
		return ""
	}
	last := all[len(all)-1]
	return line[last[2]:last[3]]
}

// colorOf returns the first match of re in the render of "x" with st.
func colorOf(re *regexp.Regexp, st interface{ Render(...string) string }) string {
	return re.FindString(st.Render("x"))
}

// TestSelectedRelatedRowIsBold is CRITICAL-1: the selected Related row and the
// selected "Card #id" row have a bold title (FR-015).
func TestSelectedRelatedRowIsBold(t *testing.T) {
	c := fullCard(7)
	c.ConflictsWith = []int64{9001}
	for _, tc := range []struct {
		name    string
		related int
		text    string
	}{
		{"related row", 0, "Related 7-1"},
		{"marked id row", 2, "Card #9001"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := cardScreen(t, cardBackend(), c)
			m.card.related = tc.related
			m = trueColorWindow(m)
			line := lineWith(strings.Split(viewText(m), "\n"), tc.text)
			if line == "" {
				t.Fatalf("no row %q", tc.text)
			}
			params := sgrBefore(line, tc.text)
			if params != "1" && !strings.HasPrefix(params, "1;") {
				t.Errorf("title %q has no bold SGR, got %q in %q", tc.text, params, line)
			}
		})
	}
}

// TestCutCardRowsKeepMargin is WARNING-1: a row that is cut still ends with one
// space before the right frame edge.
func TestCutCardRowsKeepMargin(t *testing.T) {
	c := fullCard(7)
	c.Project = strings.Repeat("p", 200)
	lines := frameLines(cardScreen(t, cardBackend(), c), 80, 24)
	for i, l := range lines[1 : len(lines)-1] {
		r := []rune(l)
		if r[len(r)-2] != ' ' {
			t.Errorf("body line %d has no space before the right edge: %q", i, l)
		}
	}
}

// TestStatusMCPLastFailureWraps is WARNING-2: at 80 columns the whole error of
// the last MCP failure stays visible.
func TestStatusMCPLastFailureWraps(t *testing.T) {
	answer := statusAnswer()
	answer.MCPFailures = apiproto.MCPFailures{Count24h: 3, Last: &apiproto.MCPFailureReport{
		Tool:  "brain_search",
		At:    apiproto.Time{Time: time.Date(2026, 11, 8, 10, 15, 0, 0, time.UTC)},
		Error: "daemon unreachable",
	}}
	lines := frameLines(statusScreenModel(t, statusBackend(&answer)), 80, 24)
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"● 3 failures in 24 h", "brain_search", "daemon unreachable"} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lacks %q:\n%s", want, joined)
		}
	}
}

// TestCardLoadingHasNoScrollbar is WARNING-3: while another card loads, the
// right edge has no thumb and the help line has no position.
func TestCardLoadingHasNoScrollbar(t *testing.T) {
	m := goldenWindow(cardScreen(t, cardBackend(), longCard(80)))
	m, _ = send(m, key("end"))
	if p := percentOf(viewText(m)); p != 100 {
		t.Fatalf("setup: position = %d, want 100", p)
	}
	m, _ = m.loadCard(8, 0)
	v := viewText(m)
	if !strings.Contains(v, "Loading card") {
		t.Fatalf("no loading text:\n%s", v)
	}
	for i, e := range edgeChars(t, v) {
		if e != "│" {
			t.Errorf("edge of body line %d = %q, want │", i, e)
		}
	}
	if p := percentOf(v); p != -1 {
		t.Errorf("loading card shows a position (%d): %q", p, helpPos(v))
	}
}

// TestSelectedSearchGlyphKeepsTypeColor is WARNING-4: on a selected row the
// type glyph has the type color on the selection background.
func TestSelectedSearchGlyphKeepsTypeColor(t *testing.T) {
	m := trueColorWindow(screenSearchModel(t, []apiproto.SearchHit{
		typedHit(1, "Score row", "decision", 0.84),
		typedHit(2, "Other row", "note", 0.60),
	}))
	line := lineWith(strings.Split(viewText(m), "\n"), "Score row")
	params := sgrBefore(line, "◆")
	wantFg := colorOf(fgTrueColor, m.theme.warn)
	wantBg := colorOf(bgTrueColor, m.theme.selRow)
	if wantFg == "" || wantBg == "" {
		t.Fatalf("setup: fg %q, bg %q", wantFg, wantBg)
	}
	if !strings.Contains(params, wantFg) || !strings.Contains(params, wantBg) {
		t.Errorf("glyph SGR %q lacks type color %q or selection background %q", params, wantFg, wantBg)
	}
}

// TestEmptySearchHasNoRepeatedFilters is INFO-1: the empty state shows only
// "No cards found."; the box and the chips hold the query and the filters.
func TestEmptySearchHasNoRepeatedFilters(t *testing.T) {
	m := screenSearchModel(t, nil)
	m.search.last = apiproto.SearchParams{Query: "zzz", Project: "alpha", Type: "note"}
	v := viewText(m)
	if !strings.Contains(v, "No cards found.") {
		t.Fatalf("no empty text:\n%s", v)
	}
	for _, bad := range []string{"Query:", "Project: ", "all projects"} {
		if strings.Contains(v, bad) {
			t.Errorf("empty state repeats %q:\n%s", bad, v)
		}
	}
}

// TestChipsSanitizeFilters is INFO-3: a filter value with a control code does
// not reach the chips.
func TestChipsSanitizeFilters(t *testing.T) {
	m := screenSearchModel(t, nil)
	m.search.project = "al\x1b[31mpha"
	m.search.typ = "no\x07te"
	line := m.chipsLine()
	if strings.Contains(line, "\x1b[31m") || strings.Contains(line, "\x07") {
		t.Errorf("chips keep a control code: %q", line)
	}
}

// TestSingularCounts is INFO-4: a count of 1 reads "1 result" and "1 card".
func TestSingularCounts(t *testing.T) {
	one := screenSearchModel(t, []apiproto.SearchHit{typedHit(1, "Only", "note", 0.5)})
	v := ansi.Strip(viewText(one))
	if !strings.Contains(v, "1 result") || strings.Contains(v, "1 results") {
		t.Errorf("Search count is not singular:\n%s", v)
	}

	fb := runningBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return apiproto.CardPage{Cards: feedDayCards()[:1]}, nil
	}
	feed, _ := send(connectedModel(t, fb), key("2"))
	v = ansi.Strip(viewText(feed))
	if !strings.Contains(v, "1 card") || strings.Contains(v, "1 cards") {
		t.Errorf("Recent count is not singular:\n%s", v)
	}
}

// TestSelectedRowsTrueColor is INFO-5: the selected Recent row has a bold title
// and the selection background up to the right edge.
func TestSelectedRowsTrueColor(t *testing.T) {
	fb := runningBackend()
	fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return apiproto.CardPage{Cards: feedDayCards()}, nil
	}
	m, _ := send(connectedModel(t, fb), key("2"))
	m = trueColorWindow(m)
	wantBg := colorOf(bgTrueColor, m.theme.selRow)
	var sel string
	for _, l := range strings.Split(viewText(m), "\n") {
		if strings.Contains(l, wantBg) && strings.Contains(l, "▌") {
			sel = l
			break
		}
	}
	if sel == "" {
		t.Fatalf("no selected row with background %s:\n%s", wantBg, viewText(m))
	}
	idx := strings.LastIndex(sel, wantBg)
	if idx < 0 || !strings.Contains(sel, "\x1b[1;") {
		t.Errorf("selected Recent row has no bold title: %q", sel)
	}
}
