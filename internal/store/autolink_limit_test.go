package store

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
)

// autoLinkLimitWant is the per-card limit of auto related links that the tests expect.
// The production constant is autoLinkMaxLinks; the tests name the number on purpose, so a
// change of the limit must change the tests too.
//
// @created-by T001 (261216-limit-auto-links)
const autoLinkLimitWant = 30

// linkedIDs returns the sorted IDs of the cards that a related/auto link of the card
// reaches. With out = true it reads the links that leave the card, otherwise the links
// that arrive at it.
//
// @created-by T001 (261216-limit-auto-links)
func linkedIDs(ctx context.Context, t *testing.T, s *Store, id int64, out bool) []int64 {
	t.Helper()
	query := `SELECT src_card_id FROM card_links WHERE dst_card_id = ? AND relation = 'related' AND origin = 'auto'`
	if out {
		query = `SELECT dst_card_id FROM card_links WHERE src_card_id = ? AND relation = 'related' AND origin = 'auto'`
	}
	rows, err := s.db.QueryContext(ctx, query, id)
	if err != nil {
		t.Fatalf("query links of card %d: %v", id, err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var x int64
		if err := rows.Scan(&x); err != nil {
			t.Fatalf("scan link: %v", err)
		}
		ids = append(ids, x)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read links of card %d: %v", id, err)
	}
	slices.Sort(ids)
	return ids
}

// TestAutoLinkLimitKeepsStrongestAndNearest checks that a new card links to at most 30
// cards, in both directions, and that the kept cards are the ones with the most shared
// entities, then the nearest occurred_at, then the higher card ID.
//
// @created-by T001 (261216-limit-auto-links)
func TestAutoLinkLimitKeepsStrongestAndNearest(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")

	mk := func(ext string, day int, names ...string) int64 {
		return applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, ext, nil, day), entityCard("Card "+ext, names...))
	}

	var want []int64
	// 10 older cards share 3 entities with the new card: they stay, however far they are.
	for i := range 10 {
		want = append(want, mk(fmt.Sprintf("strong%d", i), 1+i, "alpha", "beta", "gamma"))
	}
	// 25 older cards share 2 entities. The new card is on day 100.
	for i := range 4 { // days 40..43: the farthest, all dropped
		mk(fmt.Sprintf("far%d", i), 40+i, "alpha", "beta")
	}
	// Two cards on the same day 59: the time distance ties, so only the higher ID stays.
	mk("tie-low", 59, "alpha", "beta")
	tieHigh := mk("tie-high", 59, "alpha", "beta")
	want = append(want, tieHigh)
	for i := range 19 { // days 60..78: the nearest, all stay
		want = append(want, mk(fmt.Sprintf("near%d", i), 60+i, "alpha", "beta"))
	}

	newID := mk("new", 100, "alpha", "beta", "gamma")
	slices.Sort(want)

	if len(want) != autoLinkLimitWant {
		t.Fatalf("test data: %d expected links, want %d", len(want), autoLinkLimitWant)
	}
	if got := linkedIDs(ctx, t, s, newID, true); !slices.Equal(got, want) {
		t.Errorf("links from the new card = %v\nwant %v", got, want)
	}
	if got := linkedIDs(ctx, t, s, newID, false); !slices.Equal(got, want) {
		t.Errorf("links to the new card = %v\nwant %v", got, want)
	}
}

// autoLinkSeed inserts one link row with the given kind and origin.
//
// @created-by T001 (261216-limit-auto-links)
func autoLinkSeed(ctx context.Context, t *testing.T, s *Store, src, dst int64, relation, origin string, weight float64) {
	t.Helper()
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO card_links(src_card_id, dst_card_id, relation, weight, origin) VALUES (?, ?, ?, ?, ?)`,
		src, dst, relation, weight, origin); err != nil {
		t.Fatalf("insert link %d->%d %s/%s: %v", src, dst, relation, origin, err)
	}
}

// autoLinkSeedPair inserts a related/auto link in both directions.
//
// @created-by T001 (261216-limit-auto-links)
func autoLinkSeedPair(ctx context.Context, t *testing.T, s *Store, a, b int64, weight float64) {
	t.Helper()
	autoLinkSeed(ctx, t, s, a, b, "related", "auto", weight)
	autoLinkSeed(ctx, t, s, b, a, "related", "auto", weight)
}

// hasLinkRow reports whether one link row exists.
//
// @created-by T001 (261216-limit-auto-links)
func hasLinkRow(t *testing.T, s *Store, src, dst int64, relation, origin string) bool {
	t.Helper()
	return countRows(t, s,
		`SELECT count(*) FROM card_links WHERE src_card_id = ? AND dst_card_id = ? AND relation = ? AND origin = ?`,
		src, dst, relation, origin) == 1
}

// TestMigration0017PrunesAutoLinks checks that the upgrade from version 16 keeps the top
// 30 related/auto links of each card, keeps a pair that is in the top 30 of only one of
// its two cards, removes the other pairs in both directions, and does not touch the
// manual, supersedes and conflicts links.
//
// @created-by T001 (261216-limit-auto-links)
func TestMigration0017PrunesAutoLinks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = s.Close()
		}
	})
	src := seedQueueSource(ctx, t, s, "personal")

	// Cards without entities: the links are inserted by hand below.
	mk := func(ext string, day int) int64 {
		return applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, ext, nil, day), entityCard("Card "+ext))
	}

	center := mk("center", 100)
	// Rank of the center card: weight 3 first, then weight 2 by the nearest occurred_at.
	var top []int64
	for i := range 10 {
		id := mk(fmt.Sprintf("heavy%d", i), 1+i)
		autoLinkSeedPair(ctx, t, s, center, id, 3)
		top = append(top, id)
	}
	// 26 cards with weight 2 on days 40..65: days 46..65 are in the top 30 (20 cards).
	var cut []int64   // days 40..44: outside the top 30 of the center and of their own list
	var oneSide int64 // day 45: outside the top 30 of the center, inside its own
	for day := 40; day <= 65; day++ {
		id := mk(fmt.Sprintf("mid%d", day), day)
		autoLinkSeedPair(ctx, t, s, center, id, 2)
		switch {
		case day <= 44:
			cut = append(cut, id)
		case day == 45:
			oneSide = id
		default:
			top = append(top, id)
		}
	}
	if len(top) != autoLinkLimitWant || len(cut) != 5 {
		t.Fatalf("test data: top = %d, cut = %d", len(top), len(cut))
	}

	// Each cut card has 30 stronger links of its own, so the center is outside its top 30 too.
	var fillers []int64
	for i := range autoLinkLimitWant {
		fillers = append(fillers, mk(fmt.Sprintf("filler%d", i), 20))
	}
	for _, c := range cut {
		for _, f := range fillers {
			autoLinkSeedPair(ctx, t, s, c, f, 5)
		}
	}

	// Other link kinds are never pruned, even on a pair that is pruned.
	extra := mk("extra", 50)
	autoLinkSeed(ctx, t, s, center, extra, "related", "manual", 1)
	autoLinkSeed(ctx, t, s, extra, center, "related", "manual", 1)
	autoLinkSeed(ctx, t, s, center, extra, "supersedes", "auto", 1)
	autoLinkSeed(ctx, t, s, extra, center, "conflicts", "auto", 1)
	autoLinkSeed(ctx, t, s, center, cut[0], "supersedes", "auto", 1)
	autoLinkSeed(ctx, t, s, cut[1], center, "conflicts", "auto", 1)

	wantAutoBefore := (len(top) + len(cut) + 1 + len(cut)*len(fillers)) * 2
	if n := countRows(t, s, `SELECT count(*) FROM card_links WHERE relation = 'related' AND origin = 'auto'`); n != wantAutoBefore {
		t.Fatalf("test data: %d auto links before the upgrade, want %d", n, wantAutoBefore)
	}

	// Go back to version 16, so the next Open runs migration 0017.
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 16"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	closed = true
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s, err = Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	for _, id := range top {
		for _, pair := range [2][2]int64{{center, id}, {id, center}} {
			if !hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
				t.Errorf("top 30 link %d->%d was removed", pair[0], pair[1])
			}
		}
	}
	for _, pair := range [2][2]int64{{center, oneSide}, {oneSide, center}} {
		if !hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
			t.Errorf("link %d->%d was removed, but the pair is in the top 30 of one card", pair[0], pair[1])
		}
	}
	for _, id := range cut {
		for _, pair := range [2][2]int64{{center, id}, {id, center}} {
			if hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
				t.Errorf("link %d->%d stays, but the pair is outside the top 30 of both cards", pair[0], pair[1])
			}
		}
		for _, f := range fillers {
			for _, pair := range [2][2]int64{{id, f}, {f, id}} {
				if !hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
					t.Errorf("top 30 link %d->%d of a cut card was removed", pair[0], pair[1])
				}
			}
		}
	}

	for _, l := range []struct {
		src, dst         int64
		relation, origin string
	}{
		{center, extra, "related", "manual"},
		{extra, center, "related", "manual"},
		{center, extra, "supersedes", "auto"},
		{extra, center, "conflicts", "auto"},
		{center, cut[0], "supersedes", "auto"},
		{cut[1], center, "conflicts", "auto"},
	} {
		if !hasLinkRow(t, s, l.src, l.dst, l.relation, l.origin) {
			t.Errorf("link %d->%d %s/%s was removed, want it kept", l.src, l.dst, l.relation, l.origin)
		}
	}

	wantAuto := wantAutoBefore - len(cut)*2
	if n := countRows(t, s, `SELECT count(*) FROM card_links WHERE relation = 'related' AND origin = 'auto'`); n != wantAuto {
		t.Errorf("auto links after the upgrade = %d, want %d", n, wantAuto)
	}
}

// TestMigration0017KeepsOutcomeLinks checks that the upgrade from version 16 keeps the
// related/auto pair of two cards of one outcome item, in both directions, also when the pair
// is outside the top 30 of both cards. RecordOutcome writes such a pair between the outcome
// card and a decision card (FR-045), and nothing writes it again. Two control pairs in the
// same position must still be removed: two cards of one session item, and two cards of
// different items.
//
// @created-by T001 (261216-keep-same-item-links)
// @spec FR-045
func TestMigration0017KeepsOutcomeLinks(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	s, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	closed := false
	t.Cleanup(func() {
		if !closed {
			_ = s.Close()
		}
	})
	src := seedQueueSource(ctx, t, s, "personal")

	// The outcome pair goes through the real path: RecordOutcome links the outcome card and
	// the decision card.
	ids, err := s.RecordOutcome(ctx, outcomeRecord("proj", "keep"))
	if err != nil {
		t.Fatalf("RecordOutcome: %v", err)
	}
	outcome, decision := ids.OutcomeCardID, ids.DecisionCardIDs[0]
	if n := countRows(t, s, `SELECT count(*) FROM card_links
		WHERE src_card_id = ? AND dst_card_id = ? AND relation = 'related' AND origin = 'auto' AND weight < 2`,
		outcome, decision); n != 1 {
		t.Fatalf("test data: RecordOutcome wrote no related/auto link below weight 2 between the outcome cards")
	}

	// Cards without entities: the links are inserted by hand below.
	mk := func(ext string, day int) int64 {
		return applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, ext, nil, day), entityCard("Card "+ext))
	}
	sessA := mk("sessA", 100)
	sessB := mk("sessB", 100)
	other1 := mk("other1", 100)
	other2 := mk("other2", 100)

	// sessA and sessB belong to one session item. Seq 99 avoids the UNIQUE (item_id, seq) key.
	if _, err := s.db.ExecContext(ctx,
		`UPDATE cards SET item_id = (SELECT item_id FROM cards WHERE id = ?), seq = 99 WHERE id = ?`,
		sessA, sessB); err != nil {
		t.Fatalf("move sessB to the item of sessA: %v", err)
	}
	sameItem := `SELECT count(*) FROM cards a JOIN cards b ON a.item_id = b.item_id WHERE a.id = ? AND b.id = ?`
	if n := countRows(t, s, sameItem, sessA, sessB); n != 1 {
		t.Fatalf("test data: sessA and sessB do not share an item")
	}
	if n := countRows(t, s, sameItem, other1, other2); n != 0 {
		t.Fatalf("test data: control cards share an item")
	}

	// Every card of the three pairs has 30 stronger links (weight 2), so each pair is outside
	// the top 30 of both of its cards.
	for i := range autoLinkLimitWant {
		f := mk(fmt.Sprintf("filler%d", i), 100)
		for _, c := range []int64{outcome, decision, sessA, sessB, other1, other2} {
			autoLinkSeedPair(ctx, t, s, c, f, 2)
		}
	}
	autoLinkSeedPair(ctx, t, s, sessA, sessB, 1)
	autoLinkSeedPair(ctx, t, s, other1, other2, 1)

	// Go back to version 16, so the next Open runs migration 0017.
	if _, err := s.db.ExecContext(ctx, "PRAGMA user_version = 16"); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	closed = true
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	s, err = Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	for _, pair := range [2][2]int64{{outcome, decision}, {decision, outcome}} {
		if !hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
			t.Errorf("outcome link %d->%d was removed, want it kept", pair[0], pair[1])
		}
	}
	for _, pair := range [4][2]int64{{sessA, sessB}, {sessB, sessA}, {other1, other2}, {other2, other1}} {
		if hasLinkRow(t, s, pair[0], pair[1], "related", "auto") {
			t.Errorf("link %d->%d stays, but it is not an outcome link and is outside the top 30 of both cards", pair[0], pair[1])
		}
	}
}
