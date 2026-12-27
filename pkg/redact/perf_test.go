package redact_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/perfslack"
	"github.com/shod/memortex/pkg/redact"
)

const (
	// perfInputSize is the size of the generated text (research R11, SC-004).
	perfInputSize = 1 << 20
	// perfLimit is the time budget for redacting perfInputSize bytes (SC-004).
	perfLimit = time.Second
)

// perfSecretLines builds fake secret lines at run time from parts. No complete
// secret appears in the source, so secret scanners do not flag this file.
func perfSecretLines() []string {
	alnum := strings.Repeat("aB3dE5gH7j", 4)
	return []string{
		"token = " + "gh" + "p_" + alnum[:36],
		"export AWS_ACCESS_KEY_ID=" + "AK" + "IA" + strings.ToUpper(alnum[:16]),
		"DATABASE_URL=" + "postgres" + "://user:" + "pa55" + "word" + "@db.example.com:5432/app",
		"Authorization: " + "Bear" + "er " + alnum + alnum[:12],
		"API_" + "SECRET=" + alnum[:32],
	}
}

// perfCleanLines is code, prose and paths without secrets.
var perfCleanLines = []string{
	"func (s *Store) Search(ctx context.Context, q string) ([]Card, error) {",
	"\tif err := s.db.QueryRowContext(ctx, query, args...).Scan(&id); err != nil {",
	"The daemon collects work history and turns it into short search cards.",
	"Each card keeps a title, a summary and the path of the source session.",
	"C:/Projects/acme-store/pkg/redact/rules.go",
	"/home/user/projects/acme-store/cmd/memortex/main.go:128",
	"commit 40feea0 feat(t020): add TestDefaultOrder for built-in rule priority",
	"    return fmt.Errorf(\"load session %s: %w\", sessionID, err)",
	"",
}

// perfText builds about size bytes of mixed text. About 1% of lines hold a secret.
func perfText(size int) string {
	secrets := perfSecretLines()
	var b strings.Builder
	b.Grow(size + 256)
	for i := 0; b.Len() < size; i++ {
		if i%100 == 0 {
			b.WriteString(secrets[(i/100)%len(secrets)])
		} else {
			b.WriteString(perfCleanLines[i%len(perfCleanLines)])
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// BenchmarkRedact1MB measures Redact on 1 MB of mixed text.
func BenchmarkRedact1MB(b *testing.B) {
	text := perfText(perfInputSize)
	r := redact.Default()
	b.SetBytes(int64(len(text)))
	b.ResetTimer()
	for b.Loop() {
		r.Redact(text)
	}
}

// TestRedact1MBUnderOneSecond checks SC-004: 1 MB is redacted in under 1 s.
// It skips in CI, because timing on a shared runner is not stable.
func TestRedact1MBUnderOneSecond(t *testing.T) {
	if os.Getenv("CI") != "" {
		t.Skip("perf test skipped in CI: shared runner timing is not stable")
	}
	text := perfText(perfInputSize)
	r := redact.Default()

	start := time.Now()
	res := r.Redact(text)
	elapsed := time.Since(start)

	if res.Total == 0 {
		t.Fatal("the generated text has secrets, but Redact replaced none")
	}
	t.Logf("redacted %d bytes in %v (%d replacements)", len(text), elapsed, res.Total)
	if elapsed > perfslack.Scale(perfLimit) {
		t.Errorf("Redact took %v, limit %v", elapsed, perfslack.Scale(perfLimit))
	}
}
