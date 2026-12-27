package redact_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// @created-by T019

func TestSecretsKeepsHighEntropyPathSegments(t *testing.T) {
	for _, p := range []string{
		`C:\Users\x\Temp\TestScopeCwdInsideRepository2752530090\001\repo-a`,
		"/work/agent-a7f8a00c8f40e56cd/repo",
	} {
		if got := redact.Secrets().Redact(p).Text; got != p {
			t.Errorf("Secrets changed %q to %q", p, got)
		}
	}
}

func TestSecretsMasksTokens(t *testing.T) {
	token := "ghp_" + strings.Repeat("a", 36)
	got := redact.Secrets().Redact("https://" + token + "@github.com/acme/repo").Text
	if strings.Contains(got, token) {
		t.Fatalf("token kept: %q", got)
	}
}

func TestSecretsHasNoEntropyRule(t *testing.T) {
	if slices.Contains(redact.Secrets().Types(), "high_entropy") {
		t.Fatal("Secrets has the high_entropy rule")
	}
	first, second := redact.Secrets(), redact.Secrets()
	if first != second {
		t.Fatal("Secrets is not built once")
	}
}
