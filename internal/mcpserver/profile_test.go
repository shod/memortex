package mcpserver

import (
	"strconv"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// teamCeilingProfile is the profile of a client that may read team items only.
//
// @created-by T017
var teamCeilingProfile = Profile{MaxScope: "team", DefaultScope: "team"}

// TestProfileTeamCeilingNeverReturnsPersonal calls every data tool with every scope value under
// a profile with the ceiling team. No call may return a personal item (SC-002). The scope
// values "", team and all give the effective scope team; personal is outside the ceiling.
//
// @created-by T017
// @spec FR-006
// @spec FR-007
// @spec FR-008
func TestProfileTeamCeilingNeverReturnsPersonal(t *testing.T) {
	cs, fx := newScopeToolsEnv(t, WithProfile(teamCeilingProfile))
	for _, c := range scopeToolCases() {
		for _, scope := range []string{"", "personal", "team", "all"} {
			name := c.tool + "/scope=" + scope
			if scope == "" {
				name = c.tool + "/no-scope"
			}
			t.Run(name, func(t *testing.T) {
				args := c.args(fx)
				if scope != "" {
					args["scope"] = scope
				}
				res := callTool(t, cs, c.tool, args)
				if scope == "personal" {
					requireOutsideCeiling(t, c.tool, res, "personal", "team")
					return
				}
				requireTeamOnly(t, c.tool, res)
			})
		}
	}
}

// requireOutsideCeiling checks that a result is the scope_outside_ceiling tool error: the text
// names the requested scope and the ceiling, and there is no structured content (no items).
//
// @created-by T017
// @spec FR-007
func requireOutsideCeiling(t *testing.T, tool string, res *mcp.CallToolResult, requested, ceiling string) {
	t.Helper()
	if !res.IsError {
		t.Fatalf("%s: isError = false; text %q", tool, resultText(t, res))
	}
	want := "scope " + requested + " is outside the ceiling " + ceiling + " of this client"
	if got := resultText(t, res); got != want {
		t.Errorf("%s: text = %q; want %q", tool, got, want)
	}
	if res.StructuredContent != nil {
		t.Errorf("%s: structured content %v; want no items", tool, res.StructuredContent)
	}
}

// TestProfileTeamCeilingAllIsTeam checks the contract rule that scope all under the ceiling
// team gives the effective scope team, not an error.
//
// @created-by T017
// @spec FR-006
func TestProfileTeamCeilingAllIsTeam(t *testing.T) {
	cs, fx := newScopeToolsEnv(t, WithProfile(teamCeilingProfile))
	args := scopeToolCases()[0].args(fx)
	args["scope"] = "all"
	res := callTool(t, cs, "search", args)
	var out struct {
		EffectiveScope string `json:"effective_scope"`
	}
	decodeStructured(t, res, &out)
	if out.EffectiveScope != "team" {
		t.Errorf("effective_scope = %q; want team", out.EffectiveScope)
	}
}

// TestProfileTeamCeilingRateCardPersonalCard checks that rate_card for a personal card under a
// team ceiling looks like a missing card and the daemon gets no request (FR-012).
//
// @created-by T017
// @spec FR-012
func TestProfileTeamCeilingRateCardPersonalCard(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 1, Useful: 1}}
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	cs := connectWith(t, st, WithDaemon(d), WithProfile(teamCeilingProfile))

	for _, id := range []int64{fx.PersonalCardID, fx.ProfileCardID} {
		res := callTool(t, cs, "rate_card", map[string]any{"id": id, "verdict": "wrong"})
		if !res.IsError {
			t.Fatalf("card %d: isError = false; text %q", id, resultText(t, res))
		}
		want := "card " + strconv.FormatInt(id, 10) + " not found"
		if got := resultText(t, res); got != want {
			t.Errorf("card %d: text = %q; want %q", id, got, want)
		}
	}
	if got := d.rateCalled(); len(got) != 0 {
		t.Errorf("daemon got %+v; want no request", got)
	}
}

// TestProfileAllCeilingRateCardPersonalCard checks that rate_card uses the ceiling, not the
// default scope: under max_scope all with default_scope team a personal card can be rated and
// the daemon gets the request (FR-012).
//
// @created-by T019
// @spec FR-012
func TestProfileAllCeilingRateCardPersonalCard(t *testing.T) {
	d := &fakeDaemon{rateRes: RateResult{CardID: 1, Useful: 1}}
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	cs := connectWith(t, st, WithDaemon(d), WithProfile(Profile{MaxScope: "all", DefaultScope: "team"}))

	res := callTool(t, cs, "rate_card", map[string]any{"id": fx.PersonalCardID, "verdict": "useful"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got := d.rateCalled(); len(got) != 1 {
		t.Errorf("daemon requests = %+v; want 1", got)
	}
}
