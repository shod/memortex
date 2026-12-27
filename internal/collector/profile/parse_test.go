package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// readFixture loads a T003 fixture from testdata/.
//
// @created-by T015
func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return string(b)
}

// TestParseFixtures checks section split and the card mapping per fixture.
//
// @created-by T015
// @spec FR-062, FR-064
func TestParseFixtures(t *testing.T) {
	tests := []struct {
		name string
		file string
		want []store.ProfileSection
	}{
		{
			name: "two sections in file order",
			file: "two_sections.md",
			want: []store.ProfileSection{
				{
					Title:    "Who I am",
					Summary:  "Developer and architect, Windows 11.",
					Keywords: "Who I am Developer and architect, Windows 11.",
				},
				{
					Title:    "Projects",
					Summary:  "- acme-store: second brain for agents",
					Keywords: "Projects - acme-store: second brain for agents",
				},
			},
		},
		{
			name: "preamble becomes section Profile and the title line is ignored",
			file: "preamble.md",
			want: []store.ProfileSection{
				{
					Title:    "Profile",
					Summary:  "I build local tools for AI agents.",
					Keywords: "Profile I build local tools for AI agents.",
				},
				{
					Title:    "Who I am",
					Summary:  "Developer and architect.",
					Keywords: "Who I am Developer and architect.",
				},
				{
					Title:    "Projects",
					Summary:  "- acme-store: second brain for agents",
					Keywords: "Projects - acme-store: second brain for agents",
				},
			},
		},
		{
			name: "no heading gives one section Profile",
			file: "no_sections.md",
			want: []store.ProfileSection{{
				Title:    "Profile",
				Summary:  "I build local tools for AI agents.\nI prefer small, simple tools.",
				Keywords: "Profile I build local tools for AI agents.\nI prefer small, simple tools.",
			}},
		},
		{
			name: "empty file gives no sections",
			file: "empty.md",
			want: nil,
		},
		{
			name: "same headings stay two sections in file order",
			file: "same_heading.md",
			want: []store.ProfileSection{
				{
					Title:    "Notes",
					Summary:  "First notes section.",
					Keywords: "Notes First notes section.",
				},
				{
					Title:    "Notes",
					Summary:  "Second notes section.",
					Keywords: "Notes Second notes section.",
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Parse(readFixture(t, tt.file))
			assertSections(t, got, tt.want)
		})
	}
}

// TestParseH3StaysInText checks that ### and deeper headings are section text.
//
// @created-by T015
// @spec FR-062
func TestParseH3StaysInText(t *testing.T) {
	got := Parse(readFixture(t, "h3.md"))
	if len(got) != 1 {
		t.Fatalf("got %d sections, want 1: %+v", len(got), got)
	}
	if got[0].Title != "Projects" {
		t.Errorf("title = %q, want Projects", got[0].Title)
	}
	for _, part := range []string{"### acme-store", "#### Details", "Deeper heading text."} {
		if !strings.Contains(got[0].Summary, part) {
			t.Errorf("summary %q misses %q", got[0].Summary, part)
		}
	}
}

// TestParseFencedBlocks checks that ## inside ``` or ~~~ blocks is not a heading.
//
// @created-by T015
// @spec FR-062
func TestParseFencedBlocks(t *testing.T) {
	got := Parse(readFixture(t, "fenced.md"))
	if len(got) != 2 {
		t.Fatalf("got %d sections, want 2: %+v", len(got), got)
	}
	if got[0].Title != "Notes" || got[1].Title != "Next" {
		t.Errorf("titles = %q, %q; want Notes, Next", got[0].Title, got[1].Title)
	}
	for _, part := range []string{"## not a heading", "## also not a heading", "key = value"} {
		if !strings.Contains(got[0].Summary, part) {
			t.Errorf("first summary %q misses %q", got[0].Summary, part)
		}
	}
	if got[1].Summary != "The real second section." {
		t.Errorf("second summary = %q", got[1].Summary)
	}
}

// TestParseEmptySectionUsesTitleAsSummary checks the empty-text rule.
//
// @created-by T015
// @spec FR-062
func TestParseEmptySectionUsesTitleAsSummary(t *testing.T) {
	got := Parse(readFixture(t, "empty_section.md"))
	if len(got) != 2 {
		t.Fatalf("got %d sections, want 2: %+v", len(got), got)
	}
	if got[0].Title != "Empty" || got[0].Summary != "Empty" {
		t.Errorf("first = %+v, want title and summary Empty", got[0])
	}
	if got[1].Title != "Filled" || got[1].Summary != "Some text." {
		t.Errorf("second = %+v", got[1])
	}
}

// TestParseBOMAndCRLF checks BOM removal and CRLF normalization (built in memory).
//
// @created-by T015
// @spec FR-062
func TestParseBOMAndCRLF(t *testing.T) {
	text := "\uFEFF## Who I am\r\nLine one.\r\nLine two.\r\n\r\n## Projects\r\nacme-store\r\n"
	want := []store.ProfileSection{
		{
			Title:    "Who I am",
			Summary:  "Line one.\nLine two.",
			Keywords: "Who I am Line one.\nLine two.",
		},
		{
			Title:    "Projects",
			Summary:  "acme-store",
			Keywords: "Projects acme-store",
		},
	}
	assertSections(t, Parse(text), want)
}

// TestParseWhitespaceOnly checks that a blank file gives no sections.
//
// @created-by T015
// @spec FR-062
func TestParseWhitespaceOnly(t *testing.T) {
	if got := Parse("\uFEFF \r\n\t\n  "); len(got) != 0 {
		t.Errorf("got %+v, want no sections", got)
	}
}

// TestParseLimits checks the rune limits of title, summary and keywords.
//
// @created-by T015
// @spec FR-064
func TestParseLimits(t *testing.T) {
	t.Run("long title is cut to 120 runes with an ellipsis", func(t *testing.T) {
		title := strings.Repeat("É", 150)
		got := Parse("## " + title + "\nbody\n")
		if len(got) != 1 {
			t.Fatalf("got %d sections, want 1", len(got))
		}
		assertCut(t, "title", got[0].Title, 120, strings.Repeat("É", 119)+"…")
	})
	t.Run("title of exactly 120 runes is kept", func(t *testing.T) {
		title := strings.Repeat("É", 120)
		got := Parse("## " + title + "\nbody\n")
		if len(got) != 1 || got[0].Title != title {
			t.Fatalf("title changed: %+v", got)
		}
	})
	t.Run("long section fixture: summary cut to 1500 runes", func(t *testing.T) {
		got := Parse(readFixture(t, "long_section.md"))
		if len(got) != 1 {
			t.Fatalf("got %d sections, want 1", len(got))
		}
		if n := utf8.RuneCountInString(got[0].Summary); n != 1500 {
			t.Errorf("summary has %d runes, want 1500", n)
		}
		if !strings.HasSuffix(got[0].Summary, "…") {
			t.Errorf("summary does not end with an ellipsis")
		}
		if n := utf8.RuneCountInString(got[0].Keywords); n > 4000 {
			t.Errorf("keywords have %d runes, want at most 4000", n)
		}
		if !strings.HasPrefix(got[0].Keywords, got[0].Title+" ") {
			t.Errorf("keywords do not start with the title and a space")
		}
	})
	t.Run("summary of exactly 1500 runes is kept", func(t *testing.T) {
		body := strings.Repeat("é", 1500)
		got := Parse("## T\n" + body + "\n")
		if len(got) != 1 || got[0].Summary != body {
			t.Fatalf("summary changed: %d sections", len(got))
		}
	})
	t.Run("keywords are cut to 4000 runes", func(t *testing.T) {
		body := strings.Repeat("é", 6000)
		got := Parse("## T\n" + body + "\n")
		if len(got) != 1 {
			t.Fatalf("got %d sections, want 1", len(got))
		}
		if n := utf8.RuneCountInString(got[0].Keywords); n != 4000 {
			t.Errorf("keywords have %d runes, want 4000", n)
		}
		if !strings.HasPrefix(got[0].Keywords, "T "+strings.Repeat("é", 10)) {
			t.Errorf("keywords do not start with the title and the text")
		}
	})
}

// assertSections compares two section slices field by field.
//
// @created-by T015
func assertSections(t *testing.T, got, want []store.ProfileSection) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d sections, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("section %d:\n got  %+v\n want %+v", i, got[i], want[i])
		}
	}
}

// assertCut checks the rune count and the exact text of a cut value.
//
// @created-by T015
func assertCut(t *testing.T, field, got string, maxRunes int, want string) {
	t.Helper()
	if n := utf8.RuneCountInString(got); n != maxRunes {
		t.Errorf("%s has %d runes, want %d", field, n, maxRunes)
	}
	if got != want {
		t.Errorf("%s = %q, want %q", field, got, want)
	}
}

// TestParseEmptyHeadingGetsProfileTitle checks a line "## " with no title text.
// The contract does not cover it. Chosen behavior: the section is kept with the
// title "Profile" (the preamble fallback), so a card never has an empty title.
//
// @created-by T027
// @spec FR-062, FR-064
func TestParseEmptyHeadingGetsProfileTitle(t *testing.T) {
	got := Parse("## One\nA.\n\n## \nB.\n")
	if len(got) != 2 {
		t.Fatalf("got %d sections, want 2: %+v", len(got), got)
	}
	if got[1].Title != "Profile" || got[1].Summary != "B." {
		t.Errorf("section 1 = %+v, want title Profile and summary B.", got[1])
	}
}
