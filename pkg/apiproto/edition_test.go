package apiproto

import (
	"encoding/json"
	"strings"
	"testing"
)

// @created-by T001
func TestEditionHelpers(t *testing.T) {
	cases := []struct{ in, short, label string }{
		{EditionCommunity, "CE", "Community Edition (CE)"},
		{EditionEnterprise, "EE", "Enterprise Edition (EE)"},
		{"", "", ""},
		{"open-source", "", ""},
	}
	for _, c := range cases {
		if got := EditionShort(c.in); got != c.short {
			t.Errorf("EditionShort(%q) = %q, want %q", c.in, got, c.short)
		}
		if got := EditionLabel(c.in); got != c.label {
			t.Errorf("EditionLabel(%q) = %q, want %q", c.in, got, c.label)
		}
	}
}

// @created-by T001
func TestStatusEditionJSON(t *testing.T) {
	b, err := json.Marshal(Status{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), `"edition"`) {
		t.Errorf("empty edition must be left out: %s", b)
	}
	b, err = json.Marshal(Status{Edition: EditionEnterprise})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"edition":"enterprise"`) {
		t.Errorf("edition missing: %s", b)
	}
}
