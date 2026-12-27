package storetest

import (
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Names of the sources that SeedInternalSources creates.
//
// @created-by tiny/261207-internal-sources
const (
	NoteSourceName      = "manual"         // the internal source of RecordNote
	OutcomeSourceName   = "Agent outcomes" // the internal source of RecordOutcome
	CollectorSourceName = "Claude Code"    // a claude_code collector
)

// SeedInternalSources writes, through the real writers, one note (one card in the internal
// source NoteSourceName), one outcome (an outcome card and a decision card in the internal
// source OutcomeSourceName) and a claude_code collector source CollectorSourceName with a
// 300-second interval and no item. at is the occurrence time of the note and the outcome.
//
// @created-by tiny/261207-internal-sources
func SeedInternalSources(t testing.TB, s *store.Store, at time.Time) {
	t.Helper()
	ctx := t.Context()
	if _, err := s.RecordNote(ctx, store.NoteRecord{
		Key: "note:1", Type: "note", Title: "A note", Summary: "A manual note.",
		AtomsJSON: "[]", Keywords: "note", At: at,
	}); err != nil {
		t.Fatalf("storetest: record note: %v", err)
	}
	card := func(typ, title string) store.CardInput {
		return store.CardInput{Card: store.Card{
			Type: typ, Title: title, Summary: "We chose SQLite for storage.", Keywords: "storage",
			AtomsJSON: "[]", Importance: 3, OccurredAt: at,
		}}
	}
	if _, err := s.RecordOutcome(ctx, store.OutcomeRecord{
		Project: "acme-store",
		Item: store.Item{
			ExternalID: "outcome:o1", Kind: "outcome", Title: "Outcome o1", MetaJSON: "{}",
			StartedAt: &at, OccurredAt: at,
		},
		Cards:    []store.CardInput{card("outcome", "Outcome o1"), card("decision", "Decision o1")},
		Entities: [][]store.EntityInput{nil, nil},
	}); err != nil {
		t.Fatalf("storetest: record outcome: %v", err)
	}
	if _, err := s.UpsertSource(ctx, store.Source{
		Kind: "claude_code", Name: CollectorSourceName, Enabled: true, SyncIntervalS: 300,
	}); err != nil {
		t.Fatalf("storetest: upsert collector source: %v", err)
	}
}
