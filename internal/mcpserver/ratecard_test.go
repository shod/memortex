package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// codeCardNotFoundTest is the daemon error code of an unknown card (404). The
// mcpserver component cannot import apiproto, so the test uses the literal.
const codeCardNotFoundTest = "card_not_found"

// RateCard records the request and returns the set answer.
//
// @created-by T025
func (f *fakeDaemon) RateCard(_ context.Context, req RateInput) (RateResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rateCalls = append(f.rateCalls, req)
	return f.rateRes, f.rateErr
}

// rateCalled returns a copy of the rate_card requests that the daemon got.
//
// @created-by T025
func (f *fakeDaemon) rateCalled() []RateInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]RateInput(nil), f.rateCalls...)
}

// connectRate starts a server over a real temp store with one seeded card and the fake daemon.
// The default scope is all. rate_card reads the card before the daemon call (FR-012), so the
// store must hold the card that a test rates. It returns the session, the store and the card.
//
// @created-by T014
// @spec FR-012
func connectRate(t *testing.T, d Daemon) (*mcp.ClientSession, *store.Store, store.Card) {
	t.Helper()
	st := newStore(t)
	cards := seedCards(t, st, []store.Card{{
		Type: "decision", Title: "Rated card", Summary: "A card that an agent rates.", Importance: 2,
		OccurredAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	}}, "rate-project")
	return connectWith(t, st, WithDaemon(d)), st, cards[0]
}

// requireCardUnchanged fails when the card row differs from the row before the call. rate_card
// must read the store only; the daemon writes the mark.
//
// @created-by T014
func requireCardUnchanged(t *testing.T, st *store.Store, before store.Card) {
	t.Helper()
	after, err := st.GetCard(t.Context(), before.ID)
	if err != nil {
		t.Fatalf("GetCard: %v", err)
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("rate_card changed the card row: before %+v, after %+v", before, after)
	}
}

// TestRateCardSaved checks the daemon request (source agent, client name from
// initialize), the structured answer and the text.
//
// @created-by T025
// @spec FR-006
func TestRateCardSaved(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 42, Useful: 1, Wrong: 3}}
	cs, st, card := connectRate(t, d)

	res := callTool(t, cs, "rate_card", map[string]any{"id": card.ID, "verdict": "wrong", "reason": "old fact"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "Saved: card 42 marked wrong (useful 1, wrong 3)."; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		CardID    int64  `json:"card_id"`
		Verdict   string `json:"verdict"`
		Duplicate bool   `json:"duplicate"`
		Useful    int    `json:"useful"`
		Wrong     int    `json:"wrong"`
	}
	decodeStructured(t, res, &sc)
	if sc.CardID != 42 || sc.Verdict != "wrong" || sc.Duplicate || sc.Useful != 1 || sc.Wrong != 3 {
		t.Errorf("structured = %+v", sc)
	}
	want := RateInput{CardID: card.ID, Verdict: "wrong", Reason: "old fact", Source: "agent", Client: "test-client"}
	if got := d.rateCalled(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("daemon request = %+v; want [%+v]", got, want)
	}
	requireCardUnchanged(t, st, card)
}

// TestRateCardUseful checks a useful mark without a reason.
//
// @created-by T025
// @spec FR-006
func TestRateCardUseful(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 7, Useful: 2, Wrong: 0}}
	cs, st, card := connectRate(t, d)

	res := callTool(t, cs, "rate_card", map[string]any{"id": card.ID, "verdict": "useful"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "Saved: card 7 marked useful (useful 2, wrong 0)."; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	want := RateInput{CardID: card.ID, Verdict: "useful", Source: "agent", Client: "test-client"}
	if got := d.rateCalled(); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("daemon request = %+v; want [%+v]", got, want)
	}
	requireCardUnchanged(t, st, card)
}

// TestRateCardDuplicate checks the text and the flag of a duplicate mark.
//
// @created-by T025
// @spec FR-006
func TestRateCardDuplicate(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 42, Duplicate: true, Useful: 1, Wrong: 3}}
	cs, _, card := connectRate(t, d)

	res := callTool(t, cs, "rate_card", map[string]any{"id": card.ID, "verdict": "wrong"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "Already saved in the last 10 minutes."; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		Duplicate bool `json:"duplicate"`
	}
	decodeStructured(t, res, &sc)
	if !sc.Duplicate {
		t.Errorf("duplicate = false; want true")
	}
}

// TestRateCardInvalidInput checks that bad input gives isError with the name of
// the field and that nothing reaches the daemon.
//
// @created-by T025
// @spec FR-006
func TestRateCardInvalidInput(t *testing.T) {
	tests := []struct {
		name  string
		args  map[string]any
		field string
	}{
		{name: "missing id", args: map[string]any{"verdict": "wrong"}, field: "id"},
		{name: "zero id", args: map[string]any{"id": 0, "verdict": "wrong"}, field: "id"},
		{name: "missing verdict", args: map[string]any{"id": 42}, field: "verdict"},
		{name: "unknown verdict", args: map[string]any{"id": 42, "verdict": "maybe"}, field: "verdict"},
		{name: "long reason", args: map[string]any{"id": 42, "verdict": "wrong", "reason": strings.Repeat("é", 501)}, field: "reason"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := &fakeDaemon{}
			cs := connectNote(t, d)
			res := callTool(t, cs, "rate_card", tc.args)
			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got := resultText(t, res); !strings.Contains(got, tc.field) {
				t.Errorf("text %q does not name the field %q", got, tc.field)
			}
			if got := d.rateCalled(); len(got) != 0 {
				t.Errorf("daemon got %+v; want no request", got)
			}
		})
	}
}

// TestRateCardErrors checks the error texts of the contract: a missing card and
// a daemon that does not run.
//
// @created-by T025
// @spec FR-006
func TestRateCardErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "daemon not running",
			err:  ErrDaemonNotRunning,
			want: "the memortex daemon is not running; nothing was saved",
		},
		{
			name: "wrapped daemon not running",
			err:  fmt.Errorf("dial: %w", ErrDaemonNotRunning),
			want: "the memortex daemon is not running; nothing was saved",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs, st, card := connectRate(t, &fakeDaemon{rateErr: tc.err})
			res := callTool(t, cs, "rate_card", map[string]any{"id": card.ID, "verdict": "wrong"})
			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got := resultText(t, res); got != tc.want {
				t.Errorf("text = %q; want %q", got, tc.want)
			}
			requireCardUnchanged(t, st, card)
		})
	}
}

// TestRateCardCardNotFound checks that an unknown card gives "card N not found" from the local
// read, and that the daemon gets no request.
//
// @created-by T014
// @spec FR-006
// @spec FR-012
func TestRateCardCardNotFound(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 42, Useful: 1}}
	cs, st, card := connectRate(t, d)

	res := callTool(t, cs, "rate_card", map[string]any{"id": 42, "verdict": "wrong"})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "card 42 not found"; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	if got := d.rateCalled(); len(got) != 0 {
		t.Errorf("daemon got %+v; want no request", got)
	}
	requireCardUnchanged(t, st, card)
}

// TestRateCardStoreUnavailable checks that a store that cannot open fails closed: under the
// scope team the card cannot be checked, so the reply is "card N not found" and the daemon gets
// no request. Under the ceiling all the daemon path stays as before, even with the default
// scope team.
//
// @created-by T014
// @modified-by T019
// @spec FR-012
func TestRateCardStoreUnavailable(t *testing.T) {
	open := func(context.Context) (*store.Store, error) { return nil, errors.New("store cannot open") }
	connect := func(t *testing.T, d Daemon, opts ...Option) *mcp.ClientSession {
		srv := New(open, "brain.sqlite", "test", append([]Option{WithDaemon(d)}, opts...)...)
		serverT, clientT := mcp.NewInMemoryTransports()
		go func() { _ = srv.Run(t.Context(), serverT) }()
		cs, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil).Connect(t.Context(), clientT, nil)
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		t.Cleanup(func() { _ = cs.Close() })
		return cs
	}
	args := map[string]any{"id": 42, "verdict": "wrong"}

	for _, scope := range []string{"team", "personal"} {
		t.Run(scope, func(t *testing.T) {
			d := &fakeDaemon{rateRes: RateResult{CardID: 42, Useful: 1}}
			res := callTool(t, connect(t, d, WithProfile(Profile{MaxScope: scope, DefaultScope: scope})), "rate_card", args)
			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got, want := resultText(t, res), "card 42 not found"; got != want {
				t.Errorf("text = %q; want %q", got, want)
			}
			if got := d.rateCalled(); len(got) != 0 {
				t.Errorf("daemon got %+v; want no request", got)
			}
		})
	}
	t.Run("all", func(t *testing.T) {
		d := &fakeDaemon{rateRes: RateResult{CardID: 42, Useful: 1, Wrong: 1}}
		res := callTool(t, connect(t, d, WithProfile(Profile{MaxScope: "all", DefaultScope: "team"})), "rate_card", args)
		if res.IsError {
			t.Fatalf("isError; text %q", resultText(t, res))
		}
		if got := d.rateCalled(); len(got) != 1 {
			t.Errorf("daemon requests = %+v; want 1", got)
		}
	})
}

// TestRateCardNoDaemon checks that a server without a daemon answers like a
// daemon that does not run.
//
// @created-by T025
// @spec FR-006
func TestRateCardNoDaemon(t *testing.T) {
	cs := connectNote(t, nil)
	res := callTool(t, cs, "rate_card", map[string]any{"id": 42, "verdict": "wrong"})
	if !res.IsError {
		t.Fatalf("isError = false; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "the memortex daemon is not running; nothing was saved"; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
}
