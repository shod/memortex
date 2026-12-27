package perfslack

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	tests := []struct {
		in   string
		want float64
	}{
		{"", 1},
		{"abc", 1},
		{"0", 1},
		{"0.5", 1},
		{"-3", 1},
		{"NaN", 1},
		{"1", 1},
		{"2.5", 2.5},
		{"3", 3},
		{"10", 10},
		{"50", 10},
		{"+Inf", 10},
	}
	for _, tt := range tests {
		if got := parse(tt.in); got != tt.want {
			t.Errorf("parse(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestScale(t *testing.T) {
	t.Setenv(EnvVar, "")
	if got := Scale(100 * time.Millisecond); got != 100*time.Millisecond {
		t.Errorf("Scale without the variable = %v, want 100ms", got)
	}
	t.Setenv(EnvVar, "3")
	if got := Scale(100 * time.Millisecond); got != 300*time.Millisecond {
		t.Errorf("Scale with factor 3 = %v, want 300ms", got)
	}
}
