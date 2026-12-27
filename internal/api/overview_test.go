package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// overviewEnv is a temporary store with a server over it, for the overview
// endpoints /sources, /queue and /costs.
type overviewEnv struct {
	st *store.Store
	h  http.Handler
}

// newOverviewEnv opens a fresh ReadWrite store and builds a server over it. The
// server uses the fixed clock now and the fixed time zone loc for budget days.
func newOverviewEnv(t *testing.T, now time.Time, loc *time.Location) *overviewEnv {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	opts := append(testOptions(), WithClock(func() time.Time { return now }), WithLocation(loc))
	return &overviewEnv{st: st, h: New(Deps{Store: st}, opts...).Handler()}
}

// get sends GET path and fails unless the answer is 200.
func (e *overviewEnv) get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := do(t, e.h, http.MethodGet, path)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200 (body %q)", path, rec.Code, rec.Body.String())
	}
	return rec
}

// source creates a source and returns its ID.
func (e *overviewEnv) source(t *testing.T, kind, name string, enabled bool, intervalS int) int64 {
	t.Helper()
	id, err := e.st.UpsertSource(t.Context(), store.Source{Kind: kind, Name: name, Enabled: enabled, SyncIntervalS: intervalS})
	if err != nil {
		t.Fatalf("UpsertSource %s: %v", name, err)
	}
	return id
}

// syncRun stores one finished sync run of a source.
func (e *overviewEnv) syncRun(t *testing.T, sourceID int64, finished time.Time, run store.SyncRun) {
	t.Helper()
	id, err := e.st.StartSyncRun(t.Context(), sourceID, "manual")
	if err != nil {
		t.Fatalf("StartSyncRun: %v", err)
	}
	run.ID, run.FinishedAt = id, &finished
	if err := e.st.FinishSyncRun(t.Context(), run); err != nil {
		t.Fatalf("FinishSyncRun: %v", err)
	}
}

// segment creates one item with one segment in the given status.
func (e *overviewEnv) segment(t *testing.T, sourceID int64, name, status string, attempts int, lastError string) int64 {
	t.Helper()
	ctx := t.Context()
	at := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	itemID, err := e.st.CreateItem(ctx, store.Item{
		SourceID: sourceID, ExternalID: "ext-" + name, Kind: "session", Title: "title " + name, OccurredAt: at,
	})
	if err != nil {
		t.Fatalf("CreateItem %s: %v", name, err)
	}
	id, err := e.st.CreateSegment(ctx, store.Segment{
		ItemID: itemID, Seq: 1, StartedAt: at, EndedAt: at.Add(time.Minute),
		Text: "text " + name, ContentHash: "h-" + name, Status: status,
		Attempts: attempts, LastError: lastError,
	})
	if err != nil {
		t.Fatalf("CreateSegment %s: %v", name, err)
	}
	return id
}

// calls stores llm_calls rows through ReleaseBatch. The calls are the only rows
// that /costs counts.
func (e *overviewEnv) calls(t *testing.T, sourceID int64, calls ...store.LLMCall) {
	t.Helper()
	ctx := t.Context()
	e.segment(t, sourceID, "calls", "pending", 0, "")
	b, err := e.st.NextBatch(ctx, time.Now(), func(segs []store.Segment) []store.Segment { return segs })
	if err != nil {
		t.Fatalf("NextBatch: %v", err)
	}
	for i := range calls {
		calls[i].Attempt, calls[i].Provider, calls[i].Model = 1, "claude-cli", "haiku"
		calls[i].PromptVersion, calls[i].Outcome = 1, "cards"
		calls[i].StartedAt, calls[i].EndedAt = time.Now(), time.Now()
	}
	if err := e.st.ReleaseBatch(ctx, b.ID, calls); err != nil {
		t.Fatalf("ReleaseBatch: %v", err)
	}
}

// setting stores one setting.
func (e *overviewEnv) setting(t *testing.T, key, value string) {
	t.Helper()
	if err := e.st.SetSetting(t.Context(), key, value); err != nil {
		t.Fatalf("SetSetting %s: %v", key, err)
	}
}

// sourceByName finds a source of the answer by name.
func sourceByName(t *testing.T, list apiproto.SourceList, name string) apiproto.Source {
	t.Helper()
	for _, s := range list.Sources {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("source %q not in the answer %+v", name, list.Sources)
	return apiproto.Source{}
}

// TestSourcesList checks that /sources lists each source with its kind, flag,
// interval, last sync and warnings.
//
// @created-by T038
// @spec FR-016
func TestSourcesList(t *testing.T) {
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), time.UTC)
	before := time.Now().Add(-time.Minute)

	alpha := e.source(t, "claude_code", "alpha", true, 300)
	beta := e.source(t, "manual", "beta", false, 900)
	e.source(t, "manual", "gamma", true, 60)

	// alpha has an old failed run and a newer ok run: the newer one is the last sync.
	e.syncRun(t, alpha, time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC), store.SyncRun{Status: "failed", Error: "old failure"})
	okAt := time.Date(2026, 11, 8, 10, 30, 0, 0, time.UTC)
	e.syncRun(t, alpha, okAt, store.SyncRun{Status: "ok", ItemsNew: 4, SegmentsNew: 7, CardsCreated: 3, ParseErrors: 1})
	failAt := time.Date(2026, 11, 8, 11, 0, 0, 0, time.UTC)
	e.syncRun(t, beta, failAt, store.SyncRun{Status: "failed", ItemsNew: 1, Error: "root is missing"})

	raised := []store.SourceWarning{
		{SourceID: alpha, Kind: "format", Message: "unknown line format"},
		{SourceID: alpha, Kind: "retention", Message: "files are removed after 30 days"},
		{SourceID: beta, Kind: "root_missing", Message: "root folder not found"},
	}
	for _, w := range raised {
		if err := e.st.RaiseWarning(t.Context(), w); err != nil {
			t.Fatalf("RaiseWarning %s: %v", w.Kind, err)
		}
	}

	rec := e.get(t, "/sources")
	list := decodeJSON[apiproto.SourceList](t, rec)
	if len(list.Sources) != 3 {
		t.Fatalf("got %d sources, want 3: %+v", len(list.Sources), list.Sources)
	}

	t.Run("source with an ok last sync", func(t *testing.T) {
		got := sourceByName(t, list, "alpha")
		if got.ID != alpha || got.Kind != "claude_code" || !got.Enabled || got.IntervalS != 300 {
			t.Errorf("alpha = %+v, want id %d claude_code enabled interval 300", got, alpha)
		}
		ls := got.LastSync
		if ls == nil {
			t.Fatal("alpha has no last_sync, want the newest finished run")
		}
		if ls.Status != "ok" || ls.ItemsNew != 4 || ls.SegmentsNew != 7 || ls.CardsCreated != 3 || ls.ParseErrors != 1 || ls.Error != "" {
			t.Errorf("last_sync = %+v, want ok with items 4, segments 7, cards 3, parse errors 1, no error", ls)
		}
		if ls.FinishedAt == nil || !ls.FinishedAt.Equal(okAt) {
			t.Errorf("finished_at = %v, want %v", ls.FinishedAt, okAt)
		}
		if ls.StartedAt.Before(before) || ls.StartedAt.IsZero() {
			t.Errorf("started_at = %v, want a time of this test run", ls.StartedAt)
		}
		if len(got.Warnings) != 2 {
			t.Fatalf("alpha warnings = %+v, want 2", got.Warnings)
		}
		for i, kind := range []string{"format", "retention"} {
			w := got.Warnings[i]
			if w.Source != "alpha" || w.Kind != kind || w.Message != raised[i].Message || w.RaisedAt.IsZero() {
				t.Errorf("alpha warning %d = %+v, want source alpha, kind %s, message %q, a raised_at", i, w, kind, raised[i].Message)
			}
		}
	})

	t.Run("disabled source with a failed last sync", func(t *testing.T) {
		got := sourceByName(t, list, "beta")
		if got.ID != beta || got.Kind != "manual" || got.Enabled || got.IntervalS != 900 {
			t.Errorf("beta = %+v, want id %d manual disabled interval 900", got, beta)
		}
		ls := got.LastSync
		if ls == nil {
			t.Fatal("beta has no last_sync")
		}
		if ls.Status != "failed" || ls.ItemsNew != 1 || ls.Error != "root is missing" {
			t.Errorf("last_sync = %+v, want failed with items 1 and error %q", ls, "root is missing")
		}
		if ls.FinishedAt == nil || !ls.FinishedAt.Equal(failAt) {
			t.Errorf("finished_at = %v, want %v", ls.FinishedAt, failAt)
		}
		if len(got.Warnings) != 1 || got.Warnings[0].Kind != "root_missing" || got.Warnings[0].Source != "beta" {
			t.Errorf("beta warnings = %+v, want one root_missing", got.Warnings)
		}
	})

	t.Run("source that never ran has no last sync and an empty warning list", func(t *testing.T) {
		got := sourceByName(t, list, "gamma")
		if got.LastSync != nil {
			t.Errorf("gamma last_sync = %+v, want none", got.LastSync)
		}
		if got.Warnings == nil || len(got.Warnings) != 0 {
			t.Errorf("gamma warnings = %#v, want an empty non-nil list", got.Warnings)
		}
		if got.Kind != "manual" || !got.Enabled || got.IntervalS != 60 {
			t.Errorf("gamma = %+v, want manual enabled interval 60", got)
		}
	})
}

// TestSourcesListCodex checks that /sources lists a codex source like any other.
//
// @created-by T036
// @spec FR-022
// @spec FR-024
func TestSourcesListCodex(t *testing.T) {
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), time.UTC)
	id := e.source(t, "codex", "codex", true, 120)
	if err := e.st.RaiseWarning(t.Context(), store.SourceWarning{SourceID: id, Kind: "format", Message: "unknown line format"}); err != nil {
		t.Fatalf("RaiseWarning: %v", err)
	}
	okAt := time.Date(2026, 11, 8, 10, 30, 0, 0, time.UTC)
	e.syncRun(t, id, okAt, store.SyncRun{
		Status: "ok", ItemsSeen: 5, ItemsNew: 4, ItemsUpdated: 1, SegmentsNew: 12, SegmentsSkipped: 2,
		LinesTotal: 160, ParseErrors: 3,
	})
	list := decodeJSON[apiproto.SourceList](t, e.get(t, "/sources"))
	got := sourceByName(t, list, "codex")
	ls := got.LastSync
	if ls == nil {
		t.Fatal("codex has no last_sync, want the finished run")
	}
	if ls.Status != "ok" || ls.ItemsNew != 4 || ls.SegmentsNew != 12 || ls.ParseErrors != 3 || ls.Error != "" {
		t.Errorf("codex last_sync = %+v, want ok with items 4, segments 12, parse errors 3, no error", ls)
	}
	if ls.FinishedAt == nil || !ls.FinishedAt.Equal(okAt) {
		t.Errorf("codex finished_at = %v, want %v", ls.FinishedAt, okAt)
	}
	if got.ID != id || got.Kind != "codex" || !got.Enabled || got.IntervalS != 120 {
		t.Errorf("codex = %+v, want id %d kind codex enabled interval 120", got, id)
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Kind != "format" || got.Warnings[0].Source != "codex" {
		t.Errorf("codex warnings = %+v, want one format warning", got.Warnings)
	}
}

// TestSourcesEmpty checks that /sources answers an empty list, not null.
//
// @created-by T038
// @spec FR-016
func TestSourcesEmpty(t *testing.T) {
	e := newOverviewEnv(t, time.Now(), time.UTC)
	list := decodeJSON[apiproto.SourceList](t, e.get(t, "/sources"))
	if list.Sources == nil || len(list.Sources) != 0 {
		t.Errorf("sources = %#v, want an empty non-nil list", list.Sources)
	}
}

// TestQueueCounts checks that /queue counts each status, 0 for an absent one.
//
// @created-by T038
// @spec FR-017
func TestQueueCounts(t *testing.T) {
	e := newOverviewEnv(t, time.Now(), time.UTC)

	t.Run("empty database", func(t *testing.T) {
		got := decodeJSON[apiproto.QueueSummary](t, e.get(t, "/queue"))
		if got.Counts != (apiproto.QueueCounts{}) {
			t.Errorf("counts = %+v, want all zero", got.Counts)
		}
		if got.Failed == nil || len(got.Failed) != 0 {
			t.Errorf("failed = %#v, want an empty non-nil list", got.Failed)
		}
	})

	src := e.source(t, "manual", "alpha", true, 300)
	for i, st := range []string{"open", "pending", "pending", "carded", "carded", "carded", "skipped", "failed"} {
		e.segment(t, src, fmt.Sprintf("s%d", i), st, 0, "")
	}
	t.Run("counts by status", func(t *testing.T) {
		got := decodeJSON[apiproto.QueueSummary](t, e.get(t, "/queue"))
		want := apiproto.QueueCounts{Open: 1, Pending: 2, Processing: 0, Carded: 3, Skipped: 1, Failed: 1}
		if got.Counts != want {
			t.Errorf("counts = %+v, want %+v", got.Counts, want)
		}
	})
}

// TestQueueFailed checks the failed list of /queue: source, item title, attempts,
// last error, and the limit of 20.
//
// @created-by T038
// @spec FR-017
func TestQueueFailed(t *testing.T) {
	e := newOverviewEnv(t, time.Now(), time.UTC)
	alpha := e.source(t, "manual", "alpha", true, 300)
	beta := e.source(t, "manual", "beta", true, 300)
	e.segment(t, alpha, "fine", "carded", 0, "")
	a := e.segment(t, alpha, "a", "failed", 3, "provider timeout")
	b := e.segment(t, beta, "b", "failed", 1, "invalid card")

	got := decodeJSON[apiproto.QueueSummary](t, e.get(t, "/queue"))
	if got.Counts.Failed != 2 || got.Counts.Carded != 1 {
		t.Errorf("counts = %+v, want failed 2 and carded 1", got.Counts)
	}
	if len(got.Failed) != 2 {
		t.Fatalf("failed = %+v, want 2 entries", got.Failed)
	}
	want := map[int64]apiproto.FailedSegment{
		a: {SegmentID: a, Source: "alpha", ItemTitle: "title a", Attempts: 3, LastError: "provider timeout"},
		b: {SegmentID: b, Source: "beta", ItemTitle: "title b", Attempts: 1, LastError: "invalid card"},
	}
	for _, f := range got.Failed {
		w, ok := want[f.SegmentID]
		if !ok {
			t.Errorf("unexpected failed segment %+v", f)
			continue
		}
		if f.Source != w.Source || f.ItemTitle != w.ItemTitle || f.Attempts != w.Attempts || f.LastError != w.LastError {
			t.Errorf("failed segment = %+v, want %+v", f, w)
		}
		if f.UpdatedAt.IsZero() {
			t.Errorf("segment %d has no updated_at", f.SegmentID)
		}
	}

	t.Run("at most 20 entries while the count shows all", func(t *testing.T) {
		for i := range 22 {
			e.segment(t, alpha, fmt.Sprintf("many%d", i), "failed", 1, "boom")
		}
		got := decodeJSON[apiproto.QueueSummary](t, e.get(t, "/queue"))
		if len(got.Failed) != 20 {
			t.Errorf("len(failed) = %d, want 20", len(got.Failed))
		}
		if got.Counts.Failed != 24 {
			t.Errorf("counts.failed = %d, want 24", got.Counts.Failed)
		}
	})
}

// TestCostsSeededData checks that /costs matches the seeded llm_calls: today, the
// month, 30 days oldest first, and the limits from the settings.
//
// @created-by T038
// @spec FR-018
func TestCostsSeededData(t *testing.T) {
	// 23:30 UTC on Nov 8 is already Nov 9 at UTC+13.
	plus13 := time.FixedZone("UTC+13", 13*3600)
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 23, 30, 0, 0, time.UTC), plus13)
	src := e.source(t, "manual", "alpha", true, 300)
	e.calls(t, src,
		store.LLMCall{BudgetDay: "2026-11-09", CostUSD: 0.25, Cards: 2},
		store.LLMCall{BudgetDay: "2026-11-09", CostUSD: 0.5, Cards: 1},
		store.LLMCall{BudgetDay: "2026-11-08", CostUSD: 1, Cards: 3},
		store.LLMCall{BudgetDay: "2026-11-01", CostUSD: 2, Cards: 5},
		store.LLMCall{BudgetDay: "2026-10-31", CostUSD: 8, Cards: 8}, // last month
	)
	e.setting(t, "budget.daily_usd", "2.5")
	e.setting(t, "budget.daily_cards", "120")

	got := decodeJSON[apiproto.CostSummary](t, e.get(t, "/costs"))

	if want := (apiproto.CostDay{Day: "2026-11-09", USD: 0.75, Cards: 3}); got.Today != want {
		t.Errorf("today = %+v, want %+v (the local day, not the UTC day)", got.Today, want)
	}
	if want := (apiproto.CostMonth{FromDay: "2026-11-01", USD: 3.75, Cards: 11}); got.Month != want {
		t.Errorf("month = %+v, want %+v", got.Month, want)
	}
	if want := (apiproto.CostLimits{DailyUSD: 2.5, DailyCards: 120}); got.Limits != want {
		t.Errorf("limits = %+v, want %+v", got.Limits, want)
	}
	if len(got.Days) != 30 {
		t.Fatalf("len(days) = %d, want 30", len(got.Days))
	}
	if got.Days[0].Day != "2026-10-11" || got.Days[29].Day != "2026-11-09" {
		t.Errorf("days run %s .. %s, want 2026-10-11 .. 2026-11-09 (oldest first)", got.Days[0].Day, got.Days[29].Day)
	}
	byDay := map[string]apiproto.CostDay{}
	for _, d := range got.Days {
		byDay[d.Day] = d
	}
	for _, want := range []apiproto.CostDay{
		{Day: "2026-11-09", USD: 0.75, Cards: 3},
		{Day: "2026-11-08", USD: 1, Cards: 3},
		{Day: "2026-11-05"},
		{Day: "2026-10-31", USD: 8, Cards: 8},
	} {
		if byDay[want.Day] != want {
			t.Errorf("day %s = %+v, want %+v", want.Day, byDay[want.Day], want)
		}
	}
}

// TestCostsDaysFollowLocation checks that the day of /costs comes from
// queue.BudgetDay in the configured zone, in a zone behind UTC too.
//
// @created-by T038
// @spec FR-018
// @spec FR-019
func TestCostsDaysFollowLocation(t *testing.T) {
	tests := []struct {
		name      string
		now       time.Time
		loc       *time.Location
		today     string
		monthFrom string
		firstDay  string
	}{
		{
			name: "zone ahead of UTC is on the next day",
			now:  time.Date(2026, 11, 8, 23, 30, 0, 0, time.UTC), loc: time.FixedZone("UTC+13", 13*3600),
			today: "2026-11-09", monthFrom: "2026-11-01", firstDay: "2026-10-11",
		},
		{
			name: "zone behind UTC is on the previous day",
			now:  time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC), loc: time.FixedZone("UTC-5", -5*3600),
			today: "2026-11-30", monthFrom: "2026-11-01", firstDay: "2026-11-01",
		},
		{
			name: "UTC",
			now:  time.Date(2026, 11, 8, 23, 30, 0, 0, time.UTC), loc: time.UTC,
			today: "2026-11-08", monthFrom: "2026-11-01", firstDay: "2026-10-10",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newOverviewEnv(t, tt.now, tt.loc)
			got := decodeJSON[apiproto.CostSummary](t, e.get(t, "/costs"))
			if got.Today != (apiproto.CostDay{Day: tt.today}) {
				t.Errorf("today = %+v, want a zero day %s", got.Today, tt.today)
			}
			if got.Month != (apiproto.CostMonth{FromDay: tt.monthFrom}) {
				t.Errorf("month = %+v, want a zero month from %s", got.Month, tt.monthFrom)
			}
			if len(got.Days) != 30 {
				t.Fatalf("len(days) = %d, want 30", len(got.Days))
			}
			if got.Days[29].Day != tt.today {
				t.Fatalf("last day = %s, want %s", got.Days[29].Day, tt.today)
			}
			if got.Days[0].Day != tt.firstDay {
				t.Errorf("first day = %s, want %s", got.Days[0].Day, tt.firstDay)
			}
		})
	}
}

// TestCostsDefaultLimits checks that /costs sends the default limits when the
// settings are not stored.
//
// @created-by T038
// @spec FR-018
func TestCostsDefaultLimits(t *testing.T) {
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), time.UTC)
	got := decodeJSON[apiproto.CostSummary](t, e.get(t, "/costs"))
	if want := (apiproto.CostLimits{DailyUSD: 1, DailyCards: 300}); got.Limits != want {
		t.Errorf("limits = %+v, want the defaults %+v", got.Limits, want)
	}
}

// TestCostsInvalidLimitsUseDefaults checks that /costs rejects the values the
// carder rejects: an exponent USD value gives the default 1.0, not 100.
//
// @created-by T041
// @spec FR-018
func TestCostsInvalidLimitsUseDefaults(t *testing.T) {
	e := newOverviewEnv(t, time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC), time.UTC)
	e.setting(t, "budget.daily_usd", "1e2")
	e.setting(t, "budget.daily_cards", "100001")
	got := decodeJSON[apiproto.CostSummary](t, e.get(t, "/costs"))
	if want := (apiproto.CostLimits{DailyUSD: 1, DailyCards: 300}); got.Limits != want {
		t.Errorf("limits = %+v, want the defaults %+v", got.Limits, want)
	}
}
