package queue

import (
	"unicode/utf8"

	"github.com/shod/memortex/internal/store"
)

// Pack chooses the leading segments of one item that form the next batch.
//
// segs are the segments of one item in seq order. The result is a prefix of
// segs: the sum of text_chars stays within maxChars, a run segment is always
// alone, and the first segment is always taken, even when it alone is over the
// limit (the oversize case). A doc segment is also always alone. Packing stops
// at the first segment that does not fit. Empty input gives empty output.
//
// @created-by T008
// @modified-by T011
// @spec FR-002
func Pack(segs []store.Segment, maxChars int) []store.Segment {
	if len(segs) == 0 {
		return []store.Segment{}
	}

	// The first segment is always taken; a run or doc segment is never batched.
	if isSolo(segs[0]) {
		return segs[:1]
	}

	total := segmentChars(segs[0])
	n := 1

	for n < len(segs) && !isSolo(segs[n]) {
		total += segmentChars(segs[n])
		if total > maxChars {
			break
		}

		n++
	}

	return segs[:n]
}

// kindRun is the segment kind that is always summarized alone.
const kindRun = "run"

// kindDoc is the segment kind of a markdown document section. It is always
// summarized alone, so a removed section never deletes the cards of a kept one
// (research R11).
//
// @created-by T011
const kindDoc = "doc"

// isSolo reports whether a segment must be the only one in its batch.
//
// @created-by T011
func isSolo(s store.Segment) bool {
	return s.Kind == kindRun || s.Kind == kindDoc
}

// segmentChars returns the size of a segment: text_chars, or the rune count of
// the text when text_chars is 0.
func segmentChars(s store.Segment) int {
	if s.TextChars > 0 {
		return s.TextChars
	}

	return utf8.RuneCountInString(s.Text)
}
