package search

import (
	"fmt"
	"strings"
	"testing"
)

// @created-by T020
// @spec FR-009, FR-013, FR-014

func TestBuildMatch(t *testing.T) {
	tests := []struct {
		name   string
		text   string
		want   string
		wantOK bool
	}{
		// Examples from contracts/search.md.
		// Cyrillic on purpose: Russian tokenization and the "ё" folding are features of BuildMatch.
		{"contract: cyrillic words", "ошибки клубного бота", `"ошибки"* OR "клубного"* OR "бота"*`, true},
		{"contract: short words no star", "go db", `"go" OR "db"`, true},
		{"contract: mixed case and digits", "SQLite FTS5 migration", `"sqlite"* OR "fts5"* OR "migration"*`, true},
		{"contract: unclosed quote and bracket", `"unclosed AND (`, `"unclosed"* OR "and"`, true},
		{"contract: yo folded", "ёлка", `"елка"*`, true},
		{"contract: punctuation only", "!!! ...", "", false},

		// Prefix star threshold is 4 runes.
		{"3 runes no star", "abc", `"abc"`, true},
		{"4 runes star", "abcd", `"abcd"*`, true},
		{"3 non-ASCII runes no star", "été", `"été"`, true},
		{"4 non-ASCII runes star", "étés", `"étés"*`, true},

		// Operators and special characters are plain text.
		{"AND", "AND", `"and"`, true},
		{"OR", "OR", `"or"`, true},
		{"NOT", "NOT", `"not"`, true},
		{"NEAR", "NEAR", `"near"*`, true},
		{"star", "foo*", `"foo"`, true},
		{"caret", "^foo", `"foo"`, true},
		{"colon column filter", "title:foo", `"title"* OR "foo"`, true},
		{"parentheses", "(foo)", `"foo"`, true},
		{"double quotes", `"foo bar"`, `"foo" OR "bar"`, true},
		{"all operators together", `a AND b OR c NOT d NEAR e * ^ : ( ) "`, `"a" OR "and" OR "b" OR "or" OR "c" OR "not" OR "d" OR "near"* OR "e"`, true},

		// Duplicates and folding.
		{"duplicates removed, order kept", "foo bar foo baz bar", `"foo" OR "bar" OR "baz"`, true},
		{"duplicates differ only by case", "Foo FOO foo", `"foo"`, true},
		// Cyrillic on purpose: "ё" and "е" fold to the same token.
		{"yo and ye are the same token", "ёлка елка", `"елка"*`, true},
		{"uppercase yo folded", "Ёлка", `"елка"*`, true},

		// Unsearchable input.
		{"empty", "", "", false},
		{"whitespace", " \t\n  ", "", false},
		{"punctuation only", "?!.,;-_+=<>[]{}", "", false},
		{"emoji only", "😀🎉🚀", "", false},
		{"only operators", `* ^ : ( ) "`, "", false},
		{"emoji between words", "foo😀bar", `"foo" OR "bar"`, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := BuildMatch(tc.text)
			if ok != tc.wantOK {
				t.Fatalf("BuildMatch(%q) ok = %v, want %v (expr %q)", tc.text, ok, tc.wantOK, got)
			}
			if got != tc.want {
				t.Errorf("BuildMatch(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestBuildMatchTokenLimit(t *testing.T) {
	words := make([]string, 40)
	for i := range words {
		// Unique 3-rune tokens so none is deduplicated and none gets a star.
		words[i] = fmt.Sprintf("w%02d", i)
	}

	got, ok := BuildMatch(strings.Join(words, " "))
	if !ok {
		t.Fatal("BuildMatch ok = false, want true")
	}
	terms := strings.Split(got, " OR ")
	if len(terms) != 32 {
		t.Fatalf("got %d terms, want 32: %q", len(terms), got)
	}
	// The first 32 tokens are kept, in input order.
	if terms[0] != `"w00"` || terms[31] != `"w31"` {
		t.Errorf("kept terms %q ... %q, want first 32 in order", terms[0], terms[31])
	}
}

func TestBuildMatchTokenLimitCountsUniqueTokens(t *testing.T) {
	// Duplicates do not use up the 32-token budget.
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, "dup w%02d ", i%31)
	}
	got, ok := BuildMatch(b.String())
	if !ok {
		t.Fatal("BuildMatch ok = false, want true")
	}
	terms := strings.Split(got, " OR ")
	if len(terms) != 32 { // "dup" + 31 unique w-tokens
		t.Fatalf("got %d terms, want 32: %q", len(terms), got)
	}
}
