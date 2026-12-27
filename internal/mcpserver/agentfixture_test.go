package mcpserver

import (
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
)

// agentFixtureClock is the fixed "now" of the agent tool tests.
//
// @created-by T002
var agentFixtureClock = time.Date(2026, 11, 11, 12, 0, 0, 0, time.UTC)

// agentFixture holds the ids that the agent tool tests need.
//
//   - Clock: the fixed clock 2026-11-11T12:00:00Z.
//   - ProjectIDs: project id by slug (stargazer, scribe, tripbot).
//   - CardIDs: card ids by project slug, in the order they were seeded.
//   - PinnedCardID: the one pinned card (project stargazer).
//   - DecisionCardIDs: cards of type decision, and note cards that carry a
//     decision atom (modules auth and payments, one with non-ASCII text).
//   - NonASCIICardID: the note whose decision atom says "módulo auth".
//   - BrokenAtomsCardID: the card whose atoms_json is not valid JSON.
//   - GitCardID: the card whose item comes from a github source; all other
//     cards come from a claude_code source.
//
// tripbot has no card in the 30 days before Clock. Every project has at least
// one card whose text contains "login".
//
// @created-by T002
type agentFixture struct {
	Clock             time.Time
	ProjectIDs        map[string]int64
	CardIDs           map[string][]int64
	PinnedCardID      int64
	DecisionCardIDs   []int64
	NonASCIICardID    int64
	BrokenAtomsCardID int64
	GitCardID         int64
}

// agentCardSpec describes one fixture card.
//
// @created-by T002
type agentCardSpec struct {
	typ, title, summary, keywords, atoms string
	date                                 string // YYYY-MM-DD
	importance                           int
	pinned                               bool
	github                               bool
	decision                             bool // collect the id in DecisionCardIDs
	nonASCII                             bool
	broken                               bool
	entities                             []string
}

// agentFixtureSpecs returns the cards of every fixture project.
//
// @created-by T002
func agentFixtureSpecs() map[string][]agentCardSpec {
	return map[string][]agentCardSpec{
		"stargazer": {
			{typ: "task", title: "Add login screen", summary: "Build the login screen with Firebase auth.", keywords: "login firebase flutter", date: "2026-07-05", importance: 2, entities: []string{"flutter", "firebase"}},
			{typ: "error_fix", title: "Fix crash on startup", summary: "Null check crash in the splash widget was fixed.", keywords: "crash splash", date: "2026-08-20", importance: 2, entities: []string{"flutter"}},
			{
				typ: "decision", title: "Use Firebase auth", summary: "Auth goes through Firebase, not a custom server.", keywords: "auth firebase", date: "2026-09-15", importance: 3, decision: true, entities: []string{"firebase"},
				atoms: `[{"type":"decision","text":"module auth uses Firebase Auth"},{"type":"reason","text":"no own server to maintain"},{"type":"rejected","text":"custom JWT server"}]`,
			},
			{typ: "note", title: "Daily stargazer cache", summary: "Notes about caching the daily stargazer text.", keywords: "cache stargazer", date: "2026-11-05", importance: 3, pinned: true, entities: []string{"sqlite"}},
			{typ: "run", title: "Release build run", summary: "Ran the release build and the smoke test.", keywords: "release build", date: "2026-11-10", importance: 1, entities: []string{"flutter"}},
			{
				typ: "note", title: "Payments module plan", summary: "Plan for the payments module.", keywords: "payments plan", date: "2026-10-02", importance: 2, decision: true,
				atoms: `[{"type":"decision","text":"module payments starts with one-time purchases"},{"type":"reason","text":"subscriptions need a backend"}]`,
			},
		},
		"scribe": {
			{typ: "task", title: "Login with Apple", summary: "Add the login with Apple button.", keywords: "login apple", date: "2026-07-01", importance: 2, entities: []string{"flutter", "firebase"}},
			{typ: "error_fix", title: "Fix login token refresh", summary: "The login token refresh loop was fixed.", keywords: "login token refresh", date: "2026-09-02", importance: 2, entities: []string{"firebase"}},
			{
				typ: "decision", title: "Use Riverpod for state", summary: "State management uses Riverpod.", keywords: "riverpod state", date: "2026-10-20", importance: 3, decision: true, entities: []string{"riverpod", "flutter"},
				atoms: `[{"type":"decision","text":"module payments uses Riverpod notifiers"},{"type":"rejected","text":"Bloc"}]`,
			},
			{typ: "note", title: "Phrase list ideas", summary: "Ideas for the phrase list screen.", keywords: "phrases ideas", date: "2026-11-03", importance: 1, entities: []string{"riverpod"}},
			{typ: "run", title: "Nightly sync run", summary: "Nightly sync of the phrase database.", keywords: "sync nightly", date: "2026-11-09", importance: 1, github: true, entities: []string{"sqlite"}},
			{
				typ: "note", title: "Decisión sobre autenticación", summary: "Nota sobre la autenticación.", keywords: "autenticación", date: "2026-10-25", importance: 2, decision: true, nonASCII: true,
				atoms: `[{"type":"decision","text":"módulo auth uses Firebase"},{"type":"reason","text":"less code"}]`,
			},
			{typ: "note", title: "Broken atoms card", summary: "This card has an atoms value that is not JSON.", keywords: "broken atoms", date: "2026-10-30", importance: 1, broken: true, atoms: `{not json`},
		},
		"tripbot": {
			{typ: "task", title: "Login for tour guides", summary: "Guides sign in with the login form.", keywords: "login guides", date: "2026-07-10", importance: 2, entities: []string{"sqlite"}},
			{typ: "error_fix", title: "Fix map tile cache", summary: "Map tiles were cached twice; fixed.", keywords: "map tiles cache", date: "2026-08-01", importance: 2, entities: []string{"sqlite"}},
			{
				typ: "decision", title: "Store tours in SQLite", summary: "Tours are stored in a local SQLite file.", keywords: "sqlite tours", date: "2026-08-25", importance: 3, decision: true, entities: []string{"sqlite"},
				atoms: `[{"type":"decision","text":"module auth is skipped for guests"},{"type":"reason","text":"guests only read tours"}]`,
			},
			{typ: "note", title: "Route ideas", summary: "Notes about route ideas.", keywords: "route ideas", date: "2026-09-05", importance: 1},
			{typ: "run", title: "Export run", summary: "Ran the tour export.", keywords: "export tours", date: "2026-09-20", importance: 1},
		},
	}
}

// seedAgentFixture seeds three projects (stargazer, scribe, tripbot) with cards
// of the types task, error_fix, decision, note and run, tech entities, one
// pinned card, decision atoms for the modules auth and payments, and one card
// with a broken atoms_json. It returns the ids the tests need.
//
// @created-by T002
func seedAgentFixture(t testing.TB, st *store.Store) agentFixture {
	t.Helper()
	ctx := t.Context()
	fx := agentFixture{
		Clock:      agentFixtureClock,
		ProjectIDs: map[string]int64{},
		CardIDs:    map[string][]int64{},
	}
	claude := store.Source{Kind: "claude_code", Name: "fixture-claude", Enabled: true}
	gh := store.Source{Kind: "github", Name: "fixture-github", Enabled: true}
	slugs := []string{"stargazer", "scribe", "tripbot"}
	specs := agentFixtureSpecs()

	for _, slug := range slugs {
		for i, sp := range specs[slug] {
			day, err := time.Parse("2006-01-02", sp.date)
			if err != nil {
				t.Fatalf("fixture date %q: %v", sp.date, err)
			}
			src := claude
			if sp.github {
				src = gh
			}
			card := seedCardFrom(t, st, src,
				store.Item{ExternalID: "fixture-" + slug + "-" + string(rune('a'+i)), Kind: "note", Title: sp.title},
				store.Card{
					Type: sp.typ, Title: sp.title, Summary: sp.summary, Keywords: sp.keywords,
					AtomsJSON: sp.atoms, Importance: sp.importance, Pinned: sp.pinned,
					OccurredAt: day.Add(10 * time.Hour),
				}, slug)
			fx.CardIDs[slug] = append(fx.CardIDs[slug], card.ID)
			if card.ProjectID != nil {
				fx.ProjectIDs[slug] = *card.ProjectID
			}
			for _, name := range sp.entities {
				eid, err := st.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: name})
				if err != nil {
					t.Fatalf("UpsertEntity %s: %v", name, err)
				}
				if err := st.LinkCardEntity(ctx, card.ID, eid); err != nil {
					t.Fatalf("LinkCardEntity: %v", err)
				}
			}
			if sp.pinned {
				fx.PinnedCardID = card.ID
			}
			if sp.decision {
				fx.DecisionCardIDs = append(fx.DecisionCardIDs, card.ID)
			}
			if sp.github {
				fx.GitCardID = card.ID
			}
			if sp.nonASCII {
				fx.NonASCIICardID = card.ID
			}
			if sp.broken {
				fx.BrokenAtomsCardID = card.ID
			}
		}
	}

	// seedCardFrom upserts projects without a path, so set the paths last.
	paths := map[string]string{"stargazer": `C:\Projects\stargazer`, "scribe": `C:\Projects\scribe`}
	for _, slug := range slugs {
		if _, err := st.UpsertProject(ctx, store.Project{Slug: slug, Name: slug, LocalPath: paths[slug]}); err != nil {
			t.Fatalf("UpsertProject %s: %v", slug, err)
		}
	}
	return fx
}

// TestSeedAgentFixture checks the counts and ids of the agent fixture.
//
// @created-by T002
func TestSeedAgentFixture(t *testing.T) {
	st := newStore(t)
	fx := seedAgentFixture(t, st)
	ctx := t.Context()

	projects, err := st.ListProjects(ctx)
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(projects) != 3 {
		t.Fatalf("projects = %d; want 3", len(projects))
	}
	paths := map[string]string{}
	for _, p := range projects {
		paths[p.Slug] = p.LocalPath
	}
	if paths["stargazer"] != `C:\Projects\stargazer` || paths["scribe"] != `C:\Projects\scribe` {
		t.Errorf("project paths = %v", paths)
	}
	want := map[string]int{"stargazer": 6, "scribe": 7, "tripbot": 5}
	for slug, n := range want {
		if got := len(fx.CardIDs[slug]); got != n {
			t.Errorf("cards of %s = %d; want %d", slug, got, n)
		}
	}

	pinned, err := st.GetCard(ctx, fx.PinnedCardID)
	if err != nil {
		t.Fatalf("GetCard pinned: %v", err)
	}
	if !pinned.Pinned || pinned.ProjectID == nil || *pinned.ProjectID != fx.ProjectIDs["stargazer"] {
		t.Errorf("pinned card = %+v; want a pinned stargazer card", pinned)
	}

	cutoff := fx.Clock.AddDate(0, 0, -30)
	for _, id := range fx.CardIDs["tripbot"] {
		c, err := st.GetCard(ctx, id)
		if err != nil {
			t.Fatalf("GetCard %d: %v", id, err)
		}
		if !c.OccurredAt.Before(cutoff) {
			t.Errorf("tripbot card %d at %s is inside the last 30 days", id, c.OccurredAt)
		}
	}
	if len(fx.DecisionCardIDs) != 5 || fx.NonASCIICardID == 0 || fx.BrokenAtomsCardID == 0 || fx.GitCardID == 0 {
		t.Errorf("fixture ids = %+v", fx)
	}
}
