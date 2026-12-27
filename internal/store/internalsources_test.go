package store

import (
	"database/sql"
	"testing"
)

// TestIsInternalSource checks which kind and name pairs count as internal sources.
//
// @created-by T001
// @spec tiny/261207-internal-sources
func TestIsInternalSource(t *testing.T) {
	cases := []struct {
		kind, name string
		want       bool
	}{
		{"manual", "manual", true},
		{"manual", "profile", false},
		{"outcome", "Agent outcomes", true},
		// The core does not know the `case` kind any more (T063): it is not an internal source.
		{"case", "cases", false},
		{"brain_sync", "sync:abc", true},
		{"claude_code", "Claude Code (home PC)", false},
		{"codex", "codex", false},
		{"markdown", "docs", false},
		{"github", "gh", false},
	}
	for _, c := range cases {
		if got := IsInternalSource(c.kind, c.name); got != c.want {
			t.Errorf("IsInternalSource(%q, %q) = %v, want %v", c.kind, c.name, got, c.want)
		}
	}
}

// TestInternalSourceWrites seeds a note, an outcome, an empty case source, the profile source
// and a collector through the store writers and checks the write summary.
//
// @created-by T001
// @spec tiny/261207-internal-sources
func TestInternalSourceWrites(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)

	if _, err := s.RecordNote(ctx, NoteRecord{
		Key: "note:1", Type: "note", Title: "A note", Summary: "A manual note.",
		AtomsJSON: "[]", Keywords: "note", At: outcomeAt,
	}); err != nil {
		t.Fatalf("RecordNote: %v", err)
	}
	if _, err := s.RecordOutcome(ctx, outcomeRecord("acme-store", "o1")); err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	// The source list of the query has no `case` kind any more (T052): a module that registers
	// it as a derived kind does not make a source that the core calls internal.
	registerLegacyCaseKind(s)
	caseID, err := s.UpsertSource(ctx, Source{Kind: "case", Name: "cases", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource case: %v", err)
	}
	profileID, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "profile", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource profile: %v", err)
	}
	collectorID, err := s.UpsertSource(ctx, Source{Kind: "claude_code", Name: "Claude Code", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource collector: %v", err)
	}
	manual, err := s.GetSourceByName(ctx, manualSourceName)
	if err != nil {
		t.Fatalf("GetSourceByName manual: %v", err)
	}
	outcome, err := s.GetSourceByName(ctx, outcomeSourceName)
	if err != nil {
		t.Fatalf("GetSourceByName outcome: %v", err)
	}

	got, err := s.InternalSourceWrites(ctx)
	if err != nil {
		t.Fatalf("InternalSourceWrites: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("got %d internal sources, want 2: %+v", len(got), got)
	}
	if w := got[manual.ID]; w.Cards != 1 || w.LastWriteAt == nil {
		t.Errorf("note source = %+v, want 1 card and a time", w)
	}
	if w := got[outcome.ID]; w.Cards != 2 || w.LastWriteAt == nil {
		t.Errorf("outcome source = %+v, want 2 cards and a time", w)
	}
	if _, ok := got[caseID]; ok {
		t.Error("the case source must not be listed by the core query")
	}
	if _, ok := got[profileID]; ok {
		t.Error("the profile source must not be internal")
	}
	if _, ok := got[collectorID]; ok {
		t.Error("a collector source must not be internal")
	}
	if w := got[manual.ID]; w.LastWriteAt != nil && w.LastWriteAt.Location().String() != "UTC" {
		t.Errorf("LastWriteAt is not UTC: %v", w.LastWriteAt.Location())
	}
}

// TestInternalSourceWritesDerivedKinds checks that a source of a derived kind that the caller
// passes is internal and counts its cards, while the same source without the kind is not listed.
func TestInternalSourceWritesDerivedKinds(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	registerLegacyCaseKind(s)
	caseID, err := s.UpsertSource(ctx, Source{Kind: "case", Name: "cases", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource case: %v", err)
	}
	err = s.WithTx(ctx, func(tx *sql.Tx) error {
		_, _, err := s.UpsertDerivedCardTx(ctx, tx, DerivedCard{
			Module: "workflows", Kind: "case", ExternalID: "1", Title: "A case", Summary: "A case card.",
			Keywords: []string{"case"}, OccurredAt: derivedBase, Scope: "team",
		})
		return err
	})
	if err != nil {
		t.Fatalf("UpsertDerivedCardTx: %v", err)
	}

	got, err := s.InternalSourceWrites(ctx, "case")
	if err != nil {
		t.Fatalf("InternalSourceWrites: %v", err)
	}
	if w, ok := got[caseID]; !ok || w.Cards != 1 || w.LastWriteAt == nil {
		t.Errorf("case source = %+v (listed %v), want 1 card and a time", w, ok)
	}
	if !IsInternalSourceOf("case", "cases", []string{"case"}) {
		t.Error("IsInternalSourceOf must accept a registered derived kind")
	}
	if IsInternalSourceOf("case", "cases", nil) {
		t.Error("IsInternalSourceOf must not accept the case kind without a module")
	}
	none, err := s.InternalSourceWrites(ctx)
	if err != nil {
		t.Fatalf("InternalSourceWrites without kinds: %v", err)
	}
	if _, ok := none[caseID]; ok {
		t.Error("the case source must not be internal without the derived kind")
	}
}
