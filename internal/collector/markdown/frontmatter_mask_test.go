package markdown

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/redact"
)

// TestFrontmatterMaskSecretKeys checks that a frontmatter value is masked with
// its key, like the same line in a body (the card view reads meta_json).
//
// @created-by phase-5-review
// @spec FR-029
func TestFrontmatterMaskSecretKeys(t *testing.T) {
	t.Parallel()

	secrets := []string{"hunter2pass", "plainTok3n", "x1y2z3w4", "k1abcdef", "k2abcdef", "AKIAIOSFODNN7EXAMPLE"}
	doc := "---\n" +
		"title: Creds\n" +
		"password: hunter2pass\n" +
		"db_token: plainTok3n\n" +
		"db:\n  password: x1y2z3w4\n" +
		"api_keys:\n  - k1abcdef\n  - k2abcdef\n" +
		"api_secret_keys: [k1abcdef, k2abcdef]\n" +
		"note: AKIAIOSFODNN7EXAMPLE\n" +
		"status: active\n" +
		"tokens: 5\n" +
		"---\n" +
		"password: hunter2pass\n" +
		"db_token: plainTok3n\n"

	fm, body, problem := SplitFrontmatter(doc)
	if problem != nil {
		t.Fatalf("problem: %+v", problem)
	}

	red := redact.Default()
	c := &Collector{opts: Options{Redactor: red}}

	meta, _, _ := c.frontmatterMeta(fm, nil)
	maskedBody := c.mask(body)

	for _, s := range secrets {
		if strings.Contains(meta, s) {
			t.Errorf("meta_json holds %q: %s", s, meta)
		}
	}

	if strings.Contains(maskedBody, "hunter2pass") || strings.Contains(maskedBody, "plainTok3n") {
		t.Fatalf("body is not masked, the test premise is wrong: %q", maskedBody)
	}

	for _, keep := range []string{`"status":"active"`, `"tokens":5`, `"title":"Creds"`} {
		if !strings.Contains(meta, keep) {
			t.Errorf("meta_json lost %s: %s", keep, meta)
		}
	}

	// The masked value equals the masked body value of the same line.
	if !strings.Contains(meta, `"password":"[REDACTED:env_secret]"`) ||
		!strings.Contains(maskedBody, "password: [REDACTED:env_secret]") {
		t.Errorf("frontmatter and body differ: meta=%s body=%q", meta, maskedBody)
	}
}

// TestFrontmatterMaskTitle checks that a secret title is masked with the key.
//
// @created-by phase-5-review
// @spec FR-029
func TestFrontmatterMaskTitle(t *testing.T) {
	t.Parallel()

	c := &Collector{opts: Options{Redactor: redact.Default()}}
	_, title, _ := c.frontmatterMeta(map[string]any{"title": "AKIAIOSFODNN7EXAMPLE"}, nil)

	if strings.Contains(title, "AKIAIOSFODNN7EXAMPLE") {
		t.Errorf("title holds the secret: %q", title)
	}
}

// TestSplitFrontmatterAliasBomb checks that an alias bomb gives a Problem fast
// and cheaply, and that the body is kept.
//
// @created-by phase-5-review
// @spec FR-030
func TestSplitFrontmatterAliasBomb(t *testing.T) {
	var b strings.Builder

	b.WriteString("---\na: &a0 [x, x, x, x, x, x, x, x, x]\n")

	for i := 1; i <= 9; i++ {
		prev := "a" + string(rune('0'+i-1))
		cur := "a" + string(rune('0'+i))
		b.WriteString(strings.Repeat(" ", 0) + "b" + string(rune('0'+i)) + ": &" + cur + " [")
		b.WriteString(strings.TrimSuffix(strings.Repeat("*"+prev+", ", 9), ", "))
		b.WriteString("]\n")
	}

	b.WriteString("---\nBody text stays.\n")

	raw := b.String()
	if len(raw) > 1024 {
		t.Fatalf("bomb is %d bytes, want under 1 KB", len(raw))
	}

	var before, after runtime.MemStats

	runtime.ReadMemStats(&before)

	start := time.Now()
	fm, body, problem := SplitFrontmatter(raw)
	elapsed := time.Since(start)

	runtime.ReadMemStats(&after)

	if problem == nil || fm != nil {
		t.Fatalf("want a problem and a nil map, got problem=%v fm=%v", problem, fm)
	}

	if !strings.Contains(body, "Body text stays.") {
		t.Errorf("body = %q, want the body kept", body)
	}

	if elapsed > time.Second {
		t.Errorf("took %v, want under 1 s", elapsed)
	}

	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 50<<20 {
		t.Errorf("allocated %d bytes, want under 50 MB", alloc)
	}
}
