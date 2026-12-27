package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"testing"
)

// profileRows is the catalog of a small bundle for the state tests.
func profileRows() []ProfileRow {
	return []ProfileRow{
		{ID: "default", Version: 1, ContentHash: "h-default", Layer: "builtin", State: "active"},
		{ID: "runbook", Version: 2, ContentHash: "h-runbook", Layer: "bundle", State: "disabled"},
	}
}

// TestProfileStateSeedRead checks that a new store reads the seeded state row and no profiles.
//
// @created-by T023
// @spec FR-017
func TestProfileStateSeedRead(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)

	st, err := s.ProfileState(ctx)
	if err != nil {
		t.Fatalf("ProfileState: %v", err)
	}
	if st.BundleState != "none" || len(st.Problems) != 0 || st.CheckedAt != nil || st.RequeuedTotal != 0 {
		t.Errorf("seed state = %+v, want none, no problems, never checked, 0 requeued", st)
	}
	rows, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("ListProfiles = %v, want none", rows)
	}
}

// TestApplyProfilesWritesRowsAndState checks that ApplyProfiles writes the rows (sorted by id) and
// the state row, and that the state row reads back with the problems and the check time.
//
// @created-by T023
// @spec FR-017
func TestApplyProfilesWritesRowsAndState(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)

	problems := []ProfileProblem{{File: "profiles/runbook.yaml", Line: 7, Column: 3, Message: "card type \"outage\" is not declared"}}
	if err := s.ApplyProfiles(ctx, ProfilesInput{BundleState: "ok", Problems: problems, Rows: profileRows()}); err != nil {
		t.Fatalf("ApplyProfiles: %v", err)
	}

	rows, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if len(rows) != 2 || rows[0].ID != "default" || rows[1].ID != "runbook" {
		t.Fatalf("rows = %+v, want default then runbook", rows)
	}
	if rows[1].Version != 2 || rows[1].Layer != "bundle" || rows[1].State != "disabled" || rows[1].ContentHash != "h-runbook" {
		t.Errorf("runbook row = %+v", rows[1])
	}
	st, err := s.ProfileState(ctx)
	if err != nil {
		t.Fatalf("ProfileState: %v", err)
	}
	if st.BundleState != "ok" || !slices.Equal(st.Problems, problems) {
		t.Errorf("state = %+v, want ok with the problem", st)
	}
	if st.CheckedAt == nil || !st.CheckedAt.Equal(scopeClockAt) {
		t.Errorf("CheckedAt = %v, want %v", st.CheckedAt, scopeClockAt)
	}
}

// TestApplyProfilesReplacesRows checks that a second apply updates a changed row, removes a
// profile that left the catalog, writes the drift of the input and keeps requeued_total.
//
// @created-by T023
// @modified-by T050
// @spec FR-017
func TestApplyProfilesReplacesRows(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	if err := s.ApplyProfiles(ctx, ProfilesInput{BundleState: "ok", Rows: profileRows()}); err != nil {
		t.Fatal(err)
	}
	if err := execSQL(ctx, s, `UPDATE prompt_profiles SET drift = 5 WHERE id = 'default'`); err != nil {
		t.Fatal(err)
	}
	if err := execSQL(ctx, s, `UPDATE profile_state SET requeued_total = 42`); err != nil {
		t.Fatal(err)
	}

	next := []ProfileRow{{ID: "default", Version: 3, ContentHash: "h-new", Layer: "builtin", State: "active", Drift: 1}}
	if err := s.ApplyProfiles(ctx, ProfilesInput{BundleState: "ok", Rows: next}); err != nil {
		t.Fatal(err)
	}

	rows, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "default" || rows[0].Version != 3 || rows[0].ContentHash != "h-new" {
		t.Fatalf("rows = %+v, want only default v3", rows)
	}
	if rows[0].Drift != 1 {
		t.Errorf("drift = %d, want 1 (written from the input)", rows[0].Drift)
	}
	// A later apply with drift 0 clears it.
	next[0].Drift = 0
	if err := s.ApplyProfiles(ctx, ProfilesInput{BundleState: "ok", Rows: next}); err != nil {
		t.Fatal(err)
	}
	if rows, err = s.ListProfiles(ctx); err != nil || len(rows) != 1 || rows[0].Drift != 0 {
		t.Errorf("rows = %+v, err = %v, want drift 0 after a clearing apply", rows, err)
	}
	st, err := s.ProfileState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.RequeuedTotal != 42 {
		t.Errorf("RequeuedTotal = %d, want 42 (kept)", st.RequeuedTotal)
	}
}

// TestApplyProfilesReadOnly checks that a read-only store refuses the write.
//
// @created-by T023
func TestApplyProfilesReadOnly(t *testing.T) {
	s := openScopeStore(t)
	s.mode = ReadOnly
	if err := s.ApplyProfiles(t.Context(), ProfilesInput{BundleState: "ok"}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}

// seedProfileSegments inserts a markdown source and a Claude Code source with these segments:
//
//	1: item notes/a.md, carded, one card (default v1)
//	2: item notes/b.md, carded, one card (runbook v2)
//	3: item notes/b.md, carded, two cards (default v1 first, runbook v2 second)
//	4: item notes/c.md, pending, with an old card (runbook v1)
//	5: item notes/c.md, processing
//	6: item notes/c.md, skipped
//	7: item notes/c.md, failed
//	8: Claude Code item, carded, one card (default v1)
//
// @created-by T044
func seedProfileSegments(ctx context.Context, t *testing.T, s *Store) {
	t.Helper()
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'markdown', 'notes'), (2, 'claude_code', 'cc')`,
		`INSERT INTO items(id, source_id, external_id, kind, url, occurred_at) VALUES
			(1, 1, 'a', 'note', 'notes/a.md', '2026-11-01T10:00:00Z'),
			(2, 1, 'b', 'note', 'notes/b.md', '2026-11-01T10:00:00Z'),
			(3, 1, 'c', 'note', 'notes/c.md', '2026-11-01T10:00:00Z'),
			(4, 2, 'd', 'session', NULL, '2026-11-01T10:00:00Z')`,
	}
	segs := []struct {
		id, item, seq int
		status        string
	}{
		{1, 1, 0, "carded"},
		{2, 2, 0, "carded"},
		{3, 2, 1, "carded"},
		{4, 3, 0, "pending"},
		{5, 3, 1, "processing"},
		{6, 3, 2, "skipped"},
		{7, 3, 3, "failed"},
		{8, 4, 0, "carded"},
	}
	for _, g := range segs {
		n := strconv.Itoa(g.id)
		steps = append(steps, `INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, status)
			VALUES (`+n+`, `+strconv.Itoa(g.item)+`, `+strconv.Itoa(g.seq)+`, '2026-11-01T10:00:00Z',
			'2026-11-01T10:05:00Z', 't', 1, 'h`+n+`', '`+g.status+`')`)
	}
	cards := []struct {
		id, item, seg int
		profile       string
		version       int
	}{
		{1, 1, 1, "default", 1},
		{2, 2, 2, "runbook", 2},
		{3, 2, 3, "default", 1},
		{4, 2, 3, "runbook", 2},
		{5, 3, 4, "runbook", 1},
		{6, 4, 8, "default", 1},
	}
	for _, c := range cards {
		steps = append(steps, `INSERT INTO cards(id, item_id, segment_id, seq, title, summary, occurred_at, profile_id, profile_version)
			VALUES (`+strconv.Itoa(c.id)+`, `+strconv.Itoa(c.item)+`, `+strconv.Itoa(c.seg)+`, `+strconv.Itoa(c.id)+`,
			'C', 's', '2026-11-01T10:05:00Z', '`+c.profile+`', `+strconv.Itoa(c.version)+`)`)
	}
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
}

// segmentStatus reads the status of one segment.
//
// @created-by T044
func segmentStatus(ctx context.Context, t *testing.T, s *Store, id int64) string {
	t.Helper()
	var v string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM segments WHERE id = ?`, id).Scan(&v); err != nil {
		t.Fatalf("status of segment %d: %v", id, err)
	}
	return v
}

// TestProfileCardSegments checks that the list holds only carded markdown segments, one row per
// segment, with the item path and the profile of the first card, ordered by segment id.
//
// @created-by T044
// @spec FR-027
func TestProfileCardSegments(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedProfileSegments(ctx, t, s)

	got, err := s.ProfileCardSegments(ctx)
	if err != nil {
		t.Fatalf("ProfileCardSegments: %v", err)
	}
	want := []ProfileSegment{
		{SegmentID: 1, ItemPath: "notes/a.md", ProfileID: "default", ProfileVersion: 1},
		{SegmentID: 2, ItemPath: "notes/b.md", ProfileID: "runbook", ProfileVersion: 2},
		// Segment 3 has two cards; the card with the lowest id (default v1) decides.
		{SegmentID: 3, ItemPath: "notes/b.md", ProfileID: "default", ProfileVersion: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("segments = %+v, want %+v", got, want)
	}
}

// TestProfileCardSegmentsListsWholeBatch checks the real data shape: one batch of three segments
// has cards that point only to the first segment (segment_id = batch_id = first segment id). Every
// segment of the batch is listed with the profile of the batch, and a segment of another batch of
// the same item is not mixed in.
//
// @created-by REVIEW-FIX-7
// @spec FR-025, FR-027
func TestProfileCardSegmentsListsWholeBatch(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	steps := []string{
		`INSERT INTO sources(id, kind, name) VALUES (1, 'markdown', 'notes')`,
		`INSERT INTO items(id, source_id, external_id, kind, url, occurred_at)
			VALUES (1, 1, 'a', 'note', 'notes/a.md', '2026-11-01T10:00:00Z')`,
	}
	// Segments 10, 11, 12 are one batch (id 10); segment 13 is a second batch (id 13).
	for _, g := range []struct{ id, seq, batch int }{{10, 0, 10}, {11, 1, 10}, {12, 2, 10}, {13, 3, 13}} {
		n := strconv.Itoa(g.id)
		steps = append(steps, `INSERT INTO segments(id, item_id, seq, started_at, ended_at, text, text_chars, content_hash, status, batch_id)
			VALUES (`+n+`, 1, `+strconv.Itoa(g.seq)+`, '2026-11-01T10:00:00Z', '2026-11-01T10:05:00Z', 't', 1, 'h`+n+`',
			'carded', `+strconv.Itoa(g.batch)+`)`)
	}
	steps = append(steps,
		`INSERT INTO cards(id, item_id, segment_id, batch_id, seq, title, summary, occurred_at, profile_id, profile_version)
			VALUES (1, 1, 10, 10, 1, 'C', 's', '2026-11-01T10:05:00Z', 'runbook', 1),
			       (2, 1, 10, 10, 2, 'C', 's', '2026-11-01T10:05:00Z', 'runbook', 1),
			       (3, 1, 13, 13, 3, 'C', 's', '2026-11-01T10:05:00Z', 'default', 1)`)
	for _, q := range steps {
		if err := execSQL(ctx, s, q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}

	got, err := s.ProfileCardSegments(ctx)
	if err != nil {
		t.Fatalf("ProfileCardSegments: %v", err)
	}
	want := []ProfileSegment{
		{SegmentID: 10, ItemPath: "notes/a.md", ProfileID: "runbook", ProfileVersion: 1},
		{SegmentID: 11, ItemPath: "notes/a.md", ProfileID: "runbook", ProfileVersion: 1},
		{SegmentID: 12, ItemPath: "notes/a.md", ProfileID: "runbook", ProfileVersion: 1},
		{SegmentID: 13, ItemPath: "notes/a.md", ProfileID: "default", ProfileVersion: 1},
	}
	if !slices.Equal(got, want) {
		t.Errorf("segments = %+v, want %+v", got, want)
	}
}

// TestProfileCardSegmentsEmpty checks that a store without markdown cards gives an empty list.
//
// @created-by T044
// @spec FR-027
func TestProfileCardSegmentsEmpty(t *testing.T) {
	s := openScopeStore(t)
	got, err := s.ProfileCardSegments(t.Context())
	if err != nil {
		t.Fatalf("ProfileCardSegments: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("segments = %+v, want none", got)
	}
}

// TestRequeueSegments checks that carded segments become pending with their cards kept, that
// segments in other states do not change, and that the count goes to requeued_total.
//
// @created-by T044
// @spec FR-027
func TestRequeueSegments(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedProfileSegments(ctx, t, s)
	cardsBefore := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards`)

	// 1 and 3 are carded; 4 is pending, 5 processing, 6 skipped, 7 failed; 99 does not exist.
	n, err := s.RequeueSegments(ctx, []int64{1, 3, 4, 5, 6, 7, 99})
	if err != nil {
		t.Fatalf("RequeueSegments: %v", err)
	}
	if n != 2 {
		t.Errorf("count = %d, want 2", n)
	}
	want := map[int64]string{
		1: "pending", 2: "carded", 3: "pending", 4: "pending",
		5: "processing", 6: "skipped", 7: "failed", 8: "carded",
	}
	for id, st := range want {
		if got := segmentStatus(ctx, t, s, id); got != st {
			t.Errorf("segment %d status = %q, want %q", id, got, st)
		}
	}
	if got := scopeCount(ctx, t, s, `SELECT COUNT(*) FROM cards`); got != cardsBefore {
		t.Errorf("cards = %d, want %d (kept)", got, cardsBefore)
	}
	st, err := s.ProfileState(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.RequeuedTotal != 2 {
		t.Errorf("RequeuedTotal = %d, want 2", st.RequeuedTotal)
	}

	// A second call adds to the total; the already pending segments do not count again.
	n, err = s.RequeueSegments(ctx, []int64{1, 2})
	if err != nil {
		t.Fatalf("second RequeueSegments: %v", err)
	}
	if n != 1 {
		t.Errorf("second count = %d, want 1", n)
	}
	if st, err = s.ProfileState(ctx); err != nil || st.RequeuedTotal != 3 {
		t.Errorf("RequeuedTotal = %d, %v; want 3", st.RequeuedTotal, err)
	}
}

// TestRequeueSegmentsEmpty checks that an empty list changes nothing.
//
// @created-by T044
// @spec FR-027
func TestRequeueSegmentsEmpty(t *testing.T) {
	ctx := t.Context()
	s := openScopeStore(t)
	seedProfileSegments(ctx, t, s)

	n, err := s.RequeueSegments(ctx, nil)
	if err != nil || n != 0 {
		t.Fatalf("RequeueSegments(nil) = %d, %v; want 0, nil", n, err)
	}
	if got := segmentStatus(ctx, t, s, 1); got != "carded" {
		t.Errorf("segment 1 status = %q, want carded", got)
	}
	if st, err := s.ProfileState(ctx); err != nil || st.RequeuedTotal != 0 {
		t.Errorf("RequeuedTotal = %d, %v; want 0", st.RequeuedTotal, err)
	}
}

// TestRequeueSegmentsReadOnly checks that a read-only store refuses the write.
//
// @created-by T044
func TestRequeueSegmentsReadOnly(t *testing.T) {
	s := openScopeStore(t)
	s.mode = ReadOnly
	if _, err := s.RequeueSegments(t.Context(), []int64{1}); !errors.Is(err, ErrReadOnly) {
		t.Errorf("err = %v, want ErrReadOnly", err)
	}
}
