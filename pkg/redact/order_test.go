package redact_test

import (
	"slices"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// TestDefaultOrder pins the priority order of the built-in rules (research R4)
// and checks that Default returns the same Redactor on every call.
func TestDefaultOrder(t *testing.T) {
	want := []string{
		"private_key", "jwt", "anthropic_key", "openai_key", "github_token", "gitlab_token",
		"aws_key", "telegram_token", "db_url", "env_secret", "high_entropy",
	}

	if got := redact.Default().Types(); !slices.Equal(got, want) {
		t.Errorf("Default().Types() = %v, want %v", got, want)
	}

	first, second := redact.Default(), redact.Default()
	if first != second {
		t.Error("Default() returned different pointers; want the same Redactor")
	}
}
