package claudecode

import (
	"strings"
	"time"
)

// kindDialog is the kind of every segment in the dialog story (FR-016).
const kindDialog = "dialog"

// segment is one piece of a session: a real user message and everything
// until the next real user message (FR-014).
type segment struct {
	Seq       int
	Kind      string
	FromUUID  string
	ToUUID    string
	StartedAt time.Time
	EndedAt   time.Time
	Events    []Event
}

// segmentBuilder cuts the normalized events of one session into segments.
// Call add for each event in file order, then result.
//
// @created-by T019
// @spec FR-014 FR-016 FR-018
type segmentBuilder struct {
	nextSeq int
	closed  []segment
	cur     *segment
	// curHasUser is true when cur already holds a real user message.
	curHasUser bool
}

// newSegmentBuilder returns a builder whose first segment gets the number
// firstSeq (1 for a new session, the next free number for a resumed one,
// FR-018).
func newSegmentBuilder(firstSeq int) *segmentBuilder {
	return &segmentBuilder{nextSeq: firstSeq}
}

// add takes the next event of the session. A real user message closes the
// current segment and starts the next one. Lines before the first real user
// message join the first segment.
func (b *segmentBuilder) add(ev Event) {
	real := isRealUserMessage(ev)
	if b.cur != nil && real && b.curHasUser {
		b.closed = append(b.closed, *b.cur)
		b.cur, b.curHasUser = nil, false
	}
	if b.cur == nil {
		b.cur = &segment{Seq: b.nextSeq, Kind: kindDialog, FromUUID: ev.UUID, StartedAt: ev.Timestamp}
		b.nextSeq++
	}
	if real {
		b.curHasUser = true
	}
	b.cur.Events = append(b.cur.Events, ev)
	b.cur.ToUUID = ev.UUID
	b.cur.EndedAt = ev.Timestamp
}

// result returns the closed segments in order and the open (last) segment.
// The open segment is nil when no event was added. The open segment is not
// part of closed.
func (b *segmentBuilder) result() (closed []segment, open *segment) {
	if b.cur == nil {
		return b.closed, nil
	}
	seg := *b.cur
	return b.closed, &seg
}

// isRealUserMessage reports whether ev starts a segment: a user line with
// text that is not meta, not from a side chain, not a compact summary and
// not the output of a slash command (research R15). A slash command itself
// counts. A line with only tool results does not.
func isRealUserMessage(ev Event) bool {
	if ev.Type != "user" || ev.IsMeta || ev.IsSidechain || ev.IsCompactSummary {
		return false
	}
	var texts []string
	for _, b := range ev.Blocks {
		if b.Kind == "text" {
			texts = append(texts, b.Text)
		}
	}
	if len(texts) == 0 {
		return false
	}
	return !strings.Contains(strings.Join(texts, "\n"), "<local-command-")
}
