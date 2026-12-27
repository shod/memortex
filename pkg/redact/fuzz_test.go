package redact_test

import (
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// FuzzRedact checks the safety properties of Redact on arbitrary input (FR-009):
// it never panics, a second pass changes nothing and counts 0, and Total equals
// the sum of ByType. Plain "go test" runs only the seed corpus.
func FuzzRedact(f *testing.F) {
	// Fake secrets are built from parts so no complete secret is in the source.
	ghToken := "gh" + "p_" + "aB3dE5gH7jaB3dE5gH7jaB3dE5gH7jaB3dE5"
	seeds := []string{
		"",
		"plain text without secrets",
		"line one\r\nAPI_" + "SECRET=aB3dE5gH7jaB3dE5gH7jaB3dE5gH7jaB\r\nline three\r\n",
		"token = " + ghToken + "\r\n",
		"bad utf8 \xff\xfe\xc3\x28 token " + ghToken + " \xf0\x28\x8c\xbc",
		"[REDACTED:github_token]",
		"[REDACTED:[REDACTED:x]]",
		"[REDACTED:" + ghToken + "]",
		"DATABASE_URL=" + "postgres" + "://user:" + "pa55" + "word" + "@db.example.com:5432/app",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	r := redact.Default()
	f.Fuzz(func(t *testing.T, text string) {
		out := r.Redact(text)

		sum := 0
		for _, n := range out.ByType {
			sum += n
		}
		if out.Total != sum {
			t.Fatalf("Total = %d, sum(ByType) = %d", out.Total, sum)
		}

		again := r.Redact(out.Text)
		if again.Total != 0 {
			t.Fatalf("second pass Total = %d, want 0", again.Total)
		}
		if again.Text != out.Text {
			t.Fatalf("second pass changed the text:\nfirst:  %q\nsecond: %q", out.Text, again.Text)
		}
	})
}
