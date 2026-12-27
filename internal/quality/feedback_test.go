package quality

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// validMark returns a Mark that passes validation.
func validMark() Mark {
	return Mark{CardID: 42, Verdict: "wrong", Reason: "the cache moved", Source: "agent", Client: "claude-code"}
}

// problemFields returns the field names of the problems.
func problemFields(ps []FieldProblem) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Field)
	}
	return out
}

// TestValidateFeedbackAccepts checks that both verdicts and an empty reason pass.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackAccepts(t *testing.T) {
	for _, verdict := range []string{"useful", "wrong"} {
		m := validMark()
		m.Verdict = verdict
		if ps := ValidateFeedback(m, 500); len(ps) != 0 {
			t.Errorf("verdict %q: want no problems, got %v", verdict, ps)
		}
	}
	for _, source := range []string{"agent", "user"} {
		m := validMark()
		m.Source = source
		m.Reason = ""
		m.Client = ""
		if ps := ValidateFeedback(m, 500); len(ps) != 0 {
			t.Errorf("source %q: want no problems, got %v", source, ps)
		}
	}
}

// TestValidateFeedbackVerdict checks that other verdicts are rejected and the problem lists the allowed values.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackVerdict(t *testing.T) {
	for _, verdict := range []string{"", "good", "Useful", "bad"} {
		m := validMark()
		m.Verdict = verdict
		ps := ValidateFeedback(m, 500)
		if len(ps) != 1 || ps[0].Field != "verdict" {
			t.Errorf("verdict %q: want one problem on verdict, got %v", verdict, ps)
			continue
		}
		if !strings.Contains(ps[0].Problem, "useful") || !strings.Contains(ps[0].Problem, "wrong") {
			t.Errorf("verdict %q: problem %q must list useful and wrong", verdict, ps[0].Problem)
		}
	}
}

// TestValidateFeedbackReasonLimit checks the reason limit counts runes, not bytes.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackReasonLimit(t *testing.T) {
	const limit = 50
	m := validMark()
	m.Reason = strings.Repeat("é", limit) // 100 bytes, 50 runes: allowed
	if ps := ValidateFeedback(m, limit); len(ps) != 0 {
		t.Errorf("reason of %d runes: want no problems, got %v", limit, ps)
	}
	m.Reason = strings.Repeat("é", limit+1)
	ps := ValidateFeedback(m, limit)
	if len(ps) != 1 || ps[0].Field != "reason" {
		t.Errorf("reason of %d runes: want one problem on reason, got %v", limit+1, ps)
	}
}

// TestValidateFeedbackClientLimit checks the client limit of 64 runes.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackClientLimit(t *testing.T) {
	m := validMark()
	m.Client = strings.Repeat("é", 64)
	if ps := ValidateFeedback(m, 500); len(ps) != 0 {
		t.Errorf("client of 64 runes: want no problems, got %v", ps)
	}
	m.Client = strings.Repeat("é", 65)
	ps := ValidateFeedback(m, 500)
	if len(ps) != 1 || ps[0].Field != "client" {
		t.Errorf("client of 65 runes: want one problem on client, got %v", ps)
	}
}

// TestValidateFeedbackSource checks that only agent and user are accepted.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackSource(t *testing.T) {
	for _, source := range []string{"", "bot", "Agent"} {
		m := validMark()
		m.Source = source
		ps := ValidateFeedback(m, 500)
		if len(ps) != 1 || ps[0].Field != "source" {
			t.Errorf("source %q: want one problem on source, got %v", source, ps)
		}
	}
}

// TestValidateFeedbackCardID checks that a card id of 0 or less is rejected.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackCardID(t *testing.T) {
	for _, id := range []int64{0, -1} {
		m := validMark()
		m.CardID = id
		ps := ValidateFeedback(m, 500)
		if len(ps) != 1 || ps[0].Field != "card_id" {
			t.Errorf("card id %d: want one problem on card_id, got %v", id, ps)
		}
	}
}

// TestValidateFeedbackAllProblems checks that every invalid field is reported.
//
// @created-by T022
// @spec FR-010
func TestValidateFeedbackAllProblems(t *testing.T) {
	m := Mark{CardID: 0, Verdict: "x", Reason: strings.Repeat("a", 11), Source: "x", Client: strings.Repeat("a", 65)}
	got := problemFields(ValidateFeedback(m, 10))
	want := map[string]bool{"card_id": true, "verdict": true, "reason": true, "source": true, "client": true}
	if len(got) != len(want) {
		t.Fatalf("want problems on %d fields, got %v", len(want), got)
	}
	for _, f := range got {
		if !want[f] {
			t.Errorf("unexpected problem field %q", f)
		}
	}
}

// TestMaskFeedbackSecrets checks that no secret of testdata/reasons_secrets.json is left (SC-004).
//
// @created-by T022
// @spec SC-004
func TestMaskFeedbackSecrets(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "reasons_secrets.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture struct {
		Reasons []struct {
			Type     string   `json:"type"`
			Template string   `json:"template"`
			Parts    []string `json:"parts"`
		} `json:"reasons"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse fixture: %v", err)
	}
	if len(fixture.Reasons) == 0 {
		t.Fatal("fixture has no reasons")
	}

	left := 0
	for _, r := range fixture.Reasons {
		secret := strings.Join(r.Parts, "")
		reason := strings.Replace(r.Template, "{SECRET}", secret, 1)
		in := Mark{CardID: 7, Verdict: "wrong", Reason: reason, Source: "user", Client: "panel"}

		out := MaskFeedback(in)

		if out.Reason == "" {
			t.Errorf("%s: masked reason is empty", r.Type)
			continue
		}
		if strings.Contains(out.Reason, secret) {
			left++
			t.Errorf("%s: the secret is still in the masked reason", r.Type)
		}
		// The text around the secret must stay, so the mask does not drop the whole reason.
		if prefix, _, _ := strings.Cut(r.Template, "{SECRET}"); !strings.Contains(out.Reason, strings.TrimSpace(prefix)) {
			t.Errorf("%s: masked reason lost the text before the secret: %q", r.Type, out.Reason)
		}
		if out.CardID != in.CardID || out.Verdict != in.Verdict || out.Source != in.Source || out.Client != in.Client {
			t.Errorf("%s: mask changed a field other than the text: %+v", r.Type, out)
		}
	}
	if left != 0 {
		t.Errorf("secrets left after masking: %d, want 0", left)
	}
}

// TestMaskFeedbackKeepsPlainText checks that a mark without a secret is not changed.
//
// @created-by T022
// @spec FR-010
func TestMaskFeedbackKeepsPlainText(t *testing.T) {
	in := validMark()
	if out := MaskFeedback(in); out != in {
		t.Errorf("plain mark changed: got %+v, want %+v", out, in)
	}
}
