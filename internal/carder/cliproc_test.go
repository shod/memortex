package carder_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/shod/memortex/internal/carder"
)

// @created-by T001
func TestSafeText(t *testing.T) {
	// The secret is built at run time so that the secrets scanner does not
	// flag this file.
	secret := "ghp_" + strings.Repeat("a1B2c3D4e5F6", 3)

	tests := []struct {
		name    string
		in      string
		want    string // exact result; not checked when empty
		wantLen int    // exact length in characters; not checked when 0
		absent  string // must not be in the result; not checked when empty
	}{
		{name: "trims", in: "  boom \n", want: "boom"},
		{name: "masks a secret", in: "call failed: " + secret, absent: secret},
		{name: "cuts a long text", in: strings.Repeat("a b ", 300), wantLen: carder.MaxSafeMsg},
		{name: "cuts by characters", in: strings.Repeat("é ", 600), wantLen: carder.MaxSafeMsg},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := carder.SafeText(tt.in)
			if tt.want != "" && got != tt.want {
				t.Errorf("SafeText = %q, want %q", got, tt.want)
			}
			if tt.wantLen != 0 && utf8.RuneCountInString(got) != tt.wantLen {
				t.Errorf("SafeText length = %d, want %d", utf8.RuneCountInString(got), tt.wantLen)
			}
			if tt.absent != "" && strings.Contains(got, tt.absent) {
				t.Error("SafeText did not mask the secret")
			}
		})
	}
	if carder.MaxSafeMsg != 500 {
		t.Errorf("MaxSafeMsg = %d, want 500", carder.MaxSafeMsg)
	}
}

// @created-by T001
func TestSafeToken(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{name: "keeps a subtype", in: "error_max_turns", want: "error_max_turns"},
		{name: "keeps a hyphen and digits", in: "Error-2", want: "Error-2"},
		{name: "drops a text with a space", in: "error max turns", want: ""},
		{name: "drops punctuation", in: "error:max", want: ""},
		{name: "drops a long text", in: strings.Repeat("a", 65), want: ""},
		{name: "empty", in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := carder.SafeToken(tt.in); got != tt.want {
				t.Errorf("SafeToken(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// @created-by T001
func TestIsLimitText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want bool
	}{
		{name: "usage limit", in: "Claude AI usage limit reached|1700000000", want: true},
		{name: "rate limit", in: "Rate limit exceeded", want: true},
		{name: "hit your limit", in: "You have HIT YOUR LIMIT", want: true},
		{name: "limit reached", in: "weekly limit reached", want: true},
		{name: "other error", in: "invalid model name", want: false},
		{name: "empty", in: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := carder.IsLimitText(tt.in); got != tt.want {
				t.Errorf("IsLimitText(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}
