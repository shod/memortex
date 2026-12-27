package redact

import (
	"regexp"
	"sync"
)

// RegexpRule builds a Rule whose secret is capture group group of re.
//
// After a match the search restarts at the last byte of the group, not after it.
// A trailing boundary that consumes one character then does not hide an adjacent
// secret (research R5), and the restarted search still sees one real byte of
// leading context, so ^, \A and \b do not match falsely in the middle of a word.
// A match that starts before the end of the previous group is skipped.
// A match where the group did not take part is skipped too.
func RegexpRule(name string, re *regexp.Regexp, group int) Rule {
	return Rule{
		Name: name,
		Find: func(text string) [][2]int {
			if re == nil || group < 0 || group > re.NumSubexp() {
				return nil
			}
			var spans [][2]int
			offset := 0   // start of the searched slice of text
			minStart := 0 // a new group must start at or after the previous group end
			for offset <= len(text) {
				loc := re.FindStringSubmatchIndex(text[offset:])
				if loc == nil {
					break
				}
				s, e := loc[2*group], loc[2*group+1]
				if s < 0 || e < 0 {
					// The group is not set: move past the whole match.
					offset += max(loc[1], 1)
					continue
				}
				s, e = offset+s, offset+e
				if s < minStart {
					// This match reuses the kept context byte: try again one byte later.
					offset += loc[0] + 1
					continue
				}
				spans = append(spans, [2]int{s, e})
				minStart = e
				// Restart at the last byte of the group; always make progress.
				offset = max(e-1, offset+1)
			}
			return spans
		},
	}
}

// builtinRules is the ordered built-in rule list. The order is the priority.
// The fixed-format rules come first (research R4).
func builtinRules() []Rule {
	return append(fixedRules(), dbURLRule(), envSecretRule(), highEntropyRule())
}

// defaultRedactor builds the built-in rule set once.
var defaultRedactor = sync.OnceValue(func() *Redactor {
	r, err := New(builtinRules()...)
	if err != nil {
		panic("redact: built-in rules are invalid: " + err.Error())
	}
	return r
})

// Default returns the built-in rule set. Same value on every call.
func Default() *Redactor {
	return defaultRedactor()
}

// Redact is Default().Redact(text).
func Redact(text string) Result {
	return Default().Redact(text)
}

// secretsRedactor is the built-in rule set without the high_entropy rule.
//
// @created-by T019
var secretsRedactor = sync.OnceValue(func() *Redactor {
	r, err := New(append(fixedRules(), dbURLRule(), envSecretRule())...)
	if err != nil {
		panic("redact: built-in rules are invalid: " + err.Error())
	}
	return r
})

// Secrets returns the built-in rule set without the high_entropy rule. Use it for text that must
// stay usable as a key, such as repository root paths and origins: tokens, keys, database URLs
// and env secrets are still masked. Same value on every call.
//
// @created-by T019
func Secrets() *Redactor {
	return secretsRedactor()
}
