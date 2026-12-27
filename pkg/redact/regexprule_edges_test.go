package redact_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// @created-by T053

func TestRegexpRuleInvalidInputFindsNothing(t *testing.T) {
	re := regexp.MustCompile(`key=(\w+)`)
	cases := []struct {
		name  string
		re    *regexp.Regexp
		group int
	}{
		{"nil regexp", nil, 0},
		{"negative group", re, -1},
		{"group past the last one", re, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rule := redact.RegexpRule("x", tc.re, tc.group)
			if got := rule.Find("key=abc"); len(got) != 0 {
				t.Errorf("Find = %v, want no spans", got)
			}
		})
	}
}

func TestRegexpRuleSkipsMatchWhereGroupDidNotTakePart(t *testing.T) {
	// Group 2 takes part only in the "b=" branch; the "a=" match has no such group.
	re := regexp.MustCompile(`a=(\d+)|b=(\w+)`)
	rule := redact.RegexpRule("x", re, 2)
	got := rule.Find("a=12 b=xyz")
	want := [][2]int{{7, 10}}
	if !slices.Equal(got, want) {
		t.Errorf("Find = %v, want %v", got, want)
	}
}
