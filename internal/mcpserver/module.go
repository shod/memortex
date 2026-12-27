package mcpserver

import (
	"strings"
	"unicode"
)

// trimChars are cut from both ends of every word and of the module, so `auth.`
// at the end of a sentence matches `auth`.
//
// @created-by T026
const trimChars = ".-"

// matchesModule reports whether module occurs as a whole word in any of the
// fields. Words are split by every rune that is not a letter, a digit, `_`,
// `-` or `.`, and compared case-insensitively.
//
// An empty module matches nothing.
//
// @created-by T023
// @modified-by T026
func matchesModule(module string, fields ...string) bool {
	if module == "" {
		return false
	}
	module = strings.Trim(module, trimChars)
	if module == "" {
		return false
	}
	for _, field := range fields {
		for _, word := range strings.FieldsFunc(field, isNotWordRune) {
			if strings.EqualFold(strings.Trim(word, trimChars), module) {
				return true
			}
		}
	}
	return false
}

// isNotWordRune reports whether r separates words: it is not a letter, a
// digit, `_`, `-` or `.`.
//
// @created-by T026
func isNotWordRune(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' && r != '.'
}
