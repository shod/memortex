package contradict

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

func readAnswer(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/answers/" + name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return strings.ReplaceAll(string(raw), "\r\n", "\n")
}

// @created-by T010
func TestParseAnswerValid(t *testing.T) {
	tests := []struct {
		file    string
		verdict string
	}{
		{"valid_supersedes.txt", VerdictSupersedes},
		{"valid_conflicts.txt", VerdictConflicts},
		{"valid_none.txt", VerdictNone},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			got, err := ParseAnswer(readAnswer(t, tc.file))
			if err != nil {
				t.Fatalf("ParseAnswer: %v", err)
			}
			if got.Verdict != tc.verdict {
				t.Errorf("verdict = %q, want %q", got.Verdict, tc.verdict)
			}
			if got.Reason == "" {
				t.Error("reason is empty")
			}
		})
	}
}

// @created-by T010
func TestParseAnswerInvalid(t *testing.T) {
	tests := []struct {
		file string
		want string
	}{
		{"invalid_not_json.txt", "JSON"},
		{"invalid_text_around.txt", "JSON"},
		{"invalid_unknown_verdict.txt", "verdict"},
		{"invalid_missing_reason.txt", "reason"},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			_, err := ParseAnswer(readAnswer(t, tc.file))
			if err == nil {
				t.Fatal("ParseAnswer: want an error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q", err, tc.want)
			}
		})
	}
	for _, raw := range []string{
		"", "   ", "null", "[]", `{"verdict": null, "reason": "x"}`,
		`{"verdict": "none", "reason": null}`, `{"verdict": "none", "reason": "a"} {"x": 1}`,
	} {
		if _, err := ParseAnswer(raw); err == nil {
			t.Errorf("ParseAnswer(%q): want an error", raw)
		}
	}
}

// @created-by T010
func TestParseAnswerReasonCut(t *testing.T) {
	got, err := ParseAnswer(readAnswer(t, "long_reason.txt"))
	if err != nil {
		t.Fatalf("ParseAnswer: %v", err)
	}
	if n := utf8.RuneCountInString(got.Reason); n != ReasonMax {
		t.Errorf("reason length = %d, want %d", n, ReasonMax)
	}

	long := strings.Repeat("é", 250)
	got, err = ParseAnswer(`{"verdict": "none", "reason": "  ` + long + `  ", "extra": 1}`)
	if err != nil {
		t.Fatalf("ParseAnswer: %v", err)
	}
	if !utf8.ValidString(got.Reason) || utf8.RuneCountInString(got.Reason) != ReasonMax {
		t.Errorf("reason is not cut by characters: %d runes", utf8.RuneCountInString(got.Reason))
	}

	got, err = ParseAnswer(`{"verdict": "none", "reason": "  short  "}`)
	if err != nil || got.Reason != "short" {
		t.Errorf("reason = %q, err = %v; want trimmed \"short\"", got.Reason, err)
	}
}
