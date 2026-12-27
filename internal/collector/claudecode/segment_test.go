package claudecode

import (
	"testing"
	"time"
)

// buildSegments feeds the events of a built session to a new builder.
func buildSegments(t *testing.T, b *sessionBuilder, firstSeq int) (closed []segment, open *segment) {
	t.Helper()
	sb := newSegmentBuilder(firstSeq)
	for _, ev := range eventsOf(t, b) {
		sb.add(ev)
	}
	return sb.result()
}

// allSegments returns closed and open segments as one list.
func allSegments(closed []segment, open *segment) []segment {
	out := append([]segment(nil), closed...)
	if open != nil {
		out = append(out, *open)
	}
	return out
}

func TestSegmentBoundaryAtUserMessage(t *testing.T) {
	b := newTestSession()
	b.userText("first question").
		assistantText("first answer").
		userText("second question").
		assistantText("second answer").
		userText("third question")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 2 {
		t.Fatalf("closed segments = %d, want 2", len(closed))
	}
	if open == nil {
		t.Fatal("open segment is nil, want the last segment")
	}
	for i, s := range closed {
		if len(s.Events) != 2 {
			t.Errorf("closed[%d] events = %d, want 2", i, len(s.Events))
		}
	}
	if len(open.Events) != 1 {
		t.Errorf("open events = %d, want 1", len(open.Events))
	}
}

func TestSegmentToolResultDoesNotStartSegment(t *testing.T) {
	b := newTestSession()
	b.userText("run the tests").
		assistantToolUse("Bash", map[string]any{"command": "go test ./..."})
	b.userToolResult(b.toolID(), "ok", false).
		assistantText("tests pass")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 0 {
		t.Fatalf("closed segments = %d, want 0", len(closed))
	}
	if open == nil || len(open.Events) != 4 {
		t.Fatalf("open segment = %+v, want one segment with 4 events", open)
	}
}

func TestSegmentNotRealUserMessages(t *testing.T) {
	b := newTestSession()
	b.userText("real question").
		metaLine("Caveat: generated while running local commands.").
		sidechainLine("sub-agent note").
		compactSummary("Summary of the earlier work.").
		slashOutput("command output").
		assistantText("answer")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 0 {
		t.Fatalf("closed segments = %d, want 0", len(closed))
	}
	if open == nil || open.Seq != 1 {
		t.Fatalf("open segment = %+v, want segment 1", open)
	}
}

func TestSegmentLeadingLinesJoinFirstSegment(t *testing.T) {
	b := newTestSession()
	b.assistantText("line before any user message").
		userText("first question").
		assistantText("answer").
		userText("second question")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 1 {
		t.Fatalf("closed segments = %d, want 1", len(closed))
	}
	if got := len(closed[0].Events); got != 3 {
		t.Errorf("segment 1 events = %d, want 3 (leading line included)", got)
	}
	if closed[0].FromUUID != "u-0001" {
		t.Errorf("segment 1 from_uuid = %q, want the leading line u-0001", closed[0].FromUUID)
	}
	if open == nil || open.Seq != 2 {
		t.Errorf("open segment = %+v, want segment 2", open)
	}
}

func TestSegmentUUIDsAndTimes(t *testing.T) {
	b := newTestSession()
	b.userText("q1").
		assistantText("a1").
		userText("q2").
		assistantText("a2").
		assistantText("a2 more")
	events := eventsOf(t, b)

	closed, open := buildSegments(t, b, 1)
	segs := allSegments(closed, open)

	if len(segs) != 2 {
		t.Fatalf("segments = %d, want 2", len(segs))
	}
	want := []struct {
		from, to   Event
		wantEvents int
	}{
		{events[0], events[1], 2},
		{events[2], events[4], 3},
	}
	for i, w := range want {
		s := segs[i]
		if s.FromUUID != w.from.UUID || s.ToUUID != w.to.UUID {
			t.Errorf("segment %d uuids = %q..%q, want %q..%q", i+1, s.FromUUID, s.ToUUID, w.from.UUID, w.to.UUID)
		}
		if !s.StartedAt.Equal(w.from.Timestamp) {
			t.Errorf("segment %d started_at = %v, want %v", i+1, s.StartedAt, w.from.Timestamp)
		}
		if !s.EndedAt.Equal(w.to.Timestamp) {
			t.Errorf("segment %d ended_at = %v, want %v", i+1, s.EndedAt, w.to.Timestamp)
		}
		if len(s.Events) != w.wantEvents {
			t.Errorf("segment %d events = %d, want %d", i+1, len(s.Events), w.wantEvents)
		}
	}
}

func TestSegmentSequenceNumbersAndKind(t *testing.T) {
	b := newTestSession()
	for _, q := range []string{"q1", "q2", "q3", "q4"} {
		b.userText(q).assistantText("answer to " + q)
	}

	closed, open := buildSegments(t, b, 1)
	segs := allSegments(closed, open)

	if len(segs) != 4 {
		t.Fatalf("segments = %d, want 4", len(segs))
	}
	for i, s := range segs {
		if s.Seq != i+1 {
			t.Errorf("segments[%d].Seq = %d, want %d", i, s.Seq, i+1)
		}
		if s.Kind != kindDialog {
			t.Errorf("segments[%d].Kind = %q, want %q", i, s.Kind, kindDialog)
		}
	}
}

func TestSegmentSequenceStartsAtFirstSeq(t *testing.T) {
	b := newTestSession()
	b.userText("q1").assistantText("a1").userText("q2").assistantText("a2")

	closed, open := buildSegments(t, b, 5)
	segs := allSegments(closed, open)

	if len(segs) != 2 {
		t.Fatalf("segments = %d, want 2", len(segs))
	}
	if segs[0].Seq != 5 || segs[1].Seq != 6 {
		t.Errorf("seq = %d, %d, want 5, 6 (resumed session, FR-018)", segs[0].Seq, segs[1].Seq)
	}
}

func TestSegmentLastIsOpen(t *testing.T) {
	b := newTestSession()
	b.userText("only question").assistantText("answer")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 0 {
		t.Errorf("closed segments = %d, want 0", len(closed))
	}
	if open == nil {
		t.Fatal("open segment is nil, want the only segment")
	}
	if open.Seq != 1 {
		t.Errorf("open.Seq = %d, want 1", open.Seq)
	}
}

func TestSegmentNoEvents(t *testing.T) {
	closed, open := newSegmentBuilder(1).result()

	if len(closed) != 0 || open != nil {
		t.Errorf("result = %v, %v, want no segments", closed, open)
	}
}

// The clock is not an input of the builder: a long pause between lines does
// not split a segment. Idle closing belongs to the scheduler (FR-015).
func TestSegmentPauseDoesNotSplit(t *testing.T) {
	b := newTestSession()
	b.userText("question").
		advance(3 * time.Hour).
		assistantText("late answer")

	closed, open := buildSegments(t, b, 1)

	if len(closed) != 0 || open == nil || len(open.Events) != 2 {
		t.Errorf("closed=%d open=%+v, want one open segment with 2 events", len(closed), open)
	}
}
