package redact_test

import (
	"math"
	"strings"
	"testing"
	"unicode"
)

const (
	base62 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	hexLow = "0123456789abcdef"
	// entropySeed is the fixed seed of all tokens in this file.
	entropySeed = 14
)

// entropyTok returns a deterministic token of n characters from alphabet.
func entropyTok(offset uint64, n int, alphabet string) string {
	return token(entropySeed+offset, n, alphabet)
}

// shannonBits is a test copy of the Shannon entropy over bytes (research R8).
// It checks the inputs of these cases, so they do not depend on the rule code.
func shannonBits(s string) float64 {
	counts := map[rune]int{}
	for _, r := range s {
		counts[r]++
	}
	var h float64
	for _, n := range counts {
		p := float64(n) / float64(len(s))
		h -= p * math.Log2(p)
	}
	return h
}

// uuid builds a UUID from hex parts at run time.
func uuid() string {
	return strings.Join([]string{
		entropyTok(10, 8, hexLow),
		entropyTok(11, 4, hexLow),
		entropyTok(12, 4, hexLow),
		entropyTok(13, 4, hexLow),
		entropyTok(14, 12, hexLow),
	}, "-")
}

func init() {
	tok := entropyTok(0, 40, base62)
	m := marker("high_entropy")
	one := map[string]int{"high_entropy": 1}

	pos := func(tmpl string) posCase {
		return posCase{
			in:    strings.ReplaceAll(tmpl, "%T", tok),
			want:  strings.ReplaceAll(tmpl, "%T", m),
			types: one,
		}
	}

	register("high_entropy", typeCases{
		pos: []posCase{
			pos("%T"),
			pos(`"%T"`),
			pos("see %T here"),
			pos("GET /api/keys/%T"),
			pos("https://example.com/download?sig=%T"),
		},
		neg: []string{
			// A 40-character git hash and a 64-character SHA-256: hex has too low entropy.
			"commit " + entropyTok(1, 40, hexLow),
			entropyTok(2, 64, hexLow),
			// A UUID.
			"id " + uuid(),
			// A Windows path and a long URL split into short segments.
			`C:\Users\developer\AppData\Local\Programs\Microsoft VS Code\bin\code.exe`,
			"https://example.com/documentation/guides/getting-started/installation?lang=en&ref=docs",
			// A 44-character identifier without digits.
			entropyTok(3, 44, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"),
			// A random token shorter than 32 characters.
			entropyTok(4, 31, base62),
			// A 40-character token with low entropy.
			strings.Repeat("ab12", 10),
		},
	})
}

// TestHighEntropyInputs checks that the positive token really is a candidate:
// 40 characters, a letter, a digit and entropy above 4.0.
func TestHighEntropyInputs(t *testing.T) {
	tok := entropyTok(0, 40, base62)
	if len(tok) != 40 {
		t.Fatalf("len = %d, want 40", len(tok))
	}
	if !strings.ContainsFunc(tok, unicode.IsLetter) || !strings.ContainsFunc(tok, unicode.IsDigit) {
		t.Errorf("token needs a letter and a digit: %q", tok)
	}
	if h := shannonBits(tok); h <= 4.0 {
		t.Errorf("entropy = %.2f, want > 4.0", h)
	}
}

// TestHighEntropy runs the table cases of the high_entropy type.
func TestHighEntropy(t *testing.T) {
	runTypeCases(t, "high_entropy")
}
