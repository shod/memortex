package obsidian

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// @created-by T006
// @spec FR-009
func TestFolderName(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"plain", "scribe", "scribe"},
		{"forbidden", "a/b:c", "a b c"},
		{"empty", "", "untitled"},
		{"reserved", "nul", "_nul"},
		{"trailing dot", "proj.", "proj"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := FolderName(c.in); got != c.want {
				t.Errorf("FolderName(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// @created-by T006
// @spec FR-009
func TestNoteNameSuffixes(t *testing.T) {
	if got, want := CardNoteName("Choose FTS5", 12), "Choose FTS5 (c12)"; got != want {
		t.Errorf("CardNoteName = %q, want %q", got, want)
	}
	if got, want := EntityNoteName("SQLite", "tech"), "SQLite (tech)"; got != want {
		t.Errorf("EntityNoteName = %q, want %q", got, want)
	}
	if got, want := ProjectNoteName("scribe"), "scribe (project)"; got != want {
		t.Errorf("ProjectNoteName = %q, want %q", got, want)
	}
}

// @created-by T006
// @spec FR-009
func TestCardNoteNameRules(t *testing.T) {
	cases := []struct {
		name, title, want string
	}{
		{"backslash", `a\b`, "a b (c1)"},
		{"slash", "a/b", "a b (c1)"},
		{"colon", "a:b", "a b (c1)"},
		{"star", "a*b", "a b (c1)"},
		{"question", "a?b", "a b (c1)"},
		{"quote", `a"b`, "a b (c1)"},
		{"less", "a<b", "a b (c1)"},
		{"greater", "a>b", "a b (c1)"},
		{"pipe", "a|b", "a b (c1)"},
		{"hash", "a#b", "a b (c1)"},
		{"caret", "a^b", "a b (c1)"},
		{"open bracket", "a[b", "a b (c1)"},
		{"close bracket", "a]b", "a b (c1)"},
		{"percent", "a%b", "a b (c1)"},
		{"control", "a\x00b\tc\nd", "a b c d (c1)"},
		{"space runs", "a   b    c", "a b c (c1)"},
		{"forbidden runs", "a: / b", "a b (c1)"},
		{"trailing dot", "title.", "title (c1)"},
		{"trailing dots and spaces", "title. . ", "title (c1)"},
		{"empty", "", "untitled (c1)"},
		{"only forbidden", "???", "untitled (c1)"},
		{"non-ASCII", "Café FTS5", "Café FTS5 (c1)"},
		{"redacted marker", "key [REDACTED:high_entropy] x", "key REDACTED high_entropy x (c1)"},
		{"reserved con", "CON", "_CON (c1)"},
		{"reserved nul", "nul", "_nul (c1)"},
		{"reserved com1", "COM1", "_COM1 (c1)"},
		{"reserved lpt9", "LPT9", "_LPT9 (c1)"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := CardNoteName(c.title, 1); got != c.want {
				t.Errorf("CardNoteName(%q, 1) = %q, want %q", c.title, got, c.want)
			}
		})
	}
}

// @created-by T006
// @spec FR-009
func TestCardNoteNameLongTitle(t *testing.T) {
	title := strings.TrimSpace(strings.Repeat("word ", 40)) // 199 runes
	got := CardNoteName(title, 1)
	base, ok := strings.CutSuffix(got, " (c1)")
	if !ok {
		t.Fatalf("CardNoteName = %q, want the suffix %q", got, " (c1)")
	}
	if n := utf8.RuneCountInString(base); n == 0 || n > 80 {
		t.Errorf("title part has %d runes, want 1..80", n)
	}
	if strings.HasSuffix(base, " ") || !strings.HasSuffix(base, "word") {
		t.Errorf("title part %q must end at a word end", base)
	}
}

// @created-by T006
// @spec FR-009
func TestCardNoteNameLongTitleNonASCII(t *testing.T) {
	title := strings.TrimSpace(strings.Repeat("café ", 40))
	base, _ := strings.CutSuffix(CardNoteName(title, 1), " (c1)")
	if n := utf8.RuneCountInString(base); n == 0 || n > 80 {
		t.Errorf("title part has %d runes, want 1..80", n)
	}
	if !strings.HasSuffix(base, "café") {
		t.Errorf("title part %q must end at a word end", base)
	}
}

// @created-by T006
// @spec FR-009
func TestEntityAndProjectNameRules(t *testing.T) {
	if got, want := EntityNoteName("C/C++", "tech"), "C C++ (tech)"; got != want {
		t.Errorf("EntityNoteName = %q, want %q", got, want)
	}
	if got, want := EntityNoteName("", "tech"), "untitled (tech)"; got != want {
		t.Errorf("EntityNoteName empty = %q, want %q", got, want)
	}
	if got, want := ProjectNoteName("my: proj"), "my proj (project)"; got != want {
		t.Errorf("ProjectNoteName = %q, want %q", got, want)
	}
	if got, want := ProjectNoteName("Zürich"), "Zürich (project)"; got != want {
		t.Errorf("ProjectNoteName non-ASCII = %q, want %q", got, want)
	}
}

// @created-by T006
// @spec FR-009
func TestUniquerClaim(t *testing.T) {
	u := NewUniquer()
	if got, want := u.Claim("SQLite", "tech", 7), "SQLite (tech)"; got != want {
		t.Errorf("first claim = %q, want %q", got, want)
	}
	if got, want := u.Claim("sqlite", "tech", 42), "sqlite (tech 42)"; got != want {
		t.Errorf("case-insensitive clash = %q, want %q", got, want)
	}
	if got, want := u.Claim("Go", "tech", 3), "Go (tech)"; got != want {
		t.Errorf("other name = %q, want %q", got, want)
	}
}

// @created-by T006
// @spec FR-009
func TestUniquerClaimAppliesNameRules(t *testing.T) {
	u := NewUniquer()
	if got, want := u.Claim("A/B", "tech", 1), "A B (tech)"; got != want {
		t.Errorf("first claim = %q, want %q", got, want)
	}
	if got, want := u.Claim("a b", "tech", 2), "a b (tech 2)"; got != want {
		t.Errorf("clash after sanitizing = %q, want %q", got, want)
	}
}
