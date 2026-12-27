package tui

import (
	"strings"
	"testing"
)

// TestSanitize checks that sanitize strips terminal control characters
// and keeps readable text unchanged (research R10).
//
// @created-by T004
func TestSanitize(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "plain ascii", in: "hello world", want: "hello world"},
		{name: "newline kept", in: "a\nb", want: "a\nb"},
		{name: "nul removed", in: "a\x00b", want: "ab"},
		{name: "bell removed", in: "a\x07b", want: "ab"},
		{name: "backspace removed", in: "a\x08b", want: "ab"},
		{name: "vertical tab and form feed removed", in: "a\x0b\x0cb", want: "ab"},
		{name: "carriage return alone removed", in: "a\rb", want: "ab"},
		{name: "DEL removed", in: "a\x7fb", want: "ab"},
		{name: "tab becomes four spaces", in: "a\tb", want: "a    b"},
		{name: "crlf becomes lf", in: "a\r\nb", want: "a\nb"},
		{name: "lone ESC removed", in: "a\x1bb", want: "ab"},
		{name: "C1 controls removed", in: "a\u0080b\u009fc\u0085d", want: "abcd"},
		{name: "non-ASCII unchanged", in: "Héllo, wörld", want: "Héllo, wörld"},
		{name: "cjk unchanged", in: "你好，世界", want: "你好，世界"},
		{name: "emoji unchanged", in: "ok 🚀 done", want: "ok 🚀 done"},
		{name: "invalid utf8 becomes replacement", in: "a\xffb", want: "a�b"},
		{name: "truncated utf8 becomes replacement", in: "a\xd0", want: "a�"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := sanitize(tt.in)

			if got != tt.want {
				t.Errorf("sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestSanitizeStripsEscapeSequences checks that no ESC remains after sanitize.
// The printable rest of a CSI sequence (for example "[2J") may stay.
//
// @created-by T004
func TestSanitizeStripsEscapeSequences(t *testing.T) {
	t.Parallel()

	inputs := []string{
		"x\x1b[2Jy",
		"\x1b[31mred\x1b[0m",
		"\x1b[1;1H",
		"\x1b]0;title\x07",
		"\x1b",
	}
	for _, in := range inputs {
		got := sanitize(in)
		if strings.ContainsRune(got, '\x1b') {
			t.Errorf("sanitize(%q) = %q: ESC remains", in, got)
		}
	}
}
