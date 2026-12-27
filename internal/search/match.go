package search

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxMatchTokens caps the number of distinct tokens in one MATCH expression.
	maxMatchTokens = 32
	// prefixMinRunes is the shortest token that gets a prefix star.
	prefixMinRunes = 4
)

// BuildMatch converts free text to an FTS5 MATCH expression (research R3).
// ok == false means the text has no searchable words.
//
// The text is lower-cased, "ё" is folded to "е", and it is split on every rune
// that is not a letter or digit. Tokens are de-duplicated (first occurrence
// wins), capped at 32, quoted, and joined with " OR ". Tokens of 4 or more
// runes get a prefix star. Quoting makes FTS5 operators plain text.
//
// @created-by T022
// @spec FR-009, FR-013, FR-014
func BuildMatch(text string) (expr string, ok bool) {
	folded := strings.Map(func(r rune) rune {
		r = unicode.ToLower(r)
		if r == 'ё' {
			return 'е'
		}
		return r
	}, text)
	words := strings.FieldsFunc(folded, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	seen := make(map[string]struct{}, len(words))
	parts := make([]string, 0, len(words))
	for _, w := range words {
		if _, dup := seen[w]; dup {
			continue
		}
		seen[w] = struct{}{}
		term := `"` + w + `"`
		if utf8.RuneCountInString(w) >= prefixMinRunes {
			term += "*"
		}
		parts = append(parts, term)
		if len(parts) == maxMatchTokens {
			break
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, " OR "), true
}
