package store

import (
	"context"
	"slices"
	"testing"
)

// profileOf is the profile id and version stored in one row.
type profileOf struct {
	id      string
	version int
}

// profilesOf reads the profile id and version of every row of a table (cards or llm_calls).
func profilesOf(ctx context.Context, t *testing.T, s *Store, table string) []profileOf {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, `SELECT profile_id, profile_version FROM `+table+` ORDER BY id`)
	if err != nil {
		t.Fatalf("read profiles of %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	var out []profileOf
	for rows.Next() {
		var p profileOf
		if err := rows.Scan(&p.id, &p.version); err != nil {
			t.Fatalf("scan profile of %s: %v", table, err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read profiles of %s: %v", table, err)
	}
	return out
}

// wantProfiles asserts that a table has n rows and every row has the given profile.
func wantProfiles(ctx context.Context, t *testing.T, s *Store, table string, n int, want profileOf) {
	t.Helper()
	got := profilesOf(ctx, t, s, table)
	if len(got) != n {
		t.Fatalf("%s has %d rows, want %d", table, len(got), n)
	}
	for i, p := range got {
		if p != want {
			t.Errorf("%s row %d profile = %+v, want %+v", table, i, p, want)
		}
	}
}

// TestApplyCardResultWritesProfile checks that a saved card result writes the profile
// id and version on every card and on every llm_calls row.
//
// @created-by T006
func TestApplyCardResultWritesProfile(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "profile-write", nil)

	cards := []CardInput{answerCard("First", ""), answerCard("Second", "")}
	for i := range cards {
		cards[i].Card.ProfileID = "work-notes"
		cards[i].Card.ProfileVersion = 3
	}
	first, second := okCall(b, "invalid", 0), okCall(b, "cards", 2)
	first.ProfileID, first.ProfileVersion = "work-notes", 3
	second.Attempt, second.ProfileID, second.ProfileVersion = 2, "work-notes", 3

	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: cards, Calls: []LLMCall{first, second}}); err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	want := profileOf{id: "work-notes", version: 3}
	wantProfiles(ctx, t, s, "cards", 2, want)
	wantProfiles(ctx, t, s, "llm_calls", 2, want)
}

// TestApplyCardResultEmptyProfileIsDefault checks that a card and a call with no
// profile are saved as the default profile, version 1.
//
// @created-by T006
func TestApplyCardResultEmptyProfileIsDefault(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	_, b := processingBatch(ctx, t, s, src, "profile-default", nil)

	in := answerCard("No profile", "")
	if in.Card.ProfileID != "" || in.Card.ProfileVersion != 0 {
		t.Fatalf("test card has a profile: %q v%d", in.Card.ProfileID, in.Card.ProfileVersion)
	}
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: []CardInput{in}, Calls: []LLMCall{okCall(b, "cards", 1)}}); err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	want := profileOf{id: "default", version: 1}
	wantProfiles(ctx, t, s, "cards", 1, want)
	wantProfiles(ctx, t, s, "llm_calls", 1, want)
}

// insertProfileCall inserts one success llm_calls row of the earlier batch with a profile.
func insertProfileCall(ctx context.Context, t *testing.T, s *Store, batchID, itemID int64, profileID string, profileVersion int) {
	t.Helper()
	err := execSQL(ctx, s, `INSERT INTO llm_calls
		(batch_id, item_id, attempt, provider, model, prompt_version, outcome, started_at, ended_at, budget_day,
		 profile_id, profile_version)
		VALUES (?, ?, 1, 'claude-cli', 'haiku', 1, 'cards', '2026-11-05T10:00:00Z', '2026-11-05T10:00:05Z', '2026-11-05', ?, ?)`,
		batchID, itemID, profileID, profileVersion)
	if err != nil {
		t.Fatalf("insert llm_calls with profile: %v", err)
	}
}

// TestFindReuseMatchesProfile checks that a twin is found only when the profile id and
// version of its llm_calls row match the asked profile.
//
// @created-by T006
func TestFindReuseMatchesProfile(t *testing.T) {
	cases := []struct {
		name      string
		stored    profileOf
		askID     string
		askVer    int
		wantFound bool
	}{
		{"same profile and version", profileOf{"work-notes", 2}, "work-notes", 2, true},
		{"other profile id", profileOf{"work-notes", 2}, "research", 2, false},
		{"other profile version", profileOf{"work-notes", 2}, "work-notes", 3, false},
		{"default on both sides", profileOf{"default", 1}, "default", 1, true},
		{"default asked, custom stored", profileOf{"work-notes", 2}, "default", 1, false},
		{"custom asked, default stored", profileOf{"default", 1}, "work-notes", 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			s := openProjectsStore(t)
			src := seedQueueSource(ctx, t, s, "personal")
			b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-profile", reuseTwin{status: "carded"})
			insertProfileCall(ctx, t, s, oldBatch, b.ItemID, tc.stored.id, tc.stored.version)

			got, ok, err := s.FindReuse(ctx, b, 1, tc.askID, tc.askVer)
			if err != nil {
				t.Fatalf("FindReuse: %v", err)
			}
			if ok != tc.wantFound {
				t.Fatalf("FindReuse ok = %v (result %+v), want %v", ok, got, tc.wantFound)
			}
			if ok && got.Status != "carded" {
				t.Errorf("FindReuse status = %q, want carded", got.Status)
			}
		})
	}
}

// requeueByHand sets the segments of an item back to pending, the way a re-queue does,
// without touching the cards. It uses plain SQL, so a test of the card replace does not
// depend on RequeueSegments.
func requeueByHand(ctx context.Context, t *testing.T, s *Store, itemID int64) {
	t.Helper()
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'pending', batch_id = NULL WHERE item_id = ?`, itemID); err != nil {
		t.Fatalf("re-queue segments of item %d: %v", itemID, err)
	}
}

// claimByHand moves the pending segments of an item into a new batch and returns that batch.
// It follows the queue: the batch id is the id of the first segment of the batch (see
// newBatchTx), so a re-queued whole item gets the same batch id as before.
func claimByHand(ctx context.Context, t *testing.T, s *Store, old Batch) Batch {
	t.Helper()
	all, err := s.ListSegmentsByItem(ctx, old.ItemID)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	var pending []Segment
	for _, g := range all {
		if g.Status == "pending" {
			pending = append(pending, g)
		}
	}
	if len(pending) == 0 {
		t.Fatalf("item %d has no pending segment to claim", old.ItemID)
	}
	newID := pending[0].ID
	if err := execSQL(ctx, s, `UPDATE segments SET status = 'processing', batch_id = ? WHERE item_id = ? AND status = 'pending'`,
		newID, old.ItemID); err != nil {
		t.Fatalf("claim segments of item %d: %v", old.ItemID, err)
	}
	segs, err := s.ListSegmentsByItem(ctx, old.ItemID)
	if err != nil {
		t.Fatalf("ListSegmentsByItem: %v", err)
	}
	var batch []Segment
	for _, g := range segs {
		if g.BatchID != nil && *g.BatchID == newID && g.Status == "processing" {
			batch = append(batch, g)
		}
	}
	return Batch{ID: newID, ItemID: old.ItemID, Mode: old.Mode, Segments: batch}
}

// cardTitles returns the titles of the cards of an item, in id order.
func cardTitles(ctx context.Context, t *testing.T, s *Store, itemID int64) []string {
	t.Helper()
	rows, err := s.db.QueryContext(ctx, `SELECT title FROM cards WHERE item_id = ? ORDER BY id`, itemID)
	if err != nil {
		t.Fatalf("read card titles of item %d: %v", itemID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatalf("scan card title: %v", err)
		}
		out = append(out, title)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read card titles of item %d: %v", itemID, err)
	}
	return out
}

// TestRequeuedSegmentsKeepOldCardsSearchable checks that between the re-queue and the save of
// the new result the old cards stay in the table and the FTS index (FR-027).
//
// @created-by T045
// @spec FR-027
func TestRequeuedSegmentsKeepOldCardsSearchable(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "requeue-keep", nil)
	oldIDs, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: []CardInput{answerCard("Oldcard", "")}})
	if err != nil {
		t.Fatalf("ApplyCardResult (old): %v", err)
	}

	requeueByHand(ctx, t, s, itemID)
	_ = claimByHand(ctx, t, s, b) // a new batch exists, but its result is not saved yet

	if got := cardTitles(ctx, t, s, itemID); len(got) != 1 || got[0] != "Oldcard" {
		t.Errorf("cards after re-queue = %v, want [Oldcard]", got)
	}
	if got := ftsMatch(ctx, t, s, "Oldcard"); len(got) != 1 || got[0] != oldIDs[0] {
		t.Errorf("search for Oldcard = %v, want [%d]", got, oldIDs[0])
	}
}

// TestApplyCardResultReplacesOldBatchCards checks that saving the result of a new batch for
// re-queued segments deletes the old cards of these segments and their FTS rows in the same
// transaction, and that the new cards are searchable (FR-027).
//
// @created-by T045
// @spec FR-027
func TestApplyCardResultReplacesOldBatchCards(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "requeue-replace", nil)
	oldIDs, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: []CardInput{answerCard("Oldcard", ""), answerCard("Oldtwo", "")}})
	if err != nil {
		t.Fatalf("ApplyCardResult (old): %v", err)
	}

	requeueByHand(ctx, t, s, itemID)
	nb := claimByHand(ctx, t, s, b)
	newIDs, err := s.ApplyCardResult(ctx, CardResult{Batch: nb, Cards: []CardInput{answerCard("Newcard", "")}})
	if err != nil {
		t.Fatalf("ApplyCardResult (new): %v", err)
	}

	if got := cardTitles(ctx, t, s, itemID); len(got) != 1 || got[0] != "Newcard" {
		t.Errorf("cards after save = %v, want [Newcard]", got)
	}
	for _, old := range []string{"Oldcard", "Oldtwo"} {
		if got := ftsMatch(ctx, t, s, old); len(got) != 0 {
			t.Errorf("search for %s = %v, want none (old FTS row removed)", old, got)
		}
	}
	if got := ftsMatch(ctx, t, s, "Newcard"); len(got) != 1 || got[0] != newIDs[0] {
		t.Errorf("search for Newcard = %v, want [%d]", got, newIDs[0])
	}
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards WHERE id IN (?, ?)`, oldIDs[0], oldIDs[1]); n != 0 {
		t.Errorf("%d old cards remain, want 0", n)
	}
	ftsIntegrityCheck(ctx, t, s)
}

// TestApplyCardResultKeepsCardsOfOtherSegments checks that the delete of old cards touches only
// the segments of the saved batch: the cards of another item stay.
//
// @created-by T045
// @spec FR-027
func TestApplyCardResultKeepsCardsOfOtherSegments(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "requeue-target", nil)
	otherID, ob := processingBatch(ctx, t, s, src, "requeue-other", nil)
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: []CardInput{answerCard("Oldcard", "")}}); err != nil {
		t.Fatalf("ApplyCardResult (target): %v", err)
	}
	otherIDs, err := s.ApplyCardResult(ctx, CardResult{Batch: ob, Cards: []CardInput{answerCard("Bystander", "")}})
	if err != nil {
		t.Fatalf("ApplyCardResult (other): %v", err)
	}

	requeueByHand(ctx, t, s, itemID)
	nb := claimByHand(ctx, t, s, b)
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: nb, Cards: []CardInput{answerCard("Newcard", "")}}); err != nil {
		t.Fatalf("ApplyCardResult (new): %v", err)
	}

	if got := cardTitles(ctx, t, s, otherID); len(got) != 1 || got[0] != "Bystander" {
		t.Errorf("cards of the other item = %v, want [Bystander]", got)
	}
	if got := ftsMatch(ctx, t, s, "Bystander"); len(got) != 1 || got[0] != otherIDs[0] {
		t.Errorf("search for Bystander = %v, want [%d]", got, otherIDs[0])
	}
}

// TestRequeueWholeBatchKeepsEverySegmentCarded checks FR-025 and FR-027 on the real data shape: a
// batch of two segments has cards that point only to the first segment. After a version bump the
// profile list holds both segments, the re-queue moves both, and the save of the new batch result
// leaves no segment without a card.
//
// @created-by REVIEW-FIX-7
// @spec FR-025, FR-027
func TestRequeueWholeBatchKeepsEverySegmentCarded(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	if err := execSQL(ctx, s, `UPDATE sources SET kind = 'markdown' WHERE id = ?`, src); err != nil {
		t.Fatalf("make the source markdown: %v", err)
	}
	itemID, b := processingBatch(ctx, t, s, src, "whole-batch", nil)
	if len(b.Segments) != 2 || b.ID != b.Segments[0].ID {
		t.Fatalf("test batch = id %d with %d segments, want the first segment id and 2 segments", b.ID, len(b.Segments))
	}
	in := answerCard("Oldcard", "")
	in.Card.ProfileID, in.Card.ProfileVersion = "runbook", 1
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: b, Cards: []CardInput{in}}); err != nil {
		t.Fatalf("ApplyCardResult (old): %v", err)
	}
	// The real shape: the card points to the first segment only.
	if n := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards WHERE segment_id = ? AND batch_id = ?`, b.ID, b.ID); n != 1 {
		t.Fatalf("cards of the first segment = %d, want 1", n)
	}

	listed, err := s.ProfileCardSegments(ctx)
	if err != nil {
		t.Fatalf("ProfileCardSegments: %v", err)
	}
	var ids []int64
	for _, p := range listed {
		if p.ProfileID != "runbook" || p.ProfileVersion != 1 {
			t.Errorf("segment %d profile = %s v%d, want runbook v1", p.SegmentID, p.ProfileID, p.ProfileVersion)
		}
		ids = append(ids, p.SegmentID)
	}
	if want := []int64{b.Segments[0].ID, b.Segments[1].ID}; !slices.Equal(ids, want) {
		t.Fatalf("listed segments = %v, want every segment of the batch %v", ids, want)
	}

	if n, err := s.RequeueSegments(ctx, ids); err != nil || n != 2 {
		t.Fatalf("RequeueSegments = %d, %v; want 2", n, err)
	}
	nb := claimByHand(ctx, t, s, b)
	if len(nb.Segments) != 2 {
		t.Fatalf("new batch has %d segments, want 2", len(nb.Segments))
	}
	newIn := answerCard("Newcard", "")
	newIn.Card.ProfileID, newIn.Card.ProfileVersion = "runbook", 2
	if _, err := s.ApplyCardResult(ctx, CardResult{Batch: nb, Cards: []CardInput{newIn}}); err != nil {
		t.Fatalf("ApplyCardResult (new): %v", err)
	}

	if got := cardTitles(ctx, t, s, itemID); len(got) != 1 || got[0] != "Newcard" {
		t.Errorf("cards after save = %v, want [Newcard]", got)
	}
	// Every segment still finds its cards, now with the new version.
	after, err := s.ProfileCardSegments(ctx)
	if err != nil {
		t.Fatalf("ProfileCardSegments (after): %v", err)
	}
	if len(after) != 2 {
		t.Fatalf("segments with cards after save = %+v, want both", after)
	}
	for _, p := range after {
		if p.ProfileVersion != 2 {
			t.Errorf("segment %d version = %d, want 2", p.SegmentID, p.ProfileVersion)
		}
	}
}
