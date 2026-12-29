package carder

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// @created-by T018
// @spec FR-001, FR-005, FR-006, FR-007, SC-001

// carderBase is the start of the fake clock; every seeded segment ended before it.
var carderBase = time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

// fixture is a real store, a fake clock and a scripted provider.
type fixture struct {
	t     *testing.T
	st    *store.Store
	src   int64
	clock *fakeClock
	prov  *fakeProvider
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "brain.sqlite"), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	src, err := st.UpsertSource(t.Context(), store.Source{
		Kind: "claude_code", Name: "cc-personal", Namespace: "personal", Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}

	return &fixture{t: t, st: st, src: src, clock: newFakeClock(carderBase), prov: newFakeProvider()}
}

func (f *fixture) carder() *Carder {
	return New(f.st, f.prov, WithClock(f.clock))
}

func (f *fixture) set(key, value string) {
	f.t.Helper()
	if err := f.st.SetSetting(f.t.Context(), key, value); err != nil {
		f.t.Fatalf("SetSetting %s: %v", key, err)
	}
}

// projects creates the given projects and returns the ID of the one named pick.
func (f *fixture) projects(pick string, slugs ...string) *int64 {
	f.t.Helper()
	var picked *int64
	for _, s := range slugs {
		id, err := f.st.UpsertProject(f.t.Context(), store.Project{Slug: s, Name: s})
		if err != nil {
			f.t.Fatalf("UpsertProject %s: %v", s, err)
		}
		if s == pick {
			picked = &id
		}
	}

	return picked
}

// item creates a session item with the given project (may be nil).
func (f *fixture) item(ext string, project *int64, occurred time.Time) int64 {
	f.t.Helper()
	id, err := f.st.CreateItem(f.t.Context(), store.Item{
		SourceID: f.src, ExternalID: ext, Kind: "session", ProjectID: project, OccurredAt: occurred,
	})
	if err != nil {
		f.t.Fatalf("CreateItem %s: %v", ext, err)
	}

	return id
}

// segment creates a pending segment that ended endMin minutes before carderBase.
func (f *fixture) segment(itemID int64, seq int, kind, text string, endMin int) int64 {
	f.t.Helper()
	end := carderBase.Add(-time.Duration(endMin) * time.Minute)
	id, err := f.st.CreateSegment(f.t.Context(), store.Segment{
		ItemID: itemID, Seq: seq, Kind: kind, StartedAt: end.Add(-time.Minute), EndedAt: end,
		Text: text, ContentHash: fmt.Sprintf("h-%d-%d", itemID, seq), Status: "pending",
	})
	if err != nil {
		f.t.Fatalf("CreateSegment %d/%d: %v", itemID, seq, err)
	}

	return id
}

func (f *fixture) status(segID int64) store.Segment {
	f.t.Helper()
	g, err := f.st.GetSegment(f.t.Context(), segID)
	if err != nil {
		f.t.Fatalf("GetSegment %d: %v", segID, err)
	}

	return g
}

func (f *fixture) cards(itemID int64) []store.Card {
	f.t.Helper()
	cs, err := f.st.ListCards(f.t.Context(), store.CardFilter{ItemID: itemID})
	if err != nil {
		f.t.Fatalf("ListCards: %v", err)
	}

	return cs
}

// ok pushes a valid answer text with fixed token numbers.
func (f *fixture) ok(text string) {
	f.prov.push(Response{Text: text, Model: "test-model", TokensIn: 1000, TokensOut: 200, CostUSD: 0.002, CostReported: true})
}

// once runs one pass and fails the test on an error.
func (f *fixture) once() bool {
	f.t.Helper()
	did, err := f.carder().RunOnce(f.t.Context())
	if err != nil {
		f.t.Fatalf("RunOnce: %v", err)
	}

	return did
}

// waitFor polls cond for two seconds of real time.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timeout: %s", what)
}

// startRun runs c.Run in a goroutine and stops it when the test ends.
func startRun(t *testing.T, c *Carder) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = c.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Error("Run did not stop after the context was canceled")
		}
	})
}

// designFixture seeds the design example (card-prompt.md section 5) as one pending segment.
func designFixture(t *testing.T) (*fixture, int64, int64) {
	t.Helper()
	f := newFixture(t)
	tripbot := f.projects("tripbot", "scribe", "lumen", "tripbot", "terra", "grove", "apex")
	item := f.item("design", tripbot, time.Date(2026, 11, 1, 14, 20, 0, 0, time.UTC))
	seg := f.segment(item, 1, "dialog", exampleSegment, 30)

	return f, item, seg
}

// previous is the previous_card value for a card.
func previous(c store.Card) string { return c.Title + " — " + c.Summary }

func TestRunOnceDesignExample(t *testing.T) {
	f, item, seg := designFixture(t)
	f.set("llm.model", "test-model")
	f.set("llm.timeout_s", "120")
	f.ok(readAnswer(t, "example.json"))

	batch := store.Batch{ID: seg, ItemID: item, Mode: "dialog", Segments: []store.Segment{f.status(seg)}}
	bc, err := f.st.BatchContext(t.Context(), batch)
	if err != nil {
		t.Fatalf("BatchContext: %v", err)
	}
	wantInput := BuildInput(bc, batch, "")

	if !f.once() {
		t.Fatal("RunOnce = false, want true (a batch was taken)")
	}

	cards := f.cards(item)
	if len(cards) != 1 || cards[0].Type != "error_fix" {
		t.Fatalf("cards = %+v, want exactly one error_fix card", cards)
	}
	if g := f.status(seg); g.Status != "carded" {
		t.Errorf("segment status = %q, want carded", g.Status)
	}
	hits, err := f.st.SearchCandidates(t.Context(), store.CandidateQuery{Match: "webhook timeout", Limit: 10})
	if err != nil {
		t.Fatalf("SearchCandidates: %v", err)
	}
	if len(hits) != 1 || hits[0].CardID != cards[0].ID {
		t.Errorf("SearchCandidates = %+v, want the new card %d", hits, cards[0].ID)
	}

	reqs := f.prov.recorded()
	if len(reqs) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(reqs))
	}
	r := reqs[0]
	if r.System != SystemPrompt {
		t.Error("Request.System is not SystemPrompt")
	}
	if !bytes.Equal(r.Schema, CardSchema) {
		t.Error("Request.Schema is not CardSchema")
	}
	if r.Model != "test-model" || r.Timeout != 120*time.Second {
		t.Errorf("Model = %q, Timeout = %v, want test-model and 2m0s from settings", r.Model, r.Timeout)
	}
	if r.Input != wantInput {
		t.Errorf("Request.Input differs from BuildInput\n--- got ---\n%s\n--- want ---\n%s", r.Input, wantInput)
	}
	if !strings.Contains(r.Input, exampleSegment) || metaLine(t, r.Input, "project") != "tripbot" {
		t.Errorf("Request.Input misses the design example text or the project:\n%s", r.Input)
	}
}

func TestRunOnceSkipAnswer(t *testing.T) {
	f, item, seg := designFixture(t)
	other := f.segment(item, 2, "dialog", "USER: ok", 20)
	f.ok(readAnswer(t, "skip.json"))

	if !f.once() {
		t.Fatal("RunOnce = false, want true")
	}
	if n := len(f.cards(item)); n != 0 {
		t.Errorf("cards = %d, want 0 after a skip answer", n)
	}
	for _, id := range []int64{seg, other} {
		g := f.status(id)
		if g.Status != "skipped" || !strings.HasPrefix(g.SkipReason, "llm:") {
			t.Errorf("segment %d = %q / %q, want skipped with an llm: reason", id, g.Status, g.SkipReason)
		}
	}
}

func TestRunOnceEmptyQueueMakesNoCall(t *testing.T) {
	f := newFixture(t)
	if f.once() {
		t.Error("RunOnce = true on an empty queue, want false")
	}
	if n := f.prov.callCount(); n != 0 {
		t.Errorf("provider calls = %d, want 0", n)
	}
}

func runDigest(t *testing.T) string {
	t.Helper()
	// Read as a file: the carder must never import internal/collector.
	raw, err := os.ReadFile(filepath.Join("..", "collector", "claudecode", "testdata", "run_night.digest.golden"))
	if err != nil {
		t.Fatal(err)
	}

	return string(raw)
}

func TestRunOnceRunSegmentIsAlone(t *testing.T) {
	f := newFixture(t)
	item := f.item("night", nil, carderBase.Add(-time.Hour))
	runSeg := f.segment(item, 1, "run", runDigest(t), 60)
	dialogSeg := f.segment(item, 2, "dialog", "USER: next question", 30)
	f.ok(readAnswer(t, "run_ok.json"))

	if !f.once() {
		t.Fatal("RunOnce = false, want true")
	}

	reqs := f.prov.recorded()
	if len(reqs) != 1 {
		t.Fatalf("provider calls = %d, want 1", len(reqs))
	}
	if v := metaLine(t, reqs[0].Input, "mode"); v != "run" {
		t.Errorf("mode = %q, want run", v)
	}
	if v := metaLine(t, reqs[0].Input, "segments"); v != "1" {
		t.Errorf("segments = %q, want 1 (run batch alone)", v)
	}
	if strings.Contains(reqs[0].Input, "next question") {
		t.Error("the dialog segment went into the run batch")
	}
	if g := f.status(dialogSeg); g.Status != "pending" {
		t.Errorf("dialog segment = %q, want pending", g.Status)
	}
	if g := f.status(runSeg); g.Status != "carded" {
		t.Errorf("run segment = %q, want carded", g.Status)
	}

	cards := f.cards(item)
	runs := 0
	for _, c := range cards {
		if c.Type == "run" {
			runs++
		}
	}
	if len(cards) != 4 || runs != 1 {
		t.Errorf("cards = %d with %d run cards, want 4 with 1", len(cards), runs)
	}
}

func TestRunOncePreviousCardOfSameItem(t *testing.T) {
	f := newFixture(t)
	f.set("llm.max_card_chars", "2000")
	item := f.item("two-batches", nil, carderBase.Add(-time.Hour))
	f.segment(item, 1, "dialog", "USER: "+strings.Repeat("a", 1500), 60)
	f.segment(item, 2, "dialog", "USER: "+strings.Repeat("b", 1500), 30)
	f.ok(readAnswer(t, "example.json"))
	second := baseCard()
	second["title"] = "Second batch title"
	f.ok(answerJSON(t, false, nil, second))

	took1, took2 := f.once(), f.once()
	if !took1 || !took2 {
		t.Fatal("RunOnce did not take two batches")
	}

	reqs := f.prov.recorded()
	if len(reqs) != 2 {
		t.Fatalf("provider calls = %d, want 2", len(reqs))
	}
	if v := metaLine(t, reqs[0].Input, "previous_card"); v != "none" {
		t.Errorf("first previous_card = %q, want none", v)
	}
	var first store.Card
	for _, c := range f.cards(item) {
		if c.Type == "error_fix" {
			first = c
		}
	}
	if first.ID == 0 {
		t.Fatal("the card of the first batch is missing")
	}
	if got, want := metaLine(t, reqs[1].Input, "previous_card"), previous(first); got != want {
		t.Errorf("second previous_card = %q, want %q", got, want)
	}
}

// oversizeText returns six blocks of exactly 1000 runes each, so max_card_chars 2000 gives 3 parts.
func oversizeText() string {
	var b strings.Builder
	for i := range 6 {
		marker := "USER:"
		if i%2 == 1 {
			marker = "ASSISTANT:"
		}
		head := fmt.Sprintf("%s block%d ", marker, i)
		b.WriteString(head + strings.Repeat("x", 999-len([]rune(head))) + "\n")
	}

	return b.String()
}

func partAnswer(t *testing.T, k int) string {
	t.Helper()
	c := baseCard()
	c["title"] = fmt.Sprintf("Part %d title", k)
	c["summary"] = fmt.Sprintf("Summary of part %d is long enough.", k)

	return answerJSON(t, false, nil, c)
}

func TestRunOnceOversizeSegmentParts(t *testing.T) {
	f := newFixture(t)
	f.set("llm.max_card_chars", "2000")
	item := f.item("big", nil, carderBase.Add(-time.Hour))
	seg := f.segment(item, 1, "dialog", oversizeText(), 30)
	for k := 1; k <= 3; k++ {
		f.ok(partAnswer(t, k))
	}

	if !f.once() {
		t.Fatal("RunOnce = false, want true")
	}

	reqs := f.prov.recorded()
	if len(reqs) != 3 {
		t.Fatalf("provider calls = %d, want 3 (one per part)", len(reqs))
	}
	for k, r := range reqs {
		if v, want := metaLine(t, r.Input, "segments"), fmt.Sprintf("part %d of 3", k+1); v != want {
			t.Errorf("call %d segments = %q, want %q", k+1, v, want)
		}
		if !strings.Contains(r.Input, fmt.Sprintf("block%d ", 2*k)) {
			t.Errorf("call %d does not hold its first block", k+1)
		}
		if k > 0 {
			want := fmt.Sprintf("Part %d title — Summary of part %d is long enough.", k, k)
			if got := metaLine(t, r.Input, "previous_card"); got != want {
				t.Errorf("call %d previous_card = %q, want %q (last card of the part before)", k+1, got, want)
			}
		}
	}
	if n := len(f.cards(item)); n != 3 {
		t.Errorf("cards = %d, want 3", n)
	}
	if g := f.status(seg); g.Status != "carded" {
		t.Errorf("segment = %q, want carded", g.Status)
	}
}

func TestRunOnceOversizeWritesAllCardsInOneTransaction(t *testing.T) {
	f := newFixture(t)
	f.set("llm.max_card_chars", "2000")
	item := f.item("big-fail", nil, carderBase.Add(-time.Hour))
	seg := f.segment(item, 1, "dialog", oversizeText(), 30)
	f.ok(partAnswer(t, 1))
	f.ok(partAnswer(t, 2))
	f.prov.pushErr(&CallError{Kind: "fake", SafeMsg: "third part failed"})

	// The result of the batch may be an error or a recorded failure; both are fine here.
	_, _ = f.carder().RunOnce(t.Context())

	if n := f.prov.callCount(); n < 3 {
		t.Fatalf("provider calls = %d, want at least 3", n)
	}
	if n := len(f.cards(item)); n != 0 {
		t.Errorf("cards = %d, want 0: parts 1 and 2 must not be stored when part 3 fails", n)
	}
	if g := f.status(seg); g.Status == "carded" {
		t.Error("segment is carded although part 3 failed")
	}
}

// TestRunPicksUpNewSegmentAfterOneIdlePoll checks SC-001: a segment that becomes
// pending while the carder waits on an empty queue is carded after one idle poll.
func TestRunPicksUpNewSegmentAfterOneIdlePoll(t *testing.T) {
	f := newFixture(t)
	startRun(t, f.carder())

	waitFor(t, "the carder waits on the fake clock", func() bool { return f.clock.waiting() >= 1 })
	if d := f.clock.lastAsked(); d != idleWait {
		t.Errorf("idle wait = %v, want %v", d, idleWait)
	}
	if n := f.prov.callCount(); n != 0 {
		t.Fatalf("provider calls = %d on an empty queue, want 0", n)
	}

	item := f.item("late", nil, carderBase.Add(-time.Minute))
	seg := f.segment(item, 1, "dialog", exampleSegment, 1)
	f.ok(readAnswer(t, "example.json"))

	f.clock.Advance(idleWait)

	waitFor(t, "the new segment is carded", func() bool { return f.status(seg).Status == "carded" })
	if n := len(f.cards(item)); n != 1 {
		t.Errorf("cards = %d, want 1", n)
	}
}

// TestRunTakesNoSecondBatchWhileACallRuns checks FR-005: one batch at a time.
func TestRunTakesNoSecondBatchWhileACallRuns(t *testing.T) {
	f := newFixture(t)
	older := f.item("older", nil, carderBase.Add(-2*time.Hour))
	newer := f.item("newer", nil, carderBase.Add(-time.Hour))
	olderSeg := f.segment(older, 1, "dialog", "USER: older item", 90)
	newerSeg := f.segment(newer, 1, "dialog", "USER: newer item", 30)
	f.ok(readAnswer(t, "example.json"))
	f.ok(readAnswer(t, "example.json"))
	release := make(chan struct{})
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	t.Cleanup(open)
	f.prov.mu.Lock()
	f.prov.block = release
	f.prov.mu.Unlock()

	startRun(t, f.carder())
	waitFor(t, "the first call starts", func() bool { return f.prov.callCount() == 1 })
	time.Sleep(100 * time.Millisecond)

	if n := f.prov.callCount(); n != 1 {
		t.Errorf("provider calls = %d while the first call blocks, want 1", n)
	}
	if g := f.status(newerSeg); g.Status != "processing" {
		t.Errorf("newer item segment = %q, want processing (newest work first)", g.Status)
	}
	if g := f.status(olderSeg); g.Status != "pending" {
		t.Errorf("older item segment = %q, want pending (no second batch taken)", g.Status)
	}

	open()
	waitFor(t, "both items are carded", func() bool {
		return f.status(newerSeg).Status == "carded" && f.status(olderSeg).Status == "carded"
	})
	if n := f.prov.callCount(); n != 2 {
		t.Errorf("provider calls = %d, want 2", n)
	}
}

// TestRunCallNotReadyKeepsBatchPending checks that a not-ready error of Call is
// handled like a failed Ready check, for every provider: the state is
// not_ready, the segment waits without an attempt, the carder does not call
// again at once and it logs the error one time.
//
// @spec 043-codex-cli-provider/FR-012
func TestRunCallNotReadyKeepsBatchPending(t *testing.T) {
	f := newFixture(t)
	item := f.item("login", nil, carderBase.Add(-time.Minute))
	seg := f.segment(item, 1, "dialog", exampleSegment, 1)
	for range 3 {
		f.prov.pushErr(NotReady("sign in to the demo provider"))
	}
	var logs bytes.Buffer
	c := New(f.st, f.prov, WithClock(f.clock), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))

	for pass := 1; pass <= 2; pass++ {
		took, err := c.RunOnce(t.Context())
		if err != nil || took {
			t.Fatalf("pass %d: took %v, err %v; want an idle wait without an error", pass, took, err)
		}
		if n := f.prov.callCount(); n != pass {
			t.Fatalf("pass %d: provider calls = %d, want %d", pass, n, pass)
		}
		if g := f.status(seg); g.Status != "pending" || g.Attempts != 0 || g.LastError != "" {
			t.Errorf("pass %d: segment = %q, attempts %d, error %q; want pending without an attempt",
				pass, g.Status, g.Attempts, g.LastError)
		}
	}
	status, err := f.st.CarderStatus(t.Context(), "2000-01-01")
	if err != nil {
		t.Fatalf("CarderStatus: %v", err)
	}
	if status.State.State != "not_ready" || status.State.Reason != "sign in to the demo provider" {
		t.Errorf("state = %q / %q, want not_ready with the reason", status.State.State, status.State.Reason)
	}
	if n := strings.Count(logs.String(), "level=ERROR"); n != 1 {
		t.Errorf("error log records = %d, want 1\n%s", n, logs.String())
	}

	// The login is back: the same carder cards the segment.
	f.prov.script = nil
	f.ok(readAnswer(t, "example.json"))
	if took, err := c.RunOnce(t.Context()); err != nil || !took {
		t.Fatalf("after the login: took %v, err %v", took, err)
	}
	if g := f.status(seg); g.Status != "carded" {
		t.Errorf("segment = %q, want carded", g.Status)
	}
}
