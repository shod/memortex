package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

// reuseRow is the queue state of one segment after ApplyReuse.
type reuseRow struct {
	status      string
	skipReason  sql.NullString
	nextAttempt sql.NullString
	lastError   sql.NullString
}

// readReuseRow reads the status, skip reason and retry fields of one segment.
func readReuseRow(ctx context.Context, t *testing.T, s *Store, id int64) reuseRow {
	t.Helper()
	var r reuseRow
	err := s.db.QueryRowContext(ctx,
		`SELECT status, skip_reason, next_attempt_at, last_error FROM segments WHERE id = ?`, id).
		Scan(&r.status, &r.skipReason, &r.nextAttempt, &r.lastError)
	if err != nil {
		t.Fatalf("read segment %d: %v", id, err)
	}
	return r
}

// TestApplyReuseCopiesSkipReason checks that every segment of the batch gets
// the reused status and skip reason, and that stale retry fields are cleared.
//
// @created-by T052
// @spec FR-023
func TestApplyReuseCopiesSkipReason(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, _ := seedReuseBatch(ctx, t, s, src, "apply-skip",
		reuseTwin{status: "skipped", reason: "llm:not_useful"}, reuseTwin{status: "skipped", reason: "llm:not_useful"})
	for _, g := range b.Segments {
		if err := execSQL(ctx, s,
			`UPDATE segments SET next_attempt_at = '2026-11-05T10:00:00Z', last_error = 'boom' WHERE id = ?`, g.ID); err != nil {
			t.Fatalf("seed retry fields: %v", err)
		}
	}

	if err := s.ApplyReuse(ctx, b, Reuse{Status: "skipped", SkipReason: "llm:not_useful"}); err != nil {
		t.Fatalf("ApplyReuse: %v", err)
	}
	for _, g := range b.Segments {
		r := readReuseRow(ctx, t, s, g.ID)
		if r.status != "skipped" || r.skipReason.String != "llm:not_useful" || !r.skipReason.Valid {
			t.Errorf("segment %d = %+v, want skipped with llm:not_useful", g.ID, r)
		}
		if r.nextAttempt.Valid || r.lastError.Valid {
			t.Errorf("segment %d keeps retry fields: %+v", g.ID, r)
		}
	}
}

// TestApplyReuseCardedStoresNullReason checks that a carded result stores a NULL
// skip reason (not an empty string) and adds no card and no llm_calls row.
//
// @created-by T052
// @spec FR-023
func TestApplyReuseCardedStoresNullReason(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, _ := seedReuseBatch(ctx, t, s, src, "apply-carded", reuseTwin{status: "carded"})

	if err := s.ApplyReuse(ctx, b, Reuse{Status: "carded"}); err != nil {
		t.Fatalf("ApplyReuse: %v", err)
	}
	r := readReuseRow(ctx, t, s, b.Segments[0].ID)
	if r.status != "carded" || r.skipReason.Valid {
		t.Errorf("segment = %+v, want carded with NULL skip_reason", r)
	}
	for _, table := range []string{"cards", "llm_calls"} {
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if n != 0 {
			t.Errorf("%s has %d rows after reuse, want 0 (nothing was sent to the provider)", table, n)
		}
	}
}

// TestFindReuseMixedTwinsIsCarded checks that one carded twin among
// LLM-skipped twins makes the whole reused result carded.
//
// @created-by T052
// @spec FR-023
func TestFindReuseMixedTwinsIsCarded(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, oldBatch := seedReuseBatch(ctx, t, s, src, "reuse-mixed",
		reuseTwin{status: "skipped", reason: "llm:not_useful"}, reuseTwin{status: "carded"})
	insertReuseCall(ctx, t, s, oldBatch, b.ItemID, 1, "cards")

	got, ok, err := s.FindReuse(ctx, b, 1, "default", 1)
	if err != nil {
		t.Fatalf("FindReuse: %v", err)
	}
	if !ok || got.Status != "carded" || got.SkipReason != "" {
		t.Errorf("FindReuse = %+v, ok %v; want carded with no skip reason", got, ok)
	}
}

// TestApplyReuseReadOnly checks that a read-only store refuses the write and
// leaves the segments unchanged.
//
// @created-by T052
// @spec FR-023
func TestApplyReuseReadOnly(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	b, _ := seedReuseBatch(ctx, t, s, src, "apply-ro", reuseTwin{status: "carded"})
	s.mode = ReadOnly

	if err := s.ApplyReuse(ctx, b, Reuse{Status: "carded"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("ApplyReuse err = %v, want ErrReadOnly", err)
	}
	if r := readReuseRow(ctx, t, s, b.Segments[0].ID); r.status != "pending" {
		t.Errorf("status = %q, want pending (unchanged)", r.status)
	}
}

// TestAutoLinkBoundaries checks the edges of the weaker link rule: cards with no
// project never link on one shared entity, and exactly 7 days apart still links.
//
// @created-by T052
// @spec FR-022
func TestAutoLinkBoundaries(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	proj, err := s.UpsertProject(ctx, Project{Slug: "scribe", Name: "Scribe"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	// Without a project, one shared entity is not enough, even on the same day.
	a := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "np0", nil, 1), entityCard("No project A", "kafka"))
	b := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "np1", nil, 1), entityCard("No project B", "kafka"))
	for _, id := range []int64{a, b} {
		if links, err := s.ListCardLinks(ctx, id); err != nil || len(links) != 0 {
			t.Errorf("card %d links = %+v (err %v), want none (no project, one shared entity)", id, links, err)
		}
	}

	// Exactly 7 days apart in the same project still links in both directions.
	early := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "d0", &proj, 10), entityCard("Day ten", "nats"))
	late := applyGraph(ctx, t, s, graphBatch(ctx, t, s, src, "d1", &proj, 17), entityCard("Day seventeen", "nats"))
	wantLink(ctx, t, s, late, early, 1)
	wantLink(ctx, t, s, early, late, 1)
}

// TestCarderStateReadOnly checks that a read-only store refuses to write the
// carder state but still reports the default idle status.
//
// @created-by T052
// @spec FR-025
func TestCarderStateReadOnly(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	s.mode = ReadOnly

	if err := s.SetCarderState(ctx, CarderState{State: "running"}); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("SetCarderState err = %v, want ErrReadOnly", err)
	}
	st, err := s.CarderStatus(ctx, "2026-11-05")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	if st.State.State != "idle" {
		t.Errorf("state = %q, want idle (nothing was written)", st.State.State)
	}
}

// TestCarderQueriesFailOnClosedStore checks that a closed database turns into a
// wrapped error, not a zero value, for the usage, state and status calls.
//
// @created-by T052
// @spec FR-025
func TestCarderQueriesFailOnClosedStore(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	if err := s.db.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	if _, err := s.BudgetUsage(ctx, "2026-11-05"); err == nil {
		t.Error("BudgetUsage on a closed store: want an error")
	}
	if _, err := s.CarderStatus(ctx, "2026-11-05"); err == nil {
		t.Error("CarderStatus on a closed store: want an error")
	}
	if err := s.SetCarderState(ctx, CarderState{State: "running"}); err == nil {
		t.Error("SetCarderState on a closed store: want an error")
	}
}

// TestApplyReuseKeepsCardUIDs checks that ApplyReuse does not replace a card, so the
// uid and the local id of every card of the item stay the same.
//
// @created-by T010
// @spec FR-003
func TestApplyReuseKeepsCardUIDs(t *testing.T) {
	ctx := t.Context()
	s := openProjectsStore(t)
	src := seedQueueSource(ctx, t, s, "personal")
	itemID, b := processingBatch(ctx, t, s, src, "reuse-uid", nil)
	cardAgain(ctx, t, s, b, 2)
	before := batchCardUIDs(ctx, t, s, itemID)
	if len(before) != 2 {
		t.Fatalf("uids before reuse = %v, want 2", before)
	}

	if err := s.ApplyReuse(ctx, b, Reuse{Status: "carded"}); err != nil {
		t.Fatalf("ApplyReuse: %v", err)
	}
	after := batchCardUIDs(ctx, t, s, itemID)
	if len(after) != 2 || after[0] != before[0] || after[1] != before[1] {
		t.Errorf("uids after reuse = %v, want %v", after, before)
	}
}
