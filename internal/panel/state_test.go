package panel

import "testing"

// @created-by T005
// @spec FR-021

func TestStateOf(t *testing.T) {
	tests := []struct {
		word string
		kind string
	}{
		{"ok", "ok"},
		{"enabled", "ok"},
		{"running", "ok"},
		{"paused", "warn"},
		{"partial", "warn"},
		{"failed", "fail"},
		{"error", "fail"},
		{"errors", "fail"},
		{"down", "fail"},
		{"never synced", "none"},
		{"disabled", "none"},
		{"unknown", "none"},
		{"something else", "none"},
	}
	for _, tc := range tests {
		t.Run(tc.word, func(t *testing.T) {
			got := stateOf(tc.word)
			if got.Kind != tc.kind {
				t.Errorf("stateOf(%q).Kind = %q, want %q", tc.word, got.Kind, tc.kind)
			}
			if got.Word != tc.word {
				t.Errorf("stateOf(%q).Word = %q, want %q", tc.word, got.Word, tc.word)
			}
			if got.Word == "" {
				t.Errorf("stateOf(%q).Word is empty", tc.word)
			}
		})
	}
}
