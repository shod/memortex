package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// @created-by T022
//
// Tests of stale data and of the reconnect (spec US2 scenarios 2 to 4; FR-005,
// FR-008; SC-003; data-model.md "ConnState"; research R5; contracts/cli.md
// "Screen layout"). They drive Update by hand with the tick seam of T021, so no
// test waits.
//
// Assumptions the tests make, which T023 and T024 must follow:
//   - Model.stale is true while the connection is not up and data of an earlier
//     connection (search hits or an open card) is on screen;
//   - the header then shows "connection lost, reconnecting" and the body title
//     shows "(stale)"; with no data on screen the header keeps the "daemon is
//     not running" text of T021 and nothing is stale;
//   - every failure that leaves the connected phase schedules a retry tick,
//     also a failure that comes from a status refresh;
//   - an ErrUnauthorized on a connected model is retried like ErrNotRunning:
//     Rediscover runs again with no key press;
//   - after a successful reconnect stale is false and the open screen reloads:
//     the search screen runs the latest search again with the same parameters;
//     the card screen asks for the open card again by id.

// staleHits is the number of hits on screen: the default limit of 8 (FR-012).
const staleHits = 8

// daemonMode is the state of the fake daemon.
//
// @created-by T022
type daemonMode int

const (
	daemonUp       daemonMode = iota // every call works
	daemonDown                       // every call fails with ErrNotRunning
	daemonOldToken                   // every call fails with ErrUnauthorized until Rediscover
)

// fakeDaemon wraps the scripted functions of a fakeBackend so that a test can
// stop the daemon, bring it back, or give it a new token.
//
// @created-by T022
type fakeDaemon struct {
	fb   *fakeBackend
	mode daemonMode
}

// newFakeDaemon returns a running daemon that answers searches with ten hits
// and cards with fullCard(id).
//
// @created-by T022
func newFakeDaemon() *fakeDaemon {
	fb := cardBackend()
	d := &fakeDaemon{fb: fb}
	fail := func() error {
		switch d.mode {
		case daemonDown:
			return apiclient.ErrNotRunning
		case daemonOldToken:
			return apiclient.ErrUnauthorized
		}
		return nil
	}
	status, search, cards, card := fb.OnStatus, fb.OnSearch, fb.OnCards, fb.OnCard
	fb.OnStatus = func(ctx context.Context) (apiproto.Status, error) {
		if err := fail(); err != nil {
			return apiproto.Status{}, err
		}
		return status(ctx)
	}
	fb.OnSearch = func(ctx context.Context, p apiproto.SearchParams) (apiproto.SearchAnswer, error) {
		if err := fail(); err != nil {
			return apiproto.SearchAnswer{}, err
		}
		return search(ctx, p)
	}
	fb.OnCards = func(ctx context.Context, p apiproto.CardParams) (apiproto.CardPage, error) {
		if err := fail(); err != nil {
			return apiproto.CardPage{}, err
		}
		return cards(ctx, p)
	}
	fb.OnCard = func(ctx context.Context, id int64) (apiproto.FullCard, error) {
		if err := fail(); err != nil {
			return apiproto.FullCard{}, err
		}
		return card(ctx, id)
	}
	// Every connection gets a new event stream. The default fake hands out the
	// same stream each time, and the model closes it at a loss; after a
	// reconnect it would end at once and the model would reopen it for ever.
	fb.OnEvents = func(context.Context) (EventStream, error) {
		if err := fail(); err != nil {
			return nil, err
		}
		return newFakeStream(), nil
	}
	// Rediscover reads the new token of a restarted daemon.
	fb.OnRediscover = func() error {
		if d.mode == daemonOldToken {
			d.mode = daemonUp
		}
		return nil
	}
	return d
}

// noToken fails the test when the view holds the token.
//
// @created-by T022
func noToken(t *testing.T, m Model, fb *fakeBackend) {
	t.Helper()
	if strings.Contains(viewText(m), fb.Token()) {
		t.Fatalf("the view holds the token:\n%s", viewText(m))
	}
}

// searchScreenOf returns a connected model with the hits of the search "sqlite"
// on screen and the focus in the result list.
//
// @created-by T022
func searchScreenOf(t *testing.T, d *fakeDaemon) (Model, *tickRecorder) {
	t.Helper()
	m, rec, _ := connTestModel(t, d.fb)
	m, _ = send(m, runCmd(m.Init())...)
	if m.conn.phase != phaseConnected {
		t.Fatalf("setup: phase = %v", m.conn.phase)
	}
	m = focusList(doSearch(m, "sqlite"))
	if len(m.search.hits) != staleHits {
		t.Fatalf("setup: %d hits, want %d", len(m.search.hits), staleHits)
	}
	return m, rec
}

// cardScreenOf returns a connected model that shows card 3, opened from the
// result list.
//
// @created-by T022
func cardScreenOf(t *testing.T, d *fakeDaemon) (Model, *tickRecorder) {
	t.Helper()
	m, rec := searchScreenOf(t, d)
	m, _ = send(m, key("down"), key("down"), key("enter"))
	if m.screen != screenCard || !strings.Contains(viewText(m), "Title 3") {
		t.Fatalf("setup: card 3 is not on screen:\n%s", viewText(m))
	}
	return m, rec
}

// lose stops the daemon and delivers a failed status refresh, which is how the
// model learns about the loss while it sits on a screen.
//
// @created-by T022
func lose(m Model, d *fakeDaemon) Model {
	d.mode = daemonDown
	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrNotRunning})
	return m
}

// reconnect brings the daemon back and fires the retry tick that is waiting.
//
// @created-by T022
func reconnect(t *testing.T, m Model, d *fakeDaemon, rec *tickRecorder) Model {
	t.Helper()
	d.mode = daemonUp
	m, _ = send(m, rec.last(t))
	if m.conn.phase != phaseConnected {
		t.Fatalf("after the retry tick: phase = %v, want connected\n%s", m.conn.phase, viewText(m))
	}
	return m
}

func TestStaleNotSetWhileConnected(t *testing.T) {
	d := newFakeDaemon()
	m, _ := searchScreenOf(t, d)
	if m.stale {
		t.Error("stale is set on a connected model")
	}
	v := viewText(m)
	for _, s := range []string{"(stale)", "connection lost"} {
		if strings.Contains(v, s) {
			t.Errorf("a connected view holds %q:\n%s", s, v)
		}
	}
}

func TestStaleSearchDataKeptAfterDaemonStops(t *testing.T) {
	d := newFakeDaemon()
	m, _ := searchScreenOf(t, d)
	m = lose(m, d)

	if !m.stale {
		t.Error("stale is not set after the daemon stopped")
	}
	if got := len(m.search.hits); got != staleHits {
		t.Errorf("hits = %d, want the %d hits kept", got, staleHits)
	}
	v := viewText(m)
	for _, s := range []string{"Card 01", "(stale)", "connection lost, reconnecting"} {
		if !strings.Contains(v, s) {
			t.Errorf("view lacks %q:\n%s", s, v)
		}
	}
	noToken(t, m, d.fb)
}

func TestStaleSearchCallFailureKeepsHits(t *testing.T) {
	// The daemon stops, and the next search call is what fails.
	d := newFakeDaemon()
	m, _ := searchScreenOf(t, d)
	d.mode = daemonDown
	m = doSearch(m, "sqlite")

	if !m.stale {
		t.Error("stale is not set after a search call failed with ErrNotRunning")
	}
	if got := len(m.search.hits); got != staleHits {
		t.Errorf("hits = %d, want the %d hits kept", got, staleHits)
	}
	v := viewText(m)
	for _, s := range []string{"Card 01", "(stale)", "connection lost, reconnecting"} {
		if !strings.Contains(v, s) {
			t.Errorf("view lacks %q:\n%s", s, v)
		}
	}
	noToken(t, m, d.fb)
}

func TestStaleCardKeptAfterDaemonStops(t *testing.T) {
	d := newFakeDaemon()
	m, _ := cardScreenOf(t, d)
	m = lose(m, d)

	if !m.stale {
		t.Error("stale is not set after the daemon stopped")
	}
	if m.screen != screenCard {
		t.Errorf("screen = %v, want the card screen kept", m.screen)
	}
	v := viewText(m)
	for _, s := range []string{"Title 3", "Summary text of the card", "(stale)", "connection lost, reconnecting"} {
		if !strings.Contains(v, s) {
			t.Errorf("view lacks %q:\n%s", s, v)
		}
	}
	noToken(t, m, d.fb)
}

func TestStaleNotSetWithoutData(t *testing.T) {
	// The daemon was never reached, so nothing on screen is old.
	fb := downBackend(apiclient.ErrNotRunning)
	m, _, _ := connTestModel(t, fb)
	m = startDown(t, m)

	if m.stale {
		t.Error("stale is set although no data was ever on screen")
	}
	v := viewText(m)
	if strings.Contains(v, "(stale)") {
		t.Errorf("view holds (stale) with no data:\n%s", v)
	}
	if strings.Contains(v, "connection lost") {
		t.Errorf("view says the connection was lost, but it never was up:\n%s", v)
	}
	if !strings.Contains(v, "daemon is not running") {
		t.Errorf("header lacks the not-running text:\n%s", v)
	}
	noToken(t, m, fb)
}

func TestStaleSearchReloadsAfterReconnect(t *testing.T) {
	d := newFakeDaemon()
	m, rec := searchScreenOf(t, d)
	want := lastSearch(t, d.fb)
	before := len(d.fb.CallsOf("Search"))

	m = lose(m, d)
	m = reconnect(t, m, d, rec)

	if m.stale {
		t.Error("stale is still set after the reconnect")
	}
	if got := len(d.fb.CallsOf("Search")) - before; got != 1 {
		t.Fatalf("Search calls after the reconnect = %d, want 1 (the reload)", got)
	}
	if got := lastSearch(t, d.fb); got != want {
		t.Errorf("reload params = %+v, want the same params %+v", got, want)
	}
	if got := len(m.search.hits); got != staleHits {
		t.Errorf("hits = %d after the reload, want %d", got, staleHits)
	}
	v := viewText(m)
	if strings.Contains(v, "(stale)") || strings.Contains(v, "connection lost") {
		t.Errorf("view still shows the lost connection:\n%s", v)
	}
	if !strings.Contains(v, "Card 01") {
		t.Errorf("view lacks the hits after the reload:\n%s", v)
	}
	noToken(t, m, d.fb)
}

func TestStaleSearchReloadKeepsFiltersAndLimit(t *testing.T) {
	d := newFakeDaemon()
	m, rec := searchScreenOf(t, d)
	m.search.project, m.search.typ, m.search.limit = "alpha", "decision", 20
	m = doSearch(m, "sqlite")
	want := lastSearch(t, d.fb)
	if want.Project != "alpha" || want.Type != "decision" || want.Limit != 20 {
		t.Fatalf("setup: params = %+v", want)
	}

	m = lose(m, d)
	m = reconnect(t, m, d, rec)
	if got := lastSearch(t, d.fb); got != want {
		t.Errorf("reload params = %+v, want %+v", got, want)
	}
}

func TestStaleCardReloadsAfterReconnect(t *testing.T) {
	d := newFakeDaemon()
	m, rec := cardScreenOf(t, d)
	before := len(d.fb.CallsOf("Card"))

	m = lose(m, d)
	m = reconnect(t, m, d, rec)

	if m.stale {
		t.Error("stale is still set after the reconnect")
	}
	calls := d.fb.CallsOf("Card")
	if got := len(calls) - before; got != 1 {
		t.Fatalf("Card calls after the reconnect = %d, want 1 (the reload)", got)
	}
	if id := calls[len(calls)-1].Params; id != int64(3) {
		t.Errorf("reload asked for card %v, want 3", id)
	}
	if m.screen != screenCard {
		t.Errorf("screen = %v, want the card screen", m.screen)
	}
	v := viewText(m)
	if !strings.Contains(v, "Title 3") {
		t.Errorf("view lacks the card after the reload:\n%s", v)
	}
	if strings.Contains(v, "(stale)") || strings.Contains(v, "connection lost") {
		t.Errorf("view still shows the lost connection:\n%s", v)
	}
	noToken(t, m, d.fb)
}

func TestStaleRetriesUntilTheDaemonIsBack(t *testing.T) {
	d := newFakeDaemon()
	m, rec := searchScreenOf(t, d)
	m = lose(m, d)

	// Two retries fail: the data stays, stale stays.
	for i := 0; i < 2; i++ {
		m, _ = send(m, rec.last(t))
		if m.conn.phase == phaseConnected {
			t.Fatalf("retry %d: connected although the daemon is down", i+1)
		}
		if !m.stale || len(m.search.hits) != staleHits {
			t.Fatalf("retry %d: stale = %v, hits = %d", i+1, m.stale, len(m.search.hits))
		}
		if v := viewText(m); !strings.Contains(v, "(stale)") || !strings.Contains(v, "connection lost, reconnecting") {
			t.Fatalf("retry %d: view lacks the stale marks:\n%s", i+1, v)
		}
	}
	m = reconnect(t, m, d, rec)
	if m.stale {
		t.Error("stale is still set after the reconnect")
	}
}

func TestStaleDaemonRestartWithNewTokenReconnects(t *testing.T) {
	// The daemon restarts with a new token: the old one is refused once, and
	// after Rediscover the same call works. No key is pressed.
	d := newFakeDaemon()
	m, rec := searchScreenOf(t, d)
	want := lastSearch(t, d.fb)
	rediscovers := d.fb.Rediscovers()
	before := len(d.fb.CallsOf("Search"))

	d.mode = daemonOldToken
	m, _ = send(m, statusRefreshMsg{err: apiclient.ErrUnauthorized})
	// If the model waits for a retry tick first, fire it; no key is used.
	if m.conn.phase != phaseConnected && len(rec.msgs) > 0 {
		m, _ = send(m, rec.last(t))
	}

	if m.conn.phase != phaseConnected {
		t.Fatalf("phase = %v, want connected with no user action\n%s", m.conn.phase, viewText(m))
	}
	if d.fb.Rediscovers() <= rediscovers {
		t.Error("Rediscover was not called to read the new token")
	}
	if m.stale {
		t.Error("stale is still set after the reconnect")
	}
	if got := len(d.fb.CallsOf("Search")) - before; got != 1 {
		t.Errorf("Search calls after the reconnect = %d, want 1 (the reload)", got)
	}
	if got := lastSearch(t, d.fb); got != want {
		t.Errorf("reload params = %+v, want %+v", got, want)
	}
	if len(m.search.hits) != staleHits {
		t.Errorf("hits = %d, want %d", len(m.search.hits), staleHits)
	}
	noToken(t, m, d.fb)
}

func TestStaleSC003ConnectsWithin15SecondsOfFakeTime(t *testing.T) {
	// No daemon at start; it is up from the fourth try (after 3 failed tries).
	failures := 0
	fb := runningBackend()
	okStatus := fb.OnStatus
	fb.OnStatus = func(ctx context.Context) (apiproto.Status, error) {
		if failures < 3 {
			failures++
			return apiproto.Status{}, apiclient.ErrNotRunning
		}
		return okStatus(ctx)
	}
	m, rec, clock := connTestModel(t, fb)
	start := clock.now()
	m = startDown(t, m)

	for i := 0; m.conn.phase != phaseConnected; i++ {
		if i >= 6 {
			t.Fatalf("not connected after %d ticks, %v of fake time\n%s", i, clock.now().Sub(start), viewText(m))
		}
		if len(rec.delays) == 0 {
			t.Fatal("no retry tick was scheduled")
		}
		clock.t = clock.t.Add(rec.delays[len(rec.delays)-1])
		m, _ = send(m, rec.last(t))
		noToken(t, m, fb)
	}

	var total time.Duration
	for _, d := range rec.delays {
		total += d
	}
	elapsed := clock.now().Sub(start)
	if elapsed != total {
		t.Errorf("elapsed fake time = %v, but the scheduled delays add up to %v", elapsed, total)
	}
	if limit := (1 + 2 + 4 + 8) * time.Second; elapsed > limit {
		t.Errorf("connected after %v of fake time, want within %v (SC-003)", elapsed, limit)
	}
	if want := 7 * time.Second; elapsed != want {
		t.Errorf("elapsed = %v, want %v (waits of 1 s, 2 s and 4 s)", elapsed, want)
	}
	if failures != 3 {
		t.Errorf("failed tries = %d, want 3", failures)
	}
	if got := len(fb.CallsOf("Status")); got != 4 {
		t.Errorf("Status calls = %d, want 4", got)
	}
	if m.stale {
		t.Error("stale is set on a model that connected for the first time")
	}
}
