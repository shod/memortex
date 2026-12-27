package quality

import (
	"reflect"
	"sort"
	"testing"
)

// sortedWords returns the word set of text as a sorted slice.
//
// @created-by T010
func sortedWords(text string) []string {
	out := make([]string, 0)
	for w := range Words(text) {
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

// TestWords covers the tokenizer rules of FR-001 and R2.
//
// @created-by T010
// @spec FR-001
func TestWords(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"empty", "", []string{}},
		{"lower case", "Parser PARSER Parser", []string{"parser"}},
		{"split on non-letters", "foo-bar_baz.qux/quux", []string{"bar", "baz", "foo", "quux", "qux"}},
		{"short words dropped", "go is ok to do it", []string{}},
		{"three runes kept", "cat go", []string{"cat"}},
		{"digits kept", "migration 0007 v2 abc123", []string{"0007", "abc123", "migration"}},
		{"EN stop words dropped", "the parser and the lexer for that with this from", []string{"lexer", "parser"}},
		// Cyrillic on purpose: Russian stop words are a feature of the tokenizer.
		{"RU stop words dropped", "парсер и лексер для что это как при или", []string{"лексер", "парсер"}},
		{"non-ASCII lower case", "Café CAFÉ café", []string{"café"}},
		// Cyrillic on purpose: the tokenizer folds "ё" to "е".
		{"yo folded to ye", "Ёлка елка ёлка", []string{"елка"}},
		{"duplicates removed", "build build Build BUILD", []string{"build"}},
		{"mixed ASCII and non-ASCII", "Fixed parser: naïve lexer", []string{"fixed", "lexer", "naïve", "parser"}},
		{"punctuation only", "!!! ... --- ???", []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sortedWords(tt.text); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Words(%q) = %v, want %v", tt.text, got, tt.want)
			}
		})
	}
}

// TestWordsCRLFAndPunctuationKeepSet checks that line ends and punctuation do not change the set.
//
// @created-by T010
// @spec FR-001
func TestWordsCRLFAndPunctuationKeepSet(t *testing.T) {
	base := sortedWords("alpha beta gamma")
	if len(base) != 3 {
		t.Fatalf("base set = %v, want 3 words", base)
	}
	variants := []string{
		"alpha\r\nbeta\r\ngamma",
		"alpha\nbeta\ngamma",
		"  alpha,  beta; (gamma)!  ",
		"\"alpha\" - 'beta' ... gamma?",
		"alpha\tbeta\r\n\r\ngamma\r\n",
	}
	for _, v := range variants {
		if got := sortedWords(v); !reflect.DeepEqual(got, base) {
			t.Errorf("Words(%q) = %v, want %v", v, got, base)
		}
	}
}
