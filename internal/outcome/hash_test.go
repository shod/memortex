package outcome

import (
	"regexp"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/redact"
)

// TestFakeSecretsDetected checks that the redactor finds every fake secret.
func TestFakeSecretsDetected(t *testing.T) {
	r := redact.Default()
	for _, kind := range secretKinds {
		t.Run(kind, func(t *testing.T) {
			val, ok := fakeSecret(kind, 0)
			if !ok {
				t.Fatalf("no fake secret for %s", kind)
			}
			res := r.Redact(val)
			if res.ByType[kind] != 1 {
				t.Errorf("ByType[%s] = %d, want 1 (text %q)", kind, res.ByType[kind], res.Text)
			}
		})
	}
	if _, ok := fakeSecret("nope", 0); ok {
		t.Error("fakeSecret accepted an unknown kind")
	}
}

// TestMaskSecrets covers SC-004: no secret stays in any field.
func TestMaskSecrets(t *testing.T) {
	in, secrets := loadSecretsInput(t, 0)
	if len(secrets) != len(secretKinds) {
		t.Fatalf("got %d secrets, want %d", len(secrets), len(secretKinds))
	}
	before := textFields(in)
	for name, text := range before {
		for _, s := range secrets {
			if !strings.Contains(text, s) {
				t.Fatalf("fixture field %s lacks a secret", name)
			}
		}
	}

	got := Mask(in, redact.Default())
	fields := textFields(got)
	if len(fields) != len(before) {
		t.Fatalf("got %d fields, want %d", len(fields), len(before))
	}
	for name, text := range fields {
		if !strings.Contains(text, "[REDACTED:") {
			t.Errorf("field %s has no marker", name)
		}
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("field %s still holds a secret", name)
				break
			}
		}
	}
	if got.Project != in.Project || len(got.Tags) != len(in.Tags) {
		t.Errorf("project or tags changed: %q %v", got.Project, got.Tags)
	}
}

// TestMaskKeepsInput checks that Mask leaves the original input untouched.
func TestMaskKeepsInput(t *testing.T) {
	in, secrets := loadSecretsInput(t, 0)
	Mask(in, redact.Default())
	if !strings.Contains(in.Summary, secrets[0]) {
		t.Error("Mask changed the original summary")
	}
	if !strings.Contains(in.Decisions[0].Text, secrets[0]) {
		t.Error("Mask changed the original decision")
	}
}

// baseInput returns an outcome for the hash tests.
func baseInput() Input {
	return Input{
		Project: "stargazer",
		Summary: "Feature done.",
		Decisions: []Decision{
			{Text: "use FTS5", Reason: "fast"},
			{Text: "use WAL", Reason: "safe"},
		},
		Rejected: []Rejected{{Option: "bleve", Reason: "heavy"}},
		Problems: []Problem{{Problem: "flaky test", Fix: "fixed font"}},
		Tags:     []string{"module:auth", "area:db"},
	}
}

var hexRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// TestHashShape checks that the hash is 64 hex characters and stable.
func TestHashShape(t *testing.T) {
	h := Hash(baseInput())
	if !hexRe.MatchString(h) {
		t.Fatalf("Hash = %q, want 64 hex characters", h)
	}
	if h2 := Hash(baseInput()); h2 != h {
		t.Errorf("Hash is not stable: %q vs %q", h, h2)
	}
}

// TestHashSameContent checks that spaces, tag case and tag order do not change the hash.
func TestHashSameContent(t *testing.T) {
	want := Hash(baseInput())
	if !hexRe.MatchString(want) {
		t.Fatalf("Hash = %q, want 64 hex characters", want)
	}
	tests := []struct {
		name   string
		change func(*Input)
	}{
		{"spaces around summary", func(in *Input) { in.Summary = "  Feature done.\n" }},
		{"spaces around decision", func(in *Input) {
			in.Decisions[0].Text = " use FTS5 "
			in.Decisions[0].Reason = "\tfast "
		}},
		{"spaces around rejected", func(in *Input) {
			in.Rejected[0].Option = " bleve "
			in.Rejected[0].Reason = " heavy\n"
		}},
		{"spaces around problem", func(in *Input) {
			in.Problems[0].Problem = " flaky test "
			in.Problems[0].Fix = " fixed font "
		}},
		{"tag case", func(in *Input) { in.Tags = []string{"Module:Auth", "AREA:DB"} }},
		{"tag order", func(in *Input) { in.Tags = []string{"area:db", "module:auth"} }},
		{"tag spaces", func(in *Input) { in.Tags = []string{" module:auth ", " area:db"} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput()
			tc.change(&in)
			if got := Hash(in); got != want {
				t.Errorf("Hash = %q, want %q", got, want)
			}
		})
	}
}

// TestHashDifferentContent checks that a real change gives another hash.
func TestHashDifferentContent(t *testing.T) {
	base := Hash(baseInput())
	if !hexRe.MatchString(base) {
		t.Fatalf("Hash = %q, want 64 hex characters", base)
	}
	tests := []struct {
		name   string
		change func(*Input)
	}{
		{"decision order", func(in *Input) {
			in.Decisions[0], in.Decisions[1] = in.Decisions[1], in.Decisions[0]
		}},
		{"decision reason", func(in *Input) { in.Decisions[0].Reason = "simple" }},
		{"decision text", func(in *Input) { in.Decisions[0].Text = "use BM25" }},
		{"project", func(in *Input) { in.Project = "other-project" }},
		{"summary", func(in *Input) { in.Summary = "Feature half done." }},
		{"rejected reason", func(in *Input) { in.Rejected[0].Reason = "slow" }},
		{"problem fix", func(in *Input) { in.Problems[0].Fix = "pinned font" }},
		{"tag set", func(in *Input) { in.Tags = []string{"module:auth"} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			in := baseInput()
			tc.change(&in)
			if got := Hash(in); got == base {
				t.Errorf("Hash did not change for %s", tc.name)
			}
		})
	}
}

// TestHashOnMaskedInput checks research R4: the hash runs on the masked input,
// so two outcomes that differ only in the raw secret value have the same hash.
func TestHashOnMaskedInput(t *testing.T) {
	a, _ := loadSecretsInput(t, 1)
	b, _ := loadSecretsInput(t, 2)
	if a.Summary == b.Summary {
		t.Fatal("the two variants must differ before Mask")
	}
	r := redact.Default()
	ha := Hash(Mask(a, r))
	hb := Hash(Mask(b, r))
	if !hexRe.MatchString(ha) {
		t.Fatalf("Hash = %q, want 64 hex characters", ha)
	}
	if ha != hb {
		t.Errorf("hash differs for secrets of the same kind: %q vs %q", ha, hb)
	}
}

// TestHashProjectCaseAndSpace checks that the project case and spaces do not
// change the hash (research R4).
func TestHashProjectCaseAndSpace(t *testing.T) {
	want := Hash(baseInput())
	for _, p := range []string{"Stargazer", " stargazer ", "STARGAZER"} {
		in := baseInput()
		in.Project = p
		if got := Hash(in); got != want {
			t.Errorf("Hash with project %q = %s, want %s", p, got, want)
		}
	}
}
