package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
)

// uniGlyphs is the Unicode glyph set, spelled out so that the frame tests do
// not depend on the glyphsFor stub.
var uniGlyphs = glyphSet{meterOn: "▮", meterOff: "▯", boxOn: "■", boxOff: "□", selected: "▌"}

// @created-by T004
func TestFitLineWidth(t *testing.T) {
	cases := []struct {
		name string
		in   string
		w    int
	}{
		{"short ascii pads", "hello", 12},
		{"exact ascii", "hello", 5},
		{"long ascii cut", "hello world", 7},
		{"styled bold", "\x1b[1mbold text here\x1b[0m", 8},
		{"styled short", "\x1b[1mbold\x1b[0m", 10},
		{"emoji title", "🚀 Launch notes", 9},
		{"emoji short", "🚀", 6},
		{"cjk title", "検索の設計", 6},
		{"cjk exact", "検索", 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := fitLine(c.in, c.w)
			if w := lipgloss.Width(got); w != c.w {
				t.Fatalf("fitLine(%q, %d) width = %d, want %d (%q)", c.in, c.w, w, c.w, got)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("fitLine(%q, %d) is not valid UTF-8: %q", c.in, c.w, got)
			}
		})
	}
}

// @created-by T004
func TestFitLineEllipsis(t *testing.T) {
	// "hello " (6 cells) + "…" (1 cell) = 7 cells.
	if got := fitLine("hello world", 7); got != "hello …" {
		t.Fatalf("fitLine cut = %q, want %q", got, "hello …")
	}
}

// @created-by T004
func TestFitLineKeepsFittingText(t *testing.T) {
	if got := fitLine("abc", 6); got != "abc   " {
		t.Fatalf("fitLine(abc, 6) = %q, want %q", got, "abc   ")
	}
}

// @created-by T004
func TestFitLineWideCharNotSplit(t *testing.T) {
	// "検索" is 4 cells, "…" is 1, the 5-cell result is padded by one space.
	got := fitLine("検索の設計", 6)
	if lipgloss.Width(got) != 6 {
		t.Fatalf("width = %d, want 6 (%q)", lipgloss.Width(got), got)
	}
	if !utf8.ValidString(got) {
		t.Fatalf("broken rune in %q", got)
	}
	if got != "検索… " {
		t.Fatalf("fitLine = %q, want %q", got, "検索… ")
	}
}

// @created-by T004
func TestFitLineStyledNoBrokenEscape(t *testing.T) {
	got := fitLine("\x1b[1mbold text here\x1b[0m", 6)
	if lipgloss.Width(got) != 6 {
		t.Fatalf("width = %d, want 6 (%q)", lipgloss.Width(got), got)
	}
	if !strings.Contains(got, "bold") || !strings.Contains(got, "…") {
		t.Fatalf("styled cut lost text or ellipsis: %q", got)
	}
	// Every ESC must start a complete CSI sequence that ends with a letter.
	for i := 0; i < len(got); i++ {
		if got[i] != 0x1b {
			continue
		}
		end := strings.IndexAny(got[i+1:], "m")
		if !strings.HasPrefix(got[i+1:], "[") || end < 0 {
			t.Fatalf("broken escape at %d in %q", i, got)
		}
	}
}

// @created-by T004
func TestMeterCells(t *testing.T) {
	// round(score*5) with math.Round semantics: 0.09*5 = 0.45 rounds to 0.
	cases := []struct {
		score float64
		want  string
	}{
		{0, "▯▯▯▯▯"},
		{0.09, "▯▯▯▯▯"},
		{0.44, "▮▮▯▯▯"},
		{0.84, "▮▮▮▮▯"},
		{1, "▮▮▮▮▮"},
		{1.7, "▮▮▮▮▮"},
		{-0.2, "▯▯▯▯▯"},
	}
	for _, c := range cases {
		got := meter(c.score, uniGlyphs)
		if got != c.want {
			t.Errorf("meter(%v) = %q, want %q", c.score, got, c.want)
		}
		if n := strings.Count(got, "▮"); n != strings.Count(c.want, "▮") {
			t.Errorf("meter(%v) has %d filled cells", c.score, n)
		}
	}
}

// @created-by T004
func TestBoxesCells(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{-3, "□□□□□"},
		{0, "□□□□□"},
		{1, "■□□□□"},
		{3, "■■■□□"},
		{5, "■■■■■"},
		{9, "■■■■■"},
	}
	for _, c := range cases {
		if got := boxes(c.n, uniGlyphs); got != c.want {
			t.Errorf("boxes(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

// TestFilledBoxes checks that the queue meter draws only filled cells, capped
// at the limit, and nothing for an empty group.
//
// @created-by T025
// @spec FR-028
func TestFilledBoxes(t *testing.T) {
	ascii := glyphSet{boxOn: "#", boxOff: "."}
	cases := []struct {
		name string
		n    int
		g    glyphSet
		want string
	}{
		{"negative", -2, uniGlyphs, ""},
		{"zero", 0, uniGlyphs, ""},
		{"one", 1, uniGlyphs, "■"},
		{"three", 3, uniGlyphs, "■■■"},
		{"limit", 5, uniGlyphs, "■■■■■"},
		{"capped", 9, uniGlyphs, "■■■■■"},
		{"ascii", 2, ascii, "##"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := filledBoxes(c.n, meterCells, lipgloss.NewStyle(), c.g); got != c.want {
				t.Errorf("filledBoxes(%d) = %q, want %q", c.n, got, c.want)
			}
		})
	}
}

// @created-by T004
func TestSectionTitle(t *testing.T) {
	th := newTheme(colorprofile.NoTTY, false)
	got := sectionTitle("Summary", 20, th)
	want := "Summary " + strings.Repeat("─", 12)
	if got != want {
		t.Fatalf("sectionTitle = %q, want %q", got, want)
	}
	if lipgloss.Width(got) != 20 {
		t.Fatalf("width = %d, want 20", lipgloss.Width(got))
	}
}

// @created-by T004
func TestRowGutter(t *testing.T) {
	if got := rowGutter(true, uniGlyphs); got != "▌ " {
		t.Errorf("rowGutter(true) = %q, want %q", got, "▌ ")
	}
	if got := rowGutter(false, uniGlyphs); got != "  " {
		t.Errorf("rowGutter(false) = %q, want two spaces", got)
	}
}

// @created-by T004
func TestChipNoColor(t *testing.T) {
	th := newTheme(colorprofile.NoTTY, false)
	if got := chip("sqlite", th); got != " sqlite " {
		t.Fatalf("chip = %q, want %q", got, " sqlite ")
	}
}

// @created-by T004
func TestScrollThumb(t *testing.T) {
	t.Run("card fits: full edge", func(t *testing.T) {
		for _, total := range []int{0, 5, 10} {
			top, size := scrollThumb(10, total, 0)
			if top != 0 || size != 10 {
				t.Errorf("total=%d: got (%d, %d), want (0, 10)", total, top, size)
			}
		}
	})
	t.Run("offset 0: thumb at top", func(t *testing.T) {
		// h=10, total=40: size = round(100/40) = round(2.5) = 3.
		top, size := scrollThumb(10, 40, 0)
		if top != 0 || size != 3 {
			t.Errorf("got (%d, %d), want (0, 3)", top, size)
		}
	})
	t.Run("last offset: thumb at bottom", func(t *testing.T) {
		top, size := scrollThumb(10, 40, 30)
		if size != 3 || top+size != 10 {
			t.Errorf("got (%d, %d), want thumb ending at row 10", top, size)
		}
	})
	t.Run("thumb is at least one row", func(t *testing.T) {
		_, size := scrollThumb(5, 1000, 0)
		if size != 1 {
			t.Errorf("size = %d, want 1", size)
		}
	})
}

// @created-by T004
func TestRightAlign(t *testing.T) {
	got := rightAlign("left", "right", 20)
	if lipgloss.Width(got) != 20 {
		t.Fatalf("width = %d, want 20 (%q)", lipgloss.Width(got), got)
	}
	if !strings.HasPrefix(got, "left") || !strings.HasSuffix(got, "right") {
		t.Fatalf("rightAlign = %q", got)
	}
}

// @created-by T004
func TestRightAlignNarrow(t *testing.T) {
	got := rightAlign("a very long left text", "right", 12)
	if lipgloss.Width(got) != 12 {
		t.Fatalf("width = %d, want 12 (%q)", lipgloss.Width(got), got)
	}
	if !strings.HasSuffix(got, "right") || !strings.Contains(got, "…") {
		t.Fatalf("rightAlign narrow = %q", got)
	}
}
