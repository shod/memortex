package mcpserver

import (
	"reflect"
	"testing"
)

// TestClosestSlugs covers ranking, ties, limits and Unicode input.
//
// @created-by T017
func TestClosestSlugs(t *testing.T) {
	tests := []struct {
		name  string
		input string
		slugs []string
		n     int
		want  []string
	}{
		{"exact match first", "scribe", []string{"stargazer", "scribe", "tripbot"}, 3, []string{"scribe", "tripbot", "stargazer"}},
		{"typo ranks nearest first", "stargazr", []string{"stargazer", "scribe", "tripbot"}, 1, []string{"stargazer"}},
		{"ties sorted by slug", "ab", []string{"bb", "aa", "ac"}, 3, []string{"aa", "ac", "bb"}},
		{"n larger than list", "a", []string{"b", "a"}, 10, []string{"a", "b"}},
		{"n zero", "a", []string{"a", "b"}, 0, []string{}},
		{"n negative", "a", []string{"a", "b"}, -1, []string{}},
		{"empty list", "a", nil, 3, []string{}},
		{"non-ASCII input", "projét", []string{"projèt", "xxxxxx", "prot"}, 2, []string{"projèt", "prot"}},
		{"case insensitive", "SCRIBE", []string{"scribe", "Scribe2"}, 2, []string{"scribe", "Scribe2"}},
		{"empty input", "", []string{"bb", "a"}, 2, []string{"a", "bb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			orig := append([]string(nil), tt.slugs...)
			got := closestSlugs(tt.input, tt.slugs, tt.n)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("closestSlugs(%q, %v, %d) = %v, want %v", tt.input, tt.slugs, tt.n, got, tt.want)
			}
			if !reflect.DeepEqual(orig, append([]string(nil), tt.slugs...)) {
				t.Errorf("input slice was mutated: %v -> %v", orig, tt.slugs)
			}
		})
	}
}
