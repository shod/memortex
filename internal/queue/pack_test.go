package queue

import (
	"slices"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// seg builds a segment with an explicit size.
func seg(seq int, kind string, chars int) store.Segment {
	return store.Segment{Seq: seq, Kind: kind, TextChars: chars}
}

// seqs returns the seq numbers of segments, for easy comparison.
func seqs(segs []store.Segment) []int {
	out := make([]int, 0, len(segs))
	for _, s := range segs {
		out = append(out, s.Seq)
	}
	return out
}

// TestPack covers the packing rules of FR-002.
//
// @created-by T008
// @modified-by T010
// @spec FR-002
func TestPack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		segs     []store.Segment
		maxChars int
		want     []int
	}{
		{name: "empty input", segs: nil, maxChars: 100, want: []int{}},
		{
			name:     "all fit",
			segs:     []store.Segment{seg(1, "dialog", 30), seg(2, "dialog", 30), seg(3, "dialog", 40)},
			maxChars: 100,
			want:     []int{1, 2, 3},
		},
		{
			name:     "sum equal to the limit fits",
			segs:     []store.Segment{seg(1, "dialog", 50), seg(2, "dialog", 50)},
			maxChars: 100,
			want:     []int{1, 2},
		},
		{
			name:     "stops at the first segment that does not fit",
			segs:     []store.Segment{seg(1, "dialog", 60), seg(2, "dialog", 60), seg(3, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "does not skip a big segment to take a later small one",
			segs:     []store.Segment{seg(1, "dialog", 90), seg(2, "dialog", 50), seg(3, "dialog", 5)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "oversize first segment is taken alone",
			segs:     []store.Segment{seg(1, "dialog", 500), seg(2, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "single oversize segment",
			segs:     []store.Segment{seg(1, "dialog", 500)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "run segment first is alone",
			segs:     []store.Segment{seg(1, "run", 10), seg(2, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "run segment in the middle ends the batch before it",
			segs:     []store.Segment{seg(1, "dialog", 10), seg(2, "run", 10), seg(3, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "oversize run segment first is alone",
			segs:     []store.Segment{seg(1, "run", 500), seg(2, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		// A doc segment is always alone in its batch (research R11).
		{
			name:     "doc segment first is alone, next doc segments are small",
			segs:     []store.Segment{seg(1, "doc", 10), seg(2, "doc", 10), seg(3, "doc", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "doc segment first is alone, next dialog segments are small",
			segs:     []store.Segment{seg(1, "doc", 10), seg(2, "dialog", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "oversize doc segment first is alone",
			segs:     []store.Segment{seg(1, "doc", 500), seg(2, "doc", 10)},
			maxChars: 100,
			want:     []int{1},
		},
		{
			name:     "text_chars 0 counts the runes of the text",
			segs:     []store.Segment{{Seq: 1, Kind: "dialog", Text: "abcdé"}, {Seq: 2, Kind: "dialog", Text: "abcdé"}},
			maxChars: 9,
			want:     []int{1},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := seqs(Pack(tt.segs, tt.maxChars))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Pack() seqs = %v, want %v", got, tt.want)
			}
		})
	}
}
