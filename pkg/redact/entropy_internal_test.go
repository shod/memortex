package redact

import (
	"math"
	"strings"
	"testing"
)

func TestShannon(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want float64
	}{
		{"empty", "", 0},
		{"one symbol", "aaaa", 0},
		{"16 hex digits", "0123456789abcdef", 4.0},
		{"two equal symbols", "abab", 1.0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := shannon(tc.in); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("shannon(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsCandidate(t *testing.T) {
	t.Parallel()
	// Built from parts: no secret appears as one literal (research R9).
	valid := "Zx9" + strings.Repeat("Qp7k", 9) + "m"
	uuid := "123e4567" + "-e89b" + "-12d3" + "-a456" + "-426614174000"
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"valid 40 bytes", valid, true},
		{"valid after trim of dots", "..." + valid + "---", true},
		{"uuid", uuid, false},
		{"no digit", strings.Repeat("Abcd", 10), false},
		{"no letter", strings.Repeat("1234", 10), false},
		{"31 bytes after trim", "._-" + "a1" + strings.Repeat("b", 29) + "-_.", false},
		{"32 bytes after trim", "._-" + "a1" + strings.Repeat("b", 30) + "-_.", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := isCandidate(tc.in); got != tc.want {
				t.Errorf("isCandidate(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
