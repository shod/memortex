package mcpserver

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// scopeLeakProject is a project that holds only personal cards. Under the scope team it must
// look like a project that does not exist.
//
// @created-by T011
const scopeLeakProject = "private-lab"

// scopeMissingCardID is a card id that no fixture card has.
//
// @created-by T011
const scopeMissingCardID = 900001

// seedPersonalOnlyProject adds one personal decision card to the project scopeLeakProject. The
// project has no team card. It runs ApplyScope again, so the new rows get the scope of their
// repository.
//
// @created-by T011
func seedPersonalOnlyProject(t *testing.T, st *store.Store, fx scopeFixture) {
	t.Helper()
	ctx := t.Context()
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "scope-leak", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	pid, err := st.UpsertProject(ctx, store.Project{Slug: scopeLeakProject, Name: scopeLeakProject})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	at := fx.Clock.AddDate(0, 0, -1)
	res, err := st.ApplyFileUpdate(ctx, store.FileUpdate{
		File: store.SourceFile{SourceID: srcID, Path: "scope-leak.jsonl", State: "active"},
		Item: store.Item{
			SourceID: srcID, ExternalID: "scope-leak", Kind: "session", Title: "Lab secret decision",
			ProjectID: &pid, OccurredAt: at,
		},
		RepoRoot: scopeFixturePersonalRoot, Origin: scopeFixturePersonalOrigin,
	})
	if err != nil {
		t.Fatalf("ApplyFileUpdate: %v", err)
	}
	text := "Personal lab decision about deploy and retry."
	if _, err := st.CreateCard(ctx, store.Card{
		ItemID: res.ItemID, Seq: 1, ProjectID: &pid, Type: "decision", Title: "Lab secret decision",
		Summary: text, Keywords: "deploy retry",
		AtomsJSON:  `[{"type":"decision","text":"` + text + `"}]`,
		Importance: 2, OccurredAt: at,
	}); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}
	applyScopeFixture(t, st)
}

// newScopeLeakEnv seeds the scope fixture, the project cards and the personal-only project, and
// connects a client with the fixed fixture clock. The options are added after the clock.
//
// @created-by T011
func newScopeLeakEnv(t *testing.T, opts ...Option) (*mcp.ClientSession, scopeFixture) {
	t.Helper()
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	seedPersonalOnlyProject(t, st, fx)
	opts = append([]Option{WithClock(func() time.Time { return fx.Clock })}, opts...)
	return connectWith(t, st, opts...), fx
}

// toolReply is the comparable part of a tool reply.
//
// @created-by T011
type toolReply struct {
	isError bool
	text    string
	content string
}

// replyOf calls a tool and returns the error flag, the full text and the JSON of the structured
// content. A string in redact is replaced by "<x>" in both, so two replies that echo different
// ids or slugs can be compared byte by byte.
//
// @created-by T011
func replyOf(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any, redact ...string) toolReply {
	t.Helper()
	res := callTool(t, cs, tool, args)
	var parts []string
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			t.Fatalf("%s: content block is %T; want text", tool, c)
		}
		parts = append(parts, tc.Text)
	}
	raw, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatalf("%s: marshal structured content: %v", tool, err)
	}
	text, content := strings.Join(parts, "\n"), string(raw)
	for _, r := range redact {
		text = strings.ReplaceAll(text, r, "<x>")
		content = strings.ReplaceAll(content, r, "<x>")
	}
	return toolReply{isError: res.IsError, text: text, content: content}
}

// requireSameReply fails when two replies are not byte-equal.
//
// @created-by T011
func requireSameReply(t *testing.T, what string, hidden, missing toolReply) {
	t.Helper()
	if hidden != missing {
		t.Errorf("%s: the reply for a hidden item differs from the reply for a missing one\nhidden:  %+v\nmissing: %+v",
			what, hidden, missing)
	}
}

// requireNoPersonalMarker fails when a reply holds a word that only personal fixture rows have.
//
// @created-by T011
func requireNoPersonalMarker(t *testing.T, what string, r toolReply, extra ...string) {
	t.Helper()
	all := strings.ToLower(r.text + "\n" + r.content)
	for _, word := range append([]string{"private", "personal", "working style", "lab secret", scopeLeakProject}, extra...) {
		if strings.Contains(all, strings.ToLower(word)) {
			t.Errorf("%s: the reply holds the personal marker %q\n%s", what, word, all)
		}
	}
}

// TestScopeNotFoundGetCard checks that get_card for a personal card under the scope team gives
// the same reply as get_card for a missing id.
//
// @created-by T011
// @spec FR-013
func TestScopeNotFoundGetCard(t *testing.T) {
	cs, fx := newScopeLeakEnv(t)
	missingID := strconv.Itoa(scopeMissingCardID)

	for _, id := range []int64{fx.PersonalCardID, fx.PersonalOtherCardID, fx.ProfileCardID} {
		hidden := replyOf(t, cs, "get_card", map[string]any{"id": id, "scope": "team"}, strconv.FormatInt(id, 10))
		missing := replyOf(t, cs, "get_card", map[string]any{"id": scopeMissingCardID, "scope": "team"}, missingID)
		if !missing.isError || !strings.Contains(missing.text, "not found") {
			t.Fatalf("get_card for a missing id: %+v; want the not found error", missing)
		}
		requireSameReply(t, "get_card "+strconv.FormatInt(id, 10), hidden, missing)
	}
}

// TestScopeNotFoundRateCard checks that rate_card for a personal card under the ceiling
// team gives the same reply as rate_card for a missing id, and that the daemon gets no mark.
//
// @created-by T011
// @modified-by T019
// @spec FR-012
// @spec FR-013
func TestScopeNotFoundRateCard(t *testing.T) {
	// The daemon would accept any mark. A personal card must still look missing.
	hiddenDaemon := &fakeDaemon{rateRes: RateResult{CardID: 1, Useful: 1}}
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedPersonalOnlyProject(t, st, fx)
	hiddenCS := connectWith(t, st, WithDaemon(hiddenDaemon), WithProfile(teamCeilingProfile))

	// A daemon that does not know the card, like for a missing id.
	missingDaemon := &fakeDaemon{rateErr: &DaemonError{Code: codeCardNotFoundTest}}
	missingCS := connectWith(t, st, WithDaemon(missingDaemon), WithProfile(teamCeilingProfile))

	for _, id := range []int64{fx.PersonalCardID, fx.ProfileCardID} {
		args := map[string]any{"id": id, "verdict": "wrong", "reason": "old fact"}
		hidden := replyOf(t, hiddenCS, "rate_card", args, strconv.FormatInt(id, 10))
		missing := replyOf(t, missingCS, "rate_card",
			map[string]any{"id": scopeMissingCardID, "verdict": "wrong", "reason": "old fact"},
			strconv.Itoa(scopeMissingCardID))
		if !missing.isError {
			t.Fatalf("rate_card for a missing id: isError = false; want an error reply")
		}
		requireSameReply(t, "rate_card "+strconv.FormatInt(id, 10), hidden, missing)
	}
	if got := hiddenDaemon.rateCalled(); len(got) != 0 {
		t.Errorf("daemon got the marks %+v for personal cards; want no request", got)
	}
}

// TestScopeNotFoundAboutMe checks that about_me under the scope team holds no profile entry and
// no project that has only personal cards.
//
// @created-by T011
// @spec FR-015
func TestScopeNotFoundAboutMe(t *testing.T) {
	cs, _ := newScopeLeakEnv(t)
	r := replyOf(t, cs, "about_me", map[string]any{"scope": "team"})
	if r.isError {
		t.Fatalf("about_me: isError; text %q", r.text)
	}
	requireNoPersonalMarker(t, "about_me", r, "small deploys")
}

// TestScopeNotFoundProjectSummary checks that get_project_summary for a project with only
// personal cards gives the unknown project reply of a missing slug. The reply must not name
// the personal project in its list of known projects.
//
// @created-by T011
// @spec FR-013
// @spec FR-016
func TestScopeNotFoundProjectSummary(t *testing.T) {
	cs, _ := newScopeLeakEnv(t)
	const missing = "no-such-lab"
	hidden := replyOf(t, cs, "get_project_summary", map[string]any{"project": scopeLeakProject, "scope": "team"},
		scopeLeakProject)
	gone := replyOf(t, cs, "get_project_summary", map[string]any{"project": missing, "scope": "team"}, missing)
	if !gone.isError || !strings.Contains(gone.text, "unknown project") {
		t.Fatalf("get_project_summary for a missing slug: %+v; want the unknown project error", gone)
	}
	requireSameReply(t, "get_project_summary", hidden, gone)
	requireNoPersonalMarker(t, "get_project_summary", hidden)
	// The reply for a missing slug must not name the personal project either.
	requireNoPersonalMarker(t, "get_project_summary (missing slug)", gone)
}

// TestScopeNotFoundDecisionsUnknownProject checks that get_decisions for a project with only
// personal cards gives the unknown project reply of a missing slug, with no personal slug in
// the list of known projects.
//
// @created-by T011
// @spec FR-013
// @spec FR-016
func TestScopeNotFoundDecisionsUnknownProject(t *testing.T) {
	cs, _ := newScopeLeakEnv(t)
	const missing = "no-such-lab"
	hidden := replyOf(t, cs, "get_decisions", map[string]any{"project": scopeLeakProject, "scope": "team"},
		scopeLeakProject)
	gone := replyOf(t, cs, "get_decisions", map[string]any{"project": missing, "scope": "team"}, missing)
	if !gone.isError || !strings.Contains(gone.text, "unknown project") {
		t.Fatalf("get_decisions for a missing slug: %+v; want the unknown project error", gone)
	}
	requireSameReply(t, "get_decisions", hidden, gone)
	requireNoPersonalMarker(t, "get_decisions", hidden)
}

// TestScopeNotFoundRelatedLinks checks that the related list and the superseded_by link of a
// team card name no personal card under the scope team.
//
// @created-by T011
// @spec FR-014
func TestScopeNotFoundRelatedLinks(t *testing.T) {
	cs, fx := newScopeLeakEnv(t)
	r := replyOf(t, cs, "get_card", map[string]any{"id": fx.TeamCardID, "scope": "team"})
	if r.isError {
		t.Fatalf("get_card: isError; text %q", r.text)
	}
	requireNoPersonalMarker(t, "get_card related list", r)
	for _, id := range []int64{fx.PersonalCardID, fx.PersonalOtherCardID} {
		n := strconv.FormatInt(id, 10)
		if strings.Contains(r.content, `"id":`+n+",") || strings.Contains(r.content, `"id":`+n+"}") {
			t.Errorf("get_card: the structured reply names the personal card %d: %s", id, r.content)
		}
	}
	// The team related card stays in the list.
	if !strings.Contains(r.content, "Deploy rollback and retry checklist") {
		t.Errorf("get_card: the team related card is missing from the reply: %s", r.content)
	}
}

// TestScopeNotFoundSimilarAndDecisions checks that find_similar_features shows no group of a
// project with only personal cards, and that get_decisions lists no personal decision card,
// under the scope team. Under the scope all the same data appears, so the check is not empty.
//
// @created-by T011
// @spec FR-016
func TestScopeNotFoundSimilarAndDecisions(t *testing.T) {
	cs, _ := newScopeLeakEnv(t)
	similar := map[string]any{"query": "deploy retry", "exclude_project": "no-such-project"}
	decisions := map[string]any{"project": scopeToolsProject}

	withScope := func(args map[string]any, scope string) map[string]any {
		out := map[string]any{"scope": scope}
		for k, v := range args {
			out[k] = v
		}
		return out
	}

	all := replyOf(t, cs, "find_similar_features", withScope(similar, "all"))
	if !strings.Contains(all.content, scopeLeakProject) {
		t.Fatalf("find_similar_features under all: no group of %q; the fixture is wrong: %s", scopeLeakProject, all.content)
	}
	team := replyOf(t, cs, "find_similar_features", withScope(similar, "team"))
	if team.isError {
		t.Fatalf("find_similar_features: isError; text %q", team.text)
	}
	requireNoPersonalMarker(t, "find_similar_features", team)

	allDec := replyOf(t, cs, "get_decisions", withScope(decisions, "all"))
	if !strings.Contains(allDec.content, "Deploy kit private decision") {
		t.Fatalf("get_decisions under all: no personal decision; the fixture is wrong: %s", allDec.content)
	}
	teamDec := replyOf(t, cs, "get_decisions", withScope(decisions, "team"))
	if teamDec.isError {
		t.Fatalf("get_decisions: isError; text %q", teamDec.text)
	}
	requireNoPersonalMarker(t, "get_decisions", teamDec)
}
