// Package storetest provides helpers for tests that need a real store.
//
// It uses only the exported store API, so it also works for tests in other packages
// (for example internal/search).
package storetest

import (
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// SourceName is the name of the source that SeedCards creates.
//
// @created-by T013
const SourceName = "storetest"

// seedCounter makes item external IDs unique, so SeedCards can run many times
// on the same store.
var seedCounter atomic.Int64

// InstanceID is the instance id that WithInstance gives to a test store.
//
// @created-by T009
const InstanceID = "01J00000000000000000000TST"

// uidCounter makes test card uids unique across every store of the test process.
var uidCounter atomic.Int64

// crockford is the Crockford base32 alphabet (no I, L, O, U), upper case.
const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// uidPrefix is the fixed 10-character start of every test uid. Every character
// is in the Crockford alphabet.
const uidPrefix = "01JTEST000"

// uidSuffixLen is the width of the counter part of a test uid (10 + 16 = 26).
const uidSuffixLen = 16

// NewUID returns a valid 26-character Crockford base32 ULID-shaped uid made from
// n: a fixed prefix and n in base32, zero padded. Different n give different uids.
//
// @created-by T024
// @spec FR-004
func NewUID(n int64) string {
	var suffix [uidSuffixLen]byte
	for i := uidSuffixLen - 1; i >= 0; i-- {
		suffix[i] = crockford[n&0x1f]
		n >>= 5
	}
	return uidPrefix + string(suffix[:])
}

// WithInstance returns the store option that gives a test store an instance identity,
// so it accepts new cards. Every uid is unique in the test process.
//
// @created-by T009
// @modified-by T024
// @spec FR-004
func WithInstance() store.Option {
	return WithInstanceID(InstanceID)
}

// WithInstanceID is like WithInstance but gives the store the instance id id, so
// a test can open several stores that are different instances. The id must be a
// valid 26-character ULID when the test exports or imports notes.
//
// @created-by T024
// @spec FR-004
func WithInstanceID(id string) store.Option {
	return store.WithInstance(id, func() string {
		return NewUID(uidCounter.Add(1))
	})
}

// New opens a fresh ReadWrite store in a temp directory. The store is closed
// when the test ends.
//
// @created-by T013
// @modified-by T024
func New(t testing.TB) *store.Store {
	t.Helper()
	return NewWithInstance(t, InstanceID)
}

// NewWithInstance is like New but the store has the instance id id.
//
// @created-by T024
func NewWithInstance(t testing.TB, id string) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, WithInstanceID(id))
	if err != nil {
		t.Fatalf("storetest: open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// SeedCards creates the given cards and returns them as the store reads them back
// (IDs, defaults and stored times set). It is safe to call many times on one store.
//
// It creates one test source (SourceName) and one item per card, so every card has
// its own (item_id, seq) pair. Card.ItemID is ignored and set by SeedCards; Seq
// defaults to 1 and OccurredAt defaults to a fixed time.
//
// To put a card in a project, pass slugs: projectSlugs[i] is the project slug for
// cards[i]. The project is created if it does not exist (name = slug). An empty or
// missing slug leaves Card.ProjectID as the caller set it.
//
// @created-by T013
func SeedCards(t testing.TB, s *store.Store, cards []store.Card, projectSlugs ...string) []store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: SourceName, Enabled: true})
	if err != nil {
		t.Fatalf("storetest: upsert source: %v", err)
	}
	projectIDs := map[string]int64{}
	out := make([]store.Card, 0, len(cards))
	for i, c := range cards {
		var projectID *int64
		if i < len(projectSlugs) && projectSlugs[i] != "" {
			slug := projectSlugs[i]
			id, ok := projectIDs[slug]
			if !ok {
				if id, err = s.UpsertProject(ctx, store.Project{Slug: slug, Name: slug}); err != nil {
					t.Fatalf("storetest: upsert project %q: %v", slug, err)
				}
				projectIDs[slug] = id
			}
			projectID = &id
		}
		occurred := c.OccurredAt
		if occurred.IsZero() {
			occurred = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("seed-%d", seedCounter.Add(1)), Kind: "note",
			ProjectID: projectID, OccurredAt: occurred,
		})
		if err != nil {
			t.Fatalf("storetest: create item %d: %v", i+1, err)
		}
		c.ItemID = itemID
		c.OccurredAt = occurred
		if c.Seq == 0 {
			c.Seq = 1
		}
		if projectID != nil {
			c.ProjectID = projectID
		}
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("storetest: create card %d: %v", i+1, err)
		}
		stored, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("storetest: read card %d: %v", i+1, err)
		}
		out = append(out, stored)
	}
	return out
}

// SeedProjectSpread seeds a store where the newest 100 cards belong to only a few
// projects, so a single 100-card page does not show every project.
//
// It creates cards for 12 projects (p01..p12). The newest 100 cards (by occurred_at)
// belong only to p01..p04 (25 each). Each of p05..p12 has two older cards. It also
// creates the project "empty" with no card. It returns the 12 sorted card project
// slugs and the 4 slugs of the newest cards.
//
// @created-by T001
func SeedProjectSpread(t testing.TB, s *store.Store) (all []string, newest []string) {
	t.Helper()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var cards []store.Card
	var slugs []string
	add := func(slug string, at time.Time) {
		cards = append(cards, store.Card{
			Type: "note", Title: fmt.Sprintf("%s card %d", slug, len(cards)+1),
			Summary: "spread summary", Importance: 1, OccurredAt: at,
		})
		slugs = append(slugs, slug)
	}
	for i := 5; i <= 12; i++ { // older cards: p05..p12, two each
		for j := 0; j < 2; j++ {
			add(fmt.Sprintf("p%02d", i), base.Add(time.Duration((i-5)*2+j)*time.Hour))
		}
	}
	for n := 0; n < 100; n++ { // newest 100 cards: p01..p04
		add(fmt.Sprintf("p%02d", n%4+1), base.Add(time.Duration(100+n)*time.Hour))
	}
	SeedCards(t, s, cards, slugs...)
	if _, err := s.UpsertProject(t.Context(), store.Project{Slug: "empty", Name: "empty"}); err != nil {
		t.Fatalf("storetest: upsert project %q: %v", "empty", err)
	}
	for i := 1; i <= 12; i++ {
		all = append(all, fmt.Sprintf("p%02d", i))
	}
	return all, []string{"p01", "p02", "p03", "p04"}
}
