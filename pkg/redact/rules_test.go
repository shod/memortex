package redact_test

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// boundedRe has a boundary character class on both sides of the group (research R5).
var boundedRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9])([A-Z]{4}[0-9]{4})(?:[^A-Za-z0-9]|$)`)

// leadingOnlyRe has a leading boundary and no trailing boundary.
var leadingOnlyRe = regexp.MustCompile(`(?:^|[^A-Za-z0-9])([A-Z]{4}[0-9]{4})`)

// TestRegexpRuleAdjacentMatches checks two secrets split by one shared boundary character.
func TestRegexpRuleAdjacentMatches(t *testing.T) {
	const a, b = "ABCD1234", "EFGH5678"
	rule := redact.RegexpRule("tok", boundedRe, 1)

	got := rule.Find(a + "," + b)
	want := [][2]int{{0, 8}, {9, 17}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("spans = %v, want %v", got, want)
	}
}

// TestRegexpRuleLeadingContextAfterRestart checks that a restart does not turn the
// middle of a word into the start of the text.
func TestRegexpRuleLeadingContextAfterRestart(t *testing.T) {
	const a, b = "ABCD1234", "EFGH5678"
	rule := redact.RegexpRule("tok", leadingOnlyRe, 1)

	tests := []struct {
		name string
		text string
		want [][2]int
	}{
		{"glued to a word", a + "x" + b, [][2]int{{0, 8}}},
		{"glued directly", a + b, [][2]int{{0, 8}}},
		{"split by comma", a + "," + b, [][2]int{{0, 8}, {9, 17}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := rule.Find(tt.text)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("spans = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestRegexpRuleWordBoundary checks a leading \b after a restart.
func TestRegexpRuleWordBoundary(t *testing.T) {
	re := regexp.MustCompile(`\b([A-Z]{4}[0-9]{4})`)
	rule := redact.RegexpRule("tok", re, 1)

	got := rule.Find("ABCD1234" + "xEFGH5678")
	want := [][2]int{{0, 8}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("spans = %v, want %v", got, want)
	}
}

// TestDefaultIsStable checks that Default returns one value and package Redact works.
func TestDefaultIsStable(t *testing.T) {
	first, second := redact.Default(), redact.Default()
	if first != second {
		t.Fatal("Default() returned different values")
	}
	if res := redact.Redact("plain text"); res.Text != "plain text" || res.Total != 0 {
		t.Fatalf("Redact(plain) = %+v", res)
	}
}
