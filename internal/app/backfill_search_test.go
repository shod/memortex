package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
)

// searchIDs returns the sorted card IDs the BM25 search finds for a project.
//
// @created-by T015
func searchIDs(t *testing.T, s *store.Store, project string) []int64 {
	t.Helper()
	got, err := s.SearchCandidates(context.Background(), store.CandidateQuery{
		Match: "backfilled", ProjectSlug: project, Limit: 100,
	})
	if err != nil {
		t.Fatalf("search %q: %v", project, err)
	}
	ids := make([]int64, 0, len(got))
	for _, c := range got {
		if project != "" && c.ProjectSlug != project {
			t.Errorf("search %q returned card %d of project %q", project, c.CardID, c.ProjectSlug)
		}
		ids = append(ids, c.CardID)
	}
	slices.Sort(ids)
	return ids
}

// recentIDs returns the sorted card IDs of the store filter used by MCP recent(project).
//
// @created-by T015
func recentIDs(t *testing.T, s *store.Store, project string) []int64 {
	t.Helper()
	rows, err := s.RecentCards(context.Background(), "personal", "", project, time.Time{}, 100)
	if err != nil {
		t.Fatalf("recent %q: %v", project, err)
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	slices.Sort(ids)
	return ids
}

// TestBackfillSearchByProject checks that after the backfill the search and the
// recent filter see the new project, and that a later project change is used by
// the next search without an FTS rebuild.
//
// @created-by T015
// @spec SC-004
func TestBackfillSearchByProject(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "fake-home")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// Use the identity that the command loads, so the cards are own cards for it.
	_, instOpt, err := loadInstance(config.Config{DataDir: dataDir})
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "srch", Enabled: true, SyncIntervalS: 300})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	cwds := []string{`C:\Projects\Scribe`, `/srv/scribe`, `/home/user/scribe/`, `D:\work\tripbot`, `/opt/alpha`, ``}
	wantSlug := map[int64]string{} // card ID -> expected slug ("" = none)
	for i, cwd := range cwds {
		meta := "{}"
		if cwd != "" {
			b, err := json.Marshal(map[string]string{"cwd": cwd})
			if err != nil {
				t.Fatal(err)
			}
			meta = string(b)
		}
		id, err := s.CreateItem(ctx, store.Item{
			SourceID: src, ExternalID: "srch-" + strconv.Itoa(i), Kind: "session",
			MetaJSON: meta, OccurredAt: at, StartedAt: &at,
		})
		if err != nil {
			t.Fatal(err)
		}
		cid, err := s.CreateCard(ctx, store.Card{
			ItemID: id, Type: "note", Title: "backfilled card " + strconv.Itoa(i),
			Summary: "backfilled summary", Importance: 1, OccurredAt: at,
		})
		if err != nil {
			t.Fatal(err)
		}
		ref, ok := store.ProjectFromCwd(cwd, store.ProjectRules{Home: home})
		slug := ref.Slug
		if !ok {
			slug = ""
		}
		wantSlug[cid] = slug
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if code, _, stderr := runBackfill(dataDir, "--json"); code != ExitOK {
		t.Fatalf("backfill exit code = %d; stderr: %s", code, stderr)
	}

	rw, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, instOpt)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rw.Close() }()

	idsOf := func(slug string) []int64 {
		var ids []int64
		for id, sl := range wantSlug {
			if sl == slug {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		return ids
	}

	// Search and recent give the same set: only cards of the project scribe.
	wantScribe := idsOf("scribe")
	if len(wantScribe) != 3 {
		t.Fatalf("test data has %d scribe cards, want 3", len(wantScribe))
	}
	if got := searchIDs(t, rw, "scribe"); !slices.Equal(got, wantScribe) {
		t.Errorf("search scribe = %v, want %v", got, wantScribe)
	}
	if got := recentIDs(t, rw, "scribe"); !slices.Equal(got, wantScribe) {
		t.Errorf("recent scribe = %v, want %v", got, wantScribe)
	}

	// A project with no cards gives nothing.
	if _, err := rw.EnsureProject(ctx, store.Project{Slug: "empty", Name: "empty"}); err != nil {
		t.Fatal(err)
	}
	if got := searchIDs(t, rw, "empty"); len(got) != 0 {
		t.Errorf("search empty = %v, want none", got)
	}
	if got := recentIDs(t, rw, "empty"); len(got) != 0 {
		t.Errorf("recent empty = %v, want none", got)
	}

	// Change the project of one scribe card: the next search uses the new value.
	moved := wantScribe[0]
	tour, err := rw.GetProjectBySlug(ctx, "tripbot")
	if err != nil {
		t.Fatal(err)
	}
	c, err := rw.GetCard(ctx, moved)
	if err != nil {
		t.Fatal(err)
	}
	c.ProjectID = &tour.ID
	if err := rw.UpdateCard(ctx, c); err != nil {
		t.Fatal(err)
	}
	wantScribeAfter := slices.DeleteFunc(slices.Clone(wantScribe), func(id int64) bool { return id == moved })
	if got := searchIDs(t, rw, "scribe"); !slices.Equal(got, wantScribeAfter) {
		t.Errorf("search scribe after change = %v, want %v", got, wantScribeAfter)
	}
	if got := recentIDs(t, rw, "scribe"); !slices.Equal(got, wantScribeAfter) {
		t.Errorf("recent scribe after change = %v, want %v", got, wantScribeAfter)
	}
	if got := searchIDs(t, rw, "tripbot"); !slices.Contains(got, moved) {
		t.Errorf("search tripbot = %v, want it to hold card %d", got, moved)
	}
	if got := recentIDs(t, rw, "tripbot"); !slices.Contains(got, moved) {
		t.Errorf("recent tripbot = %v, want it to hold card %d", got, moved)
	}
}
