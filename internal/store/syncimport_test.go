package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// foreignInstanceID is the instance id of the foreign instance B in these tests.
// It is a valid ULID (26 Crockford base32 characters).
const foreignInstanceID = "01J000000000000000000000B1"

// otherForeignInstanceID is a second foreign instance C.
const otherForeignInstanceID = "01J000000000000000000000C1"

// importUID returns the valid ULID of the n-th imported test card (n < 10000).
func importUID(n int) string { return fmt.Sprintf("01K0000000000000000000%04d", n) }

// openImportStore opens an own store whose clock moves one second on every call,
// so every row write changes updated_at.
func openImportStore(t *testing.T) *Store {
	t.Helper()
	base := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	var ticks int
	clock := func() time.Time {
		ticks++
		return base.Add(time.Duration(ticks) * time.Second)
	}
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance(), WithClock(clock))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// importCard builds the n-th card of a batch. The title holds the word
// "<word>n" so a search finds exactly this card.
func importCard(n int, word string) ImportCard {
	return ImportCard{
		UID:        importUID(n),
		OccurredAt: time.Date(2026, 2, n, 9, 30, 0, 0, time.UTC),
		Type:       "decision",
		Namespace:  "personal",
		Title:      fmt.Sprintf("%s%d title", word, n),
		Summary:    fmt.Sprintf("Summary of card %d", n),
		Keywords:   "sync import",
		Questions:  "why sync",
		AtomsJSON:  `[{"text":"atom"}]`,
		AtomsText:  "atom",
		Importance: 2,
		Project:    &ImportProject{Slug: "scribe", Name: "Scribe"},
		Entities:   []ImportEntity{{Kind: "tech", Name: "Go"}},
		Hash:       fmt.Sprintf("hash-%d-v1", n),
		RelPath:    fmt.Sprintf("cards/scribe/%s.md", importUID(n)),
	}
}

// importBatch builds a batch of three cards of instance B with one file each.
func importBatch(word string) ImportBatch {
	b := ImportBatch{Instance: ImportInstance{ID: foreignInstanceID, Name: "laptop", Folder: "laptop--" + foreignInstanceID}}
	for n := 1; n <= 3; n++ {
		c := importCard(n, word)
		c.Entities = append(c.Entities, ImportEntity{Kind: "topic", Name: fmt.Sprintf("Topic %d", n)})
		b.Cards = append(b.Cards, c)
		b.Files = append(b.Files, SyncFile{
			InstanceID: foreignInstanceID,
			RelPath:    c.RelPath,
			Size:       int64(100 + n),
			MTime:      time.Date(2026, 3, 1, 8, n, 0, 0, time.UTC),
			Hash:       c.Hash,
			UID:        c.UID,
		})
	}
	return b
}

// dumpQuery writes every row of one query to sb, one line per row.
func dumpQuery(t *testing.T, s *Store, sb *strings.Builder, q string) {
	t.Helper()
	rows, err := s.db.QueryContext(t.Context(), q)
	if err != nil {
		t.Fatalf("dump %q: %v", q, err)
	}
	defer func() { _ = rows.Close() }()
	cols, _ := rows.Columns()
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("dump scan: %v", err)
		}
		fmt.Fprintln(sb, vals...)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("dump rows: %v", err)
	}
}

// dumpImportRows returns every row of the tables that an import must not change on a
// repeat, as one string. A new updated_at or a new row changes the string.
func dumpImportRows(t *testing.T, s *Store) string {
	t.Helper()
	var sb strings.Builder
	for _, q := range []string{
		`SELECT id, item_id, uid, origin, sync_hash, title, summary, updated_at FROM cards ORDER BY id`,
		`SELECT id, source_id, external_id, kind, updated_at FROM items ORDER BY id`,
		`SELECT card_id, entity_id FROM card_entities ORDER BY card_id, entity_id`,
		`SELECT id, kind, name FROM entities ORDER BY id`,
		`SELECT src_card_id, dst_card_id, relation, origin FROM card_links ORDER BY 1, 2, 3`,
	} {
		dumpQuery(t, s, &sb, q)
	}
	return sb.String()
}

// TestApplyImportCreatesCards checks the first import of three foreign cards
// (research R9, FR-010, FR-012).
//
// @created-by T021
// @spec FR-006, FR-010, FR-012
func TestApplyImportCreatesCards(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)

	rep, err := s.ApplyImport(ctx, importBatch("alpha"))
	if err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if want := (ImportReport{Created: 3}); rep != want {
		t.Errorf("report = %+v, want %+v", rep, want)
	}

	name := "sync:" + foreignInstanceID
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'brain_sync' AND name = ?`, name); n != 1 {
		t.Errorf("brain_sync sources named %q = %d, want 1", name, n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'brain_sync'`); n != 1 {
		t.Errorf("brain_sync sources = %d, want 1", n)
	}
	for i := 1; i <= 3; i++ {
		uid := importUID(i)
		if n := countRows(t, s, `SELECT COUNT(*) FROM items i JOIN sources s ON s.id = i.source_id
			WHERE s.name = ? AND i.kind = 'card' AND i.external_id = ?`, name, uid); n != 1 {
			t.Errorf("items for uid %s = %d, want 1", uid, n)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM cards
			WHERE uid = ? AND origin = ? AND sync_hash = ? AND title = ? AND importance = 2`,
			uid, foreignInstanceID, fmt.Sprintf("hash-%d-v1", i), fmt.Sprintf("alpha%d title", i)); n != 1 {
			t.Errorf("card %s is missing or has wrong fields", uid)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 3 {
		t.Errorf("cards = %d, want 3", n)
	}

	// The project is found or created by slug.
	if n := countRows(t, s, `SELECT COUNT(*) FROM projects WHERE slug = 'scribe' AND name = 'Scribe'`); n != 1 {
		t.Errorf("projects scribe = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards c JOIN projects p ON p.id = c.project_id WHERE p.slug = 'scribe'`); n != 3 {
		t.Errorf("cards in project scribe = %d, want 3", n)
	}

	// The entity "Go" is shared by (kind, normalized name); each card has two entities.
	if n := countRows(t, s, `SELECT COUNT(*) FROM entities WHERE kind = 'tech' AND name = 'go'`); n != 1 {
		t.Errorf("entity tech/go = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM entities WHERE kind = 'topic'`); n != 3 {
		t.Errorf("topic entities = %d, want 3", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_entities`); n != 6 {
		t.Errorf("card_entities = %d, want 6", n)
	}

	// The cards are found by search.
	for i := 1; i <= 3; i++ {
		got, err := s.SearchCandidates(ctx, CandidateQuery{Match: fmt.Sprintf("alpha%d", i), Limit: 5})
		if err != nil {
			t.Fatalf("SearchCandidates: %v", err)
		}
		if len(got) != 1 || got[0].Title != fmt.Sprintf("alpha%d title", i) {
			t.Errorf("search alpha%d = %+v, want the one imported card", i, got)
		}
	}

	// FR-010: the import writes no segment and no LLM call.
	if n := countRows(t, s, `SELECT COUNT(*) FROM segments`); n != 0 {
		t.Errorf("segments = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM llm_calls`); n != 0 {
		t.Errorf("llm_calls = %d, want 0", n)
	}
}

// TestApplyImportRepeatIsUnchanged checks that a second apply of the same batch
// reports Unchanged and changes no row (FR-011).
//
// @created-by T021
// @spec FR-011
func TestApplyImportRepeatIsUnchanged(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	batch := importBatch("alpha")
	if _, err := s.ApplyImport(ctx, batch); err != nil {
		t.Fatalf("first ApplyImport: %v", err)
	}
	before := dumpImportRows(t, s)
	if before == "" {
		t.Fatal("dump is empty: the first import wrote nothing")
	}

	rep, err := s.ApplyImport(ctx, batch)
	if err != nil {
		t.Fatalf("second ApplyImport: %v", err)
	}
	if want := (ImportReport{Unchanged: 3}); rep != want {
		t.Errorf("report = %+v, want %+v", rep, want)
	}
	if after := dumpImportRows(t, s); after != before {
		t.Errorf("rows changed on a repeat:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestApplyImportChangedHashUpdatesInPlace checks that a new hash updates the
// card with the same local id and uid, and leaves the other cards alone.
//
// @created-by T021
// @spec FR-011, FR-012
func TestApplyImportChangedHashUpdatesInPlace(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	batch := importBatch("alpha")
	if _, err := s.ApplyImport(ctx, batch); err != nil {
		t.Fatalf("first ApplyImport: %v", err)
	}
	var idBefore int64
	if err := s.db.QueryRowContext(ctx, `SELECT id FROM cards WHERE uid = ?`, importUID(2)).Scan(&idBefore); err != nil {
		t.Fatalf("card id: %v", err)
	}

	batch.Cards[1].Hash = "hash-2-v2"
	batch.Cards[1].Title = "bravo2 title"
	batch.Cards[1].Summary = "New summary"
	batch.Cards[1].Entities = []ImportEntity{{Kind: "tech", Name: "SQLite"}}
	rep, err := s.ApplyImport(ctx, batch)
	if err != nil {
		t.Fatalf("second ApplyImport: %v", err)
	}
	if want := (ImportReport{Updated: 1, Unchanged: 2}); rep != want {
		t.Errorf("report = %+v, want %+v", rep, want)
	}

	var (
		id          int64
		uid, origin string
		hash, title string
	)
	if err := s.db.QueryRowContext(ctx, `SELECT id, uid, origin, sync_hash, title FROM cards WHERE uid = ?`, importUID(2)).
		Scan(&id, &uid, &origin, &hash, &title); err != nil {
		t.Fatalf("card row: %v", err)
	}
	if id != idBefore || uid != importUID(2) || origin != foreignInstanceID {
		t.Errorf("identity changed: id %d -> %d, uid %q, origin %q", idBefore, id, uid, origin)
	}
	if hash != "hash-2-v2" || title != "bravo2 title" {
		t.Errorf("hash = %q, title = %q; want the new values", hash, title)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 3 {
		t.Errorf("cards = %d, want 3", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM items`); n != 3 {
		t.Errorf("items = %d, want 3", n)
	}

	// The card entities are replaced, not added to.
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_entities WHERE card_id = ?`, idBefore); n != 1 {
		t.Errorf("entities of the updated card = %d, want 1", n)
	}
	// The search index follows the update.
	if got, err := s.SearchCandidates(ctx, CandidateQuery{Match: "bravo2", Limit: 5}); err != nil || len(got) != 1 {
		t.Errorf("search bravo2 = %+v, %v; want 1 card", got, err)
	}
	if got, err := s.SearchCandidates(ctx, CandidateQuery{Match: "alpha2", Limit: 5}); err != nil || len(got) != 0 {
		t.Errorf("search alpha2 = %+v, %v; want no card", got, err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM segments`) + countRows(t, s, `SELECT COUNT(*) FROM llm_calls`); n != 0 {
		t.Errorf("segments and llm_calls = %d, want 0", n)
	}
}

// TestApplyImportRefusesOwnOrigin checks that a batch with the own instance id
// writes nothing and reports every card as refused.
//
// @created-by T021
// @spec FR-005, FR-006
func TestApplyImportRefusesOwnOrigin(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	batch := importBatch("alpha")
	batch.Instance.ID = testInstanceID
	for i := range batch.Files {
		batch.Files[i].InstanceID = testInstanceID
	}

	rep, err := s.ApplyImport(ctx, batch)
	if err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if want := (ImportReport{Refused: 3}); rep != want {
		t.Errorf("report = %+v, want %+v", rep, want)
	}
	for _, table := range []string{"cards", "items", "sync_files", "sync_instances"} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s rows = %d, want 0", table, n)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sources WHERE kind = 'brain_sync'`); n != 0 {
		t.Errorf("brain_sync sources = %d, want 0", n)
	}
}

// TestApplyImportWritesSyncFiles checks the sync_files rows and
// SyncFileStates, including the isolation between two instances.
//
// @created-by T021
// @spec FR-011
func TestApplyImportWritesSyncFiles(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	batch := importBatch("alpha")
	if _, err := s.ApplyImport(ctx, batch); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}

	states, err := s.SyncFileStates(ctx, foreignInstanceID)
	if err != nil {
		t.Fatalf("SyncFileStates: %v", err)
	}
	if len(states) != 3 {
		t.Fatalf("states = %d, want 3: %+v", len(states), states)
	}
	for _, f := range batch.Files {
		got, ok := states[f.RelPath]
		if !ok {
			t.Errorf("no state for %s", f.RelPath)
			continue
		}
		if got.InstanceID != f.InstanceID || got.RelPath != f.RelPath || got.Size != f.Size ||
			!got.MTime.Equal(f.MTime) || got.Hash != f.Hash || got.UID != f.UID {
			t.Errorf("state %s = %+v, want %+v", f.RelPath, got, f)
		}
	}
	// The import records the instance for display names.
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_instances WHERE id = ? AND name = 'laptop' AND folder = ?`,
		foreignInstanceID, "laptop--"+foreignInstanceID); n != 1 {
		t.Errorf("sync_instances row for %s = %d, want 1", foreignInstanceID, n)
	}

	// A file with a new size, time and hash replaces the state row.
	changed := batch.Files[0]
	changed.Size, changed.MTime, changed.Hash = 999, changed.MTime.Add(time.Hour), "file-hash-2"
	if _, err := s.ApplyImport(ctx, ImportBatch{Instance: batch.Instance, Files: []SyncFile{changed}}); err != nil {
		t.Fatalf("ApplyImport files only: %v", err)
	}
	states, err = s.SyncFileStates(ctx, foreignInstanceID)
	if err != nil {
		t.Fatalf("SyncFileStates: %v", err)
	}
	if got := states[changed.RelPath]; got.Size != 999 || got.Hash != "file-hash-2" || !got.MTime.Equal(changed.MTime) {
		t.Errorf("replaced state = %+v, want size 999, hash file-hash-2", got)
	}
	if len(states) != 3 {
		t.Errorf("states after replace = %d, want 3", len(states))
	}

	// Another instance has its own, empty state.
	other, err := s.SyncFileStates(ctx, otherForeignInstanceID)
	if err != nil {
		t.Fatalf("SyncFileStates other: %v", err)
	}
	if len(other) != 0 {
		t.Errorf("states of another instance = %+v, want none", other)
	}
}

// TestApplyImportSkipsInvalidCards checks that one invalid card does not stop
// the import: the valid cards are written, the invalid ones are counted, and
// their files get no state row so that they are read again.
//
// @created-by T033
// @spec FR-015
func TestApplyImportSkipsInvalidCards(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	batch := importBatch("alpha")
	batch.Cards[0].Type = "Type From A Newer Version"
	batch.Cards[1].OccurredAt = time.Time{}

	rep, err := s.ApplyImport(ctx, batch)
	if err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if rep.Created != 1 || rep.Invalid != 2 || rep.Updated != 0 {
		t.Errorf("report = %+v, want created 1 and invalid 2", rep)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE origin = ?`, foreignInstanceID); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
	states, err := s.SyncFileStates(ctx, foreignInstanceID)
	if err != nil {
		t.Fatalf("SyncFileStates: %v", err)
	}
	if len(states) != 1 {
		t.Fatalf("states = %+v, want only the valid card", states)
	}
	if _, ok := states[batch.Cards[2].RelPath]; !ok {
		t.Errorf("no state row for the valid card: %+v", states)
	}
}

func TestValidCardType(t *testing.T) {
	if !ValidCardType("decision") || ValidCardType("") || ValidCardType("Nope!") {
		t.Error("ValidCardType gives a wrong answer")
	}
}

// tombstoneBatch builds a batch of instance B that holds only the given tombstones.
func tombstoneBatch(uids ...string) ImportBatch {
	b := ImportBatch{Instance: ImportInstance{ID: foreignInstanceID, Name: "laptop", Folder: "laptop--" + foreignInstanceID}}
	for _, uid := range uids {
		b.Tombstones = append(b.Tombstones, ImportTombstone{
			Origin: foreignInstanceID, UID: uid, DeletedAt: time.Date(2026, 3, 2, 12, 0, 0, 0, time.UTC),
		})
	}
	return b
}

// TestApplyImportTombstoneDeletesCard checks that a tombstone deletes the
// foreign card with its links, entities and file row, and records the pair in
// sync_tombstones (research R8, FR-018, SC-008).
//
// @created-by T036
// @spec FR-018
func TestApplyImportTombstoneDeletesCard(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	const linksOf1 = `SELECT COUNT(*) FROM card_links WHERE src_card_id = (SELECT id FROM cards WHERE uid = ?)
		OR dst_card_id = (SELECT id FROM cards WHERE uid = ?)`
	if n := countRows(t, s, linksOf1, importUID(1), importUID(1)); n == 0 {
		t.Fatal("the test needs links of card 1: the cards share an entity, so there must be automatic links")
	}

	rep, err := s.ApplyImport(ctx, tombstoneBatch(importUID(1)))
	if err != nil {
		t.Fatalf("ApplyImport with a tombstone: %v", err)
	}

	if rep.Deleted != 1 {
		t.Errorf("report Deleted = %d, want 1", rep.Deleted)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE uid = ?`, importUID(1)); n != 0 {
		t.Errorf("cards with the tombstoned uid = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 2 {
		t.Errorf("cards = %d, want the 2 other cards", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_links WHERE src_card_id NOT IN (SELECT id FROM cards)
		OR dst_card_id NOT IN (SELECT id FROM cards)`); n != 0 {
		t.Errorf("dangling links = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_files WHERE instance_id = ? AND uid = ?`,
		foreignInstanceID, importUID(1)); n != 0 {
		t.Errorf("sync_files rows of the deleted card = %d, want 0", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_tombstones WHERE origin = ? AND uid = ?`,
		foreignInstanceID, importUID(1)); n != 1 {
		t.Errorf("sync_tombstones rows = %d, want 1", n)
	}
	got, err := s.SearchCandidates(ctx, CandidateQuery{Match: "alpha1", Limit: 5})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("search finds the deleted card: %+v", got)
	}
}

// TestApplyImportTombstoneBlocksLateNote checks that a later batch with the
// old note does not bring the deleted card back (FR-018, SC-008).
//
// @created-by T036
// @spec FR-018
func TestApplyImportTombstoneBlocksLateNote(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if _, err := s.ApplyImport(ctx, tombstoneBatch(importUID(2))); err != nil {
		t.Fatalf("ApplyImport with a tombstone: %v", err)
	}

	// The old note arrives again with a new hash, as a late copy would.
	late := importBatch("alpha")
	late.Cards = late.Cards[1:2]
	late.Cards[0].Hash = "hash-2-late"
	late.Files = nil
	rep, err := s.ApplyImport(ctx, late)
	if err != nil {
		t.Fatalf("ApplyImport with the late note: %v", err)
	}
	if rep.Created != 0 || rep.Updated != 0 || rep.Blocked != 1 || rep.Unchanged != 0 {
		t.Errorf("report = %+v, want no created, no updated and 1 blocked card", rep)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE uid = ?`, importUID(2)); n != 0 {
		t.Errorf("the deleted card is back: %d rows", n)
	}
}

// TestApplyImportIgnoresTombstoneOfAnotherOrigin checks that a batch of
// instance B never deletes an own card or a card of a third instance (FR-018).
//
// @spec FR-018
func TestApplyImportIgnoresTombstoneOfAnotherOrigin(t *testing.T) {
	ctx := t.Context()
	fx := newForeignCardFixture(t)
	s := fx.s
	var ownUID string
	if err := s.db.QueryRowContext(ctx, `SELECT uid FROM cards WHERE id = ?`, fx.own).Scan(&ownUID); err != nil {
		t.Fatalf("own uid: %v", err)
	}
	third := importBatch("third")
	third.Instance = ImportInstance{ID: otherForeignInstanceID, Name: "tablet", Folder: "tablet--" + otherForeignInstanceID}
	third.Cards, third.Files = third.Cards[1:2], nil
	third.Cards[0].UID = importUID(50)
	if _, err := s.ApplyImport(ctx, third); err != nil {
		t.Fatalf("ApplyImport third: %v", err)
	}

	bad := tombstoneBatch(ownUID, importUID(50))
	bad.Tombstones[0].Origin = testInstanceID
	bad.Tombstones[1].Origin = otherForeignInstanceID
	rep, err := s.ApplyImport(ctx, bad)
	if err != nil {
		t.Fatalf("ApplyImport with foreign tombstones: %v", err)
	}
	if rep.Deleted != 0 {
		t.Errorf("report Deleted = %d, want 0", rep.Deleted)
	}
	for _, uid := range []string{ownUID, importUID(50)} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM cards WHERE uid = ?`, uid); n != 1 {
			t.Errorf("card %s: rows = %d, want 1 (it must stay)", uid, n)
		}
		if n := countRows(t, s, `SELECT COUNT(*) FROM sync_tombstones WHERE uid = ?`, uid); n != 0 {
			t.Errorf("card %s: sync_tombstones rows = %d, want 0", uid, n)
		}
	}
}

// TestApplyImportTombstoneForUnknownCard checks that a tombstone for a card
// that is not here is recorded, without an error.
//
// @created-by T036
// @spec FR-018
func TestApplyImportTombstoneForUnknownCard(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)

	rep, err := s.ApplyImport(ctx, tombstoneBatch(importUID(7)))
	if err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if want := (ImportReport{}); rep != want {
		t.Errorf("report = %+v, want %+v (no warning, no counts)", rep, want)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_tombstones WHERE origin = ? AND uid = ?`,
		foreignInstanceID, importUID(7)); n != 1 {
		t.Errorf("sync_tombstones rows = %d, want 1", n)
	}

	// The note that arrives later is not inserted.
	late := importBatch("alpha")
	late.Cards = []ImportCard{importCard(7, "alpha")}
	late.Files = nil
	if _, err := s.ApplyImport(ctx, late); err != nil {
		t.Fatalf("ApplyImport with the late note: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM cards`); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
}

// manualLinkCount counts the manual links from the card src to the card dst
// with the given relation. Both cards belong to instance B.
func manualLinkCount(t *testing.T, s *Store, src, dst, relation string) int {
	t.Helper()
	return countRows(t, s, `SELECT COUNT(*) FROM card_links
		WHERE origin = 'manual' AND relation = ?
		  AND src_card_id = (SELECT id FROM cards WHERE origin = ? AND uid = ?)
		  AND dst_card_id = (SELECT id FROM cards WHERE origin = ? AND uid = ?)`,
		relation, foreignInstanceID, src, foreignInstanceID, dst)
}

// TestApplyImportManualLink checks that a link of an imported note becomes a
// manual card link when the target card is here (FR-012).
//
// @created-by T037
// @spec FR-012
func TestApplyImportManualLink(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	b := importBatch("alpha")
	b.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}

	if _, err := s.ApplyImport(ctx, b); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}

	if n := manualLinkCount(t, s, importUID(1), importUID(2), "fixes"); n != 1 {
		t.Errorf("manual fixes links 1 -> 2 = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 0 {
		t.Errorf("sync_pending_links rows = %d, want 0 (the target is here)", n)
	}
}

// TestApplyImportPendingLink checks that a link to an absent card waits in
// sync_pending_links and is made by the import run that brings the target (FR-012).
//
// @created-by T037
// @spec FR-012
func TestApplyImportPendingLink(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	first := importBatch("alpha")
	first.Cards = first.Cards[:1]
	first.Files = first.Files[:1]
	first.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}

	if _, err := s.ApplyImport(ctx, first); err != nil {
		t.Fatalf("ApplyImport of the source: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links
		WHERE src_origin = ? AND src_uid = ? AND dst_origin = ? AND dst_uid = ? AND relation = 'fixes'`,
		foreignInstanceID, importUID(1), foreignInstanceID, importUID(2)); n != 1 {
		t.Fatalf("sync_pending_links rows = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_links WHERE origin = 'manual'`); n != 0 {
		t.Fatalf("manual links = %d, want 0 while the target is absent", n)
	}

	// A later run brings the target card; the same run makes the link.
	second := importBatch("alpha")
	second.Cards = second.Cards[1:2]
	second.Files = second.Files[1:2]
	if _, err := s.ApplyImport(ctx, second); err != nil {
		t.Fatalf("ApplyImport of the target: %v", err)
	}
	if n := manualLinkCount(t, s, importUID(1), importUID(2), "fixes"); n != 1 {
		t.Errorf("manual fixes links 1 -> 2 = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 0 {
		t.Errorf("sync_pending_links rows = %d, want 0 after the link is made", n)
	}
}

// TestApplyImportChangedNoteReplacesManualLinks checks that a changed note
// replaces all manual links of its card (FR-012).
//
// @created-by T037
// @spec FR-012
func TestApplyImportChangedNoteReplacesManualLinks(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	b := importBatch("alpha")
	b.Cards[0].Links = []ImportLink{{Relation: "supersedes", UID: importUID(2), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, b); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if n := manualLinkCount(t, s, importUID(1), importUID(2), "supersedes"); n != 1 {
		t.Fatalf("manual supersedes links 1 -> 2 = %d, want 1", n)
	}

	changed := importBatch("alpha")
	changed.Cards = changed.Cards[:1]
	changed.Files = nil
	changed.Cards[0].Hash = "hash-1-v2"
	changed.Cards[0].Links = []ImportLink{{Relation: "continues", UID: importUID(3), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, changed); err != nil {
		t.Fatalf("ApplyImport of the changed note: %v", err)
	}

	if n := manualLinkCount(t, s, importUID(1), importUID(2), "supersedes"); n != 0 {
		t.Errorf("old manual link 1 -> 2 = %d, want 0", n)
	}
	if n := manualLinkCount(t, s, importUID(1), importUID(3), "continues"); n != 1 {
		t.Errorf("new manual link 1 -> 3 = %d, want 1", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_links WHERE origin = 'manual'`); n != 1 {
		t.Errorf("manual links = %d, want exactly 1", n)
	}
}

// TestApplyImportManualLinkUpgradesAutoLink checks that a manual link of a note wins over an
// auto link with the same source, target and relation, like a local manual UpsertCardLink does
// (FR-012).
//
// @created-by T040
// @spec FR-012
func TestApplyImportManualLinkUpgradesAutoLink(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	if _, err := s.ApplyImport(ctx, importBatch("alpha")); err != nil {
		t.Fatalf("ApplyImport: %v", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin)
		 VALUES ((SELECT id FROM cards WHERE uid = ?), (SELECT id FROM cards WHERE uid = ?), 'fixes', 0.4, 'auto')`,
		importUID(1), importUID(2)); err != nil {
		t.Fatalf("insert auto link: %v", err)
	}

	changed := importBatch("alpha")
	changed.Cards = changed.Cards[:1]
	changed.Files = nil
	changed.Cards[0].Hash = "hash-1-v2"
	changed.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, changed); err != nil {
		t.Fatalf("ApplyImport of the changed note: %v", err)
	}

	if n := manualLinkCount(t, s, importUID(1), importUID(2), "fixes"); n != 1 {
		t.Errorf("manual fixes links 1 -> 2 = %d, want 1 (the manual link wins over the auto link)", n)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM card_links WHERE relation = 'fixes'`); n != 1 {
		t.Errorf("fixes links = %d, want exactly 1", n)
	}
}

// TestApplyImportPendingLinkDroppedWhenTargetTombstoned checks that a pending
// link does not wait forever for a target that its origin deleted, whether the
// tombstone comes after the pending link or before it (FR-012, FR-018).
//
// @created-by T042
// @spec FR-012
func TestApplyImportPendingLinkDroppedWhenTargetTombstoned(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	first := importBatch("alpha")
	first.Cards = first.Cards[:1]
	first.Files = first.Files[:1]
	first.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, first); err != nil {
		t.Fatalf("ApplyImport of the source: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 1 {
		t.Fatalf("sync_pending_links rows = %d, want 1", n)
	}

	// The tombstone of the target arrives after the pending link.
	if _, err := s.ApplyImport(ctx, tombstoneBatch(importUID(2))); err != nil {
		t.Fatalf("ApplyImport of the tombstone: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 0 {
		t.Errorf("sync_pending_links rows = %d after the target tombstone, want 0", n)
	}

	// A changed note links to the tombstoned target: no pending row is kept.
	changed := importBatch("alpha")
	changed.Cards = changed.Cards[:1]
	changed.Files = nil
	changed.Cards[0].Hash = "hash-1-v2"
	changed.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, changed); err != nil {
		t.Fatalf("ApplyImport of the changed note: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 0 {
		t.Errorf("sync_pending_links rows = %d for a tombstoned target, want 0", n)
	}
}

// TestApplyImportChangedNoteDropsPendingLinks checks that a changed note without
// the link removes its pending row (FR-012).
//
// @created-by T042
// @spec FR-012
func TestApplyImportChangedNoteDropsPendingLinks(t *testing.T) {
	ctx := t.Context()
	s := openImportStore(t)
	first := importBatch("alpha")
	first.Cards = first.Cards[:1]
	first.Files = first.Files[:1]
	first.Cards[0].Links = []ImportLink{{Relation: "fixes", UID: importUID(2), Origin: foreignInstanceID}}
	if _, err := s.ApplyImport(ctx, first); err != nil {
		t.Fatalf("ApplyImport of the source: %v", err)
	}
	changed := importBatch("alpha")
	changed.Cards = changed.Cards[:1]
	changed.Files = nil
	changed.Cards[0].Hash = "hash-1-v2"
	if _, err := s.ApplyImport(ctx, changed); err != nil {
		t.Fatalf("ApplyImport of the changed note: %v", err)
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sync_pending_links`); n != 0 {
		t.Errorf("sync_pending_links rows = %d, want 0 after the link was removed", n)
	}
}
