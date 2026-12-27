package quality

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// minWordRunes is the shortest word that the tokenizer keeps.
const minWordRunes = 3

// stopWords are the EN and RU words that carry no topic. The list is short on
// purpose (research R2): it only removes the most common glue words. Words of
// fewer than 3 runes are dropped by length and need no entry. "е" and "ё" are
// folded before the lookup, so the RU entries use "е".
var stopWords = map[string]struct{}{
	// EN
	"the": {}, "and": {}, "for": {}, "that": {}, "with": {}, "this": {}, "from": {},
	"are": {}, "was": {}, "not": {}, "but": {}, "you": {}, "all": {}, "can": {},
	"has": {}, "have": {}, "into": {}, "over": {}, "then": {}, "than": {}, "its": {}, "our": {},
	// RU
	"для": {}, "что": {}, "это": {}, "как": {}, "при": {}, "или": {},
	"так": {}, "его": {}, "она": {}, "они": {}, "был": {}, "над": {}, "под": {},
	"без": {}, "уже": {}, "еще": {}, "тоже": {}, "только": {}, "если": {}, "когда": {},
}

// Words returns the word set of text for duplicate detection and the thin rule.
//
// Rules: lower-case, "ё" is folded to "е", split on every rune that is not a letter
// or a digit, keep words of 3 or more runes, drop the EN and RU stop words, and
// remove duplicates. A map is the set type: Jaccard and the inverted index need
// O(1) membership and iteration without sorting.
//
// @created-by T010
// @created-by T015
// @spec FR-001
func Words(text string) map[string]struct{} {
	out := make(map[string]struct{})
	var b strings.Builder
	n := 0 // runes in b
	flush := func() {
		if n >= minWordRunes {
			w := b.String()
			if _, stop := stopWords[w]; !stop {
				out[w] = struct{}{}
			}
		}
		b.Reset()
		n = 0
	}
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		i += size
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		r = unicode.ToLower(r)
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
		n++
	}
	flush()
	return out
}
