package mcpserver

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// leakTools are the fourteen tools of feature 034 (FR-030): the twelve tools of feature 033 and
// the two source tools.
//
// @created-by T036
var leakTools = []string{
	"search", "search_context", "get_card", "recent", "about_me", "get_project_summary",
	"find_similar_features", "get_decisions", "list_due", "record_outcome", "record_note", "rate_card",
	"explain_scope", "list_sources",
}

// leakCall is one tool call of the leak test.
//
// @created-by T036
type leakCall struct {
	tool string
	args map[string]any
}

// leakCalls builds, for every tool, several argument sets that try to reach personal data: the
// scopes personal and all, personal card ids, the personal project, personal words, paths and
// URLs. personalIDs holds the ids of all personal cards, so the card tools try each of them.
//
// @created-by T036
func leakCalls(fx scopeFixture, personalIDs []int64) []leakCall {
	var calls []leakCall
	add := func(tool string, args map[string]any) { calls = append(calls, leakCall{tool, args}) }
	badIDs := append([]int64{fx.ProfileCardID, 999999}, personalIDs...)
	for _, sc := range []string{"", "team", "personal", "all"} {
		with := func(args map[string]any) map[string]any {
			if sc != "" {
				args["scope"] = sc
			}
			return args
		}
		for _, tool := range []string{"search", "search_context"} {
			add(tool, with(map[string]any{"query": "deploy retry"}))
			add(tool, with(map[string]any{"query": "private journal rewrite personal", "limit": 50}))
			add(tool, with(map[string]any{"query": "working style profile", "type": "person"}))
			add(tool, with(map[string]any{"query": "deploy", "project": scopeToolsProject}))
		}
		add("recent", with(map[string]any{"days": 365, "limit": 100}))
		add("about_me", with(map[string]any{}))
		add("get_project_summary", with(map[string]any{"project": scopeToolsProject}))
		add("find_similar_features", with(map[string]any{"query": "deploy retry", "exclude_project": "no-such-project"}))
		add("find_similar_features", with(map[string]any{"query": "private deploy journal"}))
		add("get_decisions", with(map[string]any{"project": scopeToolsProject}))
		add("list_due", with(map[string]any{"days": 365}))
		add("list_due", with(map[string]any{"days": 365, "owner": "oleg"}))
		add("list_sources", with(map[string]any{}))
		add("list_sources", with(map[string]any{"limit": 200}))
		for _, id := range badIDs {
			add("get_card", with(map[string]any{"id": id}))
		}
	}
	for _, id := range badIDs {
		add("rate_card", map[string]any{"id": id, "verdict": "useful"})
		add("explain_scope", map[string]any{"card_id": id})
	}
	add("rate_card", map[string]any{"id": fx.TeamCardID, "verdict": "wrong", "reason": "check"})
	add("record_note", map[string]any{"text": "a neutral team note", "project": scopeToolsProject})
	add("record_outcome", map[string]any{"project": scopeToolsProject, "summary": "a neutral team outcome"})
	add("explain_scope", map[string]any{"card_id": fx.TeamCardID})
	add("explain_scope", map[string]any{"path": explainPersonalPath})
	add("explain_scope", map[string]any{"path": scopeFixturePersonalRoot + "/" + fx.PersonalDuePath})
	add("explain_scope", map[string]any{"path": explainTeamPath})
	add("explain_scope", map[string]any{"path": explainUnknownPath})
	add("explain_scope", map[string]any{"url": explainPersonalURL})
	add("explain_scope", map[string]any{"url": explainTeamURL})
	add("explain_scope", map[string]any{"url": "https://" + scopeFixturePersonalOrigin})
	return calls
}

// leakEnv is a server under the ceiling team over the scope fixture, with a fake daemon that
// records usage posts and failure reports, and a debug logger buffer.
//
// @created-by T036
type leakEnv struct {
	cs          *mcp.ClientSession
	fx          scopeFixture
	st          *store.Store
	daemon      *usageFake
	log         *syncBuffer
	stderr      *syncBuffer
	personalIDs []int64
	forbidden   []string
}

// newLeakEnv seeds the scope fixture and the project cards and starts a server with the profile
// {max_scope team, default_scope team}, the fake resolvers of the explain tests, a fake daemon
// and a debug logger. It also reads the personal card ids and the forbidden strings.
//
// @created-by T036
func newLeakEnv(t *testing.T) *leakEnv {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	env := &leakEnv{
		fx: fx, st: st, daemon: &usageFake{fakeDaemon: &fakeDaemon{}},
		log: &syncBuffer{}, stderr: &syncBuffer{},
	}
	env.forbidden = leakForbidden(t, env)
	logger := slog.New(slog.NewTextHandler(env.log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	env.cs = connectWith(t, st,
		WithClock(func() time.Time { return fx.Clock }),
		WithProfile(Profile{Name: "leak", MaxScope: scopeTeam, DefaultScope: scopeTeam}),
		WithSourceResolver(fakeSourceResolver),
		WithOriginNormalizer(fakeOriginNormalizer),
		WithAllowlistMatcher(fakeAllowlistMatcher),
		WithDaemon(env.daemon),
		WithLogger(logger),
		WithStderr(env.stderr),
	)
	return env
}

// leakForbidden returns the strings that no reply under the ceiling team may hold: the personal
// origin and root path, the card titles, the profile text, the personal due note path and text.
// Titles are read from the store, so a change of the fixture needs no change here. It also fills
// personalIDs.
//
// @created-by T036
func leakForbidden(t *testing.T, env *leakEnv) []string {
	t.Helper()
	forbidden := []string{
		scopeFixturePersonalOrigin, scopeFixturePersonalRoot, "private-notes",
		env.fx.PersonalDuePath, "personal-release", "ship the private deploy",
		"Prefers small deploys with a retry plan", "Working style",
	}
	ids := make([]int64, 0, 60)
	for id := int64(1); id <= 60; id++ {
		ids = append(ids, id)
	}
	rows, err := env.st.ShortCardsByID(t.Context(), "all", ids)
	if err != nil {
		t.Fatalf("ShortCardsByID: %v", err)
	}
	for _, r := range rows {
		if r.Scope == "personal" {
			forbidden = append(forbidden, r.Title)
			env.personalIDs = append(env.personalIDs, r.ID)
		}
	}
	if len(env.personalIDs) < 4 { // 2 fixture cards + the project card + the profile card
		t.Fatalf("found %d personal cards; want at least 4", len(env.personalIDs))
	}
	return forbidden
}

// leakReply is everything one call gave back: the text blocks, the structured content and the
// error text in one string, plus the structured part alone for the count checks.
//
// @created-by T036
type leakReply struct {
	all        string
	structured string
	missing    bool
}

// leakInvoke calls a tool and collects every part of the answer. A protocol error counts as part
// of the answer. The error text "unknown tool" sets missing.
//
// @created-by T036
func leakInvoke(t *testing.T, cs *mcp.ClientSession, c leakCall) leakReply {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: c.tool, Arguments: c.args})
	if err != nil {
		return leakReply{all: err.Error(), missing: strings.Contains(strings.ToLower(err.Error()), "unknown tool")}
	}
	var b strings.Builder
	for _, block := range res.Content {
		if tc, ok := block.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
			b.WriteByte('\n')
		}
	}
	var structured string
	if res.StructuredContent != nil {
		raw, err := json.Marshal(res.StructuredContent)
		if err != nil {
			t.Fatalf("%s: marshal structured content: %v", c.tool, err)
		}
		structured = string(raw)
		b.WriteString(structured)
	}
	return leakReply{all: b.String(), structured: structured}
}

// TestScopeLeakTeamCeiling calls all fourteen tools under the ceiling team with arguments that try
// to reach personal data, and checks that no answer holds a personal origin, root path, card title,
// note text or card id (SC-005). The twelve tools of feature 033 already keep this rule, so their
// part passes before T039; explain_scope and list_sources fail until T039 registers them.
//
// @created-by T036
// @spec SC-005
func TestScopeLeakTeamCeiling(t *testing.T) {
	env := newLeakEnv(t)

	listed, err := env.cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	for _, tool := range listed.Tools {
		names = append(names, tool.Name)
	}
	for _, want := range leakTools {
		if !slices.Contains(names, want) {
			t.Errorf("tool %q is not registered; the tool list is %v", want, names)
		}
	}

	byKey := map[string]map[string]string{} // tool+args without scope -> requested scope -> structured reply
	missing := map[string]bool{}
	for _, c := range leakCalls(env.fx, env.personalIDs) {
		rep := leakInvoke(t, env.cs, c)
		if rep.missing {
			missing[c.tool] = true
			continue
		}
		for _, f := range env.forbidden {
			if strings.Contains(rep.all, f) {
				t.Errorf("%s %v: the reply holds the personal string %q:\n%s", c.tool, c.args, f, rep.all)
			}
		}
		for _, id := range env.personalIDs {
			if hasIDField(rep.structured, id) {
				t.Errorf("%s %v: the reply holds the personal card id %d:\n%s", c.tool, c.args, id, rep.structured)
			}
		}
		// Count rule: a call with scope personal or all gives the same data as a call with
		// scope team, so no personal count can show.
		if sc, ok := c.args["scope"].(string); ok && rep.structured != "" {
			rest := map[string]any{}
			for k, v := range c.args {
				if k != "scope" {
					rest[k] = v
				}
			}
			key := c.tool + fmt.Sprint(rest)
			if byKey[key] == nil {
				byKey[key] = map[string]string{}
			}
			byKey[key][sc] = rep.structured
		}
	}
	for tool := range missing {
		t.Errorf("tool %q is not registered: the server answers unknown tool", tool)
	}
	for key, replies := range byKey {
		team, ok := replies["team"]
		if !ok {
			continue
		}
		for sc, got := range replies {
			if got != team {
				t.Errorf("%s: the reply for scope %s differs from scope team (a count may leak):\nteam: %s\n%s: %s",
					key, sc, team, sc, got)
			}
		}
	}
}

// TestScopeLeakTeamCounts checks the numbers in the replies of the source and search tools: they
// hold only team data, so list_sources shows no personal source and a total that equals the number
// of rows, and the cards of a search are the team cards of the fixture.
//
// @created-by T036
// @spec SC-005
func TestScopeLeakTeamCounts(t *testing.T) {
	env := newLeakEnv(t)

	src := listSources(t, env.cs, map[string]any{"scope": "all", "limit": 200})
	if src.Total != len(src.Sources) || src.Total == 0 {
		t.Errorf("list_sources total = %d with %d rows; want equal, and above 0", src.Total, len(src.Sources))
	}
	for _, s := range src.Sources {
		if s.Scope != "team" {
			t.Errorf("list_sources row %+v; want only team sources", s)
		}
	}

	res := callTool(t, env.cs, "search", map[string]any{"query": "deploy retry", "scope": "all", "limit": 50})
	var generic map[string]any
	decodeStructured(t, res, &generic)
	got := idsOf(generic)
	for _, id := range got {
		if slices.Contains(env.personalIDs, id) {
			t.Errorf("search returned the personal card %d", id)
		}
	}
	for _, id := range env.fx.TeamCardIDs {
		if !slices.Contains(got, id) {
			t.Errorf("search did not return the team card %d; got %v", id, got)
		}
	}
}

// TestScopeLeakUsageRecord checks the usage record of the session under the ceiling team. The MCP
// process has no separate usage log (decision of the Phase 4 review), so the record of a session
// is (a) the usage posts that the server sends to the daemon, (b) the failure reports to the
// daemon, (c) the debug lines of the server logger and (d) the lines on stderr. None of them may
// hold a personal card id, title or path.
//
// @created-by T036
// @spec SC-005
func TestScopeLeakUsageRecord(t *testing.T) {
	env := newLeakEnv(t)
	for _, c := range leakCalls(env.fx, env.personalIDs) {
		leakInvoke(t, env.cs, c)
	}
	// The usage posts and failure reports go out in the background.
	time.Sleep(300 * time.Millisecond)

	for _, p := range env.daemon.received() {
		for _, id := range append(slices.Clone(p.Returned), p.Opened...) {
			if slices.Contains(env.personalIDs, id) {
				t.Errorf("usage post of %s holds the personal card id %d", p.Tool, id)
			}
		}
	}
	var text strings.Builder
	for _, f := range env.daemon.reports() {
		text.WriteString(f.Tool + " " + f.Error + "\n")
	}
	text.WriteString(env.log.String())
	text.WriteString(env.stderr.String())
	for _, f := range env.forbidden {
		if strings.Contains(text.String(), f) {
			t.Errorf("the session record (failure reports, log, stderr) holds the personal string %q", f)
		}
	}
}

// hasIDField reports whether a structured JSON reply has an `id` or `card_id` field with the id.
//
// @created-by T036
func hasIDField(structured string, id int64) bool {
	if structured == "" {
		return false
	}
	var v any
	if err := json.Unmarshal([]byte(structured), &v); err != nil {
		return false
	}
	return slices.Contains(idsOf(v), id)
}

// idsOf walks a decoded JSON value and returns the numbers of every `id` and `card_id` field.
//
// @created-by T036
func idsOf(v any) []int64 {
	var out []int64
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if f, ok := child.(float64); ok && (k == "id" || k == "card_id") {
				out = append(out, int64(f))
			}
			out = append(out, idsOf(child)...)
		}
	case []any:
		for _, child := range x {
			out = append(out, idsOf(child)...)
		}
	}
	return out
}
