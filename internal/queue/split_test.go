package queue

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestSplit checks the cut rules of Split.
//
// @created-by T009
// @spec FR-002
func TestSplit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		text     string
		maxChars int
		want     []string
	}{
		{
			name:     "text within the limit gives one part",
			text:     "USER: héllo\nASSISTANT: wörld\n",
			maxChars: 100,
			want:     []string{"USER: héllo\nASSISTANT: wörld\n"},
		},
		{
			name:     "text of exactly maxChars runes gives one part",
			text:     "USER: é\n",
			maxChars: 8,
			want:     []string{"USER: é\n"},
		},
		{
			name:     "greedy: whole blocks are packed while they fit",
			text:     "USER: aaaa\nASSISTANT: bbbb\nUSER: cc\n",
			maxChars: 27,
			want:     []string{"USER: aaaa\nASSISTANT: bbbb\n", "USER: cc\n"},
		},
		{
			name:     "cut happens before the marker that does not fit",
			text:     "USER: aaaa\nASSISTANT: bbbb\nUSER: cc\n",
			maxChars: 24,
			want:     []string{"USER: aaaa\n", "ASSISTANT: bbbb\n", "USER: cc\n"},
		},
		{
			name:     "block longer than the limit is cut at line boundaries",
			text:     "USER: a\nline2\nline3\n",
			maxChars: 14,
			want:     []string{"USER: a\nline2\n", "line3\n"},
		},
		{
			name:     "single long line is cut at maxChars runes",
			text:     "ÜÜÜÜÜÜÜÜÜÜ",
			maxChars: 4,
			want:     []string{"ÜÜÜÜ", "ÜÜÜÜ", "ÜÜ"},
		},
		{
			name:     "markers inside a line are not cut points",
			text:     "USER: x USER: y ASSISTANT: z",
			maxChars: 10,
			want:     []string{"USER: x US", "ER: y ASSI", "STANT: z"},
		},
		{
			name:     "CRLF input keeps line ends and cut points",
			text:     "USER: aa\r\nASSISTANT: b\r\n",
			maxChars: 14,
			want:     []string{"USER: aa\r\n", "ASSISTANT: b\r\n"},
		},
		{
			name:     "CRLF block is cut at line boundaries",
			text:     "USER: a\r\nline2\r\nline3\r\n",
			maxChars: 18,
			want:     []string{"USER: a\r\nline2\r\n", "line3\r\n"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := Split(tt.text, tt.maxChars)

			// Property checks hold for every case.
			if joined := strings.Join(got, ""); joined != tt.text {
				t.Errorf("parts joined = %q, want the input %q", joined, tt.text)
			}
			for i, part := range got {
				if n := utf8.RuneCountInString(part); n > tt.maxChars {
					t.Errorf("part %d has %d runes, want at most %d", i, n, tt.maxChars)
				}
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Split() = %q, want %q", got, tt.want)
			}
		})
	}
}
