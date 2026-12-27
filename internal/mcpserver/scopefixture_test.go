package mcpserver

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// Repositories of the scope fixture. The roots are plain strings: the fixture never
// touches the disk, and the store keeps them as given.
//
// @created-by T002
const (
	scopeFixtureTeamRoot       = "/w/kb"
	scopeFixtureTeamOrigin     = "github.com/acme/kb"
	scopeFixturePersonalRoot   = "/w/private-notes"
	scopeFixturePersonalOrigin = "github.com/acme/private-notes"
)

// scopeFixtureClock is the fixed "now" of the scope fixture.
//
// @created-by T002
var scopeFixtureClock = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

// scopeFixture holds the ids that the scope tests of feature 034 need.
//
// The cards of the team repository (github.com/acme/kb) have the scope team. The cards of the
// personal repository (github.com/acme/private-notes) and the profile card have the scope
// personal. Every repository card has the words "deploy" and "retry" in its summary.
//
//   - TeamCardID: team card "Deploy retry policy".
//   - TeamRelatedCardID: team card related to TeamCardID.
//   - TeamOtherCardID: a second team card with the words deploy and retry.
//   - PersonalCardID: personal card that supersedes TeamCardID, so TeamCardID has a
//     superseded_by link to a personal card.
//   - PersonalOtherCardID: a second personal card with the words deploy and retry. TeamCardID
//     has a related link to it, so the related list of TeamCardID holds a personal card.
//   - ProfileCardID: the personal profile card (type person).
//   - TeamCardIDs, PersonalCardIDs: all repository cards of each scope (no profile card).
//   - TeamDueItemID, PersonalDueItemID: markdown notes with a due date, one per scope.
//   - TeamDuePath, PersonalDuePath: the paths (and titles) of those notes.
//   - SharedEntityID: the tech entity "deploy" on a team card and a personal card (personal).
//
// @created-by T002
type scopeFixture struct {
	Clock               time.Time
	TeamCardID          int64
	TeamRelatedCardID   int64
	TeamOtherCardID     int64
	PersonalCardID      int64
	PersonalOtherCardID int64
	ProfileCardID       int64
	TeamCardIDs         []int64
	PersonalCardIDs     []int64
	TeamDueItemID       int64
	PersonalDueItemID   int64
	TeamDuePath         string
	PersonalDuePath     string
	SharedEntityID      int64
}

// seedScopeFixture seeds one team and one personal repository, their cards, links, a profile
// card and two due notes through the public store API, then runs ApplyScope so that the stored
// scopes follow the repositories. It returns the ids the tests need.
//
// @created-by T002
func seedScopeFixture(t testing.TB, st *store.Store) scopeFixture {
	t.Helper()
	ctx := t.Context()
	fx := scopeFixture{
		Clock:           scopeFixtureClock,
		TeamDuePath:     "plans/team-release.md",
		PersonalDuePath: "plans/personal-release.md",
	}
	day := scopeFixtureClock.AddDate(0, 0, -3)

	claudeID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "scope-claude", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource claude: %v", err)
	}
	// seedCard stores one Claude Code item in a repository and one card on it.
	seedCard := func(key, root, origin, title, summary string, at time.Time) int64 {
		t.Helper()
		res, err := st.ApplyFileUpdate(ctx, store.FileUpdate{
			File: store.SourceFile{SourceID: claudeID, Path: key + ".jsonl", State: "active"},
			Item: store.Item{
				SourceID: claudeID, ExternalID: key, Kind: "session", Title: title, OccurredAt: at,
			},
			RepoRoot: root, Origin: origin,
		})
		if err != nil {
			t.Fatalf("ApplyFileUpdate %s: %v", key, err)
		}
		id, err := st.CreateCard(ctx, store.Card{
			ItemID: res.ItemID, Seq: 1, Type: "note", Title: title, Summary: summary,
			Keywords: "deploy retry", Importance: 2, OccurredAt: at,
		})
		if err != nil {
			t.Fatalf("CreateCard %s: %v", key, err)
		}
		return id
	}
	team := func(key, title string, at time.Time) int64 {
		return seedCard(key, scopeFixtureTeamRoot, scopeFixtureTeamOrigin, title,
			"Team notes about deploy and retry: "+title, at)
	}
	personal := func(key, title string, at time.Time) int64 {
		return seedCard(key, scopeFixturePersonalRoot, scopeFixturePersonalOrigin, title,
			"Personal notes about deploy and retry: "+title, at)
	}
	fx.TeamCardID = team("scope-team-1", "Deploy retry policy", day)
	fx.TeamRelatedCardID = team("scope-team-2", "Deploy rollback and retry checklist", day.Add(time.Hour))
	fx.TeamOtherCardID = team("scope-team-3", "Deploy retry budget", day.Add(2*time.Hour))
	fx.PersonalCardID = personal("scope-personal-1", "Deploy retry private rewrite", day.Add(3*time.Hour))
	fx.PersonalOtherCardID = personal("scope-personal-2", "Deploy retry private journal", day.Add(4*time.Hour))
	fx.TeamCardIDs = []int64{fx.TeamCardID, fx.TeamRelatedCardID, fx.TeamOtherCardID}
	fx.PersonalCardIDs = []int64{fx.PersonalCardID, fx.PersonalOtherCardID}

	// related: team -> team and team -> personal (the personal card must stay hidden from team
	// scope readers). supersedes: the personal card replaces the team card, so the team
	// card is "superseded_by" a personal card.
	for _, l := range []store.CardLink{
		{SrcCardID: fx.TeamCardID, DstCardID: fx.TeamRelatedCardID, Relation: "related", Origin: "manual"},
		{SrcCardID: fx.TeamCardID, DstCardID: fx.PersonalOtherCardID, Relation: "related", Origin: "manual"},
		{SrcCardID: fx.PersonalCardID, DstCardID: fx.TeamCardID, Relation: "supersedes", Origin: "manual"},
	} {
		if err := st.UpsertCardLink(ctx, l); err != nil {
			t.Fatalf("UpsertCardLink %d->%d: %v", l.SrcCardID, l.DstCardID, err)
		}
	}

	// One entity on a team card and on a personal card: its scope becomes personal.
	eid, err := st.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "deploy"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	for _, cid := range []int64{fx.TeamCardID, fx.PersonalCardID} {
		if err := st.LinkCardEntity(ctx, cid, eid); err != nil {
			t.Fatalf("LinkCardEntity %d: %v", cid, err)
		}
	}
	fx.SharedEntityID = eid

	// The profile card lives on a manual item with no repository: always personal.
	manualID, err := st.UpsertSource(ctx, store.Source{Kind: "manual", Name: "profile", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource profile: %v", err)
	}
	if _, err := st.ReplaceProfileCards(ctx, manualID, "profile.md", scopeFixtureClock, []store.ProfileSection{
		{Title: "Working style", Summary: "Prefers small deploys with a retry plan.", Keywords: "profile deploy"},
	}); err != nil {
		t.Fatalf("ReplaceProfileCards: %v", err)
	}
	profile, err := st.ProfileCards(ctx)
	if err != nil || len(profile) != 1 {
		t.Fatalf("ProfileCards = %d cards, err %v; want 1 card", len(profile), err)
	}
	fx.ProfileCardID = profile[0].ID

	// Two markdown notes with a due date: one in each repository.
	mdID, err := st.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "scope-notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource markdown: %v", err)
	}
	dueNote := func(path, root, origin, action string) int64 {
		t.Helper()
		meta, err := json.Marshal(map[string]any{"frontmatter": map[string]any{
			"owner":            "oleg",
			"next_action":      action,
			"next_action_date": scopeFixtureClock.AddDate(0, 0, -1).Format(time.DateOnly),
			"status":           "open",
		}})
		if err != nil {
			t.Fatalf("encode frontmatter of %q: %v", path, err)
		}
		sum := sha256.Sum256([]byte(path))
		res, err := st.ApplyDocUpdate(ctx, store.DocUpdate{
			SourceID: mdID, Path: path, Title: path, MetaJSON: string(meta), OccurredAt: scopeFixtureClock,
			File: store.SourceFile{
				SourceID: mdID, Path: path, SizeBytes: 64, State: "active",
				FileHash: "sha256:" + hex.EncodeToString(sum[:]),
			},
			RepoRoot: root, Origin: origin,
			Parts: []store.DocPart{{Text: "Deploy retry plan: " + action, Heading: "Plan", Part: 1, Parts: 1}},
		})
		if err != nil {
			t.Fatalf("ApplyDocUpdate %q: %v", path, err)
		}
		return res.ItemID
	}
	fx.TeamDueItemID = dueNote(fx.TeamDuePath, scopeFixtureTeamRoot, scopeFixtureTeamOrigin, "ship the team deploy")
	fx.PersonalDueItemID = dueNote(fx.PersonalDuePath, scopeFixturePersonalRoot, scopeFixturePersonalOrigin, "ship the private deploy")

	applyScopeFixture(t, st)
	return fx
}

// applyScopeFixture marks the repository github.com/acme/kb as team and every other
// repository as personal, then recomputes the scope of all rows.
//
// @created-by T002
func applyScopeFixture(t testing.TB, st *store.Store) {
	t.Helper()
	repos, err := st.ListScopeRepos(t.Context())
	if err != nil {
		t.Fatalf("ListScopeRepos: %v", err)
	}
	targets := make([]store.ScopeTarget, 0, len(repos))
	for _, r := range repos {
		tg := store.ScopeTarget{ID: r.ID, Origin: r.Origin, Scope: "personal", Reason: "no match"}
		if r.Origin == scopeFixtureTeamOrigin {
			tg.Scope, tg.Reason = "team", "pattern github.com/acme/kb"
		}
		targets = append(targets, tg)
	}
	if _, err := st.ApplyScope(t.Context(), store.ScopeInput{BundleState: "none", Repos: targets}); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
}

// TestScopeFixtureSeeds checks that the shared helper seeds without error and that the stored
// scopes follow the repositories.
//
// @created-by T002
func TestScopeFixtureSeeds(t *testing.T) {
	st := newStore(t)
	fx := seedScopeFixture(t, st)

	counts, err := st.CardCountsByScope(t.Context())
	if err != nil {
		t.Fatalf("CardCountsByScope: %v", err)
	}
	wantTeam, wantPersonal := len(fx.TeamCardIDs), len(fx.PersonalCardIDs)+1 // +1: the profile card
	if counts.Team != wantTeam || counts.Personal != wantPersonal {
		t.Fatalf("cards by scope = %+v; want team %d, personal %d", counts, wantTeam, wantPersonal)
	}
	links, err := st.ListCardLinks(t.Context(), fx.TeamCardID)
	if err != nil {
		t.Fatalf("ListCardLinks: %v", err)
	}
	var relTeam, relPersonal bool
	for _, l := range links {
		if l.Relation == "related" && l.SrcCardID == fx.TeamCardID {
			relTeam = relTeam || l.DstCardID == fx.TeamRelatedCardID
			relPersonal = relPersonal || l.DstCardID == fx.PersonalOtherCardID
		}
	}
	if !relTeam || !relPersonal {
		t.Fatalf("related links of the team card: team %v, personal %v; want both", relTeam, relPersonal)
	}
	if fx.ProfileCardID == 0 || fx.SharedEntityID == 0 || !fx.Clock.Equal(scopeFixtureClock) {
		t.Fatalf("fixture ids are empty: %+v", fx)
	}

	for scope, wantItem := range map[string]int64{"team": fx.TeamDueItemID, "personal": fx.PersonalDueItemID} {
		notes, err := st.DueNotes(t.Context(), scope)
		if err != nil {
			t.Fatalf("DueNotes %s: %v", scope, err)
		}
		if len(notes) != 1 || notes[0].ItemID != wantItem {
			t.Fatalf("DueNotes(%s) = %+v; want only item %d", scope, notes, wantItem)
		}
	}
}
