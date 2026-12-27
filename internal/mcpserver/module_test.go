package mcpserver

import "testing"

// TestMatchesModule checks the whole-word module match. Word characters are
// letters, digits, `_`, `-` and `.`; every other rune separates words.
//
// An empty module matches nothing: the tool treats an empty module as "no
// filter" and does not call matchesModule at all.
//
// @created-by T023
func TestMatchesModule(t *testing.T) {
	tests := []struct {
		name   string
		module string
		fields []string
		want   bool
	}{
		{"plain word in a phrase", "auth", []string{"Auth flow"}, true},
		{"colon is a separator", "auth", []string{"module:auth"}, true},
		{"non-ASCII phrase around the module", "auth", []string{"módulo auth"}, true},
		{"uppercase module", "AUTH", []string{"auth flow"}, true},
		{"non-ASCII module", "école", []string{"École prête"}, true},
		{"match in the second field", "auth", []string{"billing", "fix auth bug"}, true},
		{"exact whole field", "auth", []string{"auth"}, true},
		{"trailing dot of a sentence", "auth", []string{"Use auth."}, true},
		{"leading hyphen", "auth", []string{"-auth"}, true},
		{"module with edge dot is trimmed", "auth.", []string{"auth flow"}, true},
		{"module of only dots matches nothing", "..", []string{"a.. b"}, false},

		{"prefix letters oauth", "auth", []string{"oauth"}, false},
		{"suffix letters authorize", "auth", []string{"authorize"}, false},
		{"hyphen is a word char", "auth", []string{"auth-service"}, false},
		{"dot is a word char", "auth", []string{"auth.v2"}, false},
		{"underscore is a word char", "auth", []string{"auth_v2"}, false},
		{"digit is a word char", "auth", []string{"auth2"}, false},
		{"no field matches", "auth", []string{"billing", "payments"}, false},
		{"no fields", "auth", nil, false},
		{"empty field", "auth", []string{""}, false},
		{"empty module matches nothing", "", []string{"Auth flow", ""}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchesModule(tc.module, tc.fields...); got != tc.want {
				t.Errorf("matchesModule(%q, %q) = %v, want %v", tc.module, tc.fields, got, tc.want)
			}
		})
	}
}
