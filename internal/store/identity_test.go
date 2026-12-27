package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

// identityOrigin is the instance id used by the identity tests.
const identityOrigin = "01J00000000000000000000AAA"

// uidGen returns a generator of unique, predictable uids.
func uidGen() func() string {
	n := 0
	return func() string {
		n++
		return fmt.Sprintf("01J000000000000000UID%05d", n)
	}
}

// openIdentityStore opens a fresh ReadWrite store with an instance identity.
//
// @created-by T008
func openIdentityStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite,
		WithInstance(identityOrigin, uidGen()))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// cardIdentity is the uid and origin columns of one card row.
type cardIdentity struct {
	uid, origin string
}

// readIdentities returns the identity of every card, in id order.
func readIdentities(ctx context.Context, t *testing.T, s *Store) []cardIdentity {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, `SELECT COALESCE(uid, ''), COALESCE(origin, '') FROM cards ORDER BY id`)
	if err != nil {
		t.Fatalf("read identities: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []cardIdentity
	for rows.Next() {
		var c cardIdentity
		if err := rows.Scan(&c.uid, &c.origin); err != nil {
			t.Fatalf("scan identity: %v", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("identities rows: %v", err)
	}
	return out
}

// checkOwnIdentities fails unless there are want cards and each has the own origin and a unique uid.
func checkOwnIdentities(ctx context.Context, t *testing.T, s *Store, want int) {
	t.Helper()
	ids := readIdentities(ctx, t, s)
	if len(ids) != want {
		t.Fatalf("cards = %d, want %d", len(ids), want)
	}
	seen := map[string]bool{}
	for i, c := range ids {
		if c.uid == "" || c.origin != identityOrigin {
			t.Errorf("card %d = %+v, want a uid and origin %s", i, c, identityOrigin)
		}
		if seen[c.uid] {
			t.Errorf("card %d repeats uid %q", i, c.uid)
		}
		seen[c.uid] = true
	}
}

// TestEnsureCardIdentityFillsOldCards checks that cards without identity get the own
// origin and a uid from the generator, that the count is returned, and that a second
// call changes nothing.
//
// @created-by T008
// @spec FR-004
func TestEnsureCardIdentityFillsOldCards(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: src, ExternalID: "old", Kind: "session", Title: "old", OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	// Cards made before the identity step have NULL uid and origin: insert them by SQL.
	for seq := range 3 {
		c := validCard(itemID)
		if err := execSQL(ctx, s,
			`INSERT INTO cards(item_id, seq, namespace, card_type, title, summary, keywords, atoms_json, importance, occurred_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			itemID, seq, c.Namespace, c.Type, fmt.Sprintf("old card %d", seq), c.Summary, c.Keywords, c.AtomsJSON,
			c.Importance, "2026-03-04T05:06:07.000Z"); err != nil {
			t.Fatalf("insert old card: %v", err)
		}
	}

	n, err := s.EnsureCardIdentity(ctx)
	if err != nil {
		t.Fatalf("EnsureCardIdentity: %v", err)
	}
	if n != 3 {
		t.Errorf("first call changed %d cards, want 3", n)
	}
	checkOwnIdentities(ctx, t, s, 3)
	before := readIdentities(ctx, t, s)

	n, err = s.EnsureCardIdentity(ctx)
	if err != nil {
		t.Fatalf("EnsureCardIdentity again: %v", err)
	}
	if n != 0 {
		t.Errorf("second call changed %d cards, want 0", n)
	}
	after := readIdentities(ctx, t, s)
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("card %d identity changed: %+v -> %+v", i, before[i], after[i])
		}
	}
}

// TestCreateCardSetsIdentity checks that a new card gets a uid and the own origin,
// and that Card scans carry UID, Origin and SyncHash.
//
// @created-by T008
// @spec FR-004
func TestCreateCardSetsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: src, ExternalID: "new", Kind: "session", Title: "new", OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	id, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	checkOwnIdentities(ctx, t, s, 1)

	if err := execSQL(ctx, s, `UPDATE cards SET sync_hash = 'abc123' WHERE id = ?`, id); err != nil {
		t.Fatalf("set sync_hash: %v", err)
	}
	got, err := s.GetCard(ctx, id)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if got.UID == "" || got.Origin != identityOrigin || got.SyncHash != "abc123" {
		t.Errorf("card = uid %q origin %q sync_hash %q, want a uid, %s and abc123",
			got.UID, got.Origin, got.SyncHash, identityOrigin)
	}
}

// TestApplyCardResultSetsIdentity checks that cards made from an LLM answer get identity.
//
// @created-by T008
// @spec FR-004
func TestApplyCardResultSetsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)
	src := seedQueueSource(ctx, t, s, "work")
	_, b := processingBatch(ctx, t, s, src, "id", nil)

	_, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b,
		Cards: []CardInput{answerCard("Quokka routing", ""), answerCard("Wombat caching", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	checkOwnIdentities(ctx, t, s, 2)
}

// TestRecordOutcomeSetsIdentity checks that outcome and decision cards get identity.
//
// @created-by T008
// @spec FR-004
func TestRecordOutcomeSetsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)

	if _, err := s.RecordOutcome(ctx, outcomeRecord("idproj", "a")); err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	checkOwnIdentities(ctx, t, s, 2)
}

// TestReplaceProfileCardsSetsIdentity checks that new profile cards get identity.
//
// @created-by T008
// @spec FR-004
func TestReplaceProfileCardsSetsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)
	src, err := s.UpsertSource(ctx, Source{Kind: "manual", Name: "profile", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	sections := []ProfileSection{
		{Title: "Who I am", Summary: "A Go developer in Warsaw.", Keywords: "developer, golang"},
		{Title: "How I work", Summary: "I prefer small commits.", Keywords: "workflow, tdd"},
	}
	loc := filepath.Join(t.TempDir(), "profile.md")
	if _, err := s.ReplaceProfileCards(ctx, src, loc, collectorBase, sections); err != nil {
		t.Fatalf("ReplaceProfileCards: %v", err)
	}
	checkOwnIdentities(ctx, t, s, 2)
}

// TestApplyReuseSetsIdentity checks that a reuse of a carded result leaves every card
// with the own origin and a uid.
//
// @created-by T008
// @spec FR-004
func TestApplyReuseSetsIdentity(t *testing.T) {
	ctx := t.Context()
	s := openIdentityStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "id-reuse", reuseTwin{status: "carded"})
	// A card of the earlier twin batch.
	old := validCard(b.ItemID)
	old.Seq = 7
	old.BatchID = &oldBatch
	if _, err := s.CreateCard(ctx, old); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}

	if err := s.ApplyReuse(ctx, b, Reuse{Status: "carded"}); err != nil {
		t.Fatalf("ApplyReuse: %v", err)
	}
	checkOwnIdentities(ctx, t, s, len(readIdentities(ctx, t, s)))
}

// TestWriterWithoutInstanceRefusesCard checks that a writer store without WithInstance
// refuses a card insert with ErrNoInstance.
//
// @created-by T008
// @spec FR-004
func TestWriterWithoutInstanceRefusesCard(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: src, ExternalID: "none", Kind: "session", Title: "none", OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}

	_, err = s.CreateCard(ctx, validCard(itemID))
	if !errors.Is(err, ErrNoInstance) {
		t.Fatalf("CreateCard error = %v, want ErrNoInstance", err)
	}
	if n := tableCount(ctx, t, s, "cards"); n != 0 {
		t.Errorf("cards = %d, want 0 after a refused insert", n)
	}
}

// foreignCardFixture is an own store with one own card and one foreign card.
type foreignCardFixture struct {
	s       *Store
	own     int64
	foreign int64
}

// newForeignCardFixture imports one card of the foreign instance (named "laptop")
// and creates one own card.
//
// @created-by T035
func newForeignCardFixture(t *testing.T) foreignCardFixture {
	t.Helper()
	ctx := t.Context()
	s := openImportStore(t)
	b := importBatch("foreign")
	b.Cards, b.Files = b.Cards[:1], b.Files[:1]
	if _, err := s.ApplyImport(ctx, b); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	var foreign int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM cards WHERE origin = ?`, foreignInstanceID).Scan(&foreign); err != nil {
		t.Fatalf("find foreign card: %v", err)
	}
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, err := s.CreateItem(ctx, Item{
		SourceID: src, ExternalID: "own-1", Kind: "session", Title: "own", OccurredAt: collectorBase,
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	own, err := s.CreateCard(ctx, validCard(itemID))
	if err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	return foreignCardFixture{s: s, own: own, foreign: foreign}
}

// wantForeignCard fails the test unless err is a refusal for the card of the
// foreign instance "laptop".
//
// @created-by T035
func wantForeignCard(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, ErrForeignCard) {
		t.Errorf("%s: error = %v, want ErrForeignCard", what, err)
		return
	}
	var fe *ForeignCardError
	if !errors.As(err, &fe) {
		t.Errorf("%s: error %v is not a *ForeignCardError", what, err)
		return
	}
	if fe.Origin != foreignInstanceID || fe.Name != "laptop" {
		t.Errorf("%s: ForeignCardError = {%q, %q}, want {%q, %q}",
			what, fe.Origin, fe.Name, foreignInstanceID, "laptop")
	}
}

// TestForeignCardWritesRefused checks that the own instance cannot change a card
// of another instance (research R5, FR-016, FR-019). Every case uses its own
// store, so an unguarded write in one case cannot hide another.
//
// @created-by T035
// @spec FR-016, FR-019
func TestForeignCardWritesRefused(t *testing.T) {
	t.Run("UpdateCard", func(t *testing.T) {
		for name, edit := range map[string]func(*Card){
			"text":       func(c *Card) { c.Summary = "changed here" },
			"pinned":     func(c *Card) { c.Pinned = true },
			"importance": func(c *Card) { c.Importance = 3 },
		} {
			t.Run(name, func(t *testing.T) {
				ctx := t.Context()
				f := newForeignCardFixture(t)
				c, err := f.s.GetCard(ctx, f.foreign)
				if err != nil {
					t.Fatalf("GetCard: %v", err)
				}
				edit(&c)
				wantForeignCard(t, "UpdateCard", f.s.UpdateCard(ctx, c))
			})
		}
	})

	t.Run("DeleteCard", func(t *testing.T) {
		f := newForeignCardFixture(t)
		wantForeignCard(t, "DeleteCard", f.s.DeleteCard(t.Context(), f.foreign))
	})

	t.Run("manual link, foreign as source", func(t *testing.T) {
		f := newForeignCardFixture(t)
		wantForeignCard(t, "link", f.s.UpsertCardLink(t.Context(),
			CardLink{SrcCardID: f.foreign, DstCardID: f.own, Origin: "manual"}))
	})

	t.Run("manual link, foreign as target", func(t *testing.T) {
		f := newForeignCardFixture(t)
		wantForeignCard(t, "link", f.s.UpsertCardLink(t.Context(),
			CardLink{SrcCardID: f.own, DstCardID: f.foreign, Origin: "manual"}))
	})

	t.Run("auto link allowed", func(t *testing.T) {
		f := newForeignCardFixture(t)
		if err := f.s.UpsertCardLink(t.Context(),
			CardLink{SrcCardID: f.own, DstCardID: f.foreign, Origin: "auto"}); err != nil {
			t.Errorf("auto link to a foreign card: %v", err)
		}
	})

	t.Run("BackfillProjects", func(t *testing.T) {
		ctx := t.Context()
		f := newForeignCardFixture(t)
		// Give the item of the foreign card a project, so the backfill would link the card.
		res, err := f.s.db.ExecContext(ctx,
			`INSERT INTO projects(slug, name, namespace) VALUES ('bf', 'Backfill', 'personal')`)
		if err != nil {
			t.Fatalf("insert project: %v", err)
		}
		pid, _ := res.LastInsertId()
		if _, err := f.s.db.ExecContext(ctx, `UPDATE cards SET project_id = NULL WHERE id = ?`, f.foreign); err != nil {
			t.Fatalf("clear card project: %v", err)
		}
		if _, err := f.s.db.ExecContext(ctx,
			`UPDATE items SET project_id = ? WHERE id = (SELECT item_id FROM cards WHERE id = ?)`,
			pid, f.foreign); err != nil {
			t.Fatalf("set item project: %v", err)
		}
		if _, err := f.s.BackfillProjects(ctx, BackfillOptions{}); err != nil {
			t.Fatalf("BackfillProjects: %v", err)
		}
		var got *int64
		if err := f.s.db.QueryRowContext(ctx, `SELECT project_id FROM cards WHERE id = ?`, f.foreign).Scan(&got); err != nil {
			t.Fatalf("read project_id: %v", err)
		}
		if got != nil {
			t.Errorf("foreign card project_id = %d, want NULL", *got)
		}
	})
}
