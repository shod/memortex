package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// memoryEnv is the agent fixture behind a Server (for the exported methods)
// and a client of a second Server over the same store (for the tools).
type memoryEnv struct {
	srv *Server
	fx  agentFixture
	ctx context.Context
	run func(name string, args map[string]any) (text string, structured any, isError bool)
}

// newMemoryEnv seeds the agent fixture and builds both access paths.
//
// @created-by T018
func newMemoryEnv(t *testing.T) *memoryEnv {
	t.Helper()
	st := newStore(t)
	fx := seedAgentFixture(t, st)
	clock := WithClock(func() time.Time { return fx.Clock })
	open := func(context.Context) (*store.Store, error) { return st, nil }
	cs := connectWith(t, st, clock)
	return &memoryEnv{
		srv: New(open, "brain.sqlite", "test", clock),
		fx:  fx,
		ctx: t.Context(),
		run: func(name string, args map[string]any) (string, any, bool) {
			res := callTool(t, cs, name, args)
			return resultText(t, res), res.StructuredContent, res.IsError
		},
	}
}

// sameJSON reports whether two values have the same JSON form. Both sides go
// through a generic decode first, so a struct and the map of the MCP round
// trip compare equal regardless of key order.
//
// @created-by T018
func sameJSON(t *testing.T, a, b any) bool {
	t.Helper()
	norm := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var generic any
		if err := json.Unmarshal(raw, &generic); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		out, err := json.Marshal(generic)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return string(out)
	}
	return norm(a) == norm(b)
}

// checkSame compares the method result with the tool result.
//
// @created-by T018
func (e *memoryEnv) checkSame(t *testing.T, tool string, args map[string]any, ans any, text string, err error) {
	t.Helper()
	wantText, wantStruct, isErr := e.run(tool, args)
	if isErr {
		t.Fatalf("%s %v: tool isError %q; the case must succeed", tool, args, wantText)
	}
	if err != nil {
		t.Fatalf("method for %s %v: error %v; want success", tool, args, err)
	}
	if text != wantText {
		t.Errorf("%s %v: text differs\nmethod:\n%s\ntool:\n%s", tool, args, text, wantText)
	}
	if !sameJSON(t, ans, wantStruct) {
		t.Errorf("%s %v: answer differs\nmethod: %+v\ntool:   %+v", tool, args, ans, wantStruct)
	}
}

// checkSameError compares the method error with the tool error text.
//
// @created-by T018
func (e *memoryEnv) checkSameError(t *testing.T, tool string, args map[string]any, err error) {
	t.Helper()
	wantText, _, isErr := e.run(tool, args)
	if !isErr {
		t.Fatalf("%s %v: tool succeeded; the case must fail", tool, args)
	}
	var plain userError
	if !errors.As(err, &plain) {
		t.Fatalf("method for %s %v: error %v (%T); want a userError", tool, args, err, err)
	}
	if string(plain) != wantText {
		t.Errorf("%s %v: error %q; tool says %q", tool, args, string(plain), wantText)
	}
}

// intp returns a pointer to n.
//
// @created-by T018
func intp(n int) *int { return &n }

// TestMemoryDecisionsMatchesTool checks that Decisions returns the answer and
// the text of get_decisions.
//
// @created-by T018
// @spec FR-020
func TestMemoryDecisionsMatchesTool(t *testing.T) {
	e := newMemoryEnv(t)
	cases := []struct {
		name string
		args map[string]any
		in   DecisionsArgs
	}{
		{"project only", map[string]any{"project": "stargazer"}, DecisionsArgs{Project: "stargazer"}},
		{"upper-case slug", map[string]any{"project": "STARGAZER"}, DecisionsArgs{Project: "STARGAZER"}},
		{"limit", map[string]any{"project": "stargazer", "limit": 1}, DecisionsArgs{Project: "stargazer", Limit: intp(1)}},
		{"module", map[string]any{"project": "stargazer", "module": "payments"}, DecisionsArgs{Project: "stargazer", Module: "payments"}},
		{"module no match", map[string]any{"project": "stargazer", "module": "zzz"}, DecisionsArgs{Project: "stargazer", Module: "zzz"}},
		{"project without decisions", map[string]any{"project": "tripbot"}, DecisionsArgs{Project: "tripbot"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ans, text, err := e.srv.Decisions(e.ctx, c.in)
			e.checkSame(t, "get_decisions", c.args, ans, text, err)
		})
	}
}

// TestMemoryDecisionsErrorsMatchTool checks that Decisions fails with the
// userError text of get_decisions.
//
// @created-by T018
// @spec FR-020
func TestMemoryDecisionsErrorsMatchTool(t *testing.T) {
	e := newMemoryEnv(t)
	long := strings.Repeat("m", 101)
	cases := []struct {
		name string
		args map[string]any
		in   DecisionsArgs
	}{
		{"unknown project", map[string]any{"project": "nope"}, DecisionsArgs{Project: "nope"}},
		{"empty project", map[string]any{"project": ""}, DecisionsArgs{}},
		{"limit zero", map[string]any{"project": "stargazer", "limit": 0}, DecisionsArgs{Project: "stargazer", Limit: intp(0)}},
		{"limit too big", map[string]any{"project": "stargazer", "limit": 51}, DecisionsArgs{Project: "stargazer", Limit: intp(51)}},
		{"module too long", map[string]any{"project": "stargazer", "module": long}, DecisionsArgs{Project: "stargazer", Module: long}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := e.srv.Decisions(e.ctx, c.in)
			e.checkSameError(t, "get_decisions", c.args, err)
		})
	}
}

// TestMemoryRecentMatchesTool checks that Recent returns the answer and the
// text of the recent tool.
//
// @created-by T018
// @spec FR-021
func TestMemoryRecentMatchesTool(t *testing.T) {
	e := newMemoryEnv(t)
	cases := []struct {
		name string
		args map[string]any
		in   RecentArgs
	}{
		{"defaults", map[string]any{}, RecentArgs{}},
		{"project", map[string]any{"project": "stargazer"}, RecentArgs{Project: "stargazer"}},
		{"days and limit", map[string]any{"project": "stargazer", "days": 365, "limit": 2}, RecentArgs{Project: "stargazer", Days: intp(365), Limit: intp(2)}},
		{"all projects wide", map[string]any{"days": 365, "limit": 50}, RecentArgs{Days: intp(365), Limit: intp(50)}},
		{"empty result", map[string]any{"project": "tripbot", "days": 1}, RecentArgs{Project: "tripbot", Days: intp(1)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ans, text, err := e.srv.Recent(e.ctx, c.in)
			e.checkSame(t, "recent", c.args, ans, text, err)
		})
	}
}

// TestMemoryRecentErrorsMatchTool checks that Recent fails with the userError
// text of the recent tool.
//
// @created-by T018
// @spec FR-021
func TestMemoryRecentErrorsMatchTool(t *testing.T) {
	e := newMemoryEnv(t)
	cases := []struct {
		name string
		args map[string]any
		in   RecentArgs
	}{
		{"limit zero", map[string]any{"limit": 0}, RecentArgs{Limit: intp(0)}},
		{"limit too big", map[string]any{"limit": 51}, RecentArgs{Limit: intp(51)}},
		{"days zero", map[string]any{"days": 0}, RecentArgs{Days: intp(0)}},
		{"days too big", map[string]any{"days": 366}, RecentArgs{Days: intp(366)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, _, err := e.srv.Recent(e.ctx, c.in)
			e.checkSameError(t, "recent", c.args, err)
		})
	}
}

// TestMemoryCardMatchesTool checks that Card returns the answer and the text
// of get_card for plain, pinned, decision and broken-atoms cards.
//
// @created-by T018
// @spec FR-021
func TestMemoryCardMatchesTool(t *testing.T) {
	e := newMemoryEnv(t)
	ids := map[string]int64{
		"first card":   e.fx.CardIDs["stargazer"][0],
		"pinned":       e.fx.PinnedCardID,
		"decision":     e.fx.DecisionCardIDs[0],
		"nonASCII":     e.fx.NonASCIICardID,
		"broken atoms": e.fx.BrokenAtomsCardID,
		"github":       e.fx.GitCardID,
	}
	for name, id := range ids {
		t.Run(name, func(t *testing.T) {
			ans, text, err := e.srv.Card(e.ctx, id)
			e.checkSame(t, "get_card", map[string]any{"id": id}, ans, text, err)
		})
	}
}

// TestMemoryCardErrorsMatchTool checks that Card fails with the userError text
// of get_card.
//
// @created-by T018
// @spec FR-021
func TestMemoryCardErrorsMatchTool(t *testing.T) {
	e := newMemoryEnv(t)
	for name, id := range map[string]int64{"not found": 999999, "zero id": 0, "negative id": -5} {
		t.Run(name, func(t *testing.T) {
			_, _, err := e.srv.Card(e.ctx, id)
			e.checkSameError(t, "get_card", map[string]any{"id": id}, err)
		})
	}
}
