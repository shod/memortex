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

// pageAll follows the cursor until the last page and returns all rows in order.
func pageAll(t *testing.T, s *store.Store, q store.CardPageQuery) []store.ShortCardRow {
	t.Helper()
	var all []store.ShortCardRow
	for range 50 {
		rows, next, err := s.CardPage(t.Context(), q)
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		all = append(all, rows...)
		if next == nil {
			return all
		}
		q.After = next
	}
	t.Fatal("CardPage cursor never ended")
	return nil
}

// TestCardPage checks order, filters, keyset paging and the limit range.
//
// @created-by T017
// @spec FR-002
func TestCardPage(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	typed := mcpCard("typed", day(4))
	typed.Type = "decision"
	other := mcpCard("other-ns", day(9))
	other.Namespace = "work"
	seedCards(t, s, []store.Card{
		mcpCard("old", day(1)),
		mcpCard("mid", day(3)),
		typed,
		mcpCard("tie-a", day(7)),
		mcpCard("tie-b", day(7)),
		mcpCard("newest", day(8)),
		other,
	}, "alpha", "alpha", "beta", "alpha", "beta", "beta", "alpha")

	t.Run("newest first, default namespace, id desc on ties", func(t *testing.T) {
		rows, next, err := s.CardPage(ctx, store.CardPageQuery{Limit: 50})
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		want := []string{"newest", "tie-b", "tie-a", "typed", "mid", "old"}
		if !slices.Equal(titles(rows), want) {
			t.Fatalf("titles = %v, want %v", titles(rows), want)
		}
		if next != nil {
			t.Errorf("next = %+v, want nil on the last page", next)
		}
		if rows[0].Project != "beta" || rows[0].Type != "note" {
			t.Errorf("row 0 = %+v", rows[0])
		}
	})
	t.Run("explicit namespace", func(t *testing.T) {
		rows, _, err := s.CardPage(ctx, store.CardPageQuery{Namespace: "work", Limit: 10})
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		if want := []string{"other-ns"}; !slices.Equal(titles(rows), want) {
			t.Errorf("titles = %v, want %v", titles(rows), want)
		}
	})
	t.Run("project filter", func(t *testing.T) {
		rows, _, err := s.CardPage(ctx, store.CardPageQuery{Project: "beta", Limit: 10})
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		if want := []string{"newest", "tie-b", "typed"}; !slices.Equal(titles(rows), want) {
			t.Errorf("titles = %v, want %v", titles(rows), want)
		}
	})
	t.Run("type filter", func(t *testing.T) {
		rows, _, err := s.CardPage(ctx, store.CardPageQuery{Type: "decision", Limit: 10})
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		if want := []string{"typed"}; !slices.Equal(titles(rows), want) {
			t.Errorf("titles = %v, want %v", titles(rows), want)
		}
	})
	t.Run("period filter is inclusive on both ends", func(t *testing.T) {
		rows, _, err := s.CardPage(ctx, store.CardPageQuery{From: day(3), To: day(7), Limit: 10})
		if err != nil {
			t.Fatalf("CardPage: %v", err)
		}
		want := []string{"tie-b", "tie-a", "typed", "mid"}
		if !slices.Equal(titles(rows), want) {
			t.Errorf("titles = %v, want %v", titles(rows), want)
		}
	})
	t.Run("limit outside 1..100 is invalid", func(t *testing.T) {
		for _, limit := range []int{-1, 0, 101} {
			_, _, err := s.CardPage(ctx, store.CardPageQuery{Limit: limit})
			if !errors.Is(err, store.ErrInvalidArgument) {
				t.Errorf("Limit %d: err = %v, want ErrInvalidArgument", limit, err)
			}
		}
		for _, limit := range []int{1, 100} {
			if _, _, err := s.CardPage(ctx, store.CardPageQuery{Limit: limit}); err != nil {
				t.Errorf("Limit %d: unexpected error %v", limit, err)
			}
		}
	})
	t.Run("cursor pages without repeats or gaps", func(t *testing.T) {
		rows, next, err := s.CardPage(ctx, store.CardPageQuery{Limit: 2})
		if err != nil || next == nil || len(rows) != 2 {
			t.Fatalf("first page: rows=%v next=%v err=%v", titles(rows), next, err)
		}
		all := pageAll(t, s, store.CardPageQuery{Limit: 2})
		want := []string{"newest", "tie-b", "tie-a", "typed", "mid", "old"}
		if !slices.Equal(titles(all), want) {
			t.Errorf("paged titles = %v, want %v", titles(all), want)
		}
	})
}

// TestCardPageStableWhileCardsArrive checks that new cards between pages cause no repeat or gap.
//
// @created-by T017
// @spec FR-002
func TestCardPageStableWhileCardsArrive(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	seedCards(t, s, []store.Card{
		mcpCard("c1", day(1)), mcpCard("c2", day(2)), mcpCard("c3", day(3)),
		mcpCard("c4", day(4)), mcpCard("c5", day(5)),
	})

	first, next, err := s.CardPage(ctx, store.CardPageQuery{Limit: 2})
	if err != nil || next == nil {
		t.Fatalf("first page: %v, next=%v, err=%v", titles(first), next, err)
	}
	// New cards arrive: one newer than everything, one older than the cursor.
	// A subtest gives seedCards a new name, so its external ids do not collide.
	t.Run("arrivals", func(t *testing.T) {
		seedCards(t, s, []store.Card{mcpCard("fresh", day(20)), mcpCard("late-old", day(2))})
	})

	rest := pageAll(t, s, store.CardPageQuery{Limit: 2, After: next})
	got := append(titles(first), titles(rest)...)
	if want := []string{"c5", "c4", "c3", "late-old", "c2", "c1"}; !slices.Equal(got, want) {
		t.Errorf("titles = %v, want %v (no fresh card, none repeated, none missed)", got, want)
	}
}

// TestCardGraph checks the card, its entities and its linked cards with the link kind.
//
// @created-by T017
// @spec FR-002
func TestCardGraph(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	cards := seedCards(t, s, []store.Card{
		mcpCard("center", day(5)), mcpCard("out", day(4)), mcpCard("in", day(3)), mcpCard("alone", day(2)),
	}, "alpha")
	center, out, in := cards[0].ID, cards[1].ID, cards[2].ID

	goID, err := s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "Go"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	if err := s.LinkCardEntity(ctx, center, goID); err != nil {
		t.Fatalf("LinkCardEntity: %v", err)
	}
	for _, l := range []store.CardLink{
		{SrcCardID: center, DstCardID: out, Relation: "continues"},
		{SrcCardID: in, DstCardID: center, Relation: "fixes"},
	} {
		if err := s.UpsertCardLink(ctx, l); err != nil {
			t.Fatalf("UpsertCardLink: %v", err)
		}
	}

	t.Run("card, entities and linked cards in both directions", func(t *testing.T) {
		g, err := s.CardGraph(ctx, center)
		if err != nil {
			t.Fatalf("CardGraph: %v", err)
		}
		if g.Card.ID != center || g.Card.Title != "center" || g.Card.Project != "alpha" {
			t.Errorf("card = %+v", g.Card)
		}
		if len(g.Entities) != 1 || g.Entities[0].Kind != "tech" || g.Entities[0].Name != "go" {
			t.Errorf("entities = %+v", g.Entities)
		}
		kinds := map[string]string{}
		for _, l := range g.Linked {
			kinds[l.Title] = l.Kind
		}
		want := map[string]string{"out": "continues", "in": "fixes"}
		if len(kinds) != len(want) || kinds["out"] != want["out"] || kinds["in"] != want["in"] {
			t.Errorf("linked kinds = %v, want %v", kinds, want)
		}
	})
	t.Run("card without entities or links", func(t *testing.T) {
		g, err := s.CardGraph(ctx, cards[3].ID)
		if err != nil {
			t.Fatalf("CardGraph: %v", err)
		}
		if len(g.Entities) != 0 || len(g.Linked) != 0 {
			t.Errorf("entities=%v linked=%v, want none", g.Entities, g.Linked)
		}
	})
	t.Run("unknown id", func(t *testing.T) {
		if _, err := s.CardGraph(ctx, 999999); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})
}

// TestCardGraphOrigin checks that the graph names the instance that owns the card:
// the id, the name from sync_instances and own (FR-017).
//
// @created-by T039
// @spec FR-017
func TestCardGraphOrigin(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	own := seedCards(t, s, []store.Card{mcpCard("own", day(1))})[0]
	foreign := importForeignCard(t, s)

	t.Run("foreign card", func(t *testing.T) {
		g, err := s.CardGraph(ctx, foreign)
		if err != nil {
			t.Fatalf("CardGraph: %v", err)
		}
		if want := (store.CardOrigin{ID: originInstanceID, Name: "cloudpc", Own: false}); g.Origin != want {
			t.Errorf("origin = %+v, want %+v", g.Origin, want)
		}
	})
	t.Run("own card", func(t *testing.T) {
		g, err := s.CardGraph(ctx, own.ID)
		if err != nil {
			t.Fatalf("CardGraph: %v", err)
		}
		if g.Origin.ID != storetest.InstanceID || !g.Origin.Own {
			t.Errorf("origin = %+v, want id %q and own", g.Origin, storetest.InstanceID)
		}
	})
}

// TestAPIReadsOnReadOnlyStore checks that CardPage and CardGraph work on a ReadOnly store.
//
// @created-by T017
// @spec FR-002
func TestAPIReadsOnReadOnlyStore(t *testing.T) {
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

	rows, _, err := ro.CardPage(ctx, store.CardPageQuery{Limit: 10})
	if err != nil || len(rows) != 1 {
		t.Errorf("CardPage: %v, %v; want 1 row", rows, err)
	}
	g, err := ro.CardGraph(ctx, cards[0].ID)
	if err != nil || g.Card.ID != cards[0].ID {
		t.Errorf("CardGraph: %+v, %v", g, err)
	}
}

// seedSegment creates one item with one segment in the given status and returns
// the segment ID. The title is the item title; attempts and lastError are stored as given.
func seedSegment(t testing.TB, s *store.Store, sourceID int64, name, status string, attempts int, lastError string) int64 {
	t.Helper()
	ctx := t.Context()
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	itemID, err := s.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: "ext-" + name, Kind: "session", Title: "title " + name, OccurredAt: at,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", name, err)
	}
	id, err := s.CreateSegment(ctx, store.Segment{
		ItemID: itemID, Seq: 1, StartedAt: at, EndedAt: at.Add(time.Minute),
		Text: "text " + name, ContentHash: "h-" + name, Status: status,
		Attempts: attempts, LastError: lastError,
	})
	if err != nil {
		t.Fatalf("CreateSegment %s: %v", name, err)
	}
	return id
}

// seedSource creates an enabled manual source and returns its ID.
func seedSource(t testing.TB, s *store.Store, name string) int64 {
	t.Helper()
	id, err := s.UpsertSource(t.Context(), store.Source{Kind: "manual", Name: name, Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", name, err)
	}
	return id
}

// seedCalls stores llm_calls rows through ReleaseBatch: it makes one pending segment,
// takes it as a batch and releases it with the calls. Each call has a budget day, a cost
// and a card count; the calls are the only rows that CostSummary counts.
func seedCalls(t testing.TB, s *store.Store, sourceID int64, calls ...store.LLMCall) {
	t.Helper()
	ctx := t.Context()
	seedSegment(t, s, sourceID, fmt.Sprintf("calls-%d", time.Now().UnixNano()), "pending", 0, "")
	b, err := s.NextBatch(ctx, time.Now(), func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	for i := range calls {
		calls[i].Attempt, calls[i].Provider, calls[i].Model = 1, "claude-cli", "haiku"
		calls[i].PromptVersion, calls[i].Outcome = 1, "cards"
		calls[i].StartedAt, calls[i].EndedAt = time.Now(), time.Now()
	}
	if err := s.ReleaseBatch(ctx, b.ID, calls); err != nil {
		t.Fatalf("ReleaseBatch: %v", err)
	}
}

// TestQueueSummaryCountsAllStatuses checks that every status has a count and that a
// status with no segments counts 0.
//
// @created-by T037
// @spec FR-017
func TestQueueSummaryCountsAllStatuses(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	src := seedSource(t, s, "alpha")

	t.Run("empty database gives zero for each status and no failed list", func(t *testing.T) {
		got, err := s.QueueSummary(ctx, 20)
		if err != nil {
			t.Fatalf("QueueSummary: %v", err)
		}
		if got.Counts != (store.SegmentCounts{}) {
			t.Errorf("Counts = %+v, want all zero", got.Counts)
		}
		if got.Failed == nil || len(got.Failed) != 0 {
			t.Errorf("Failed = %#v, want an empty non-nil list", got.Failed)
		}
	})

	for i, st := range []string{"open", "pending", "pending", "carded", "carded", "carded", "skipped", "failed"} {
		seedSegment(t, s, src, fmt.Sprintf("s%d", i), st, 0, "")
	}
	t.Run("counts by status, an absent status is 0", func(t *testing.T) {
		got, err := s.QueueSummary(ctx, 20)
		if err != nil {
			t.Fatalf("QueueSummary: %v", err)
		}
		want := store.SegmentCounts{Open: 1, Pending: 2, Processing: 0, Carded: 3, Skipped: 1, Failed: 1}
		if got.Counts != want {
			t.Errorf("Counts = %+v, want %+v", got.Counts, want)
		}
	})
}

// TestQueueSummaryFailedList checks the failed list: newest first, the limit, and the
// source, item title, attempts and last error of each entry.
//
// @created-by T037
// @spec FR-017
func TestQueueSummaryFailedList(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	alpha := seedSource(t, s, "alpha")
	beta := seedSource(t, s, "beta")

	seedSegment(t, s, alpha, "ok", "carded", 0, "")
	var failedIDs []int64
	for i := range 25 {
		src := alpha
		if i%2 == 1 {
			src = beta
		}
		failedIDs = append(failedIDs, seedSegment(t, s, src, fmt.Sprintf("f%02d", i), "failed", i+1, fmt.Sprintf("boom %02d", i)))
	}

	t.Run("20 newest failed, newest first", func(t *testing.T) {
		got, err := s.QueueSummary(ctx, 20)
		if err != nil {
			t.Fatalf("QueueSummary: %v", err)
		}
		if got.Counts.Failed != 25 {
			t.Errorf("Counts.Failed = %d, want 25 (the list limit does not cap the count)", got.Counts.Failed)
		}
		if len(got.Failed) != 20 {
			t.Fatalf("len(Failed) = %d, want 20", len(got.Failed))
		}
		for i, f := range got.Failed {
			idx := 24 - i
			wantSource := "alpha"
			if idx%2 == 1 {
				wantSource = "beta"
			}
			if f.SegmentID != failedIDs[idx] {
				t.Errorf("Failed[%d].SegmentID = %d, want %d", i, f.SegmentID, failedIDs[idx])
			}
			if f.Source != wantSource {
				t.Errorf("Failed[%d].Source = %q, want %q", i, f.Source, wantSource)
			}
			if want := fmt.Sprintf("title f%02d", idx); f.ItemTitle != want {
				t.Errorf("Failed[%d].ItemTitle = %q, want %q", i, f.ItemTitle, want)
			}
			if f.Attempts != idx+1 {
				t.Errorf("Failed[%d].Attempts = %d, want %d", i, f.Attempts, idx+1)
			}
			if want := fmt.Sprintf("boom %02d", idx); f.LastError != want {
				t.Errorf("Failed[%d].LastError = %q, want %q", i, f.LastError, want)
			}
			if f.UpdatedAt.IsZero() {
				t.Errorf("Failed[%d].UpdatedAt is zero", i)
			}
		}
	})
	t.Run("a smaller limit cuts the list", func(t *testing.T) {
		got, err := s.QueueSummary(ctx, 3)
		if err != nil {
			t.Fatalf("QueueSummary: %v", err)
		}
		if len(got.Failed) != 3 || got.Failed[0].SegmentID != failedIDs[24] {
			t.Errorf("Failed = %+v, want the 3 newest", got.Failed)
		}
	})
}

// TestCostSummaryDays checks the day list: one entry per day, zero days included,
// oldest first, ending today, summed by budget_day.
//
// @created-by T037
// @spec FR-018
func TestCostSummaryDays(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	src := seedSource(t, s, "alpha")
	seedCalls(t, s, src,
		store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 0.25, Cards: 2},
		store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 0.5, Cards: 1},
		store.LLMCall{BudgetDay: "2026-11-06", CostUSD: 1, Cards: 4},
		store.LLMCall{BudgetDay: "2026-10-12", CostUSD: 2, Cards: 7}, // 27 days before today
		store.LLMCall{BudgetDay: "2026-10-09", CostUSD: 9, Cards: 9}, // 30 days before: outside the range
	)

	got, err := s.CostSummary(ctx, "2026-11-08", "2026-11-01", 30)
	if err != nil {
		t.Fatalf("CostSummary: %v", err)
	}
	if len(got.Days) != 30 {
		t.Fatalf("len(Days) = %d, want 30", len(got.Days))
	}
	if got.Days[0].Day != "2026-10-10" || got.Days[29].Day != "2026-11-08" {
		t.Errorf("Days run from %s to %s, want 2026-10-10 to 2026-11-08", got.Days[0].Day, got.Days[29].Day)
	}
	for i := 1; i < len(got.Days); i++ {
		prev, _ := time.Parse(time.DateOnly, got.Days[i-1].Day)
		cur, _ := time.Parse(time.DateOnly, got.Days[i].Day)
		if !cur.Equal(prev.AddDate(0, 0, 1)) {
			t.Fatalf("Days[%d] = %s does not follow Days[%d] = %s", i, got.Days[i].Day, i-1, got.Days[i-1].Day)
		}
	}
	byDay := map[string]store.CostDay{}
	for _, d := range got.Days {
		byDay[d.Day] = d
	}
	for day, want := range map[string]store.CostDay{
		"2026-11-08": {Day: "2026-11-08", USD: 0.75, Cards: 3},
		"2026-11-06": {Day: "2026-11-06", USD: 1, Cards: 4},
		"2026-10-12": {Day: "2026-10-12", USD: 2, Cards: 7},
		"2026-11-07": {Day: "2026-11-07"}, // a zero day is present
		"2026-10-10": {Day: "2026-10-10"},
	} {
		if byDay[day] != want {
			t.Errorf("Days[%s] = %+v, want %+v", day, byDay[day], want)
		}
	}
	if _, ok := byDay["2026-10-09"]; ok {
		t.Error("Days holds 2026-10-09, which is outside the 30-day range")
	}
}

// TestCostSummaryTodayAndMonth checks that today and the month are sums by budget_day:
// today is one day, the month starts at monthStart and ends today.
//
// @created-by T037
// @spec FR-018
func TestCostSummaryTodayAndMonth(t *testing.T) {
	ctx := t.Context()
	s := newStore(t)
	src := seedSource(t, s, "alpha")
	seedCalls(t, s, src,
		store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 0.25, Cards: 2},
		store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 0.5, Cards: 1},
		store.LLMCall{BudgetDay: "2026-11-03", CostUSD: 1, Cards: 4},
		store.LLMCall{BudgetDay: "2026-11-01", CostUSD: 2, Cards: 5},
		store.LLMCall{BudgetDay: "2026-10-31", CostUSD: 8, Cards: 8}, // last month
	)

	got, err := s.CostSummary(ctx, "2026-11-08", "2026-11-01", 30)
	if err != nil {
		t.Fatalf("CostSummary: %v", err)
	}
	if want := (store.CostDay{Day: "2026-11-08", USD: 0.75, Cards: 3}); got.Today != want {
		t.Errorf("Today = %+v, want %+v", got.Today, want)
	}
	if want := (store.CostMonth{FromDay: "2026-11-01", USD: 3.75, Cards: 12}); got.Month != want {
		t.Errorf("Month = %+v, want %+v", got.Month, want)
	}

	t.Run("a day without calls gives zero today and month", func(t *testing.T) {
		empty := newStore(t)
		got, err := empty.CostSummary(ctx, "2026-11-08", "2026-11-01", 30)
		if err != nil {
			t.Fatalf("CostSummary: %v", err)
		}
		if got.Today != (store.CostDay{Day: "2026-11-08"}) {
			t.Errorf("Today = %+v, want zero for 2026-11-08", got.Today)
		}
		if got.Month != (store.CostMonth{FromDay: "2026-11-01"}) {
			t.Errorf("Month = %+v, want zero from 2026-11-01", got.Month)
		}
		if len(got.Days) != 30 {
			t.Errorf("len(Days) = %d, want 30 zero days", len(got.Days))
		}
	})
}

// TestQueueAndCostOnReadOnlyStore checks that both reads work in ReadOnly mode.
//
// @created-by T037
// @spec FR-019
func TestQueueAndCostOnReadOnlyStore(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "brain.sqlite")
	rw, err := store.Open(ctx, path, store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("Open rw: %v", err)
	}
	src := seedSource(t, rw, "alpha")
	seedSegment(t, rw, src, "bad", "failed", 2, "boom")
	seedCalls(t, rw, src, store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 0.5, Cards: 1})
	if err := rw.Close(); err != nil {
		t.Fatalf("Close rw: %v", err)
	}
	ro, err := store.Open(ctx, path, store.ReadOnly)
	if err != nil {
		t.Fatalf("Open ro: %v", err)
	}
	t.Cleanup(func() { _ = ro.Close() })

	q, err := ro.QueueSummary(ctx, 20)
	if err != nil || q.Counts.Failed != 1 || len(q.Failed) != 1 {
		t.Errorf("QueueSummary: %+v, %v; want 1 failed", q, err)
	}
	c, err := ro.CostSummary(ctx, "2026-11-08", "2026-11-01", 30)
	if err != nil || c.Today.USD != 0.5 || c.Today.Cards != 1 {
		t.Errorf("CostSummary: %+v, %v; want today 0.5 USD, 1 card", c, err)
	}
}
