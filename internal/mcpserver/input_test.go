package mcpserver

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckQuery(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr string
	}{
		{name: "plain", in: "sqlite fts", want: "sqlite fts"},
		{name: "trimmed", in: "  hello \n", want: "hello"},
		{name: "one rune", in: "a", want: "a"},
		{name: "1000 runes", in: strings.Repeat("é", 1000), want: strings.Repeat("é", 1000)},
		{name: "1000 after trim", in: "  " + strings.Repeat("a", 1000) + "  ", want: strings.Repeat("a", 1000)},
		{name: "empty", in: "", wantErr: "invalid query: must be 1–1000 characters"},
		{name: "blank", in: " \t\n ", wantErr: "invalid query: must be 1–1000 characters"},
		{name: "1001 runes", in: strings.Repeat("é", 1001), wantErr: "invalid query: must be 1–1000 characters"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkQuery(tc.in)
			checkResult(t, got, tc.want, err, tc.wantErr)
		})
	}
}

func intPtr(n int) *int { return &n }

func TestCheckLimit(t *testing.T) {
	tests := []struct {
		name    string
		in      *int
		def     int
		want    int
		wantErr string
	}{
		{name: "absent uses default", in: nil, def: 8, want: 8},
		{name: "zero is an error", in: intPtr(0), def: 8, wantErr: "invalid limit: must be 1–50"},
		{name: "min", in: intPtr(1), def: 8, want: 1},
		{name: "max", in: intPtr(50), def: 8, want: 50},
		{name: "middle", in: intPtr(20), def: 8, want: 20},
		{name: "negative", in: intPtr(-1), def: 8, wantErr: "invalid limit: must be 1–50"},
		{name: "too big", in: intPtr(51), def: 8, wantErr: "invalid limit: must be 1–50"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkLimit(tc.in, tc.def)
			checkResult(t, got, tc.want, err, tc.wantErr)
		})
	}
}

func TestCheckDays(t *testing.T) {
	tests := []struct {
		name    string
		in      *int
		want    int
		wantErr string
	}{
		{name: "absent uses default", in: nil, want: 7},
		{name: "zero is an error", in: intPtr(0), wantErr: "invalid days: must be 1–365"},
		{name: "min", in: intPtr(1), want: 1},
		{name: "max", in: intPtr(365), want: 365},
		{name: "negative", in: intPtr(-3), wantErr: "invalid days: must be 1–365"},
		{name: "too big", in: intPtr(366), wantErr: "invalid days: must be 1–365"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := checkDays(tc.in, 7)
			checkResult(t, got, tc.want, err, tc.wantErr)
		})
	}
}

func TestCheckType(t *testing.T) {
	const wantErr = "invalid type: must be a built-in type (note, decision, task, error_fix, howto, person, idea, run, outcome) or a custom id like incident"
	for _, typ := range []string{"note", "decision", "task", "error_fix", "howto", "person", "idea", "run", "outcome"} {
		t.Run("valid "+typ, func(t *testing.T) {
			if err := checkType(typ, nil); err != nil {
				t.Fatalf("checkType(%q) = %v, want nil", typ, err)
			}
		})
	}
	t.Run("empty means no filter", func(t *testing.T) {
		if err := checkType("", nil); err != nil {
			t.Fatalf("checkType(\"\") = %v, want nil", err)
		}
	})
	// With no module the reserved type "case" is refused (T060).
	for _, typ := range []string{"Note", " note", "error fix", "error_fix!", "case"} {
		t.Run("invalid "+typ, func(t *testing.T) {
			checkResult(t, 0, 0, checkType(typ, nil), wantErr)
		})
	}
}

// TestCheckTypeDerived checks that a registered derived card type is accepted, is named in the
// error text and that other values stay refused.
//
// @created-by T060
// @spec FR-005
func TestCheckTypeDerived(t *testing.T) {
	derived := []string{"case"}
	if err := checkType("case", derived); err != nil {
		t.Fatalf("checkType(case) with the derived type = %v, want nil", err)
	}
	err := checkType("Bad_Type", derived)
	var plain userError
	if !errors.As(err, &plain) {
		t.Fatalf("error %T is not a userError", err)
	}
	if !strings.Contains(err.Error(), "outcome, case") {
		t.Fatalf("error %q does not list the derived type", err)
	}
}

// TestCheckTypeCustom checks that a well-formed custom type id is accepted and a malformed one
// is rejected.
//
// @created-by T026
// @spec FR-017
func TestCheckTypeCustom(t *testing.T) {
	for _, typ := range []string{"incident", "post-mortem", "q4-plan"} {
		t.Run("valid "+typ, func(t *testing.T) {
			if err := checkType(typ, nil); err != nil {
				t.Fatalf("checkType(%q) = %v, want nil", typ, err)
			}
		})
	}
	for _, typ := range []string{"Bad_Type", "1abc", "a", "-x", "has space"} {
		t.Run("invalid "+typ, func(t *testing.T) {
			err := checkType(typ, nil)
			if err == nil {
				t.Fatalf("checkType(%q) = nil, want error", typ)
			}
			var plain userError
			if !errors.As(err, &plain) {
				t.Fatalf("error %T is not a userError", err)
			}
		})
	}
}

func TestCheckID(t *testing.T) {
	tests := []struct {
		name    string
		in      int64
		wantErr string
	}{
		{name: "one", in: 1},
		{name: "large", in: 1 << 40},
		{name: "zero", in: 0, wantErr: "invalid id: must be at least 1"},
		{name: "negative", in: -5, wantErr: "invalid id: must be at least 1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			checkResult(t, 0, 0, checkID(tc.in), tc.wantErr)
		})
	}
}

// checkResult compares a value and an error with the expectation and checks
// that every error is a userError with the exact text.
func checkResult[T comparable](t *testing.T, got, want T, err error, wantErr string) {
	t.Helper()
	if wantErr == "" {
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != want {
			t.Fatalf("got %v, want %v", got, want)
		}
		return
	}
	if err == nil {
		t.Fatalf("want error %q, got nil", wantErr)
	}
	var plain userError
	if !errors.As(err, &plain) {
		t.Fatalf("error %T is not a userError", err)
	}
	if err.Error() != wantErr {
		t.Fatalf("error = %q, want %q", err.Error(), wantErr)
	}
}
