package redact_test

import (
	"strings"
	"testing"
)

func init() {
	// Short, low entropy values: the later high_entropy rule must not change the
	// expected output. Expected outputs are built from the marker at run time.
	v := lowEntropy(10)
	m := marker("env_secret")
	one := map[string]int{"env_secret": 1}

	// pos builds a positive case: in with value v, want with the marker instead.
	// The template holds "%V" where the value goes.
	pos := func(tmpl string) posCase {
		return posCase{
			in:    strings.ReplaceAll(tmpl, "%V", v),
			want:  strings.ReplaceAll(tmpl, "%V", m),
			types: one,
		}
	}
	// posRaw builds a positive case with an explicit value.
	posRaw := func(tmpl, value string) posCase {
		return posCase{
			in:    strings.ReplaceAll(tmpl, "%V", value),
			want:  strings.ReplaceAll(tmpl, "%V", m),
			types: one,
		}
	}

	// anthropicKey is built from parts (research R9).
	anthropicKey := "sk-" + "ant-" + strings.Repeat("A1b2", 6)

	register("env_secret", typeCases{
		pos: []posCase{
			// Form 1: line assignment.
			pos("DB_PASSWORD=%V"),
			pos(`export API_KEY="%V"`),
			pos("SECRET='%V'"),
			pos("TOKEN=%V cmd --flag"),
			pos("  export GITHUB_TOKEN=%V"),
			// A placeholder is masked too.
			posRaw("API_KEY=%V", "${API_KEY}"),
			// A # inside an unquoted value is part of the value (research R6).
			posRaw("PASSWORD=%V", "abc#def123"),
			posRaw("PASSWORD=%V # old", "abc#def123"),
			// Form 2: colon.
			pos("GITHUB_TOKEN: %V"),
			pos("password: %V"),
			pos("- password: %V"),
			pos("password: %V # old"),
			posRaw("password: %V", "abc#def"),
			// Form 3: JSON key.
			pos(`{"password": "%V", "user": "bob"}`),
			pos(`{"apiKey": "%V"}`),
			// Form 4: long CLI flag and URL query.
			pos("tool --password %V --verbose"),
			pos("tool --api-key=%V"),
			pos("curl https://example.com/api?token=%V&page=2"),
			// Name normalization.
			pos("api-key=%V"),
			pos("Api.Key=%V"),
			pos("apiKey=%V"),
			pos("client_secret=%V"),
			// Overlap: a fixed-format type wins over env_secret (FR-008).
			{
				in:    "ANTHROPIC_API_KEY=" + anthropicKey,
				want:  "ANTHROPIC_API_KEY=" + marker("anthropic_key"),
				types: map[string]int{"anthropic_key": 1},
			},
		},
		neg: []string{
			"PORT=8080",
			"LOG_LEVEL=debug",
			`"max_tokens": 4096`,
			`"bypass": true`,
			"password: null",
			"PASSWORD=",
			"mkdir -p dir",
			`claude -p "prompt"`,
			"Token: we need to fix it",
			// An already masked value stays as it is.
			"PASSWORD=" + m,
		},
	})
}

// TestEnvSecret runs the table cases of the env_secret type.
func TestEnvSecret(t *testing.T) {
	runTypeCases(t, "env_secret")
}
