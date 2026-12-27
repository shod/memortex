package redact_test

import (
	"regexp"
	"slices"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// TestExtend checks that a caller can build a Redactor with its own rule (SC-006).
func TestExtend(t *testing.T) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

	rule := redact.RegexpRule("test_token", regexp.MustCompile(`\btt-([a-z0-9]{12})\b`), 1)
	r := mustNew(t, rule)

	t.Run("masks a match", func(t *testing.T) {
		secret := token(1, 12, alphabet)
		in := "use tt-" + secret + " for the call"
		want := "use tt-" + marker("test_token") + " for the call"

		got := r.Redact(in)
		checkResult(t, got, want, map[string]int{"test_token": 1})
	})

	t.Run("keeps text without a match", func(t *testing.T) {
		in := "nothing secret here, only tt-short"
		checkResult(t, r.Redact(in), in, nil)
	})

	t.Run("types", func(t *testing.T) {
		if got, want := r.Types(), []string{"test_token"}; !slices.Equal(got, want) {
			t.Errorf("Types() = %v, want %v", got, want)
		}
	})

	t.Run("duplicate name is an error", func(t *testing.T) {
		got, err := redact.New(rule, rule)
		if err == nil {
			t.Fatal("New with a duplicate name: want error, got nil")
		}
		if got != nil {
			t.Errorf("New returned a non-nil Redactor together with an error")
		}
	})
}
