package obsidian

import (
	"strings"
	"testing"
	"time"
)

// @created-by T008
// @spec FR-003
func TestWriteFrontmatter(t *testing.T) {
	day := time.Date(2026, 11, 10, 23, 30, 0, 0, time.UTC)
	cases := []struct {
		name  string
		props []Prop
		want  string
	}{
		{"no props", nil, "---\n---\n"},
		{"plain string", []Prop{Str("source", "claude-code")}, "---\nsource: \"claude-code\"\n---\n"},
		{"quote", []Prop{Str("k", `say "hi"`)}, "---\nk: \"say \\\"hi\\\"\"\n---\n"},
		{"backslash", []Prop{Str("k", `a\b`)}, "---\nk: \"a\\\\b\"\n---\n"},
		{"colon", []Prop{Str("k", "a: b")}, "---\nk: \"a: b\"\n---\n"},
		{"hash", []Prop{Str("k", "# not a comment")}, "---\nk: \"# not a comment\"\n---\n"},
		{"new line", []Prop{Str("k", "a\nb")}, "---\nk: \"a\\nb\"\n---\n"},
		{"non-ASCII", []Prop{Str("k", "café")}, "---\nk: \"café\"\n---\n"},
		{"empty string", []Prop{Str("k", "")}, "---\nk: \"\"\n---\n"},
		{"int", []Prop{Int("id", 12)}, "---\nid: 12\n---\n"},
		{"negative int", []Prop{Int("n", -3)}, "---\nn: -3\n---\n"},
		{"bool true", []Prop{Bool("pinned", true)}, "---\npinned: true\n---\n"},
		{"bool false", []Prop{Bool("pinned", false)}, "---\npinned: false\n---\n"},
		{"date", []Prop{Date("occurred", day)}, "---\noccurred: 2026-11-10\n---\n"},
		{
			"date converts to UTC",
			[]Prop{Date("occurred", time.Date(2026, 11, 11, 1, 0, 0, 0, time.FixedZone("x", 3*3600)))},
			"---\noccurred: 2026-11-10\n---\n",
		},
		{
			"list",
			[]Prop{List("keywords", []string{"fts5", "search", `a"b`})},
			"---\nkeywords:\n  - \"fts5\"\n  - \"search\"\n  - \"a\\\"b\"\n---\n",
		},
		{"empty list", []Prop{List("tags", nil)}, "---\ntags: []\n---\n"},
		{"word", []Prop{Word("shodbrain", "card")}, "---\nshodbrain: card\n---\n"},
		{"unsafe word is quoted", []Prop{Word("k", "a b: c")}, "---\nk: \"a b: c\"\n---\n"},
		{"empty slice list", []Prop{List("tags", []string{})}, "---\ntags: []\n---\n"},
		{
			"order kept",
			[]Prop{Int("id", 1), Str("type", "decision"), Bool("pinned", false), List("tags", []string{"a"})},
			"---\nid: 1\ntype: \"decision\"\npinned: false\ntags:\n  - \"a\"\n---\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var sb strings.Builder
			if err := WriteFrontmatter(&sb, tc.props); err != nil {
				t.Fatalf("WriteFrontmatter() error = %v", err)
			}
			if got := sb.String(); got != tc.want {
				t.Errorf("WriteFrontmatter() = %q, want %q", got, tc.want)
			}
		})
	}
}
