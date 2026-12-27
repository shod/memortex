package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// processingBatch seeds an item with processing segments that share batch_id =
// first segment id, and returns the item ID and the Batch.
func processingBatch(ctx context.Context, t *testing.T, s *Store, srcID int64, ext string, projectID *int64) (int64, Batch) {
	t.Helper()
	itemID, ids := seedQueueItem(ctx, t, s, srcID, ext,
		queueSeg{status: "processing", endMin: 5}, queueSeg{status: "processing", endMin: 9})
	if err := execSQL(ctx, s, `UPDATE segments SET batch_id = ? WHERE item_id = ?`, ids[0], itemID); err != nil {
		t.Fatalf("set batch_id: %v", err)
	}
	if projectID != nil {
		if err := execSQL(ctx, s, `UPDATE items SET project_id = ? WHERE id = ?`, *projectID, itemID); err != nil {
			t.Fatalf("set project_id: %v", err)
		}
	}
	segs, err := s.ListSegmentsByItem(ctx, itemID)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	return itemID, Batch{ID: ids[0], ItemID: itemID, Mode: "dialog", Segments: segs}
}

// answerCard returns a CardInput the way the carder maps a validated answer card.
func answerCard(title, hint string) CardInput {
	return CardInput{
		Card: Card{
			Type: "decision", Title: title, Summary: "Summary of " + title + " in two sentences.",
			Keywords: "alpha, beta", Questions: "why alpha?\nwhy beta?",
			AtomsJSON: `[{"type":"fact","text":"alpha is first"}]`, AtomsText: "fact: alpha is first",
			Importance: 2, Model: "haiku", PromptVersion: 1, TokensIn: 100, TokensOut: 20, CostUSD: 0.001,
		},
		ProjectHint: hint,
	}
}

// okCall returns an llm_calls row for the batch.
func okCall(b Batch, outcome string, cards int) LLMCall {
	end := collectorBase.Add(time.Hour)
	return LLMCall{
		BatchID: b.ID, ItemID: &b.ItemID, Attempt: 1, Provider: "claude-cli", Model: "haiku",
		PromptVersion: 1, Outcome: outcome, Cards: cards, TokensIn: 100, TokensOut: 20, CostUSD: 0.001,
		StartedAt: end.Add(-5 * time.Second), EndedAt: end, BudgetDay: "2026-11-05",
	}
}

// countRows returns the row count of a table.
func tableCount(ctx context.Context, t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// TestApplyCardResultMapsCards checks seq, namespace, occurred_at, batch links,
// the stored text fields, the returned IDs, the segment status and the FTS index.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultMapsCards(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "work")
	projID, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	itemID, b := processingBatch(ctx, t, s, src, "m", &projID)
	// Two cards from an earlier batch of the item: the new seq starts after them.
	for seq := range 2 {
		c := validCard(itemID)
		c.Seq = seq + 3 // seq 3 and 4: the maximum is 4, so the next seq is 5
		c.Title = "old " + string(rune('a'+seq))
		if _, err := s.CreateCard(ctx, c); err != nil {
			t.Fatalf("CreateCard: %v", err)
		}
	}

	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b,
		Cards: []CardInput{answerCard("Quokka routing", "other"), answerCard("Wombat caching", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("ids = %v, want 2 IDs", ids)
	}

	wantAt := collectorBase.Add(9 * time.Minute)
	for i, id := range ids {
		c, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard %d: %v", id, err)
		}
		if c.Seq != 5+i {
			t.Errorf("card %d seq = %d, want %d (max seq + 1 + i)", i, c.Seq, 5+i)
		}
		if c.ItemID != itemID || c.SegmentID == nil || *c.SegmentID != b.ID || c.BatchID == nil || *c.BatchID != b.ID {
			t.Errorf("card %d links = item %d segment %v batch %v, want item %d and first segment %d",
				i, c.ItemID, c.SegmentID, c.BatchID, itemID, b.ID)
		}
		if c.Namespace != "work" {
			t.Errorf("card %d namespace = %q, want work (from the source)", i, c.Namespace)
		}
		if !c.OccurredAt.Equal(wantAt) {
			t.Errorf("card %d occurred_at = %v, want ended_at of the last segment %v", i, c.OccurredAt, wantAt)
		}
		if c.ProjectID == nil || *c.ProjectID != projID {
			t.Errorf("card %d project = %v, want the item project %d even with a hint", i, c.ProjectID, projID)
		}
		if c.Keywords != "alpha, beta" || c.Questions != "why alpha?\nwhy beta?" ||
			c.AtomsText != "fact: alpha is first" || c.AtomsJSON != `[{"type":"fact","text":"alpha is first"}]` {
			t.Errorf("card %d text fields = %q / %q / %q / %q", i, c.Keywords, c.Questions, c.AtomsText, c.AtomsJSON)
		}
		if c.Pinned || c.Type != "decision" || c.Importance != 2 || c.Model != "haiku" || c.PromptVersion != 1 {
			t.Errorf("card %d = %+v, want pinned=false and the answer values", i, c)
		}
	}

	for _, g := range b.Segments {
		if got := segmentRow(ctx, t, s, g.ID); got.Status != "carded" {
			t.Errorf("segment %d status = %s, want carded", g.ID, got.Status)
		}
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 1 {
		t.Errorf("llm_calls rows = %d, want 1", n)
	}
	var outcome string
	var callItem *int64
	if err := s.db.QueryRowContext(ctx, `SELECT outcome, item_id FROM llm_calls`).Scan(&outcome, &callItem); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	if outcome != "cards" || callItem == nil || *callItem != itemID {
		t.Errorf("llm_calls = %s item %v, want cards item %d", outcome, callItem, itemID)
	}
	if got := ftsMatch(ctx, t, s, "quokka"); len(got) != 1 || got[0] != ids[0] {
		t.Errorf("MATCH quokka = %v, want [%d]", got, ids[0])
	}
	if got := ftsMatch(ctx, t, s, "wombat"); len(got) != 1 || got[0] != ids[1] {
		t.Errorf("MATCH wombat = %v, want [%d]", got, ids[1])
	}
}

// TestApplyCardResultFirstSeq checks that the first cards of an item start at seq 1.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultFirstSeq(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "first", nil)
	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("One", ""), answerCard("Two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	for i, id := range ids {
		c, err := s.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard: %v", err)
		}
		if c.Seq != 1+i {
			t.Errorf("card %d seq = %d, want %d", i, c.Seq, 1+i)
		}
		if c.Namespace != "personal" {
			t.Errorf("card %d namespace = %q, want personal", i, c.Namespace)
		}
	}
}

// TestApplyCardResultProjectHint checks the project lookup by hint when the item
// has no project: slug or alias, case-insensitive, else NULL.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultProjectHint(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	projID, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe", Aliases: "sailo, Scribe-App"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	cases := []struct {
		hint string
		want bool
	}{
		{"SCRIBE", true},
		{"scribe", true},
		{"sailo", true},
		{"SCRIBE-app", true},
		{"unknown", false},
		{"", false},
	}
	for i, tc := range cases {
		_, b := processingBatch(ctx, t, s, src, "hint"+string(rune('a'+i)), nil)
		ids, err := s.ApplyCardResult(ctx, CardResult{
			Batch: b, Cards: []CardInput{answerCard("Card", tc.hint)},
			Calls: []LLMCall{okCall(b, "cards", 1)},
		})
		if err != nil {
			t.Fatalf("hint %q: ApplyCardResult: %v", tc.hint, err)
		}
		c, err := s.GetCard(ctx, ids[0])
		if err != nil {
			t.Fatalf("hint %q: GetCard: %v", tc.hint, err)
		}
		switch {
		case tc.want && (c.ProjectID == nil || *c.ProjectID != projID):
			t.Errorf("hint %q: project = %v, want %d", tc.hint, c.ProjectID, projID)
		case !tc.want && c.ProjectID != nil:
			t.Errorf("hint %q: project = %d, want NULL", tc.hint, *c.ProjectID)
		}
	}
}

// TestApplyCardResultSkip checks that a skip answer stores no card, marks the
// segments skipped with skip_reason llm:<reason> and keeps the llm_calls row.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultSkip(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "skip", nil)

	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, SkipReason: "not_useful", Calls: []LLMCall{okCall(b, "skip", 0)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	if len(ids) != 0 {
		t.Errorf("ids = %v, want none", ids)
	}
	for _, g := range b.Segments {
		got := segmentRow(ctx, t, s, g.ID)
		if got.Status != "skipped" || got.SkipReason != "llm:not_useful" {
			t.Errorf("segment %d = %s / %q, want skipped / llm:not_useful", g.ID, got.Status, got.SkipReason)
		}
	}
	if n := tableCount(ctx, t, s, "cards"); n != 0 {
		t.Errorf("cards = %d, want 0", n)
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 1 {
		t.Errorf("llm_calls rows = %d, want 1", n)
	}
}

// TestApplyCardResultRollsBack checks that a failure in the middle of the write
// leaves no card, no llm_calls row and no status change. The second call row has
// an outcome that the CHECK constraint of llm_calls refuses.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultRollsBack(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "rb", nil)

	_, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b,
		Cards: []CardInput{answerCard("Rollback one", ""), answerCard("Rollback two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2), okCall(b, "bogus", 0)},
	})
	if err == nil {
		t.Fatal("ApplyCardResult succeeded; want an error from the bad llm_calls row")
	}
	if errors.Is(err, errNotImplemented) {
		t.Fatalf("err = %v; the stub is not a rollback", err)
	}
	if n := tableCount(ctx, t, s, "cards"); n != 0 {
		t.Errorf("cards = %d, want 0 after rollback", n)
	}
	if n := tableCount(ctx, t, s, "llm_calls"); n != 0 {
		t.Errorf("llm_calls rows = %d, want 0 after rollback", n)
	}
	if got := ftsMatch(ctx, t, s, "rollback"); len(got) != 0 {
		t.Errorf("MATCH rollback = %v, want none", got)
	}
	for _, g := range b.Segments {
		if got := segmentRow(ctx, t, s, g.ID); got.Status != "processing" || got.SkipReason != "" {
			t.Errorf("segment %d = %s / %q, want unchanged processing", g.ID, got.Status, got.SkipReason)
		}
	}
}

// TestApplyCardResultReadOnly checks that a read-only store refuses the write.
//
// @created-by T017
// @spec FR-010
func TestApplyCardResultReadOnly(t *testing.T) {
	s := openProjectsStore(t)
	s.mode = ReadOnly
	if _, err := s.ApplyCardResult(t.Context(), CardResult{}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("ApplyCardResult err = %v, want ErrReadOnly", err)
	}
}

// TestApplyCardResultReplacesOldCards checks that a batch that already has cards
// gets them deleted and the new ones inserted in one transaction, with a
// consistent FTS index.
//
// @created-by T028
// @spec FR-010
func TestApplyCardResultReplacesOldCards(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "replace", nil)

	if _, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Oldcard one", ""), answerCard("Oldcard two", "")},
		Calls: []LLMCall{okCall(b, "cards", 2)},
	}); err != nil {
		t.Fatalf("first ApplyCardResult: %v", err)
	}
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'processing' WHERE batch_id = ?`, b.ID); err != nil {
		t.Fatalf("reset status: %v", err)
	}

	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{answerCard("Newcard only", "")},
		Calls: []LLMCall{okCall(b, "cards", 1)},
	})
	if err != nil {
		t.Fatalf("second ApplyCardResult: %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("ids = %v, want one new card", ids)
	}
	if n := tableCount(ctx, t, s, "cards"); n != 1 {
		t.Errorf("cards = %d, want 1 (old cards replaced)", n)
	}
	if got := ftsMatch(ctx, t, s, "oldcard"); len(got) != 0 {
		t.Errorf("MATCH oldcard = %v, want none", got)
	}
	if got := ftsMatch(ctx, t, s, "newcard"); len(got) != 1 {
		t.Errorf("MATCH newcard = %v, want one", got)
	}
	ftsIntegrityCheck(ctx, t, s)
}

// graphBatch seeds an item with one processing segment that ended dayOffset days
// after collectorBase (the card occurred_at) and returns the Batch.
func graphBatch(ctx context.Context, t *testing.T, s *Store, srcID int64, ext string, projectID *int64, dayOffset int) Batch {
	t.Helper()
	itemID, ids := seedQueueItem(ctx, t, s, srcID, ext, queueSeg{status: "processing", endMin: dayOffset * 24 * 60})
	if err := execSQL(ctx, s, `UPDATE segments SET batch_id = ? WHERE item_id = ?`, ids[0], itemID); err != nil {
		t.Fatalf("set batch_id: %v", err)
	}
	if projectID != nil {
		if err := execSQL(ctx, s, `UPDATE items SET project_id = ? WHERE id = ?`, *projectID, itemID); err != nil {
			t.Fatalf("set project_id: %v", err)
		}
	}
	segs, err := s.ListSegmentsByItem(ctx, itemID)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	return Batch{ID: ids[0], ItemID: itemID, Mode: "dialog", Segments: segs}
}

// entityCard returns a CardInput that mentions the given tech entities.
func entityCard(title string, names ...string) CardInput {
	in := answerCard(title, "")
	for _, n := range names {
		in.Entities = append(in.Entities, EntityInput{Kind: "tech", Name: n})
	}
	return in
}

// applyGraph stores one card with entities for the batch and returns its ID.
func applyGraph(ctx context.Context, t *testing.T, s *Store, b Batch, in CardInput) int64 {
	t.Helper()
	ids, err := s.ApplyCardResult(ctx, CardResult{
		Batch: b, Cards: []CardInput{in}, Calls: []LLMCall{okCall(b, "cards", 1)},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult %q: %v", in.Card.Title, err)
	}
	if len(ids) != 1 {
		t.Fatalf("ids = %v, want 1 ID", ids)
	}
	return ids[0]
}

// wantLink asserts one stored related/auto link src -> dst with the given weight.
func wantLink(ctx context.Context, t *testing.T, s *Store, src, dst int64, weight float64) {
	t.Helper()
	links, err := s.ListCardLinks(ctx, src)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	for _, l := range links {
		if l.SrcCardID == src && l.DstCardID == dst {
			if l.Relation != "related" || l.Origin != "auto" || l.Weight != weight {
				t.Errorf("link %d->%d = %+v, want related/auto weight %v", src, dst, l, weight)
			}
			return
		}
	}
	t.Errorf("link %d->%d missing, links of %d = %+v", src, dst, src, links)
}

// TestApplyCardResultUpsertsEntities checks that entity names are normalized, one
// row exists per kind and name, and every card is linked to its entities.
//
// @created-by T039
// @spec FR-021
func TestApplyCardResultUpsertsEntities(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")

	first := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "e1", nil, 0),
		entityCard("First entity card", "Postgres DB", "SQLite"))
	second := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "e2", nil, 30),
		entityCard("Second entity card", "postgres db"))

	if n := tableCount(ctx, t, s, "entities"); n != 2 {
		t.Errorf("entities = %d, want 2 (Postgres DB and postgres db are one row)", n)
	}
	var kind, name string
	if err := s.db.QueryRowContext(ctx,
		`SELECT kind, name FROM entities WHERE name LIKE 'postgres%'`).Scan(&kind, &name); err != nil {
		t.Fatalf("read postgres entity: %v", err)
	}
	if kind != "tech" || name != "postgres db" {
		t.Errorf("postgres entity = %s/%s, want tech/postgres db", kind, name)
	}

	got, err := s.ListCardEntities(ctx, first)
	if err != nil {
		t.Fatalf("ListCardEntities first: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("first card entities = %+v, want 2", got)
	}
	got, err = s.ListCardEntities(ctx, second)
	if err != nil {
		t.Fatalf("ListCardEntities second: %v", err)
	}
	if len(got) != 1 || got[0].Name != "postgres db" {
		t.Errorf("second card entities = %+v, want [postgres db]", got)
	}
	if n := tableCount(ctx, t, s, "card_entities"); n != 3 {
		t.Errorf("card_entities = %d, want 3", n)
	}
}

// TestApplyCardResultLinksSharedEntities checks that two shared entities make a
// related link in both directions with weight = shared count, even when the
// cards have no project and are far apart in time.
//
// @created-by T039
// @spec FR-022
func TestApplyCardResultLinksSharedEntities(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")

	older := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "l1", nil, 0),
		entityCard("Older linked card", "sqlite", "fts5", "go"))
	newer := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "l2", nil, 90),
		entityCard("Newer linked card", "SQLite", "FTS5", "rust"))

	wantLink(ctx, t, s, newer, older, 2)
	wantLink(ctx, t, s, older, newer, 2)
	if n := tableCount(ctx, t, s, "card_links"); n != 2 {
		t.Errorf("card_links = %d, want 2 (one per direction)", n)
	}
}

// TestApplyCardResultLinksSameProjectNearInTime checks the weaker rule: the same
// project, within 7 days and one shared entity gives a link with weight 1. A
// gap of 8 days, or another project, gives no link.
//
// @created-by T039
// @spec FR-022
func TestApplyCardResultLinksSameProjectNearInTime(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	proj, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	other, err := s.UpsertProject(ctx, Project{Slug: "other", Name: "Other"})
	if err != nil {
		t.Fatalf("UpsertProject other: %v", err)
	}

	base := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "p0", &proj, 10), entityCard("Base card", "redis"))
	near := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "p1", &proj, 13), entityCard("Near card", "redis"))
	far := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "p2", &proj, 21), entityCard("Far card", "redis"))
	foreign := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "p3", &other, 11), entityCard("Foreign card", "redis"))

	wantLink(ctx, t, s, near, base, 1)
	wantLink(ctx, t, s, base, near, 1)

	// far is 8 days after base and 8 days after near: no link at all (the bound is 7 days).
	if links, err := s.ListCardLinks(ctx, far); err != nil || len(links) != 0 {
		t.Errorf("far card links = %+v (err %v), want none (8 days apart)", links, err)
	}
	// foreign shares one entity but belongs to another project: no link.
	if links, err := s.ListCardLinks(ctx, foreign); err != nil || len(links) != 0 {
		t.Errorf("foreign card links = %+v (err %v), want none (other project)", links, err)
	}
	if n := tableCount(ctx, t, s, "card_links"); n != 2 {
		t.Errorf("card_links = %d, want 2 (base <-> near only)", n)
	}
}

// TestApplyCardResultNoSelfLink checks that a card never links to itself, also
// when it has several entities.
//
// @created-by T039
// @spec FR-022
func TestApplyCardResultNoSelfLink(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")

	applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "s1", nil, 0),
		entityCard("Lonely card", "alpha", "beta", "gamma"))

	if n := tableCount(ctx, t, s, "card_entities"); n != 3 {
		t.Errorf("card_entities = %d, want 3 (entities must be written)", n)
	}
	if n := tableCount(ctx, t, s, "card_links"); n != 0 {
		t.Errorf("card_links = %d, want 0 (no link to the card itself)", n)
	}
}

// TestApplyCardResultRebuildReplacesLinks checks that a rebuild of the batch
// removes the old cards and their links (cascade) and builds the links of the
// new cards.
//
// @created-by T039
// @spec FR-022
func TestApplyCardResultRebuildReplacesLinks(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")

	peer := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "r0", nil, 0),
		entityCard("Peer card", "sqlite", "fts5"))
	b := graphBatch(ctx, t, s, src, "r1", nil, 1)
	old := applyGraph(ctx, t, s, b, entityCard("Old rebuilt card", "sqlite", "fts5"))
	wantLink(ctx, t, s, old, peer, 2)

	if err := execSQL(ctx, s, `UPDATE segments SET status = 'processing' WHERE batch_id = ?`, b.ID); err != nil {
		t.Fatalf("reset status: %v", err)
	}
	fresh := applyGraph(ctx, t, s, b, entityCard("New rebuilt card", "sqlite", "fts5", "go"))

	// SQLite may reuse the deleted rowid, so the old ID is not a safe key: check the title.
	var n int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM cards WHERE title = 'Old rebuilt card'`).Scan(&n); err != nil {
		t.Fatalf("count old card: %v", err)
	}
	if n != 0 {
		t.Errorf("cards titled %q = %d, want 0 (replaced by the rebuild)", "Old rebuilt card", n)
	}
	wantLink(ctx, t, s, fresh, peer, 2)
	wantLink(ctx, t, s, peer, fresh, 2)
	if n := tableCount(ctx, t, s, "card_links"); n != 2 {
		t.Errorf("card_links = %d, want 2 (peer <-> new card only)", n)
	}
	if n := tableCount(ctx, t, s, "card_entities"); n != 5 {
		t.Errorf("card_entities = %d, want 5 (2 for the peer, 3 for the new card)", n)
	}
}

// TestApplyCardResultSkipsBlankEntityName checks the Phase 6 review fix: the
// validator accepts a white-space-only entity name, so the store skips it
// instead of failing the whole paid batch. The card and its valid entity stay.
//
// @spec FR-021
func TestApplyCardResultSkipsBlankEntityName(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b := graphBatch(ctx, t, s, src, "blank", nil, 0)

	id := applyGraph(ctx, t, s, b, entityCard("Card with a blank entity", "   ", "sqlite"))

	if n := tableCount(ctx, t, s, "entities"); n != 1 {
		t.Errorf("entities = %d, want 1 (the blank name is skipped)", n)
	}
	var linked int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM card_entities WHERE card_id = ?`, id).Scan(&linked); err != nil {
		t.Fatalf("count card_entities: %v", err)
	}
	if linked != 1 {
		t.Errorf("card_entities of the card = %d, want 1", linked)
	}
}

// batchCardUIDs returns the uids of the cards of one item in seq order.
//
// @created-by T010
// @spec FR-003
func batchCardUIDs(ctx context.Context, t *testing.T, s *Store, itemID int64) []string {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, `SELECT uid FROM cards WHERE item_id = ? ORDER BY seq`, itemID)
	if err != nil {
		t.Fatalf("query card uids: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var uid string
		if err := rows.Scan(&uid); err != nil {
			t.Fatalf("scan card uid: %v", err)
		}
		out = append(out, uid)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read card uids: %v", err)
	}
	return out
}

// cardAgain re-cards the batch into the given number of cards.
//
// @created-by T010
// @spec FR-003
func cardAgain(ctx context.Context, t *testing.T, s *Store, b Batch, n int) {
	t.Helper()
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'processing' WHERE batch_id = ?`, b.ID); err != nil {
		t.Fatalf("reset status: %v", err)
	}
	cards := make([]CardInput, 0, n)
	for i := range n {
		cards = append(cards, answerCard(fmt.Sprintf("Card again %d of %d", i+1, n), ""))
	}
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: cards, Calls: []LLMCall{okCall(b, "cards", n)}}); err != nil {
		t.Fatalf("ApplyCardResult (%d cards): %v", n, err)
	}
}

// TestApplyCardResultKeepsUIDOnCardAgain checks that re-carding a batch keeps the uids of
// the old cards in seq order and gives a new uid only to a card without an old partner.
//
// @created-by T010
// @spec FR-003
func TestApplyCardResultKeepsUIDOnCardAgain(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "keep-uid", nil)

	cardAgain(ctx, t, s, b, 3)
	first := batchCardUIDs(ctx, t, s, itemID)
	if len(first) != 3 {
		t.Fatalf("uids after first card = %v, want 3", first)
	}

	cardAgain(ctx, t, s, b, 2)
	second := batchCardUIDs(ctx, t, s, itemID)
	if len(second) != 2 || second[0] != first[0] || second[1] != first[1] {
		t.Errorf("uids after re-card into 2 = %v, want %v", second, first[:2])
	}
}

// TestApplyCardResultGrowKeepsOldUIDs checks that re-carding 3 cards into 4 keeps the 3
// old uids in seq order and gives a new uid to the fourth card.
//
// @created-by T010
// @spec FR-003
func TestApplyCardResultGrowKeepsOldUIDs(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "grow-uid", nil)

	cardAgain(ctx, t, s, b, 3)
	first := batchCardUIDs(ctx, t, s, itemID)
	cardAgain(ctx, t, s, b, 4)
	got := batchCardUIDs(ctx, t, s, itemID)
	if len(first) != 3 || len(got) != 4 {
		t.Fatalf("uids = %v then %v, want 3 then 4", first, got)
	}
	for i := range first {
		if got[i] != first[i] {
			t.Errorf("uid %d after re-card = %q, want old %q", i+1, got[i], first[i])
		}
	}
	if got[3] == "" || slices.Contains(first, got[3]) {
		t.Errorf("fourth uid = %q, want a new non-empty uid", got[3])
	}
}
