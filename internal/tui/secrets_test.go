package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// Secret tests (SC-005, FR-007): the acceptance flows of US1 to US4 run with a
// fake backend whose errors hold a test token. Every view is collected, and none
// may hold the token. The tui package must also create no file.
//
// @created-by T032
// @spec SC-005, FR-007

// leakRun collects every view of one flow and checks them at the end.
//
// @created-by T032
type leakRun struct {
	t     *testing.T
	token string
	views []string
}

// newLeakRun uses an empty temporary folder as the working folder. At the end of
// the test it checks that the folder is still empty and that no collected view
// holds the token. The model keeps no error text of its own: it shows errors
// only through the view, so the views cover every error string.
//
// @created-by T032
func newLeakRun(t *testing.T, token string) *leakRun {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	r := &leakRun{t: t, token: token}
	t.Cleanup(func() {
		if len(r.views) == 0 {
			t.Error("the flow collected no view")
		}
		for i, v := range r.views {
			if strings.Contains(v, token) {
				t.Errorf("view %d holds the token:\n%s", i, v)
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Errorf("read the working folder: %v", err)
		}
		for _, e := range entries {
			t.Errorf("the working folder holds %q, want it empty", e.Name())
		}
	})
	return r
}

// see records the view of m and returns m.
//
// @created-by T032
func (r *leakRun) see(m Model) Model {
	r.views = append(r.views, viewText(m))
	return m
}

// do sends msgs to the model and records the view after each one.
//
// @created-by T032
func (r *leakRun) do(m Model, msgs ...any) Model {
	r.t.Helper()
	for _, msg := range msgs {
		m, _ = send(m, msg)
		r.see(m)
	}
	return m
}

// leakyErrors returns errors of every kind the model classifies. Each holds the
// token in its text, as a careless client library could do.
//
// @created-by T032
func leakyErrors(token string) []error {
	return []error{
		errors.New("request failed, Authorization: Bearer " + token),
		fmt.Errorf("%w: token %s", apiclient.ErrUnauthorized, token),
		fmt.Errorf("%w: token %s", apiclient.ErrNotRunning, token),
		fmt.Errorf("read %s: %w", token, os.ErrNotExist),
		&apiproto.APIError{Code: "internal", Message: "token " + token},
	}
}

// TestSecretsSearchAndCard is US1: search, open a card, and fail on both. After
// a failed call the daemon looks lost, so each failure gets a fresh model.
//
// @created-by T032
func TestSecretsSearchAndCard(t *testing.T) {
	good := cardBackend()
	run := newLeakRun(t, good.Token())
	m := run.see(connectedModel(t, good))
	m = run.see(doSearch(m, "sqlite"))
	m = run.do(m, key("tab"), key("enter")) // open the first hit
	run.do(m, key("esc"))
	if len(good.CallsOf("Search")) == 0 || len(good.CallsOf("Card")) == 0 {
		t.Fatalf("the flow did not search and open a card: %v", methods(good))
	}

	for _, err := range leakyErrors(good.Token()) {
		// A failing search.
		fb := cardBackend()
		fb.token = good.Token()
		m := connectedModel(t, fb)
		fb.OnSearch = func(context.Context, apiproto.SearchParams) (apiproto.SearchAnswer, error) {
			return apiproto.SearchAnswer{}, err
		}
		fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
		m = run.see(doSearch(m, "again"))
		wantFailedCall(t, fb, m, "Search", 0)

		// A failing card.
		fb = cardBackend()
		fb.token = good.Token()
		m = doSearch(connectedModel(t, fb), "sqlite")
		fb.OnCard = func(context.Context, int64) (apiproto.FullCard, error) { return apiproto.FullCard{}, err }
		fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
		m = run.do(m, key("tab"), key("enter"))
		wantFailedCall(t, fb, m, "Card", 0)
		run.do(m, key("esc"))
	}
}

// TestSecretsUnavailableDaemon is US2: the daemon is down or refuses the token,
// the user retries, and the daemon comes back.
//
// @created-by T032
func TestSecretsUnavailableDaemon(t *testing.T) {
	fb := newFakeBackend()
	run := newLeakRun(t, fb.Token())
	for _, err := range leakyErrors(fb.Token()) {
		fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
		fb.OnRediscover = func() error { return err }
		m := newTestModel(t, fb)
		m, _ = send(m, runCmd(m.Init())...)
		run.see(m)
		rediscoverBefore := len(fb.CallsOf("Rediscover"))
		m = run.do(m, key("r"), key("?"), key("?"), key("2"), key("3"), key("1"))
		m = run.do(m, retryTickMsg{attempt: m.conn.attempt})
		wantFailedCall(t, fb, m, "Rediscover", rediscoverBefore)
	}

	// The daemon comes back: the same backend now answers, a new model connects
	// and still shows no token.
	fb.OnStatus = runningBackend().OnStatus
	fb.OnRediscover = nil
	fb.OnCards = runningBackend().OnCards
	m := newTestModel(t, fb)
	m, _ = send(m, runCmd(m.Init())...)
	run.do(m, key("r"), key("3"))
}

// TestSecretsRecentFeed is US3: the feed loads, then a page, a card or the
// stream fails with an error that holds the token. A failed call makes the
// daemon look lost, so each failure gets a fresh model.
//
// @created-by T032
func TestSecretsRecentFeed(t *testing.T) {
	good := cardBackend()
	run := newLeakRun(t, good.Token())
	good.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
		return feedPage(60, 50, "alpha", "next"), nil
	}
	m, _ := send(newTestModel(t, good), key("2"))
	run.see(m)
	m = run.do(m, createdEvent(100, "new card", "alpha"), key("down"), key("enter"))
	run.do(m, key("esc"))

	// feedOn connects a fresh model on the feed screen. The first page has two
	// cards and a cursor, so one down key loads the next page.
	feedOn := func() (*fakeBackend, Model) {
		fb := cardBackend()
		fb.token = good.Token()
		fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
			return feedPage(60, 2, "alpha", "next"), nil
		}
		m, _ := send(connectedModel(t, fb), key("2"))
		return fb, m
	}
	for _, err := range leakyErrors(good.Token()) {
		down := func(fb *fakeBackend) {
			fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
		}

		// The next page fails.
		fb, m := feedOn()
		fb.OnCards = func(context.Context, apiproto.CardParams) (apiproto.CardPage, error) {
			return apiproto.CardPage{}, err
		}
		down(fb)
		m = run.do(m, key("down"))
		wantFailedCall(t, fb, m, "Cards", 1)
		if c := fb.CallsOf("Cards"); len(c) < 2 || c[len(c)-1].Params.(apiproto.CardParams).Cursor != "next" {
			t.Errorf("the failing Cards call has no cursor: %v", c)
		}

		// A card fails to open.
		fb, m = feedOn()
		fb.OnCard = func(context.Context, int64) (apiproto.FullCard, error) { return apiproto.FullCard{}, err }
		down(fb)
		m = run.do(m, key("enter"))
		wantFailedCall(t, fb, m, "Card", 0)
		run.do(m, key("esc"))

		// The stream is lost with the error.
		fb, m = feedOn()
		wantStream(t, m, fb)
		run.do(m, streamClosedMsg{stream: fb.Stream, err: err})
	}
	if len(good.CallsOf("Cards")) == 0 {
		t.Fatal("the feed made no Cards call")
	}
}

// TestSecretsStatusScreen is US4: the status screen with events, a failed read
// and a lost stream, each failure on a fresh model.
//
// @created-by T032
func TestSecretsStatusScreen(t *testing.T) {
	answer := statusAnswer()
	good := statusBackend(&answer)
	run := newLeakRun(t, good.Token())
	m := statusScreenModel(t, good)
	run.see(m)
	run.do(m,
		testEventMsg(apiproto.EventBudgetExhausted, `{}`),
		testEventMsg(apiproto.EventSyncStarted, `{"names":["claude"]}`),
		statusTickMsg{},
	)

	for _, err := range leakyErrors(good.Token()) {
		// The status read fails at the next tick.
		fb := statusBackend(&answer)
		fb.token = good.Token()
		m := statusScreenModel(t, fb)
		fb.OnStatus = func(context.Context) (apiproto.Status, error) { return apiproto.Status{}, err }
		statusBefore := len(fb.CallsOf("Status"))
		m = run.do(m, testEventMsg(apiproto.EventBudgetExhausted, `{}`), statusTickMsg{})
		wantFailedCall(t, fb, m, "Status", statusBefore)
		run.do(m, key("3"), key("1"), key("3"))

		// The stream is lost with the error.
		fb = statusBackend(&answer)
		fb.token = good.Token()
		m = statusScreenModel(t, fb)
		wantStream(t, m, fb)
		m = run.do(m, streamClosedMsg{stream: fb.Stream, err: err})
		run.do(m, reopenTickMsg{})
	}
}

// testEventMsg wraps a daemon event for the model.
//
// @created-by T032
func testEventMsg(name, data string) eventMsg {
	return eventMsg{event: testEvent(7, name, data)}
}

// wantFailedCall fails when fb has no new call of method after the first
// before calls, or when the model still shows a working connection. It proves
// that a failure flow reached the failing call.
//
// @created-by review-phase-7
func wantFailedCall(t *testing.T, fb *fakeBackend, m Model, method string, before int) {
	t.Helper()
	if got := len(fb.CallsOf(method)); got <= before {
		t.Errorf("%s calls = %d, want more than %d: %v", method, got, before, methods(fb))
	}
	if m.conn.phase == phaseConnected {
		t.Errorf("after the failed %s call the model is still connected", method)
	}
}

// wantStream fails when the model does not read the stream of fb, so a
// streamClosedMsg for that stream would be ignored.
//
// @created-by review-phase-7
func wantStream(t *testing.T, m Model, fb *fakeBackend) {
	t.Helper()
	if m.stream == nil || m.stream != EventStream(fb.Stream) {
		t.Errorf("the model does not read the stream of the fake backend")
	}
}
