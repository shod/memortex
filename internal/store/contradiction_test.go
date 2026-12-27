package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// contradictionNow is the fixed clock of the contradiction tests.
//
// @created-by T003
var contradictionNow = time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

// cdSeed holds a store and helpers that create cards for the contradiction tests.
//
// @created-by T003
type cdSeed struct {
	t         *testing.T
	s         *Store
	sourceID  int64
	projectID int64
	n         int
}

// newCDSeed opens a temp store with one source and one project.
//
// @created-by T003
func newCDSeed(t *testing.T) *cdSeed {
	t.Helper()
	s, _ := openCardsStore(t)
	var sourceID int64
	if err := s.db.QueryRowContext(t.Context(), `SELECT id FROM sources LIMIT 1`).Scan(&sourceID); err != nil {
		t.Fatalf("source id: %v", err)
	}
	pid, err := s.UpsertProject(t.Context(), Project{Slug: "alpha", Name: "alpha"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	return &cdSeed{t: t, s: s, sourceID: sourceID, projectID: pid}
}

// card creates a decision card. project 0 means no project. minutes sets occurred_at.
//
// @created-by T003
func (g *cdSeed) card(title, summary string, project int64, minutes int) Card {
	g.t.Helper()
	g.n++
	c := validCard(insertItem(g.t.Context(), g.t, g.s, g.sourceID, fmt.Sprintf("cd-%d", g.n)))
	c.Type = "decision"
	c.Title = title
	c.Summary = summary
	c.OccurredAt = contradictionNow.Add(time.Duration(minutes) * time.Minute)
	if project != 0 {
		c.ProjectID = &project
	}
	id, err := g.s.CreateCard(g.t.Context(), c)
	if err != nil {
		g.t.Fatalf("CreateCard %q: %v", title, err)
	}
	stored, err := g.s.GetCard(g.t.Context(), id)
	if err != nil {
		g.t.Fatalf("GetCard %d: %v", id, err)
	}
	return stored
}

// reprocess simulates a batch re-process: the card gets a new id and keeps its uid.
//
// @created-by T003
func (g *cdSeed) reprocess(c Card) Card {
	g.t.Helper()
	ctx := g.t.Context()
	if err := g.s.DeleteCard(ctx, c.ID); err != nil {
		g.t.Fatalf("DeleteCard: %v", err)
	}
	n := g.card(c.Title, c.Summary, g.projectID, int(c.OccurredAt.Sub(contradictionNow)/time.Minute))
	if _, err := g.s.db.ExecContext(ctx, `UPDATE cards SET uid = ? WHERE id = ?`, c.UID, n.ID); err != nil {
		g.t.Fatalf("restore uid: %v", err)
	}
	n.UID = c.UID
	return n
}

// textHash is the expected text hash of a card (data-model: contradiction_scans).
//
// @created-by T003
func textHash(c Card) string {
	sum := sha256.Sum256([]byte(c.Title + "\n" + c.Summary))
	return hex.EncodeToString(sum[:])
}

// queueUIDs returns the uids that ScanQueue returns.
//
// @created-by T003
func queueUIDs(t *testing.T, s *Store, now time.Time) []string {
	t.Helper()
	got, err := s.ScanQueue(t.Context(), now, 100)
	if err != nil {
		t.Fatalf("ScanQueue: %v", err)
	}
	uids := make([]string, 0, len(got))
	for _, c := range got {
		uids = append(uids, c.UID)
	}
	return uids
}

// sameStrings reports whether two string slices are equal.
//
// @created-by T003
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// pairVerdict reads the stored verdict of a pair, or "" when there is no row.
//
// @created-by T003
func pairVerdict(t *testing.T, s *Store, older, newer string) string {
	t.Helper()
	var v string
	err := s.db.QueryRowContext(t.Context(),
		`SELECT verdict FROM contradiction_pairs WHERE older_uid = ? AND newer_uid = ?`, older, newer).Scan(&v)
	if err != nil {
		return ""
	}
	return v
}

// scanResult builds a ScanResult for the newer card with one pair verdict.
//
// @created-by T003
func scanResult(older, newer Card, verdict string) ScanResult {
	return ScanResult{
		CardUID:  newer.UID,
		TextHash: textHash(newer),
		Pairs: []PairVerdict{{
			OlderUID: older.UID, NewerUID: newer.UID,
			OlderHash: textHash(older), NewerHash: textHash(newer),
			Verdict: verdict, Reason: "because",
		}},
		Calls: []ContradictionCall{{
			OlderUID: older.UID, NewerUID: newer.UID, Attempt: 1,
			Provider: "p", Model: "m", PromptVersion: 1, TokensIn: 10, TokensOut: 5,
			CostUSD: 0.001, CostReported: true, Outcome: "verdict",
			StartedAt: contradictionNow, EndedAt: contradictionNow.Add(time.Second),
			BudgetDay: "2026-05-01",
		}},
		ScannedAt: contradictionNow,
	}
}

// TestContradictionMigrationCreatesTablesAndSettings checks migration 0006.
//
// @created-by T003
// @spec FR-013
func TestContradictionMigrationCreatesTablesAndSettings(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, filepath.Join(t.TempDir(), "brain.sqlite"), ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	requireSchemaVersion(t, s)
	for _, table := range []string{"contradiction_scans", "contradiction_pairs", "contradiction_calls"} {
		if n := countRows(t, s, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table); n != 1 {
			t.Errorf("table %s: %d found, want 1", table, n)
		}
	}
	if n := countRows(t, s, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'contradiction_calls' AND sql LIKE '%budget_day%'`); n != 1 {
		t.Errorf("budget_day index on contradiction_calls: %d found, want 1", n)
	}
	for key, want := range map[string]string{"contradict.max_pairs": "3", "contradict.daily_usd": "0.20"} {
		got, ok, err := s.GetSetting(ctx, key)
		if err != nil || !ok {
			t.Errorf("GetSetting(%s) = %q, %v, %v; want seeded", key, got, ok, err)
			continue
		}
		if got != want {
			t.Errorf("setting %s = %q, want %q", key, got, want)
		}
	}
}

// TestScanQueueSelectsCardsThatNeedAScan checks the queue rules and the order.
//
// @created-by T003
// @spec FR-001
func TestScanQueueSelectsCardsThatNeedAScan(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	fresh := g.card("Fresh", "no scan row", g.projectID, 0)
	changed := g.card("Changed", "hash changed", g.projectID, 1)
	due := g.card("Due", "retry is due", g.projectID, 2)
	g.card("NoProject", "never scanned", 0, 3)
	doneSame := g.card("DoneSame", "scanned already", g.projectID, 4)
	failedSame := g.card("FailedSame", "failed with same hash", g.projectID, 5)
	notDue := g.card("NotDue", "retry later", g.projectID, 6)
	failedChanged := g.card("FailedChanged", "failed, text changed", g.projectID, 7)

	rec := func(c Card, hash, status string, next *string) {
		t.Helper()
		if _, err := g.s.db.ExecContext(ctx,
			`INSERT INTO contradiction_scans(card_uid, text_hash, status, attempts, next_attempt_at, scanned_at)
			 VALUES (?, ?, ?, 1, ?, '2026-05-01T00:00:00Z')`, c.UID, hash, status, next); err != nil {
			t.Fatalf("seed scan row: %v", err)
		}
	}
	past, future := "2026-05-01T11:00:00Z", "2026-05-01T13:00:00Z"
	rec(changed, "old-hash", "done", nil)
	rec(due, textHash(due), "retry", &past)
	rec(doneSame, textHash(doneSame), "done", nil)
	rec(failedSame, textHash(failedSame), "failed", nil)
	rec(notDue, textHash(notDue), "retry", &future)
	rec(failedChanged, "old-hash", "failed", nil)

	// newest first: occurred_at DESC, id DESC.
	want := []string{failedChanged.UID, due.UID, changed.UID, fresh.UID}
	got := queueUIDs(t, g.s, contradictionNow)
	if !sameStrings(got, want) {
		t.Errorf("ScanQueue uids = %v, want %v", got, want)
	}

	cards, err := g.s.ScanQueue(ctx, contradictionNow, 2)
	if err != nil {
		t.Fatalf("ScanQueue limit: %v", err)
	}
	if len(cards) != 2 {
		t.Fatalf("ScanQueue limit 2 returned %d cards", len(cards))
	}
	if cards[0].TextHash != textHash(failedChanged) || cards[0].ProjectID != g.projectID || cards[0].ID != failedChanged.ID {
		t.Errorf("first queue card = %+v, want id %d with its hash and project", cards[0], failedChanged.ID)
	}
}

// TestRecordScanWritesEverythingInOneTransaction checks the rows and the links of a scan.
//
// @created-by T003
// @spec FR-002
// @spec FR-013
func TestRecordScanWritesEverythingInOneTransaction(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	newer := g.card("Use B", "we use B instead", g.projectID, 10)
	other := g.card("Use C", "we use C", g.projectID, 20)

	res := scanResult(older, newer, "supersedes")
	res.Pairs = append(res.Pairs, PairVerdict{
		OlderUID: other.UID, NewerUID: newer.UID,
		OlderHash: textHash(other), NewerHash: textHash(newer), Verdict: "none",
	})
	if err := g.s.RecordScan(ctx, res); err != nil {
		t.Fatalf("RecordScan: %v", err)
	}

	if n := countRows(t, g.s, `SELECT COUNT(*) FROM contradiction_pairs`); n != 2 {
		t.Errorf("pair rows = %d, want 2", n)
	}
	if got := pairVerdict(t, g.s, older.UID, newer.UID); got != "supersedes" {
		t.Errorf("pair verdict = %q, want supersedes", got)
	}
	if n := countRows(t, g.s,
		`SELECT COUNT(*) FROM card_links WHERE src_card_id = ? AND dst_card_id = ? AND relation = 'supersedes' AND origin = 'auto'`,
		newer.ID, older.ID); n != 1 {
		t.Errorf("supersedes link newer->older = %d rows, want 1", n)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links`); n != 1 {
		t.Errorf("card_links rows = %d, want 1 (verdict none adds no link)", n)
	}
	var status, hash string
	if err := g.s.db.QueryRowContext(ctx,
		`SELECT status, text_hash FROM contradiction_scans WHERE card_uid = ?`, newer.UID).Scan(&status, &hash); err != nil {
		t.Fatalf("read scan row: %v", err)
	}
	if status != "done" || hash != textHash(newer) {
		t.Errorf("scan row = %q, %q; want done and the text hash", status, hash)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM contradiction_calls WHERE outcome = 'verdict' AND budget_day = '2026-05-01'`); n != 1 {
		t.Errorf("call rows = %d, want 1", n)
	}

	// The scanned card leaves the queue.
	for _, uid := range queueUIDs(t, g.s, contradictionNow) {
		if uid == newer.UID {
			t.Errorf("scanned card %s is still in the queue", uid)
		}
	}
}

// TestRecordScanConflictsLinksBothWays checks that a conflict makes two auto links.
//
// @created-by T003
// @spec FR-003
func TestRecordScanConflictsLinksBothWays(t *testing.T) {
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	newer := g.card("Use B", "we use B too", g.projectID, 10)
	if err := g.s.RecordScan(t.Context(), scanResult(older, newer, "conflicts")); err != nil {
		t.Fatalf("RecordScan: %v", err)
	}
	for _, dir := range [][2]int64{{older.ID, newer.ID}, {newer.ID, older.ID}} {
		if n := countRows(t, g.s,
			`SELECT COUNT(*) FROM card_links WHERE src_card_id = ? AND dst_card_id = ? AND relation = 'conflicts' AND origin = 'auto'`,
			dir[0], dir[1]); n != 1 {
			t.Errorf("conflicts link %d->%d = %d rows, want 1", dir[0], dir[1], n)
		}
	}
}

// TestRecordScanRollsBackOnError checks that a failed scan leaves no partial rows.
//
// @created-by T003
// @spec FR-002
func TestRecordScanRollsBackOnError(t *testing.T) {
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	newer := g.card("Use B", "we use B", g.projectID, 10)
	res := scanResult(older, newer, "supersedes")
	res.Pairs = append(res.Pairs, PairVerdict{
		OlderUID: older.UID, NewerUID: "other", OlderHash: "h", NewerHash: "h", Verdict: "bogus",
	})
	if err := g.s.RecordScan(t.Context(), res); err == nil {
		t.Fatal("RecordScan with an invalid verdict returned nil")
	}
	for _, table := range []string{"contradiction_pairs", "contradiction_scans", "contradiction_calls", "card_links"} {
		if n := countRows(t, g.s, `SELECT COUNT(*) FROM `+table); n != 0 {
			t.Errorf("%s rows = %d after a failed scan, want 0", table, n)
		}
	}
}

// TestRecordScanKeepsRejectedVerdict checks that a rejected pair is never overwritten.
//
// @created-by T003
// @spec FR-011
func TestRecordScanKeepsRejectedVerdict(t *testing.T) {
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	newer := g.card("Use B", "we use B", g.projectID, 10)
	if err := g.s.RecordScan(t.Context(), scanResult(older, newer, "supersedes")); err != nil {
		t.Fatalf("RecordScan: %v", err)
	}
	if _, err := g.s.RejectContradiction(t.Context(), older.ID, newer.ID); err != nil {
		t.Fatalf("RejectContradiction: %v", err)
	}

	// A later scan with changed hashes says "conflicts"; the rejection stays.
	res := scanResult(older, newer, "conflicts")
	res.Pairs[0].OlderHash, res.Pairs[0].NewerHash = "changed-1", "changed-2"
	if err := g.s.RecordScan(t.Context(), res); err != nil {
		t.Fatalf("RecordScan again: %v", err)
	}
	if got := pairVerdict(t, g.s, older.UID, newer.UID); got != "rejected" {
		t.Errorf("pair verdict = %q, want rejected", got)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links WHERE relation IN ('supersedes', 'conflicts')`); n != 0 {
		t.Errorf("auto links = %d after a rejected pair was scanned again, want 0", n)
	}
}

// TestRejectedPairIsSymmetric checks that a rejection holds when the pair comes in the
// other order, as happens when two cards share occurred_at and get new ids on re-process.
//
// @created-by T003
// @spec FR-011
func TestRejectedPairIsSymmetric(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	cardA := g.card("Use A", "we use A", g.projectID, 0)
	cardB := g.card("Use B", "we use B", g.projectID, 10)
	if err := g.s.RecordScan(ctx, scanResult(cardA, cardB, "supersedes")); err != nil {
		t.Fatalf("RecordScan: %v", err)
	}
	if _, err := g.s.RejectContradiction(ctx, cardA.ID, cardB.ID); err != nil {
		t.Fatalf("RejectContradiction: %v", err)
	}

	// The pair comes again with the roles flipped.
	if err := g.s.RecordScan(ctx, scanResult(cardB, cardA, "supersedes")); err != nil {
		t.Fatalf("RecordScan flipped: %v", err)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links WHERE relation IN ('supersedes', 'conflicts')`); n != 0 {
		t.Errorf("auto links = %d for a rejected pair in the other order, want 0", n)
	}
	if got := pairVerdict(t, g.s, cardB.UID, cardA.UID); got != "" {
		t.Errorf("flipped pair row = %q, want no row", got)
	}

	// StoredVerdicts reports the rejection for both cards, in the asked card's view.
	for _, probe := range []struct{ asked, other Card }{{cardB, cardA}, {cardA, cardB}} {
		verdicts, err := g.s.StoredVerdicts(ctx, probe.asked.UID)
		if err != nil {
			t.Fatalf("StoredVerdicts: %v", err)
		}
		found := false
		for _, v := range verdicts {
			if v.OlderUID == probe.other.UID && v.NewerUID == probe.asked.UID && v.Verdict == "rejected" {
				found = true
			}
		}
		if !found {
			t.Errorf("StoredVerdicts(%s) = %+v, want a rejected pair with %s", probe.asked.UID, verdicts, probe.other.UID)
		}
	}

	// ReapplyVerdicts creates no link for a rejected pair.
	if n, err := g.s.ReapplyVerdicts(ctx); err != nil || n != 0 {
		t.Errorf("ReapplyVerdicts = %d, %v; want 0, nil", n, err)
	}
}

// TestScanQueueReportsAttempts checks that the queue shows the failed attempt count.
//
// @created-by T003
// @spec FR-007
func TestScanQueueReportsAttempts(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	c := g.card("Use B", "we use B", g.projectID, 10)
	got, err := g.s.ScanQueue(ctx, contradictionNow, 10)
	if err != nil || len(got) != 1 || got[0].Attempts != 0 {
		t.Fatalf("new card queue = %+v, %v; want one card with Attempts 0", got, err)
	}

	next := contradictionNow.Add(5 * time.Minute)
	if err := g.s.RecordScanFailure(ctx, c.UID, textHash(c), "boom", &next, nil); err != nil {
		t.Fatalf("RecordScanFailure: %v", err)
	}
	got, err = g.s.ScanQueue(ctx, next.Add(time.Second), 10)
	if err != nil || len(got) != 1 || got[0].Attempts != 1 {
		t.Fatalf("retry card queue = %+v, %v; want one card with Attempts 1", got, err)
	}

	// A changed text hash restarts the count.
	if _, err := g.s.db.ExecContext(ctx, `UPDATE cards SET summary = 'we use B now' WHERE id = ?`, c.ID); err != nil {
		t.Fatalf("update card: %v", err)
	}
	got, err = g.s.ScanQueue(ctx, contradictionNow, 10)
	if err != nil || len(got) != 1 || got[0].Attempts != 0 {
		t.Fatalf("changed card queue = %+v, %v; want one card with Attempts 0", got, err)
	}
}

// TestRecordScanFailureSetsRetryOrFailed checks both failure states.
//
// @created-by T003
// @spec FR-012
func TestRecordScanFailureSetsRetryOrFailed(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	c := g.card("Use B", "we use B", g.projectID, 10)
	call := ContradictionCall{
		OlderUID: "older", NewerUID: c.UID, Attempt: 1, Provider: "p", Model: "m", PromptVersion: 1,
		Outcome: "error", Error: "boom", StartedAt: contradictionNow, EndedAt: contradictionNow, BudgetDay: "2026-05-01",
	}

	next := contradictionNow.Add(5 * time.Minute)
	if err := g.s.RecordScanFailure(ctx, c.UID, textHash(c), "boom", &next, []ContradictionCall{call}); err != nil {
		t.Fatalf("RecordScanFailure retry: %v", err)
	}
	var status string
	var attempts int
	var nextText, lastErr *string
	read := func() {
		t.Helper()
		if err := g.s.db.QueryRowContext(ctx,
			`SELECT status, attempts, next_attempt_at, last_error FROM contradiction_scans WHERE card_uid = ?`,
			c.UID).Scan(&status, &attempts, &nextText, &lastErr); err != nil {
			t.Fatalf("read scan row: %v", err)
		}
	}
	read()
	if status != "retry" || attempts != 1 || nextText == nil || lastErr == nil || *lastErr != "boom" {
		t.Errorf("after retry: status=%q attempts=%d next=%v err=%v", status, attempts, nextText, lastErr)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM contradiction_calls WHERE outcome = 'error'`); n != 1 {
		t.Errorf("call rows = %d, want 1", n)
	}
	// Not due yet, then due.
	if got := queueUIDs(t, g.s, contradictionNow); sameStrings(got, []string{c.UID}) {
		t.Error("retry card is in the queue before next_attempt_at")
	}
	if got := queueUIDs(t, g.s, next.Add(time.Second)); !sameStrings(got, []string{c.UID}) {
		t.Errorf("queue after next_attempt_at = %v, want the card", got)
	}

	if err := g.s.RecordScanFailure(ctx, c.UID, textHash(c), "boom again", nil, nil); err != nil {
		t.Fatalf("RecordScanFailure failed: %v", err)
	}
	read()
	if status != "failed" || attempts != 2 || nextText != nil {
		t.Errorf("after final failure: status=%q attempts=%d next=%v", status, attempts, nextText)
	}
	if got := queueUIDs(t, g.s, next.Add(24*time.Hour)); len(got) != 0 {
		t.Errorf("failed card with the same hash is in the queue: %v", got)
	}
}

// TestRejectContradictionDeletesOnlyAutoLinks checks the removal rules and the count.
//
// @created-by T003
// @spec FR-010
func TestRejectContradictionDeletesOnlyAutoLinks(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	a := g.card("Use A", "we use A", g.projectID, 0)
	b := g.card("Use B", "we use B", g.projectID, 10)
	c := g.card("Use C", "we use C", g.projectID, 20)

	for _, l := range []CardLink{
		{SrcCardID: b.ID, DstCardID: a.ID, Relation: "supersedes", Origin: "auto"},
		{SrcCardID: a.ID, DstCardID: b.ID, Relation: "conflicts", Origin: "auto"},
		{SrcCardID: b.ID, DstCardID: a.ID, Relation: "related", Origin: "auto"},
		{SrcCardID: a.ID, DstCardID: b.ID, Relation: "fixes", Origin: "manual"},
		{SrcCardID: c.ID, DstCardID: a.ID, Relation: "supersedes", Origin: "auto"},
	} {
		if err := g.s.UpsertCardLink(ctx, l); err != nil {
			t.Fatalf("UpsertCardLink %+v: %v", l, err)
		}
	}

	removed, err := g.s.RejectContradiction(ctx, a.ID, b.ID)
	if err != nil {
		t.Fatalf("RejectContradiction: %v", err)
	}
	if removed != 2 {
		t.Errorf("removed = %d, want 2", removed)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links`); n != 3 {
		t.Errorf("card_links rows = %d, want 3 (related, manual fixes, other pair kept)", n)
	}
	if got := pairVerdict(t, g.s, a.UID, b.UID); got != "rejected" {
		t.Errorf("pair verdict = %q, want rejected", got)
	}
}

// TestRejectContradictionNoLinksChangesNothing checks that a call with 0 links
// returns 0 and writes no pair row.
//
// @created-by T003
// @spec FR-010
func TestRejectContradictionNoLinksChangesNothing(t *testing.T) {
	g := newCDSeed(t)
	a := g.card("Use A", "we use A", g.projectID, 0)
	b := g.card("Use B", "we use B", g.projectID, 10)
	removed, err := g.s.RejectContradiction(t.Context(), a.ID, b.ID)
	if err != nil || removed != 0 {
		t.Fatalf("RejectContradiction = %d, %v; want 0, nil", removed, err)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM contradiction_pairs`); n != 0 {
		t.Errorf("pair rows = %d, want 0", n)
	}
}

// TestReapplyVerdictsAfterReprocess checks that stored verdicts with equal hashes
// create the links again for the new card ids.
//
// @created-by T003
// @spec FR-005
func TestReapplyVerdictsAfterReprocess(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	newer := g.card("Use B", "we use B", g.projectID, 10)
	if err := g.s.RecordScan(ctx, scanResult(older, newer, "supersedes")); err != nil {
		t.Fatalf("RecordScan: %v", err)
	}

	newer2 := g.reprocess(newer)
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links`); n != 0 {
		t.Fatalf("links after delete = %d, want 0 (cascade)", n)
	}
	created, err := g.s.ReapplyVerdicts(ctx)
	if err != nil {
		t.Fatalf("ReapplyVerdicts: %v", err)
	}
	if created != 1 {
		t.Errorf("created = %d, want 1", created)
	}
	if n := countRows(t, g.s,
		`SELECT COUNT(*) FROM card_links WHERE src_card_id = ? AND dst_card_id = ? AND relation = 'supersedes' AND origin = 'auto'`,
		newer2.ID, older.ID); n != 1 {
		t.Errorf("supersedes link new id -> older = %d rows, want 1", n)
	}

	// A second run adds nothing.
	if created, err = g.s.ReapplyVerdicts(ctx); err != nil || created != 0 {
		t.Errorf("second ReapplyVerdicts = %d, %v; want 0, nil", created, err)
	}

	got, err := g.s.StoredVerdicts(ctx, newer.UID)
	if err != nil {
		t.Fatalf("StoredVerdicts: %v", err)
	}
	if len(got) != 1 || got[0].OlderUID != older.UID || got[0].Verdict != "supersedes" ||
		got[0].NewerHash != textHash(newer) || got[0].OlderHash != textHash(older) {
		t.Errorf("StoredVerdicts = %+v, want the supersedes pair with both hashes", got)
	}
}

// TestReapplyVerdictsSkipsChangedTextAndRejected checks that a changed hash, a
// verdict none and a rejected pair create no links.
//
// @created-by T003
// @spec FR-005
// @spec FR-011
func TestReapplyVerdictsSkipsChangedTextAndRejected(t *testing.T) {
	ctx := t.Context()
	g := newCDSeed(t)
	older := g.card("Use A", "we use A", g.projectID, 0)
	changed := g.card("Use B", "we use B", g.projectID, 10)
	rejected := g.card("Use C", "we use C", g.projectID, 20)
	none := g.card("Use D", "we use D", g.projectID, 30)
	for _, c := range []Card{changed, rejected, none} {
		if err := g.s.RecordScan(ctx, scanResult(older, c, "supersedes")); err != nil {
			t.Fatalf("RecordScan %s: %v", c.Title, err)
		}
	}
	if _, err := g.s.RejectContradiction(ctx, older.ID, rejected.ID); err != nil {
		t.Fatalf("RejectContradiction: %v", err)
	}
	if _, err := g.s.db.ExecContext(ctx,
		`UPDATE contradiction_pairs SET verdict = 'none' WHERE newer_uid = ?`, none.UID); err != nil {
		t.Fatalf("set none: %v", err)
	}
	if _, err := g.s.db.ExecContext(ctx,
		`UPDATE cards SET summary = 'we use B, changed' WHERE id = ?`, changed.ID); err != nil {
		t.Fatalf("change text: %v", err)
	}
	if _, err := g.s.db.ExecContext(ctx, `DELETE FROM card_links`); err != nil {
		t.Fatalf("clear links: %v", err)
	}

	created, err := g.s.ReapplyVerdicts(ctx)
	if err != nil {
		t.Fatalf("ReapplyVerdicts: %v", err)
	}
	if created != 0 {
		t.Errorf("created = %d, want 0", created)
	}
	if n := countRows(t, g.s, `SELECT COUNT(*) FROM card_links`); n != 0 {
		t.Errorf("card_links rows = %d, want 0", n)
	}
}

// TestContradictionWritesFailOnReadOnlyStore checks ErrReadOnly for every write.
//
// @created-by T003
func TestContradictionWritesFailOnReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := Open(ctx, path, ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	next := contradictionNow
	_, rejectErr := ro.RejectContradiction(ctx, 1, 2)
	_, reapplyErr := ro.ReapplyVerdicts(ctx)
	checks := map[string]error{
		"RecordScan":          ro.RecordScan(ctx, ScanResult{CardUID: "u", TextHash: "h"}),
		"RecordScanFailure":   ro.RecordScanFailure(ctx, "u", "h", "x", &next, nil),
		"RejectContradiction": rejectErr,
		"ReapplyVerdicts":     reapplyErr,
	}
	for name, err := range checks {
		if !errors.Is(err, ErrReadOnly) {
			t.Errorf("%s err = %v, want ErrReadOnly", name, err)
		}
	}
}

// @created-by T016
func TestRecordContradictionCalls(t *testing.T) {
	g := newCDSeed(t)
	ctx := t.Context()
	call := ContradictionCall{
		OlderUID: "o", NewerUID: "n", Attempt: 1, Provider: "fake", Model: "m", PromptVersion: 1,
		CostUSD: 0.25, Outcome: "verdict", StartedAt: contradictionNow, EndedAt: contradictionNow,
		BudgetDay: "2026-05-01",
	}
	if err := g.s.RecordContradictionCalls(ctx, []ContradictionCall{call, call}); err != nil {
		t.Fatalf("RecordContradictionCalls: %v", err)
	}
	cost, err := g.s.ContradictionCostForDay(ctx, "2026-05-01")
	if err != nil || cost != 0.5 {
		t.Errorf("cost = %v, %v; want 0.5", cost, err)
	}
	var scans int
	if err := g.s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM contradiction_scans`).Scan(&scans); err != nil || scans != 0 {
		t.Errorf("scan rows = %d, %v; want 0", scans, err)
	}
	if err := g.s.RecordContradictionCalls(ctx, nil); err != nil {
		t.Errorf("empty list: %v", err)
	}

	path := filepath.Join(t.TempDir(), "ro.sqlite")
	rw, err := Open(ctx, path, ReadWrite, testInstance())
	if err != nil {
		t.Fatalf("open rw: %v", err)
	}
	_ = rw.Close()
	ro, err := Open(ctx, path, ReadOnly, testInstance())
	if err != nil {
		t.Fatalf("open ro: %v", err)
	}
	defer func() { _ = ro.Close() }()
	if err := ro.RecordContradictionCalls(ctx, []ContradictionCall{call}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only error = %v, want ErrReadOnly", err)
	}
}
