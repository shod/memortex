package bundle

import "testing"

// @created-by T009
func TestMatch(t *testing.T) {
	snap := Snapshot{
		State: StateOK,
		Patterns: []string{
			"github.com/acme/kb",
			"github.com/acme/team-*",
			"gitlab.com/acme/sub/notes",
		},
	}
	tests := []struct {
		name    string
		origin  string
		pattern string
		ok      bool
	}{
		{"exact", "github.com/acme/kb", "github.com/acme/kb", true},
		{"wildcard match", "github.com/acme/team-a", "github.com/acme/team-*", true},
		{"wildcard does not cross segments", "github.com/acme/team-a/x", "", false},
		{"case insensitive origin", "GitHub.com/Acme/Team-A", "github.com/acme/team-*", true},
		{"nested group full path", "gitlab.com/acme/sub/notes", "gitlab.com/acme/sub/notes", true},
		{"nested group prefix only", "gitlab.com/acme/sub", "", false},
		{"other repository", "github.com/acme/other", "", false},
		{"empty origin", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pattern, ok := snap.Match(tt.origin)
			if ok != tt.ok || pattern != tt.pattern {
				t.Errorf("Match(%q) = (%q, %v), want (%q, %v)", tt.origin, pattern, ok, tt.pattern, tt.ok)
			}
		})
	}
}

// @created-by T009
func TestMatchEmptySnapshot(t *testing.T) {
	if pattern, ok := (Snapshot{}).Match("github.com/acme/kb"); ok || pattern != "" {
		t.Errorf("empty snapshot matched: (%q, %v)", pattern, ok)
	}
}
