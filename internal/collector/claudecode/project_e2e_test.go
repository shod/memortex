package claudecode

import (
	"testing"

	"github.com/shod/memortex/internal/store"
)

// @created-by T009
// @spec FR-001, FR-002, FR-005, FR-011

// TestSyncLinksItemsToProjectsAndCardKeepsProject collects sessions from several
// folders, checks which project each item gets, then runs the card step on one
// item and checks that the card keeps the project of its item.
//
// Counting: newEnv already creates the project "demo", so the test counts only
// the projects it expects (by slug), not the whole table.
func TestSyncLinksItemsToProjectsAndCardKeepsProject(t *testing.T) {
	const home = `C:\Users\me`
	e := resolveEnv(t, home)
	e.lowFilter()

	sessions := []struct{ id, cwd, wantSlug string }{
		{"sess-a", `C:\Projects\Tripbot`, "tripbot"},
		{"sess-b", `c:\projects\tripbot`, "tripbot"},
		{"sess-c", `D:\Work\tripbot`, "tripbot"},
		{"sess-d", `C:\Projects\tripbot\web`, "web"},
		{"sess-home", home, ""},
		{"sess-root", `C:\`, ""},
	}
	for _, s := range sessions {
		e.put(demoFolder, s.id+".jsonl", newSession(s.id, s.cwd, fixtureStart()).
			userText("first").assistantText("ok").bytes())
	}
	e.syncFull()

	slugOf := map[int64]string{}
	all, err := e.store.ListProjects(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		slugOf[p.ID] = p.Slug
	}

	perSlug := map[string]int{}
	var noProject int
	for _, s := range sessions {
		it := e.item(s.id)
		if s.wantSlug == "" {
			if it.ProjectID != nil {
				t.Errorf("%s: project_id = %d, want nil", s.id, *it.ProjectID)
			}
			noProject++
			continue
		}
		if it.ProjectID == nil {
			t.Errorf("%s: project_id is nil, want project %q", s.id, s.wantSlug)
			continue
		}
		if got := slugOf[*it.ProjectID]; got != s.wantSlug {
			t.Errorf("%s: project = %q, want %q", s.id, got, s.wantSlug)
		}
		perSlug[slugOf[*it.ProjectID]]++
	}
	for slug, want := range map[string]int{"tripbot": 3, "web": 1} {
		if perSlug[slug] != want {
			t.Errorf("items on %q = %d, want %d", slug, perSlug[slug], want)
		}
	}
	if noProject != 2 {
		t.Errorf("items without a project = %d, want 2", noProject)
	}
	// Exactly the two expected projects were created, plus the "demo" one of newEnv.
	for _, slug := range []string{"tripbot", "web"} {
		if _, ok := projectBySlug(t, e, slug); !ok {
			t.Errorf("project %q not created", slug)
		}
	}
	if n := countProjects(t, e); n != 3 {
		t.Errorf("projects = %d, want 3 (demo, tripbot, web)", n)
	}

	// Card step: the card holds the project of its item (FR-005).
	it := e.item("sess-a")
	segs := e.segments(it.ID)
	if len(segs) == 0 || it.ProjectID == nil {
		t.Fatalf("item sess-a: %d segments, project %v", len(segs), it.ProjectID)
	}
	batch := store.Batch{ID: segs[0].ID, ItemID: it.ID, Mode: "dialog", Segments: segs}
	ids, err := e.store.ApplyCardResult(t.Context(), store.CardResult{
		Batch: batch,
		Cards: []store.CardInput{{Card: store.Card{
			Type: "decision", Title: "Tripbot routing", Summary: "Summary of routing in two sentences.",
			Keywords: "alpha, beta", Questions: "why alpha?\nwhy beta?",
			AtomsJSON: `[{"type":"fact","text":"alpha is first"}]`, AtomsText: "fact: alpha is first",
			Importance: 2, Model: "haiku", PromptVersion: 1,
		}}},
	})
	if err != nil {
		t.Fatalf("ApplyCardResult: %v", err)
	}
	if len(ids) != 1 {
		t.Fatalf("card IDs = %v, want 1", ids)
	}
	card, err := e.store.GetCard(t.Context(), ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if card.ProjectID == nil || *card.ProjectID != *it.ProjectID {
		t.Errorf("card project_id = %v, want %d (the item project)", card.ProjectID, *it.ProjectID)
	}
}
