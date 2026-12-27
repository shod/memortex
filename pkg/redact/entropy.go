package redact

import (
	"math"
	"regexp"
	"strings"
)

const (
	// entropyMinLen is the minimal token length in bytes, after trimming (research R8).
	entropyMinLen = 32
	// entropyThreshold is the lowest Shannon entropy, in bits, that is NOT masked.
	// A token is masked when its entropy is greater than this value.
	// Hex strings have at most 16 symbols, so their entropy is at most 4.0.
	entropyThreshold = 4.0
)

// uuidRe matches a UUID. A UUID is never a secret for this rule.
var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// isTokenByte reports whether b can be part of a candidate token.
func isTokenByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	}
	return b == '_' || b == '+' || b == '~' || b == '.' || b == '-'
}

// shannon returns the Shannon entropy of s over bytes, in bits (research R8).
func shannon(s string) float64 {
	if s == "" {
		return 0
	}
	var counts [256]int
	for i := range len(s) {
		counts[s[i]]++
	}
	n := float64(len(s))
	var h float64
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		h -= p * math.Log2(p)
	}
	return h
}

// isCandidate reports whether tok passes the candidate checks of research R8
// steps 2-4: trim, length, letter and digit, not a UUID.
func isCandidate(tok string) bool {
	tok = strings.Trim(tok, ".-_")
	if len(tok) < entropyMinLen {
		return false
	}
	var letter, digit bool
	for i := range len(tok) {
		c := tok[i]
		switch {
		case c >= '0' && c <= '9':
			digit = true
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
			letter = true
		}
	}
	return letter && digit && !uuidRe.MatchString(tok)
}

// findHighEntropy returns the byte spans of trimmed candidate tokens with
// entropy above the threshold.
func findHighEntropy(text string) [][2]int {
	var spans [][2]int
	for i := 0; i < len(text); {
		if !isTokenByte(text[i]) {
			i++
			continue
		}
		start := i
		for i < len(text) && isTokenByte(text[i]) {
			i++
		}
		run := text[start:i]
		if len(run) < entropyMinLen {
			continue
		}
		trimmed := strings.TrimLeft(run, ".-_")
		s := start + (len(run) - len(trimmed))
		trimmed = strings.TrimRight(trimmed, ".-_")
		if !isCandidate(trimmed) || shannon(trimmed) <= entropyThreshold {
			continue
		}
		spans = append(spans, [2]int{s, s + len(trimmed)})
	}
	return spans
}

// highEntropyRule returns the high_entropy rule: long random-looking tokens.
func highEntropyRule() Rule {
	return Rule{Name: "high_entropy", Find: findHighEntropy}
}
