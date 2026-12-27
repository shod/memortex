package mcpserver

import (
	"testing"
	"time"
)

// TestParseDueDate checks which frontmatter values count as a valid due date (research R3).
// Only the calendar date counts: a time and a zone are ignored.
//
// @created-by T008
// @spec FR-002
func TestParseDueDate(t *testing.T) {
	tests := []struct {
		name  string
		in    any
		want  string // the calendar day as YYYY-MM-DD; empty when the value is bad
		valid bool
	}{
		{name: "date only", in: "2026-11-30", want: "2026-11-30", valid: true},
		{name: "timestamp with Z", in: "2026-11-30T10:00:00Z", want: "2026-11-30", valid: true},
		{name: "timestamp with negative zone keeps the written day", in: "2026-11-30T23:30:00-05:00", want: "2026-11-30", valid: true},
		{name: "date and time with a space", in: "2026-11-30 10:00", want: "2026-11-30", valid: true},

		{name: "word", in: "soon"},
		{name: "month and day out of range", in: "2026-13-40"},
		{name: "dotted European date", in: "30.11.2026"},
		{name: "empty string", in: ""},
		{name: "day without leading zero", in: "2026-11-3"},
		{name: "number", in: 20261130},
		{name: "boolean", in: true},
		{name: "list", in: []any{"2026-11-30"}},
		{name: "map", in: map[string]any{"date": "2026-11-30"}},
		{name: "nil", in: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseDueDate(tc.in)
			if ok != tc.valid {
				t.Fatalf("parseDueDate(%#v) valid = %v, want %v", tc.in, ok, tc.valid)
			}
			if !tc.valid {
				return
			}
			if day := got.Format(time.DateOnly); day != tc.want {
				t.Errorf("parseDueDate(%#v) day = %s, want %s", tc.in, day, tc.want)
			}
		})
	}
}
