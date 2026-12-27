package store_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// day returns a UTC time on the given day of January 2026 at noon.
func day(d int) time.Time { return time.Date(2026, 1, d, 12, 0, 0, 0, time.UTC) }

// mcpCard builds a card for the read tests.
func mcpCard(title string, at time.Time) store.Card {
	return store.Card{
		Namespace: "personal", Type: "note", Title: title, Summary: title + " summary",
		AtomsJSON: "[]", Importance: 2, OccurredAt: at,
	}
}

// newStore opens a fresh ReadWrite store in a temp directory.
//
// The arch rules forbid internal/store tests to import internal/store/storetest,
// so this file keeps its own small helpers.
func newStore(t testing.TB) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// seedCards creates one item per card (and the projects named in slugs) and
// returns the cards as the store reads them back. slugs[i] is the project of cards[i].
func seedCards(t testing.TB, s *store.Store, cards []store.Card, slugs ...string) []store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "mcpread-seed", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	out := make([]store.Card, 0, len(cards))
	for i, c := range cards {
		if i < len(slugs) && slugs[i] != "" {
			pid, err := s.UpsertProject(ctx, store.Project{Slug: slugs[i], Name: slugs[i]})
			if err != nil {
				t.Fatalf("UpsertProject: %v", err)
			}
			c.ProjectID = &pid
		}
		itemID, err := s.CreateItem(ctx, store.Item{
			SourceID: sourceID, ExternalID: fmt.Sprintf("seed-%s-%d", t.Name(), i), Kind: "note",
			ProjectID: c.ProjectID, OccurredAt: c.OccurredAt,
		})
		if err != nil {
			t.Fatalf("CreateItem: %v", err)
		}
		c.ItemID, c.Seq = itemID, 1
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
		got, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard: %v", err)
		}
		out = append(out, got)
	}
	return out
}

// titles returns the titles of the rows, in order.
func titles(rows []store.ShortCardRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return out
}

// TestRecentCards checks order, namespace, project filter and the inclusive since bound.
//
// @created-by T004
// @spec FR-001
func TestRecentCards(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	other := mcpCard("other-ns", day(9))
	other.Namespace = "work"
	seedCards(t, s, []store.Card{
		mcpCard("old", day(1)),
		mcpCard("edge", day(5)),
		mcpCard("tie-a", day(7)),
		mcpCard("tie-b", day(7)),
		mcpCard("newest", day(8)),
		other,
	}, "alpha", "alpha", "beta", "alpha", "beta", "alpha")

	t.Run("newest first, since inclusive, namespace filter", func(t *testing.T) {
		got, err := s.RecentCards(ctx, "personal", "", "", day(5), 10)
		if err != nil {
			t.Fatalf("RecentCards: %v", err)
		}
		want := []string{"newest", "tie-b", "tie-a", "edge"} // ties: id DESC
		if !slices.Equal(titles(got), want) {
			t.Fatalf("titles = %v, want %v", titles(got), want)
		}
		if got[0].Project != "beta" || got[0].Summary != "newest summary" || got[0].Type != "note" {
			t.Errorf("row 0 = %+v", got[0])
		}
	})
	t.Run("project filter", func(t *testing.T) {
		got, err := s.RecentCards(ctx, "personal", "", "beta", day(1), 10)
		if err != nil {
			t.Fatalf("RecentCards: %v", err)
		}
		if want := []string{"newest", "tie-a"}; !slices.Equal(titles(got), want) {
			t.Errorf("titles = %v, want %v", titles(got), want)
		}
	})
	t.Run("unknown project is empty without error", func(t *testing.T) {
		got, err := s.RecentCards(ctx, "personal", "", "nope", day(1), 10)
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want empty, nil", got, err)
		}
	})
	t.Run("limit", func(t *testing.T) {
		got, err := s.RecentCards(ctx, "personal", "", "", day(1), 2)
		if err != nil {
			t.Fatalf("RecentCards: %v", err)
		}
		if want := []string{"newest", "tie-b"}; !slices.Equal(titles(got), want) {
			t.Errorf("titles = %v, want %v", titles(got), want)
		}
	})
}

// TestShortCardsByID checks that the order of ids is kept and missing ids are skipped.
//
// @created-by T004
// @spec FR-001
func TestShortCardsByID(t *testing.T) {
	s := newStore(t)
	cards := seedCards(t, s, []store.Card{
		mcpCard("a", day(1)), mcpCard("b", day(2)), mcpCard("c", day(3)),
	}, "alpha", "")

	got, err := s.ShortCardsByID(t.Context(), "", []int64{cards[2].ID, 9999, cards[0].ID, cards[1].ID})
	if err != nil {
		t.Fatalf("ShortCardsByID: %v", err)
	}
	if want := []string{"c", "a", "b"}; !slices.Equal(titles(got), want) {
		t.Fatalf("titles = %v, want %v", titles(got), want)
	}
	if got[1].Project != "alpha" {
		t.Errorf("project of a = %q, want alpha", got[1].Project)
	}
	if got[0].Project != "" {
		t.Errorf("project of c = %q, want empty", got[0].Project)
	}
	empty, err := s.ShortCardsByID(t.Context(), "", nil)
	if err != nil || len(empty) != 0 {
		t.Errorf("nil ids: got %v, %v; want empty, nil", empty, err)
	}
}

// seedDetail builds a card with an entity, links in both directions and a source.
func seedDetail(t *testing.T, s *store.Store) store.Card {
	t.Helper()
	ctx := t.Context()
	sourceID, err := s.UpsertSource(ctx, store.Source{Kind: "manual", Name: "detail-src", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	itemID, err := s.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: "sess-1", Kind: "session", Title: "Session title",
		URL: "/tmp/sess-1.jsonl", OccurredAt: day(1),
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	pid, err := s.UpsertProject(ctx, store.Project{Slug: "alpha", Name: "alpha"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	mk := func(seq int, title string, at time.Time, project *int64) store.Card {
		c := mcpCard(title, at)
		c.ItemID, c.Seq, c.ProjectID = itemID, seq, project
		id, err := s.CreateCard(ctx, c)
		if err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
		got, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard: %v", err)
		}
		return got
	}
	main := mk(0, "main", day(1), &pid)
	eid, err := s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "sqlite", DisplayName: "SQLite"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	if err := s.LinkCardEntity(ctx, main.ID, eid); err != nil {
		t.Fatalf("LinkCardEntity: %v", err)
	}
	// rel1..rel4 are linked main -> rel (outgoing); rel5..rel7 rel -> main (incoming).
	weights := []float64{0.9, 0.5, 0.5, 0.1, 0.8, 0.7, 0.2}
	for i, w := range weights {
		n := i + 1
		rel := mk(n, fmt.Sprintf("rel%d", n), day(n), nil)
		l := store.CardLink{SrcCardID: main.ID, DstCardID: rel.ID, Weight: w}
		if n >= 5 {
			l = store.CardLink{SrcCardID: rel.ID, DstCardID: main.ID, Weight: w}
		}
		if err := s.UpsertCardLink(ctx, l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}
	return main
}

// TestCardDetail checks project, entities, related cards and the source reference.
//
// @created-by T004
// @spec FR-002
func TestCardDetail(t *testing.T) {
	s := newStore(t)
	main := seedDetail(t, s)

	d, err := s.CardDetail(t.Context(), "", main.ID, 5)
	if err != nil {
		t.Fatalf("CardDetail: %v", err)
	}
	if d.Card.ID != main.ID || d.Card.Title != "main" {
		t.Errorf("card = %+v", d.Card)
	}
	if d.Project != "alpha" {
		t.Errorf("project = %q, want alpha", d.Project)
	}
	if len(d.Entities) != 1 || d.Entities[0].Kind != "tech" || d.Entities[0].DisplayName != "SQLite" {
		t.Errorf("entities = %+v", d.Entities)
	}
	// weight desc (0.9, 0.8, 0.7, 0.5, 0.5), then date desc: rel3 (day 3) before rel2 (day 2).
	if want := []string{"rel1", "rel5", "rel6", "rel3", "rel2"}; !slices.Equal(titles(d.Related), want) {
		t.Errorf("related = %v, want %v", titles(d.Related), want)
	}
	wantSrc := store.SourceRef{
		SourceName: "detail-src", RecordKind: "session", RecordID: "sess-1",
		RecordTitle: "Session title", Location: "/tmp/sess-1.jsonl",
	}
	if d.Source != wantSrc {
		t.Errorf("source = %+v, want %+v", d.Source, wantSrc)
	}
}

// originInstanceID is the instance id of the foreign instance "cloudpc" in the origin tests.
// It is a valid ULID (26 Crockford base32 characters).
const originInstanceID = "01J000000000000000000000C9"

// importForeignCard imports one card of the foreign instance "cloudpc" and returns
// its card id.
//
// @created-by T039
func importForeignCard(t testing.TB, s *store.Store) int64 {
	t.Helper()
	ctx := t.Context()
	const uid, rel = "01K0000000000000000000T039", "cards/foreign.md"
	batch := store.ImportBatch{
		Instance: store.ImportInstance{ID: originInstanceID, Name: "cloudpc", Folder: "cloudpc--" + originInstanceID},
		Cards: []store.ImportCard{{
			UID: uid, OccurredAt: day(2), Type: "note", Namespace: "personal",
			Title: "foreign card", Summary: "foreign summary", AtomsJSON: "[]", Importance: 2,
			Hash: "hash-t039", RelPath: rel,
		}},
		Files: []store.SyncFile{{InstanceID: originInstanceID, RelPath: rel, Size: 10, MTime: day(2), Hash: "hash-t039", UID: uid}},
	}
	if _, err := s.ApplyImport(ctx, batch); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	cards, _, err := s.CardPage(ctx, store.CardPageQuery{Limit: 100})
	if err != nil {
		t.Fatalf("CardPage: %v", err)
	}
	for _, c := range cards {
		if c.Title == "foreign card" {
			return c.ID
		}
	}
	t.Fatal("imported foreign card not found")
	return 0
}

// TestCardDetailOrigin checks that the detail names the instance that owns the card:
// the id, the name from sync_instances and own (FR-017).
//
// @created-by T039
// @spec FR-017
func TestCardDetailOrigin(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	own := seedCards(t, s, []store.Card{mcpCard("own", day(1))})[0]
	foreign := importForeignCard(t, s)

	t.Run("foreign card", func(t *testing.T) {
		d, err := s.CardDetail(ctx, "", foreign, 5)
		if err != nil {
			t.Fatalf("CardDetail: %v", err)
		}
		if want := (store.CardOrigin{ID: originInstanceID, Name: "cloudpc", Own: false}); d.Origin != want {
			t.Errorf("origin = %+v, want %+v", d.Origin, want)
		}
	})
	t.Run("own card", func(t *testing.T) {
		d, err := s.CardDetail(ctx, "", own.ID, 5)
		if err != nil {
			t.Fatalf("CardDetail: %v", err)
		}
		if d.Origin.ID != storetest.InstanceID || !d.Origin.Own {
			t.Errorf("origin = %+v, want id %q and own", d.Origin, storetest.InstanceID)
		}
	})
}

// TestCardDetailEmptyProject checks that a card without a project has an empty slug.
//
// @created-by T004
// @spec FR-002
func TestCardDetailEmptyProject(t *testing.T) {
	s := newStore(t)
	c := seedCards(t, s, []store.Card{mcpCard("solo", day(1))})[0]
	d, err := s.CardDetail(t.Context(), "", c.ID, 5)
	if err != nil {
		t.Fatalf("CardDetail: %v", err)
	}
	if d.Project != "" || len(d.Related) != 0 || len(d.Entities) != 0 {
		t.Errorf("detail = %+v, want empty project, related and entities", d)
	}
}

// TestCardDetailNotFound checks ErrNotFound for an unknown id.
//
// @created-by T004
// @spec FR-002
func TestCardDetailNotFound(t *testing.T) {
	s := newStore(t)
	_, err := s.CardDetail(t.Context(), "", 424242, 5)
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// TestActiveProjects checks the window, the limits, the order and the latest cards.
//
// @created-by T004
// @spec FR-003
func TestActiveProjects(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	other := mcpCard("other-ns", day(20))
	other.Namespace = "work"
	seedCards(t, s, []store.Card{
		mcpCard("a-old", day(1)), // before the window
		mcpCard("a1", day(10)),
		mcpCard("a2", day(11)),
		mcpCard("a3", day(12)),
		mcpCard("a4", day(13)),
		mcpCard("b1", day(15)),
		mcpCard("noproject", day(18)),
		other,
	}, "alpha", "alpha", "alpha", "alpha", "alpha", "beta", "", "gamma")

	got, err := s.ActiveProjects(ctx, "personal", "", day(5), 10, 3)
	if err != nil {
		t.Fatalf("ActiveProjects: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("projects = %+v, want 2 (beta, alpha)", got)
	}
	if got[0].Slug != "beta" || got[1].Slug != "alpha" {
		t.Fatalf("order = %s, %s; want beta, alpha", got[0].Slug, got[1].Slug)
	}
	a := got[1]
	if a.Cards != 4 {
		t.Errorf("alpha cards = %d, want 4 (window only)", a.Cards)
	}
	if !a.LastAt.Equal(day(13)) {
		t.Errorf("alpha LastAt = %v, want %v", a.LastAt, day(13))
	}
	if want := []string{"a4", "a3", "a2"}; !slices.Equal(titles(a.Latest), want) {
		t.Errorf("alpha latest = %v, want %v", titles(a.Latest), want)
	}
	if a.Name != "alpha" {
		t.Errorf("alpha name = %q", a.Name)
	}

	one, err := s.ActiveProjects(ctx, "personal", "", day(5), 1, 3)
	if err != nil || len(one) != 1 || one[0].Slug != "beta" {
		t.Errorf("maxProjects 1: got %+v, %v; want only beta", one, err)
	}
}

// TestMCPReadsOnReadOnlyStore checks that all four queries work on a ReadOnly store.
//
// @created-by T004
// @spec NFR-001
func TestMCPReadsOnReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	cards := seedCards(t, rw, []store.Card{mcpCard("ro", day(3))}, "alpha")
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := store.Open(ctx, path, store.ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	recent, err := ro.RecentCards(ctx, "personal", "", "", day(1), 5)
	if err != nil || len(recent) != 1 {
		t.Errorf("RecentCards: %v, %v; want 1 row", recent, err)
	}
	short, err := ro.ShortCardsByID(ctx, "", []int64{cards[0].ID})
	if err != nil || len(short) != 1 {
		t.Errorf("ShortCardsByID: %v, %v; want 1 row", short, err)
	}
	if _, err := ro.CardDetail(ctx, "", cards[0].ID, 5); err != nil {
		t.Errorf("CardDetail: %v", err)
	}
	active, err := ro.ActiveProjects(ctx, "personal", "", day(1), 10, 3)
	if err != nil || len(active) != 1 {
		t.Errorf("ActiveProjects: %v, %v; want 1 project", active, err)
	}
}
