package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T028
// @spec FR-042 SC-001
//
// Wide-character tests of the visual refresh: emoji and CJK titles on Search,
// Recent and Card. Every line must be exactly as wide as the window, a long
// CJK title is cut with an ellipsis and never in the middle of a character, and
// the text of the screens is compared with golden files. The fixture is
// testdata/api/wide.json.

// wideSizes are the window sizes of the wide-character checks.
// 81 gives an even title column, so the cut with a one-cell gap runs too.
var wideSizes = []struct{ w, h int }{{80, 24}, {81, 24}, {120, 40}}

// wideFixture is the shape of testdata/api/wide.json.
//
// @created-by T028
type wideFixture struct {
	Search apiproto.SearchAnswer `json:"search"`
	Card   apiproto.FullCard     `json:"card"`
}

// loadWide reads testdata/api/wide.json.
//
// @created-by T028
func loadWide(t testing.TB) wideFixture {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "api", "wide.json"))
	if err != nil {
		t.Fatalf("read wide.json: %v", err)
	}
	var f wideFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("decode wide.json: %v", err)
	}
	if len(f.Search.Hits) < 4 {
		t.Fatalf("wide.json has %d hits, want at least 4", len(f.Search.Hits))
	}
	return f
}

// wideScreen is one screen of the wide-character checks.
//
// @created-by T028
type wideScreen struct {
	name  string
	build func(t *testing.T, f wideFixture) Model
}

// wideScreens returns Search, Recent, Card and Status built from the fixture.
//
// @created-by T028
func wideScreens() []wideScreen {
	return []wideScreen{
		{"search", func(t *testing.T, f wideFixture) Model {
			return screenSearchModel(t, f.Search.Hits)
		}},
		{"recent", func(t *testing.T, f wideFixture) Model {
			cards := make([]apiproto.ShortCard, len(f.Search.Hits))
			for i, h := range f.Search.Hits {
				cards[i] = h.ShortCard
			}
			fb := runningBackend()
			fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
				return apiproto.CardPage{Cards: cards}, nil
			}
			m, _ := send(connectedModel(t, fb), key("2"))
			return m
		}},
		{"card", func(t *testing.T, f wideFixture) Model {
			return cardScreen(t, cardBackend(), f.Card)
		}},
		{"status", func(t *testing.T, _ wideFixture) Model {
			answer := statusAnswer()
			answer.Version = "0.3.1-検索🚀"
			answer.Warnings = []apiproto.WarningDTO{{
				Source:   "検索の設計と実装のメモ🚀",
				Kind:     "format",
				Message:  "未知の行タイプが見つかりました。検索の設計と実装のメモ検索の設計と実装のメモ検索の設計と実装のメモ検索の設計と実装のメモ",
				RaisedAt: answer.StartedAt,
			}}
			return statusScreenModel(t, statusBackend(&answer))
		}},
	}
}

// requireWideFrame checks that every line is w cells wide and that it starts
// and ends with a frame character.
//
// @created-by T028
// @spec SC-001
func requireWideFrame(t *testing.T, lines []string, w int) {
	t.Helper()
	for i, l := range lines {
		if got := ansi.StringWidth(l); got != w {
			t.Errorf("line %d has width %d, want %d: %q", i+1, got, w, l)
		}
		plain := ansi.Strip(l)
		first, _ := utf8.DecodeRuneInString(plain)
		last, _ := utf8.DecodeLastRuneInString(plain)
		if !strings.ContainsRune("│┃╭╰├", first) {
			t.Errorf("line %d does not start with a frame character: %q", i+1, l)
		}
		if !strings.ContainsRune("│┃╮╯┤", last) {
			t.Errorf("line %d does not end with a frame character: %q", i+1, l)
		}
	}
}

// TestWideLineWidth checks SC-001 on the three screens at two window sizes.
//
// @created-by T028
// @spec FR-042 SC-001
func TestWideLineWidth(t *testing.T) {
	f := loadWide(t)
	for _, sc := range wideScreens() {
		for _, sz := range wideSizes {
			t.Run(fmt.Sprintf("%s_%dx%d", sc.name, sz.w, sz.h), func(t *testing.T) {
				lines := frameLines(sc.build(t, f), sz.w, sz.h)
				if len(lines) != sz.h {
					t.Errorf("view has %d lines, want %d", len(lines), sz.h)
				}
				requireWideFrame(t, lines, sz.w)
			})
		}
	}
}

// TestWideLineWidthTrueColor repeats the width check with colors on.
//
// @created-by T028
// @spec FR-042 SC-001
func TestWideLineWidthTrueColor(t *testing.T) {
	f := loadWide(t)
	for _, sc := range wideScreens() {
		for _, sz := range wideSizes {
			t.Run(fmt.Sprintf("%s_%dx%d", sc.name, sz.w, sz.h), func(t *testing.T) {
				m := sc.build(t, f)
				m, _ = send(m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor})
				lines := frameLines(m, sz.w, sz.h)
				if !strings.Contains(strings.Join(lines, "\n"), "\x1b[") {
					t.Fatalf("TrueColor view has no escape code")
				}
				for i, l := range lines {
					if got := ansi.StringWidth(l); got != sz.w {
						t.Errorf("line %d has width %d, want %d: %q", i+1, got, sz.w, l)
					}
				}
			})
		}
	}
}

// requireCutCJK checks that the line holding the long CJK title ends the
// title with "…" and that the cell before "…" is a whole wide character.
//
// @created-by T028
// @spec FR-042
func requireCutCJK(t *testing.T, line string) {
	t.Helper()
	plain := ansi.Strip(line)
	i := strings.Index(plain, "…")
	if i < 0 {
		t.Fatalf("long CJK title is not cut with %q: %q", "…", line)
	}
	before, _ := utf8.DecodeLastRuneInString(plain[:i])
	if before == utf8.RuneError || ansi.StringWidth(string(before)) != 2 {
		t.Errorf("the cell before %q is not a whole CJK character (%q): %q", "…", before, line)
	}
	if !strings.Contains(plain[:i], "検索の設計") {
		t.Errorf("the text before %q does not start with the CJK title: %q", "…", line)
	}
	if strings.ContainsRune(plain, utf8.RuneError) {
		t.Errorf("line holds a broken character: %q", line)
	}
}

// TestWideCJKCut checks that the long CJK title is cut with an ellipsis, the
// cut ends in the title column, and no half character is left.
//
// @created-by T028
// @spec FR-042
func TestWideCJKCut(t *testing.T) {
	f := loadWide(t)
	long := f.Search.Hits[3].Title
	if ansi.StringWidth(long) < 60 {
		t.Fatalf("fixture title is too short for the test: %d cells", ansi.StringWidth(long))
	}
	for _, sz := range wideSizes {
		t.Run(fmt.Sprintf("search_%dx%d", sz.w, sz.h), func(t *testing.T) {
			lines := frameLines(screenSearchModel(t, f.Search.Hits), sz.w, sz.h)
			header := lineWith(lines, "TITLE", "PROJECT")
			if header == "" {
				t.Fatalf("no header line:\n%s", strings.Join(lines, "\n"))
			}
			// The title column ends one cell before the PROJECT column.
			cut, _, _ := strings.Cut(header, "PROJECT")
			projCol := ansi.StringWidth(cut)
			row := lineWith(lines, "検索の設計と実装のメモ検索")
			if row == "" {
				t.Fatalf("no row of the long CJK title:\n%s", strings.Join(lines, "\n"))
			}
			requireCutCJK(t, row)
			plain := ansi.Strip(row)
			end := ansi.StringWidth(plain[:strings.Index(plain, "…")+len("…")])
			if end > projCol-1 || end < projCol-2 {
				t.Errorf("the cut ends at cell %d, the title column ends at cell %d: %q", end, projCol-1, row)
			}
		})
		t.Run(fmt.Sprintf("recent_%dx%d", sz.w, sz.h), func(t *testing.T) {
			m := wideScreens()[1].build(t, f)
			lines := frameLines(m, sz.w, sz.h)
			row := lineWith(lines, "検索の設計と実装のメモ検索")
			if row == "" {
				t.Fatalf("no row of the long CJK title:\n%s", strings.Join(lines, "\n"))
			}
			requireCutCJK(t, row)
		})
	}

	t.Run("short titles stay whole", func(t *testing.T) {
		lines := frameLines(screenSearchModel(t, f.Search.Hits), 100, 30)
		for _, title := range []string{"🚀 Launch notes", "検索の設計と実装のメモ", "Plain ASCII title"} {
			l := lineWith(lines, title)
			if l == "" {
				t.Errorf("title %q is missing or cut:\n%s", title, strings.Join(lines, "\n"))
			}
		}
	})
}

// TestWideGolden compares the wide-character screens at 80x24 with the golden
// files: Search and Recent in search_wide.golden, Card in card_wide.golden.
//
// @created-by T028
// @spec FR-042
func TestWideGolden(t *testing.T) {
	f := loadWide(t)
	screens := wideScreens()
	view := func(sc wideScreen) string {
		m := goldenWindow(sc.build(t, f))
		requireIdle(t, m)
		return normalizeNewlines(viewText(m))
	}
	search := view(screens[0]) + "\n=== recent ===\n" + view(screens[1])
	t.Run("search_wide", func(t *testing.T) { assertGolden(t, "search_wide.golden", search) })
	t.Run("card_wide", func(t *testing.T) { assertGolden(t, "card_wide.golden", view(screens[2])) })
}

// unicodeGlyphs are the glyphs of the Unicode glyph set that ASCII mode must
// replace (data-model.md "Glyph set"). Frame characters are not in the set.
var unicodeGlyphs = []string{"◆", "○", "▲", "◇", "■", "□", "▮", "▯", "▌"}

// asciiScreens builds the Search and Status screens the way Main does in ASCII
// mode: m.ascii is set and the theme is rebuilt with the ASCII glyph set. Search
// has hits of three types and a selected row. Status has queue counts, a paused
// carder and one warning, so every kind of glyph is drawn.
//
// @created-by T029
// @spec FR-033
func asciiScreens(t *testing.T) map[string]Model {
	t.Helper()
	hits := []apiproto.SearchHit{
		typedHit(1, "Decision row", "decision", 0.84),
		typedHit(2, "Note row", "note", 0.60),
		typedHit(3, "Fix row", "error_fix", 0.40),
	}
	search := screenSearchModel(t, hits)
	search.ascii = true
	search.theme = newTheme(colorprofile.NoTTY, true)

	answer := statusAnswer()
	status := statusScreenModel(t, statusBackend(&answer))
	status.ascii = true
	status.theme = newTheme(colorprofile.NoTTY, true)
	return map[string]Model{"search": search, "status": status}
}

// TestWideASCIIGlyphs checks FR-033: in ASCII mode the Search and Status
// screens hold none of the Unicode glyphs, they hold the ASCII ones, and every
// line has the window width. The check runs with no color and with colors on,
// because a color profile message must keep the ASCII glyph set.
//
// @created-by T029
// @spec FR-033
func TestWideASCIIGlyphs(t *testing.T) {
	wantASCII := map[string][]string{
		"search": {"*", "#", ">"},
		"status": {"#", "* running", "* on", "- paused", "! "},
	}
	for _, profile := range []colorprofile.Profile{colorprofile.NoTTY, colorprofile.TrueColor} {
		for name, m := range asciiScreens(t) {
			for _, sz := range wideSizes {
				t.Run(fmt.Sprintf("%s_%v_%dx%d", name, profile, sz.w, sz.h), func(t *testing.T) {
					m, _ := send(m, tea.ColorProfileMsg{Profile: profile})
					lines := frameLines(m, sz.w, sz.h)
					text := ansi.Strip(strings.Join(lines, "\n"))
					for _, g := range unicodeGlyphs {
						if strings.Contains(text, g) {
							t.Errorf("ASCII view holds %q:\n%s", g, text)
						}
					}
					// The header keeps "●" for the connection state, so look at
					// the body lines only.
					body := ansi.Strip(strings.Join(lines[1:len(lines)-1], "\n"))
					if strings.Contains(body, "●") {
						t.Errorf("ASCII body holds %q:\n%s", "●", text)
					}
					for _, g := range wantASCII[name] {
						if !strings.Contains(text, g) {
							t.Errorf("ASCII view lacks %q:\n%s", g, text)
						}
					}
					for i, l := range lines {
						if got := ansi.StringWidth(l); got != sz.w {
							t.Errorf("line %d has width %d, want %d: %q", i+1, got, sz.w, l)
						}
					}
				})
			}
		}
	}
}

// TestWidePickerOptionKeepsSpace checks that a cut picker option keeps one
// space before the right frame edge, like a cut card row.
//
// @created-by review-phase-6
// @spec FR-042
func TestWidePickerOptionKeepsSpace(t *testing.T) {
	long := strings.Repeat("検索の設計と実装のメモ", 8)
	fb := runningBackend()
	fb.ProjectsList = apiproto.ProjectList{Projects: []string{long, "alpha"}}
	m := focusList(doSearch(connectedModel(t, fb), "x"))
	m, _ = send(m, key("p"))
	if m.search.picker == nil {
		t.Fatal("p did not open the project picker")
	}
	lines := frameLines(m, 80, 24)
	requireWideFrame(t, lines, 80)
	found := false
	for i, l := range lines[1 : len(lines)-1] {
		plain := ansi.Strip(l)
		_, size := utf8.DecodeLastRuneInString(plain)
		if !strings.HasSuffix(plain[:len(plain)-size], " ") {
			t.Errorf("body line %d has no space before the right edge: %q", i+2, l)
		}
		if strings.Contains(plain, "検索の設計") {
			found = true
			if !strings.Contains(plain, "…") {
				t.Errorf("the long option is not cut: %q", l)
			}
		}
	}
	if !found {
		t.Errorf("no long option in the picker:\n%s", strings.Join(lines, "\n"))
	}
}
