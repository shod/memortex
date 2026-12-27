//go:build windows

package platform

import "testing"

// TestPlaceholderAttrs checks the attribute test for cloud placeholders.
//
// @created-by T014
// @spec FR-015
func TestPlaceholderAttrs(t *testing.T) {
	tests := []struct {
		name  string
		attrs uint32
		want  bool
	}{
		{"recall on data access", 0x400000, true},
		{"offline", 0x1000, true},
		{"plain archive file", 0x20, false},
		{"recall with archive", 0x400000 | 0x20, true},
		{"no attributes", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := placeholderAttrs(tt.attrs); got != tt.want {
				t.Fatalf("placeholderAttrs(%#x) = %v, want %v", tt.attrs, got, tt.want)
			}
		})
	}
}
