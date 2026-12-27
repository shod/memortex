package mcpserver

import "testing"

// TestFormatRejected checks the text form of rejected atoms: "<option> Reason:
// <reason>" shows as "<option> (<reason>)", other text stays as it is.
//
// @created-by T027
// @spec FR-022
func TestFormatRejected(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want string
	}{
		{"with reason", []string{"mock the SDK by hand Reason: too much code"}, "mock the SDK by hand (too much code)"},
		{"plain option", []string{"custom JWT server"}, "custom JWT server"},
		{"mixed", []string{"Rust Reason: slow", "Java"}, "Rust (slow); Java"},
		{"empty", nil, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := formatRejected(tc.in); got != tc.want {
				t.Errorf("formatRejected(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// TestFormatDecisionsTextRejected checks the full Rejected line; the raw atom
// text stays in the structured field.
//
// @created-by T027
// @spec FR-022
func TestFormatDecisionsTextRejected(t *testing.T) {
	got := formatDecisionsText(DecisionsAnswer{Project: "alpha", Items: []DecisionItem{{
		CardID: 7, Source: "session", Date: "2026-09-15", Text: "Use fakes",
		Rejected: []string{"mock the SDK by hand Reason: too much code"},
	}}})
	want := "Decisions of alpha, newest first:\n#7 session · 2026-09-15 · Use fakes\n   Rejected: mock the SDK by hand (too much code)"
	if got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}
