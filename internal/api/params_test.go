package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// typeParams builds params for a request with the given type filter.
func typeParams(t *testing.T, typ string) *params {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/cards", http.NoBody)
	q := r.URL.Query()
	q.Set("type", typ)
	r.URL.RawQuery = q.Encode()
	return newParams(r)
}

// TestParamsCardTypeBuiltIn checks that the built-in values work as before.
//
// @created-by T026
// @spec FR-017
func TestParamsCardTypeBuiltIn(t *testing.T) {
	for _, typ := range []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run", "outcome"} {
		t.Run(typ, func(t *testing.T) {
			p := typeParams(t, typ)
			if got := p.cardType(); got != typ {
				t.Fatalf("cardType() = %q, want %q", got, typ)
			}
			if len(p.problems) != 0 {
				t.Fatalf("problems = %v, want none", p.problems)
			}
		})
	}
}

// TestParamsCardTypeCustom checks that a well-formed custom type id is accepted
// (the type filter must not be limited to the built-in list).
//
// @created-by T026
// @spec FR-017
func TestParamsCardTypeCustom(t *testing.T) {
	for _, typ := range []string{"incident", "post-mortem", "q4-plan"} {
		t.Run(typ, func(t *testing.T) {
			p := typeParams(t, typ)
			if got := p.cardType(); got != typ {
				t.Fatalf("cardType() = %q, want %q", got, typ)
			}
			if len(p.problems) != 0 {
				t.Fatalf("problems = %v, want none", p.problems)
			}
		})
	}
}

// TestParamsCardTypeRejectsBadID checks that a malformed type id is rejected
// with a problem that names the parameter.
//
// @created-by T026
// @spec FR-017
func TestParamsCardTypeRejectsBadID(t *testing.T) {
	for _, typ := range []string{"Bad_Type", "1abc", "a", "-x", "has space"} {
		t.Run(typ, func(t *testing.T) {
			p := typeParams(t, typ)
			if got := p.cardType(); got != "" {
				t.Fatalf("cardType() = %q, want empty", got)
			}
			if len(p.problems) != 1 || p.problems[0].Name != "type" {
				t.Fatalf("problems = %v, want one problem for \"type\"", p.problems)
			}
		})
	}
}
