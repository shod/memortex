package carder

import (
	"reflect"
	"testing"

	"github.com/shod/memortex/internal/store"
)

// codexSegment creates a Codex source with one item and one pending segment and
// returns the segment ID.
//
// @created-by T008
func (f *fixture) codexSegment(endMin int) int64 {
	f.t.Helper()
	src, err := f.st.UpsertSource(f.t.Context(), store.Source{
		Kind: "codex", Name: "codex-personal", Namespace: "personal", Enabled: true,
	})
	if err != nil {
		f.t.Fatalf("UpsertSource codex: %v", err)
	}
	f.src = src
	item := f.item("codex-session", nil, carderBase)

	return f.segment(item, 1, "dialog", "Pick the queue order for the codex session.", endMin)
}

// TestSkippedKindGetsNoProviderCall checks that pending segments of a skipped
// source kind cause no provider call and keep their rows, and that the same
// segments are sent without the option.
//
// @created-by T008
// @spec FR-004, SC-002
func TestSkippedKindGetsNoProviderCall(t *testing.T) {
	f := newFixture(t)
	seg := f.codexSegment(10)
	before := f.status(seg)
	skipping := New(f.st, f.prov, WithClock(f.clock), WithSkipSourceKinds("codex"))

	for pass := 1; pass <= 2; pass++ {
		did, err := skipping.RunOnce(t.Context())
		if err != nil {
			t.Fatalf("RunOnce pass %d: %v", pass, err)
		}
		if did {
			t.Errorf("RunOnce pass %d took a batch of a skipped kind", pass)
		}
	}
	if n := f.prov.callCount(); n != 0 {
		t.Errorf("provider calls with the option = %d, want 0", n)
	}
	if after := f.status(seg); !reflect.DeepEqual(after, before) {
		t.Errorf("skipped segment changed: got %+v, want %+v", after, before)
	}

	f.ok(`{"skip":true,"skip_reason":"nothing to keep","cards":[]}`)
	if !f.once() {
		t.Fatal("RunOnce without the option took no batch")
	}
	if n := f.prov.callCount(); n != 1 {
		t.Errorf("provider calls without the option = %d, want 1", n)
	}
}

// TestSkippedKindLeavesOtherKinds checks that the carder still sends the segments
// of the other kinds, also when a skipped segment is newer.
//
// @created-by T008
// @spec FR-004, SC-002
func TestSkippedKindLeavesOtherKinds(t *testing.T) {
	f := newFixture(t)
	claude := f.segment(f.item("claude-session", nil, carderBase), 1, "dialog", "Keep the claude session text.", 30)
	codex := f.codexSegment(10)
	skipping := New(f.st, f.prov, WithClock(f.clock), WithSkipSourceKinds("codex"))
	f.ok(`{"skip":true,"skip_reason":"nothing to keep","cards":[]}`)

	for _, want := range []bool{true, false} {
		did, err := skipping.RunOnce(t.Context())
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		if did != want {
			t.Errorf("RunOnce took a batch = %v, want %v", did, want)
		}
	}
	if n := f.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d, want 1", n)
	}
	if got := f.status(claude).Status; got == "pending" {
		t.Error("segment of a kind that is on is still pending")
	}
	if got := f.status(codex).Status; got != "pending" {
		t.Errorf("segment of the skipped kind has status %q, want pending", got)
	}
}
