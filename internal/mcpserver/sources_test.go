package mcpserver

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// extraSourceCount is the number of personal repositories that seedExtraSources adds. With the
// two repositories of the scope fixture the store holds more sources than the default limit.
const extraSourceCount = 60

// seedExtraSources adds extraSourceCount personal repositories (one item each) to the scope
// fixture and recomputes the scope, so that only github.com/acme/kb is team.
//
// @created-by T035
func seedExtraSources(t *testing.T, st *store.Store) {
	t.Helper()
	ctx := t.Context()
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "extra-claude", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	for i := range extraSourceCount {
		key := fmt.Sprintf("extra-%02d", i)
		_, err := st.ApplyFileUpdate(ctx, store.FileUpdate{
			File: store.SourceFile{SourceID: srcID, Path: key + ".jsonl", State: "active"},
			Item: store.Item{
				SourceID: srcID, ExternalID: key, Kind: "session", Title: "Extra " + key,
				OccurredAt: scopeFixtureClock.AddDate(0, 0, -10),
			},
			RepoRoot: "/w/" + key, Origin: "github.com/acme/" + key,
		})
		if err != nil {
			t.Fatalf("ApplyFileUpdate %s: %v", key, err)
		}
	}
	applyScopeFixture(t, st)
}

// sourcesReply is the decoded structured reply of list_sources.
//
// @created-by T035
type sourcesReply struct {
	EffectiveScope string `json:"effective_scope"`
	ScopeWarning   string `json:"scope_warning"`
	Sources        []struct {
		Kind  string `json:"kind"`
		Name  string `json:"name"`
		Scope string `json:"scope"`
		Rule  string `json:"rule"`
		Items int    `json:"items"`
		Cards int    `json:"cards"`
	} `json:"sources"`
	Total     int  `json:"total"`
	Truncated bool `json:"truncated"`
	Allowlist struct {
		State string `json:"state"`
	} `json:"allowlist"`
}

// listSources calls list_sources and decodes a successful reply.
//
// @created-by T035
func listSources(t *testing.T, cs *mcp.ClientSession, args map[string]any) sourcesReply {
	t.Helper()
	res := callTool(t, cs, "list_sources", args)
	if res.IsError {
		t.Fatalf("list_sources %v: error %q", args, resultText(t, res))
	}
	var out sourcesReply
	decodeStructured(t, res, &out)
	return out
}

// newSourcesEnv starts a server over the scope fixture plus the extra sources.
//
// @created-by T035
func newSourcesEnv(t *testing.T, opts ...Option) (*mcp.ClientSession, scopeFixture, *store.Store) {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedExtraSources(t, st)
	opts = append([]Option{WithClock(func() time.Time { return fx.Clock })}, opts...)
	return connectWith(t, st, opts...), fx, st
}

// TestListSourcesLimitRules checks that limit is 1-200 and that an absent limit gives 50 rows.
//
// @created-by T035
// @spec FR-029
func TestListSourcesLimitRules(t *testing.T) {
	cs, _, _ := newSourcesEnv(t)
	for _, bad := range []int{0, -1, 201, 1000} {
		t.Run(fmt.Sprintf("reject/%d", bad), func(t *testing.T) {
			callRejected(t, cs, "list_sources", map[string]any{"limit": bad})
		})
	}
	total := extraSourceCount + 2
	def := listSources(t, cs, map[string]any{})
	if len(def.Sources) != 50 || def.Total != total || !def.Truncated {
		t.Errorf("default limit: %d sources, total %d, truncated %v; want 50, %d, true", len(def.Sources), def.Total, def.Truncated, total)
	}
	one := listSources(t, cs, map[string]any{"limit": 1})
	if len(one.Sources) != 1 || one.Total != total || !one.Truncated {
		t.Errorf("limit 1: %d sources, total %d, truncated %v; want 1, %d, true", len(one.Sources), one.Total, one.Truncated, total)
	}
	full := listSources(t, cs, map[string]any{"limit": 200})
	if len(full.Sources) != total || full.Total != total || full.Truncated {
		t.Errorf("limit 200: %d sources, total %d, truncated %v; want %d, %d, false", len(full.Sources), full.Total, full.Truncated, total, total)
	}
}

// TestListSourcesOrderAndRows checks the row fields and the order: team sources first, then by
// name.
//
// @created-by T035
// @spec FR-028
func TestListSourcesOrderAndRows(t *testing.T) {
	cs, _, _ := newSourcesEnv(t)
	got := listSources(t, cs, map[string]any{"limit": 200})
	if got.EffectiveScope != "all" {
		t.Errorf("effective_scope = %q; want all", got.EffectiveScope)
	}
	if len(got.Sources) == 0 {
		t.Fatalf("no sources")
	}
	first := got.Sources[0]
	if first.Kind != "repo" || first.Name != scopeFixtureTeamOrigin || first.Scope != "team" ||
		first.Rule != "pattern github.com/acme/kb" || first.Cards != 3 {
		t.Errorf("first row = %+v; want the team repository first with 3 cards", first)
	}
	for i := 1; i < len(got.Sources); i++ {
		prev, cur := got.Sources[i-1], got.Sources[i]
		if prev.Scope == "personal" && cur.Scope == "team" {
			t.Fatalf("row %d is team after a personal row", i)
		}
		if prev.Scope == cur.Scope && prev.Name > cur.Name {
			t.Errorf("rows %d and %d are not ordered by name: %q, %q", i-1, i, prev.Name, cur.Name)
		}
	}
}

// TestListSourcesKindFilter checks the kind argument: repo lists the repositories, folder lists
// none here, and another value is rejected.
//
// @created-by T035
// @spec FR-028
func TestListSourcesKindFilter(t *testing.T) {
	cs, _, _ := newSourcesEnv(t)
	repos := listSources(t, cs, map[string]any{"kind": "repo", "limit": 200})
	if repos.Total != extraSourceCount+2 {
		t.Errorf("kind repo: total %d; want %d", repos.Total, extraSourceCount+2)
	}
	folders := listSources(t, cs, map[string]any{"kind": "folder"})
	if folders.Total != 0 || len(folders.Sources) != 0 {
		t.Errorf("kind folder: %d sources, total %d; want none", len(folders.Sources), folders.Total)
	}
	callRejected(t, cs, "list_sources", map[string]any{"kind": "bogus"})
}

// TestListSourcesTeamCeilingHidesPersonal checks FR-028: under the ceiling team personal
// sources appear neither in sources nor in total, and the raw reply names none of them.
//
// @created-by T035
// @spec FR-028
func TestListSourcesTeamCeilingHidesPersonal(t *testing.T) {
	cs, _, _ := newSourcesEnv(t, WithProfile(teamCeilingProfile))
	for _, scope := range []string{"", "team", "all"} {
		t.Run("scope="+scope, func(t *testing.T) {
			args := map[string]any{"limit": 200}
			if scope != "" {
				args["scope"] = scope
			}
			res := callTool(t, cs, "list_sources", args)
			if res.IsError {
				t.Fatalf("error %q", resultText(t, res))
			}
			var got sourcesReply
			decodeStructured(t, res, &got)
			if got.Total != 1 || len(got.Sources) != 1 || got.Sources[0].Name != scopeFixtureTeamOrigin {
				t.Errorf("total %d, sources %+v; want only %q", got.Total, got.Sources, scopeFixtureTeamOrigin)
			}
			if got.EffectiveScope != "team" || got.Truncated {
				t.Errorf("effective_scope = %q, truncated = %v; want team, false", got.EffectiveScope, got.Truncated)
			}
			raw, err := json.Marshal(res.StructuredContent)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			text := resultText(t, res)
			for _, leak := range []string{"private-notes", "extra-", "personal"} {
				if strings.Contains(string(raw), leak) || strings.Contains(text, leak) {
					t.Errorf("reply holds %q: %s / %s", leak, raw, text)
				}
			}
		})
	}
	res := callTool(t, cs, "list_sources", map[string]any{"scope": "personal"})
	requireOutsideCeiling(t, "list_sources", res, "personal", "team")
}

// TestListSourcesInvalidAllowlist checks that with an invalid allowlist every source is
// personal and the reply carries the fixed warning and the allowlist state.
//
// @created-by T035
// @spec FR-017
func TestListSourcesInvalidAllowlist(t *testing.T) {
	cs, _, st := newSourcesEnv(t)
	setScopeBundleState(t, st, "invalid")
	got := listSources(t, cs, map[string]any{"limit": 200})
	if got.ScopeWarning != scopeWarningAllowlist {
		t.Errorf("scope_warning = %q; want %q", got.ScopeWarning, scopeWarningAllowlist)
	}
	if got.Allowlist.State != "invalid" {
		t.Errorf("allowlist.state = %q; want invalid", got.Allowlist.State)
	}
	if len(got.Sources) == 0 {
		t.Fatalf("no sources; want every source as personal")
	}
	for _, s := range got.Sources {
		if s.Scope != "personal" {
			t.Errorf("source %q has scope %q; want personal", s.Name, s.Scope)
		}
	}
}
