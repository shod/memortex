package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T009
// @spec FR-011 FR-012 FR-013 FR-015 FR-031
//
// Frame tests of the visual refresh: line rules L1-L7 of
// specs/026-tui-visual-refresh/contracts/ui-visual.md on every screen at two
// window sizes, with no color so that the text is measured as it is.

// frameSizes are the window sizes the frame rules are checked at.
var frameSizes = []struct{ w, h int }{{80, 24}, {120, 40}}

// frameScreen is one screen under test: how to build its model, the label of
// the active tab, and whether the screen has a selected list row.
//
// @created-by T009
type frameScreen struct {
	name        string
	tab         string
	selectedRow bool
	build       func(t *testing.T) Model
}

// frameScreens lists Search with hits, Recent, Card and Status.
//
// @created-by T009
func frameScreens() []frameScreen {
	return []frameScreen{
		{"search", " 1 Search ", true, func(t *testing.T) Model {
			fb := runningBackend()
			fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
				return apiproto.SearchAnswer{Query: p.Query, Hits: makeHits("Card", 8)}, nil
			}
			return focusList(doSearch(connectedModel(t, fb), "sqlite"))
		}},
		{"recent", " 2 Recent ", true, func(t *testing.T) Model {
			fb := runningBackend()
			fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
				return apiproto.CardPage{Cards: feedDayCards()}, nil
			}
			m, _ := send(connectedModel(t, fb), key("2"))
			return m
		}},
		{"card", " 1 Search ", true, func(t *testing.T) Model {
			return cardScreen(t, cardBackend(), fullCard(3))
		}},
		{"status", " 3 Status ", false, func(t *testing.T) Model {
			answer := statusAnswer()
			return statusScreenModel(t, statusBackend(&answer))
		}},
	}
}

// frameLines resizes the model and returns the view split into lines.
//
// @created-by T009
func frameLines(m Model, w, h int) []string {
	m, _ = send(m, tea.WindowSizeMsg{Width: w, Height: h})
	return strings.Split(strings.TrimRight(normalizeNewlines(viewText(m)), "\n"), "\n")
}

// TestFrameLineRules checks L1-L7 on every screen at 80x24 and 120x40.
//
// @created-by T009
// @spec FR-011 FR-012 FR-013 FR-015
func TestFrameLineRules(t *testing.T) {
	for _, sc := range frameScreens() {
		for _, sz := range frameSizes {
			t.Run(fmt.Sprintf("%s_%dx%d", sc.name, sz.w, sz.h), func(t *testing.T) {
				lines := frameLines(sc.build(t), sz.w, sz.h)
				if len(lines) < 3 {
					t.Fatalf("view has %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
				}
				for i, l := range lines {
					if w := ansi.StringWidth(l); w != sz.w {
						t.Errorf("L1: line %d has width %d, want %d: %q", i+1, w, sz.w, l)
					}
				}
				if first := lines[0]; !strings.HasPrefix(first, "╭─ memortex-tui") || !strings.HasSuffix(first, "─╮") {
					t.Errorf("L2: first line = %q", first)
				}
				last := lines[len(lines)-1]
				if !strings.HasPrefix(last, "╰─") || !strings.HasSuffix(last, "─╯") {
					t.Errorf("L3: last line = %q", last)
				}
				for i, l := range lines[1 : len(lines)-1] {
					if !strings.HasPrefix(l, "│") || (!strings.HasSuffix(l, "│") && !strings.HasSuffix(l, "┃")) {
						t.Errorf("L4: body line %d has no side edges: %q", i+2, l)
					}
				}
				view := strings.Join(lines, "\n")
				if !strings.Contains(lines[0], sc.tab) {
					t.Errorf("L5: first line has no active tab %q: %q", sc.tab, lines[0])
				}
				if strings.ContainsAny(lines[0], "[]") {
					t.Errorf("L5: tab line has brackets: %q", lines[0])
				}
				// The hints sit in the bottom border line; the card meta
				// line may use "·" elsewhere.
				if hint := last; strings.Contains(hint, "·") {
					t.Errorf("L6: help hints use a dot separator: %q", hint)
				}
				if sc.selectedRow {
					found := false
					for _, l := range lines[1 : len(lines)-1] {
						if strings.HasPrefix(l, "│ ▌ ") {
							found = true
						}
					}
					if strings.Contains(view, rowMark) {
						t.Errorf("L7: the row mark leaked into the view")
					}
					if !found {
						t.Errorf("L7: no row starts with \" ▌ \" (margin space, gutter) after the left edge:\n%s", view)
					}
				}
			})
		}
	}
}

// TestFrameActiveTabHasAccentBackground checks that with a TrueColor theme the
// active tab text carries the accent background.
//
// @created-by T009
// @spec FR-031
func TestFrameActiveTabHasAccentBackground(t *testing.T) {
	m := newTestModel(t, runningBackend())
	m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
	if v := viewText(m); !strings.Contains(v, "48;2;122;162;247") {
		t.Errorf("TrueColor view has no accent background (48;2;122;162;247):\n%q", v)
	}
}

// resetSeq is the SGR reset sequence.
const resetSeq = "\x1b[m"

// selectedRowLines returns the view lines that hold the selected-row glyph.
//
// @created-by review-phase-3
func selectedRowLines(view string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimRight(normalizeNewlines(view), "\n"), "\n") {
		if strings.Contains(l, "▌") {
			out = append(out, l)
		}
	}
	return out
}

// TestSelectedRowFullWidthTrueColor checks that on Search, Recent and Card the
// selected row has the window width, starts the selection background before the
// gutter, draws the glyph in the accent color, and the background runs to the
// last inner cell.
//
// @created-by review-phase-3
// @spec FR-015
func TestSelectedRowFullWidthTrueColor(t *testing.T) {
	const selBg, accentFg = "48;2;38;48;74", "38;2;122;162;247"
	for _, sc := range frameScreens() {
		if !sc.selectedRow {
			continue
		}
		t.Run(sc.name, func(t *testing.T) {
			m := sc.build(t)
			m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
			m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
			rows := selectedRowLines(viewText(m))
			if len(rows) != 1 {
				t.Fatalf("want one selected row, got %d: %q", len(rows), rows)
			}
			row := rows[0]
			if w := ansi.StringWidth(row); w != 80 {
				t.Errorf("selected row width = %d, want 80: %q", w, row)
			}
			first := strings.Index(row, selBg)
			if first < 0 {
				t.Fatalf("selected row has no selBg %s: %q", selBg, row)
			}
			if glyph := strings.Index(row, "▌"); first > glyph {
				t.Errorf("selBg starts after the gutter glyph: %q", row)
			}
			if !strings.Contains(row, accentFg) {
				t.Errorf("selected row has no accent foreground %s: %q", accentFg, row)
			}
			// The last background segment ends right before the right edge.
			last := strings.LastIndex(row, selBg+"m")
			if last < 0 {
				t.Fatalf("no plain selBg sequence in %q", row)
			}
			end := strings.Index(row[last:], resetSeq)
			if end < 0 {
				t.Fatalf("last selBg segment has no reset: %q", row)
			}
			tail := ansi.Strip(row[last+end:])
			if got := ansi.StringWidth(tail); got != 1 {
				t.Errorf("after the background %d cells remain (%q), want only the right edge", got, tail)
			}
		})
	}
}

// TestCardTabKeepsLineCount checks that selecting another related row does not
// change the number of card lines, even for a long related title.
//
// @created-by review-phase-3
// @spec FR-015
func TestCardTabKeepsLineCount(t *testing.T) {
	c := fullCard(3)
	c.Related[0].Title = "Very long related title " + strings.Repeat("word ", 40)
	m := cardScreen(t, cardBackend(), c)
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 40})
	before := m.card.viewport.TotalLineCount()
	for range 3 {
		m, _ = send(m, key("tab"))
		if got := m.card.viewport.TotalLineCount(); got != before {
			t.Fatalf("line count after tab = %d, want %d", got, before)
		}
	}
}

// TestHitTitleDropsRowMark checks that U+2063 in API text never reaches the
// view and the row keeps its margin.
//
// @created-by review-phase-3
func TestHitTitleDropsRowMark(t *testing.T) {
	fb := runningBackend()
	fb.OnSearch = func(_ context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		hits := makeHits("Card", 2)
		hits[0].Title = rowMark + "Marked title"
		return apiproto.SearchAnswer{Query: p.Query, Hits: hits}, nil
	}
	m := focusList(doSearch(connectedModel(t, fb), "sqlite"))
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	lines := strings.Split(normalizeNewlines(viewText(m)), "\n")
	found := false
	for _, l := range lines {
		if strings.Contains(l, rowMark) {
			t.Fatalf("the row mark leaked into the view: %q", l)
		}
		if strings.HasPrefix(l, "│ ▌ Marked title") {
			found = true
		}
	}
	if !found {
		t.Errorf("no row \"│ ▌ Marked title\" with its margin:\n%s", strings.Join(lines, "\n"))
	}
}
