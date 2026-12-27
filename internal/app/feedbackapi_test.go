package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shod/memortex/internal/api"
	"github.com/shod/memortex/internal/logging"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeFeedbackStore is a feedbackStore with a fixed result. It records the inputs.
//
// @created-by T024
// @spec FR-010
type fakeFeedbackStore struct {
	mu     sync.Mutex
	result store.FeedbackResult
	err    error
	inputs []store.FeedbackInput
}

func (f *fakeFeedbackStore) AddFeedback(_ context.Context, in store.FeedbackInput) (store.FeedbackResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inputs = append(f.inputs, in)

	return f.result, f.err
}

// inputList returns a copy of the inputs that AddFeedback received.
func (f *fakeFeedbackStore) inputList() []store.FeedbackInput {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.inputs)
}

// feedbackRecorderEnv is a recorder over a fake store and a hub with one subscriber.
type feedbackRecorderEnv struct {
	st  *fakeFeedbackStore
	sub *api.Sub
	rec *feedbackRecorder
}

func newFeedbackRecorderEnv(t *testing.T) *feedbackRecorderEnv {
	t.Helper()
	hub := api.NewHub()
	sub, err := hub.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	t.Cleanup(func() { hub.Unsubscribe(sub) })
	st := &fakeFeedbackStore{result: store.FeedbackResult{Useful: 1, Wrong: 3}}
	logger := logging.New(io.Discard, slog.LevelInfo)

	return &feedbackRecorderEnv{st: st, sub: sub, rec: newFeedbackRecorder(st, hub, logger, 500)}
}

// events drains the events that were published so far.
func (e *feedbackRecorderEnv) events(t *testing.T) []apiproto.Event {
	t.Helper()
	var out []apiproto.Event
	for {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		ev, err := e.sub.Next(ctx)
		cancel()
		if err != nil {
			return out
		}
		out = append(out, ev)
	}
}

// validFeedbackRequest is a valid mark with a reason of the given text.
func validFeedbackRequest(reason string) apiproto.FeedbackRequest {
	return apiproto.FeedbackRequest{CardID: 42, Verdict: "wrong", Reason: reason, Source: "agent", Client: "claude-code"}
}

// TestFeedbackRecorderMasksReason checks that the stored reason has no secret.
//
// @created-by T024
// @spec FR-010
func TestFeedbackRecorderMasksReason(t *testing.T) {
	e := newFeedbackRecorderEnv(t)
	secret := "sk-" + "ant-" + strings.Repeat("A1b2", 6)

	_, problems, err := e.rec.RecordFeedback(t.Context(), validFeedbackRequest("the key "+secret+" is stale"))

	if err != nil || len(problems) != 0 {
		t.Fatalf("RecordFeedback = problems %+v, err %v, want none", problems, err)
	}
	in := e.st.inputList()
	if len(in) != 1 {
		t.Fatalf("AddFeedback calls = %d, want 1", len(in))
	}
	if strings.Contains(in[0].Reason, secret) {
		t.Fatalf("stored reason holds the secret: %q", in[0].Reason)
	}
	if !strings.Contains(in[0].Reason, "the key") {
		t.Fatalf("stored reason = %q, want the text around the secret kept", in[0].Reason)
	}
	if in[0].CardID != 42 || in[0].Verdict != "wrong" || in[0].Source != "agent" || in[0].Client != "claude-code" {
		t.Fatalf("stored input = %+v, want the other fields unchanged", in[0])
	}
}

// TestFeedbackRecorderPublishesOncePerStoredMark checks the feedback.recorded
// event: one per stored mark, none for a repeat.
//
// @created-by T024
// @spec FR-010
func TestFeedbackRecorderPublishesOncePerStoredMark(t *testing.T) {
	e := newFeedbackRecorderEnv(t)

	ans, _, err := e.rec.RecordFeedback(t.Context(), validFeedbackRequest("moved"))
	if err != nil {
		t.Fatalf("RecordFeedback: %v", err)
	}
	if want := (apiproto.FeedbackAnswer{CardID: 42, Useful: 1, Wrong: 3}); ans != want {
		t.Fatalf("answer = %+v, want %+v", ans, want)
	}
	evs := e.events(t)
	if len(evs) != 1 || evs[0].Name != apiproto.EventFeedbackRecorded {
		t.Fatalf("events = %+v, want one %s", evs, apiproto.EventFeedbackRecorded)
	}
	var data map[string]any
	if err := json.Unmarshal(evs[0].Data, &data); err != nil {
		t.Fatalf("event data %s: %v", evs[0].Data, err)
	}
	if id, _ := data["card_id"].(float64); int64(id) != 42 {
		t.Fatalf("event data = %v, want card_id 42", data)
	}
	if v, _ := data["verdict"].(string); v == "" {
		t.Fatalf("event data = %v, want the verdict (contracts/http-api.md)", data)
	}

	e.st.result.Duplicate = true
	ans, _, err = e.rec.RecordFeedback(t.Context(), validFeedbackRequest("moved"))
	if err != nil || !ans.Duplicate {
		t.Fatalf("repeat = %+v, err %v, want duplicate true", ans, err)
	}
	if evs := e.events(t); len(evs) != 0 {
		t.Fatalf("events after a repeat = %+v, want none", evs)
	}
}

// TestFeedbackRecorderInvalidStoresNothing checks that a bad mark gives problems,
// no store call and no event.
//
// @created-by T024
// @spec FR-010
func TestFeedbackRecorderInvalidStoresNothing(t *testing.T) {
	e := newFeedbackRecorderEnv(t)
	req := validFeedbackRequest("x")
	req.Verdict = "bad"

	_, problems, err := e.rec.RecordFeedback(t.Context(), req)
	if err != nil {
		t.Fatalf("RecordFeedback err = %v, want nil", err)
	}
	if len(problems) != 1 || problems[0].Name != "verdict" {
		t.Fatalf("problems = %+v, want one problem for verdict", problems)
	}
	if n := len(e.st.inputList()); n != 0 {
		t.Fatalf("AddFeedback calls = %d, want 0", n)
	}
	if evs := e.events(t); len(evs) != 0 {
		t.Fatalf("events = %+v, want none", evs)
	}
}

// TestFeedbackRecorderUnknownCard checks that store.ErrNotFound reaches the
// handler and that no event is published.
//
// @created-by T024
// @spec FR-010
func TestFeedbackRecorderUnknownCard(t *testing.T) {
	e := newFeedbackRecorderEnv(t)
	e.st.err = store.ErrNotFound

	_, _, err := e.rec.RecordFeedback(t.Context(), validFeedbackRequest("x"))

	if !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("err = %v, want store.ErrNotFound", err)
	}
	if evs := e.events(t); len(evs) != 0 {
		t.Fatalf("events = %+v, want none", evs)
	}
}

// fakeUsageStore is a usageStore that records the ids it receives.
//
// @created-by T043
// @spec FR-005
type fakeUsageStore struct {
	err      error
	returned []int64
	opened   []int64
}

func (f *fakeUsageStore) AddUsage(_ context.Context, returned, opened []int64) error {
	f.returned, f.opened = returned, opened

	return f.err
}

// TestUsageRecorderPassesIDsToStore checks that the recorder hands both id lists
// to the store and wraps a store error.
//
// @created-by T043
// @spec FR-005
func TestUsageRecorderPassesIDsToStore(t *testing.T) {
	st := &fakeUsageStore{}
	rec := newUsageRecorder(st)

	err := rec.RecordUsage(t.Context(), apiproto.UsageRequest{Tool: "search", Returned: []int64{1, 2}, Opened: []int64{3}})
	if err != nil {
		t.Fatalf("RecordUsage: %v", err)
	}
	if !slices.Equal(st.returned, []int64{1, 2}) || !slices.Equal(st.opened, []int64{3}) {
		t.Fatalf("store got returned %v opened %v, want [1 2] and [3]", st.returned, st.opened)
	}

	boom := errors.New("boom")
	st.err = boom
	if err := rec.RecordUsage(t.Context(), apiproto.UsageRequest{}); !errors.Is(err, boom) {
		t.Fatalf("RecordUsage error = %v, want it to wrap the store error", err)
	}
}
