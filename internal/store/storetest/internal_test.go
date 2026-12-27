package storetest

import (
	"testing"
	"time"
)

// TestSeedInternalSources checks that the helper gives two internal sources with the
// documented card counts and a collector source that is not internal.
//
// @created-by tiny/261207-internal-sources
func TestSeedInternalSources(t *testing.T) {
	s := New(t)
	SeedInternalSources(t, s, time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC))

	writes, err := s.InternalSourceWrites(t.Context())
	if err != nil {
		t.Fatalf("InternalSourceWrites: %v", err)
	}
	sources, err := s.ListSources(t.Context())
	if err != nil {
		t.Fatalf("ListSources: %v", err)
	}
	want := map[string]int{NoteSourceName: 1, OutcomeSourceName: 2}
	seen := map[string]bool{}
	for _, src := range sources {
		seen[src.Name] = true
		cards, internal := want[src.Name]
		w, ok := writes[src.ID]
		if ok != internal {
			t.Errorf("%s: in InternalSourceWrites = %v, want %v", src.Name, ok, internal)
			continue
		}
		if internal && (w.Cards != cards || w.LastWriteAt == nil) {
			t.Errorf("%s: cards %d, last write %v, want %d and a time", src.Name, w.Cards, w.LastWriteAt, cards)
		}
	}
	for _, name := range []string{NoteSourceName, OutcomeSourceName, CollectorSourceName} {
		if !seen[name] {
			t.Errorf("source %q missing", name)
		}
	}
}
