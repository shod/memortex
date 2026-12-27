package store_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// profileSource creates the "manual"/"profile" source and returns its ID.
func profileSource(t testing.TB, s *store.Store) int64 {
	t.Helper()
	id, err := s.UpsertSource(t.Context(), store.Source{Kind: "manual", Name: "profile", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	return id
}

// profileSections returns two valid sections.
func profileSections() []store.ProfileSection {
	return []store.ProfileSection{
		{Title: "Who I am", Summary: "A Go developer in Warsaw.", Keywords: "developer, golang"},
		{Title: "How I work", Summary: "I prefer small commits and tests first.", Keywords: "workflow, tdd"},
	}
}

// TestReplaceProfileCardsFirstWrite checks the rows of a first write.
//
// @created-by T016
// @spec FR-062, FR-064
func TestReplaceProfileCardsFirstWrite(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sourceID := profileSource(t, s)
	loc := filepath.Join(t.TempDir(), "profile.md")
	mod := day(5)

	res, err := s.ReplaceProfileCards(ctx, sourceID, loc, mod, profileSections())
	if err != nil {
		t.Fatalf("ReplaceProfileCards: %v", err)
	}
	if want := (store.ProfileWriteResult{Inserted: 2}); res != want {
		t.Errorf("result = %+v, want %+v", res, want)
	}

	item, err := s.GetItemByExternalID(ctx, sourceID, "profile.md")
	if err != nil {
		t.Fatalf("GetItemByExternalID: %v", err)
	}
	if item.Kind != "note" || item.Title != "Profile" || item.URL != loc || !item.OccurredAt.Equal(mod) {
		t.Errorf("item = kind %q title %q url %q occurred %v; want note, Profile, %q, %v",
			item.Kind, item.Title, item.URL, item.OccurredAt, loc, mod)
	}

	cards, err := s.ProfileCards(ctx)
	if err != nil {
		t.Fatalf("ProfileCards: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("got %d cards, want 2", len(cards))
	}
	for i, c := range cards {
		sec := profileSections()[i]
		if c.ItemID != item.ID || c.Seq != i {
			t.Errorf("card %d: item %d seq %d; want item %d seq %d", i, c.ItemID, c.Seq, item.ID, i)
		}
		if c.Type != "person" || !c.Pinned || c.Importance != 3 || c.ProjectID != nil {
			t.Errorf("card %d: type %q pinned %v importance %d project %v; want person, true, 3, nil",
				i, c.Type, c.Pinned, c.Importance, c.ProjectID)
		}
		if c.Namespace != "personal" || c.Model != "profile" || c.PromptVersion != 1 {
			t.Errorf("card %d: namespace %q model %q prompt version %d; want personal, profile, 1",
				i, c.Namespace, c.Model, c.PromptVersion)
		}
		if c.Title != sec.Title || c.Summary != sec.Summary || c.Keywords != sec.Keywords {
			t.Errorf("card %d text = %q/%q/%q; want %+v", i, c.Title, c.Summary, c.Keywords, sec)
		}
		if c.TokensIn != 0 || c.TokensOut != 0 || c.CostUSD != 0 {
			t.Errorf("card %d: tokens %d/%d cost %v; want 0", i, c.TokensIn, c.TokensOut, c.CostUSD)
		}
	}
}

// TestProfileCardsFTS checks that the profile cards are found by a keyword.
//
// @created-by T016
// @spec FR-062, FR-064
func TestProfileCardsFTS(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sourceID := profileSource(t, s)
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(5), profileSections()); err != nil {
		t.Fatalf("ReplaceProfileCards: %v", err)
	}
	cards, err := s.ProfileCards(ctx)
	if err != nil || len(cards) != 2 {
		t.Fatalf("ProfileCards: %v, %v; want 2 cards", cards, err)
	}

	hits, err := s.SearchCandidates(ctx, store.CandidateQuery{Match: "golang", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(hits) != 1 || hits[0].CardID != cards[0].ID {
		t.Errorf("hits for golang = %+v; want only card %d", hits, cards[0].ID)
	}
	if len(hits) == 1 && (hits[0].Type != "person" || !hits[0].Pinned) {
		t.Errorf("hit type %q pinned %v; want person, true", hits[0].Type, hits[0].Pinned)
	}
}

// TestProfileCardsEmpty checks that a store without a profile item gives an empty list.
//
// @created-by T016
// @spec FR-062
func TestProfileCardsEmpty(t *testing.T) {
	s := newStore(t)
	cards, err := s.ProfileCards(t.Context())
	if err != nil {
		t.Fatalf("ProfileCards: %v", err)
	}
	if len(cards) != 0 {
		t.Errorf("got %d cards, want 0", len(cards))
	}
}

// TestProfileCardsOrderedBySeq checks the order after later writes grow the profile.
//
// @created-by T016
// @spec FR-062
func TestProfileCardsOrderedBySeq(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sourceID := profileSource(t, s)
	secs := profileSections()
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(5), secs[:1]); err != nil {
		t.Fatalf("first write: %v", err)
	}
	secs = append(secs, store.ProfileSection{Title: "Goals", Summary: "Ship the second brain.", Keywords: "goals"})
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(6), secs); err != nil {
		t.Fatalf("second write: %v", err)
	}
	cards, err := s.ProfileCards(ctx)
	if err != nil || len(cards) != 3 {
		t.Fatalf("ProfileCards: %v, %v; want 3 cards", cards, err)
	}
	for i, c := range cards {
		if c.Seq != i || c.Title != secs[i].Title {
			t.Errorf("card %d: seq %d title %q; want seq %d title %q", i, c.Seq, c.Title, i, secs[i].Title)
		}
	}
}

// TestReplaceProfileCardsReadOnly checks that a ReadOnly store refuses the write.
//
// @created-by T016
// @spec NFR-001
func TestReplaceProfileCardsReadOnly(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	sourceID := profileSource(t, rw)
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := store.Open(ctx, path, store.ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	_, err = ro.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", time.Now(), profileSections())
	if !errors.Is(err, store.ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// TestReplaceProfileCardsAtomic checks that a failing write leaves the old cards.
//
// The failure comes from an invalid section: an empty title is rejected like for any
// card (ErrInvalidCard). Section 0 is valid and changed, so a non-atomic write would
// already have updated it when section 1 fails. This works on the public API without
// a hook inside the transaction; a canceled context would fail before any write.
//
// @created-by T016
// @spec FR-062, FR-064
func TestReplaceProfileCardsAtomic(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sourceID := profileSource(t, s)
	old := profileSections()
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(5), old); err != nil {
		t.Fatalf("first write: %v", err)
	}
	before, err := s.ProfileCards(ctx)
	if err != nil || len(before) != 2 {
		t.Fatalf("ProfileCards before: %v, %v", before, err)
	}

	bad := []store.ProfileSection{
		{Title: "Who I am", Summary: "Changed text.", Keywords: "changed"},
		{Title: "", Summary: "A section without a title.", Keywords: "bad"},
		{Title: "Third", Summary: "Never written.", Keywords: "third"},
	}
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/other.md", day(9), bad); err == nil {
		t.Fatal("ReplaceProfileCards with an empty title: err = nil, want an error")
	}

	after, err := s.ProfileCards(ctx)
	if err != nil {
		t.Fatalf("ProfileCards after: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("got %d cards after a failed write, want %d", len(after), len(before))
	}
	for i := range before {
		if after[i].ID != before[i].ID || after[i].Summary != before[i].Summary ||
			after[i].Keywords != before[i].Keywords || !after[i].OccurredAt.Equal(before[i].OccurredAt) {
			t.Errorf("card %d changed by a failed write: before %+v, after %+v", i, before[i], after[i])
		}
	}
	item, err := s.GetItemByExternalID(ctx, sourceID, "profile.md")
	if err != nil {
		t.Fatalf("GetItemByExternalID: %v", err)
	}
	if item.URL != "/tmp/profile.md" || !item.OccurredAt.Equal(day(5)) {
		t.Errorf("item url %q occurred %v changed by a failed write", item.URL, item.OccurredAt)
	}
}

// TestReplaceProfileCardsKeepsUID checks that a changed section keeps the uid of its
// card, and that a section removed from the end takes its uid with it.
//
// @created-by T010
// @spec FR-003
func TestReplaceProfileCardsKeepsUID(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	sourceID := profileSource(t, s)
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(5), profileSections()); err != nil {
		t.Fatalf("first write: %v", err)
	}
	before, err := s.ProfileCards(ctx)
	if err != nil || len(before) != 2 || before[0].UID == "" || before[1].UID == "" {
		t.Fatalf("ProfileCards before: %+v, %v", before, err)
	}

	changed := []store.ProfileSection{
		{Title: "Who I am", Summary: "A Go developer in Krakow.", Keywords: "developer, golang"},
	}
	if _, err := s.ReplaceProfileCards(ctx, sourceID, "/tmp/profile.md", day(9), changed); err != nil {
		t.Fatalf("second write: %v", err)
	}
	after, err := s.ProfileCards(ctx)
	if err != nil || len(after) != 1 {
		t.Fatalf("ProfileCards after: %+v, %v", after, err)
	}
	if after[0].UID != before[0].UID {
		t.Errorf("uid of the changed card = %q, want %q", after[0].UID, before[0].UID)
	}
}
