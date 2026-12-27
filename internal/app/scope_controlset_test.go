package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/shod/memortex/internal/app/scheduler"
	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// controlSetWords are the words that both the team and the personal sessions contain. A search
// for one of them must never return a personal card when it asks for the team scope.
var controlSetWords = []string{"invoice", "deploy", "migration"}

// controlSession is one fixture session of the control set.
type controlSession struct {
	id    string // session id = external id of the item = marker word of the card
	cwd   string
	reads []string // absolute paths that the session reads with the Read tool
	want  string   // expected scope of the cards: "team" or "personal"
}

// controlSessionLines returns the JSONL lines of a session: one user turn, one Read call for each
// path and one assistant answer. The lines are old, so the collector closes the segment at once.
func controlSessionLines(t *testing.T, s controlSession, start time.Time) []byte {
	t.Helper()
	var out []byte
	seq := 0
	add := func(typ string, message map[string]any) {
		seq++
		line := map[string]any{
			"type": typ, "uuid": fmt.Sprintf("u-%04d", seq), "sessionId": s.id,
			"timestamp": start.Add(time.Duration(seq) * 5 * time.Second).Format("2006-01-02T15:04:05.000Z"),
			"cwd":       s.cwd, "gitBranch": "main", "version": "2.1.0", "isSidechain": false,
			"userType": "external", "message": message,
		}
		raw, err := json.Marshal(line)
		if err != nil {
			t.Fatalf("encode line: %v", err)
		}
		out = append(out, raw...)
		out = append(out, '\n')
	}
	add("user", map[string]any{
		"role":    "user",
		"content": "Check the invoice export, the deploy script and the migration plan in this repository.",
	})
	for i, p := range s.reads {
		add("assistant", map[string]any{"role": "assistant", "model": "claude-sonnet-4-5", "content": []map[string]any{{
			"type": "tool_use", "id": fmt.Sprintf("toolu_%04d", i+1), "name": "Read", "input": map[string]any{"file_path": p},
		}}})
	}
	add("assistant", map[string]any{"role": "assistant", "model": "claude-sonnet-4-5", "content": []map[string]any{{
		"type": "text", "text": "The invoice export, the deploy script and the migration plan look fine.",
	}}})
	return out
}

// controlRepo writes a fixture repository (a .git/config with the origin) and one file.
func controlRepo(t *testing.T, name, origin, file string) (root, filePath string) {
	t.Helper()
	root = makeGitRepo(t, name, origin)
	filePath = filepath.Join(root, file)
	if err := os.WriteFile(filePath, []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, filePath
}

// controlSearch runs "search --scope <scope> --json <word>" and returns the rows with their scope.
func controlSearch(t *testing.T, dataDir, scope, word string) []scopeJSONRow {
	t.Helper()
	code, stdout, stderr := runSearchIn(dataDir, "--json", "--limit", "50", "--scope", scope, word)
	if code != ExitOK {
		t.Fatalf("search --scope %s %q: exit = %d; stderr: %q", scope, word, code, stderr)
	}
	return parseScopeRows(t, stdout)
}

// TestScopeControlSet is the control-set test: team and personal sessions share the words
// "invoice", "deploy" and "migration". The whole path runs on real components: the collector with
// the real repository probe, the store, the scope runner and the search command. The cards come
// from fixed answers (no LLM, no network). One team session also reads a file of the personal
// repository, so it must be personal.
//
// @created-by T025
// @spec SC-001, NFR-09, FR-014
func TestScopeControlSet(t *testing.T) {
	runScopeControlSet(t, false)
}

// TestScopeControlSetWithProfiles is the control set with active bundle profiles (feature 032).
// The bundle also has a profile, a rule and a custom card type. The test loads the catalog and
// checks that the profile "runbook" is active. One profile runner cycle (reload, persist and the
// re-queue pass) runs on the same store as the scope runner. A markdown source in the team
// repository has a file under runbooks/, so the real carder gives its card the profile "runbook".
// The session cards carry the profile id and a type that the profile allows. Team-level queries
// must still return no personal card.
//
// @created-by T056
// @modified-by phase-8-review
// @spec SC-007, NFR-09
func TestScopeControlSetWithProfiles(t *testing.T) {
	runScopeControlSet(t, true)
}

// controlProfileFiles are the bundle files of the profile variant: one profile, one rule for it
// and one custom card type.
var controlProfileFiles = map[string]string{
	"profiles/runbook.yaml":    "version: 1\nid: runbook\nprofile_version: 1\ninstructions: |\n  The record is a runbook.\ncard_types: [incident, note]\n",
	"profiles/rules.yaml":      "version: 1\nrules:\n  - glob: \"runbooks/*.md\"\n    profile: runbook\n",
	"card-types/incident.yaml": "version: 1\nid: incident\ndescription: A production incident with its cause and fix.\n",
}

// runScopeControlSet runs the control set. With withProfiles it adds active profiles to the bundle
// and stores each card with the profile id and version.
//
// @created-by T056
func runScopeControlSet(t *testing.T, withProfiles bool) {
	ctx := t.Context()

	teamRoot, teamFile := controlRepo(t, "team-kb", "https://github.com/acme/team-kb.git", "notes.md")
	personalRoot, personalFile := controlRepo(t, "private", "https://github.com/me/private.git", "notes.md")
	// The bundle folder lives inside the team repository.
	bundleDir := filepath.Join(teamRoot, "bundle")
	if err := os.MkdirAll(bundleDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"bundle.yaml":  "version: 1\nid: acme-team\n",
		"sources.yaml": "version: 1\nrepos:\n  - github.com/acme/team-kb\nfolders: []\n",
	} {
		if err := os.WriteFile(filepath.Join(bundleDir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if withProfiles {
		for rel, content := range controlProfileFiles {
			path := filepath.Join(bundleDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	sessions := []controlSession{
		{id: "sessteamone", cwd: teamRoot, reads: []string{teamFile}, want: "team"},
		{id: "sessteamtwo", cwd: teamRoot, reads: []string{teamFile}, want: "team"},
		{id: "sesspersonal", cwd: personalRoot, reads: []string{personalFile}, want: "personal"},
		// FR-014: the session works in the team repository but reads a personal file.
		{id: "sessmixed", cwd: teamRoot, reads: []string{teamFile, personalFile}, want: "personal"},
	}

	sessionsRoot := filepath.Join(t.TempDir(), "projects")
	folder := filepath.Join(sessionsRoot, "control-set")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	for i, s := range sessions {
		data := controlSessionLines(t, s, start.Add(time.Duration(i)*time.Hour))
		if err := os.WriteFile(filepath.Join(folder, s.id+".jsonl"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	dataDir := t.TempDir()
	cfg := config.Config{DataDir: dataDir, LogLevel: "info"}
	st, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	for k, v := range map[string]string{"cc.min_user_turns": "1", "cc.min_chars": "1"} {
		if err := st.SetSetting(ctx, k, v); err != nil {
			t.Fatalf("set %s: %v", k, err)
		}
	}

	// Collection: the real collector with the real repository probe.
	srcJSON := `{"roots":[` + jsonString(sessionsRoot) + `]}`
	srcID, err := st.UpsertSource(ctx, store.Source{Kind: "claude_code", Name: "claude-code", Enabled: true, ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("upsert source: %v", err)
	}
	job, err := claudeCodeFactory(st, cfg, nil)(store.Source{ID: srcID, Kind: "claude_code", ConfigJSON: srcJSON})
	if err != nil {
		t.Fatalf("factory: %v", err)
	}
	if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
		t.Fatalf("sync: %v", err)
	}

	// Card storage: a fixed answer for each session, no LLM.
	cardOf := map[string]int64{} // session id -> card id
	for _, s := range sessions {
		it, err := st.GetItemByExternalID(ctx, srcID, s.id)
		if err != nil {
			t.Fatalf("item %s: %v", s.id, err)
		}
		segs, err := st.ListSegmentsByItem(ctx, it.ID)
		if err != nil || len(segs) == 0 {
			t.Fatalf("segments of %s: %d, %v", s.id, len(segs), err)
		}
		cardType, profileID, profileVersion := "decision", "", 0
		if withProfiles {
			// "incident" is a type that the profile "runbook" allows.
			cardType, profileID, profileVersion = "incident", "runbook", 1
		}
		ids, err := st.ApplyCardResult(ctx, store.CardResult{
			Batch: store.Batch{ID: segs[0].ID, ItemID: it.ID, Mode: "dialog", Segments: segs},
			Cards: []store.CardInput{{Card: store.Card{
				Type:       cardType,
				Title:      "Invoice deploy migration notes " + s.id,
				Summary:    "The invoice export, the deploy script and the migration plan were checked in " + s.id + ".",
				Keywords:   "invoice, deploy, migration, " + s.id,
				Questions:  "how does the invoice export work?\nhow is the deploy done?\nwhen does the migration run?",
				AtomsJSON:  `[{"type":"fact","text":"invoice deploy migration"}]`,
				AtomsText:  "fact: invoice deploy migration",
				Importance: 2, Model: "test-model", PromptVersion: 1,
				ProfileID: profileID, ProfileVersion: profileVersion,
			}}},
		})
		if err != nil || len(ids) != 1 {
			t.Fatalf("card of %s: ids = %v, err = %v", s.id, ids, err)
		}
		cardOf[s.id] = ids[0]
	}

	if withProfiles {
		controlProfileCycle(t, st, cfg, teamRoot, bundleDir)
	}

	// One scope cycle on the real store. The clock is not used: recompute is the cycle body.
	runner := newScopeRunner(newFakeExportClock(), st, bundleDir, nil, discardLog())
	runner.recompute(context.Background())
	if err := st.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	var teamIDs, personalIDs []int64
	for _, s := range sessions {
		if s.want == "team" {
			teamIDs = append(teamIDs, cardOf[s.id])
		} else {
			personalIDs = append(personalIDs, cardOf[s.id])
		}
	}

	// SC-001 / NFR-09: no personal card in the team scope; the team cards are found.
	for _, word := range controlSetWords {
		rows := controlSearch(t, dataDir, "team", word)
		got := sortedScopeIDs(rows)
		slices.Sort(teamIDs)
		if !slices.Equal(got, teamIDs) {
			t.Errorf("search --scope team %q: card ids = %v, want the team cards %v", word, got, teamIDs)
		}
		for _, r := range rows {
			if r.Scope == nil || *r.Scope != "team" {
				t.Errorf("search --scope team %q: card %d has scope %v, want team", word, r.CardID, r.Scope)
			}
			if slices.Contains(personalIDs, r.CardID) {
				t.Errorf("search --scope team %q returned the personal card %d", word, r.CardID)
			}
		}
	}

	// FR-014: the mixed session is personal and the personal scope returns its card.
	for _, word := range controlSetWords {
		rows := controlSearch(t, dataDir, "personal", word)
		got := sortedScopeIDs(rows)
		slices.Sort(personalIDs)
		if !slices.Equal(got, personalIDs) {
			t.Errorf("search --scope personal %q: card ids = %v, want %v", word, got, personalIDs)
		}
		if !slices.Contains(got, cardOf["sessmixed"]) {
			t.Errorf("search --scope personal %q lacks the mixed session card %d", word, cardOf["sessmixed"])
		}
		for _, r := range rows {
			if r.Scope == nil || *r.Scope != "personal" {
				t.Errorf("search --scope personal %q: card %d has scope %v, want personal", word, r.CardID, r.Scope)
			}
		}
	}

	if withProfiles {
		controlCheckProfileCard(t, dataDir, personalIDs)
	}
}

// controlRunbookMarker is the unique word of the runbook file of the profile variant.
const controlRunbookMarker = "zqrunbook1"

// controlProfileCycle loads the catalog of bundleDir and checks that the profile "runbook" is
// active. It runs one profile runner cycle on st, adds a markdown source in the team repository
// with the file runbooks/deploy.md, and cards it with the real carder and the runner profile.
// A second runner cycle then runs the re-queue pass over the new card, which must re-queue
// nothing.
//
// @created-by phase-8-review
// @spec SC-007
func controlProfileCycle(t *testing.T, st *store.Store, cfg config.Config, teamRoot, bundleDir string) {
	t.Helper()
	ctx := t.Context()

	cat := bundle.LoadCatalog(bundleDir)
	if len(cat.Problems) != 0 {
		t.Fatalf("LoadCatalog problems = %+v, want none", cat.Problems)
	}
	if p, ok := cat.Profiles["runbook"]; !ok || p.State != bundle.ProfileActive {
		t.Fatalf("profile runbook = %+v (found %v), want an active profile", p, ok)
	}

	profiles := newProfileRunner(newFakeExportClock(), bundleDir, discardLog())
	profiles.st = st
	profiles.reload(ctx)
	if profiles.state.Load() == nil {
		t.Fatal("the profile runner did not load the catalog")
	}
	state, err := st.ProfileState(ctx)
	if err != nil {
		t.Fatalf("ProfileState: %v", err)
	}
	if state.BundleState != "ok" {
		t.Errorf("profile state bundle_state = %q, want ok", state.BundleState)
	}
	rows, err := st.ListProfiles(ctx)
	if err != nil {
		t.Fatalf("ListProfiles: %v", err)
	}
	if !slices.ContainsFunc(rows, func(r store.ProfileRow) bool { return r.ID == "runbook" && r.State == "active" }) {
		t.Errorf("stored profiles = %+v, want runbook active", rows)
	}

	// The markdown source: a folder inside the team repository. The rule glob runbooks/*.md
	// matches the item path runbooks/deploy.md.
	kb := filepath.Join(teamRoot, "kb")
	mdLifeWrite(t, kb, "runbooks/deploy.md", controlRunbookMarker)
	mdCfg := cfg
	mdCfg.MarkdownSources = []config.MarkdownSource{{Name: "team-kb", Path: kb, Namespace: "personal"}}
	if err := prepareMarkdownSources(ctx, st, mdCfg, time.Now()); err != nil {
		t.Fatalf("prepare markdown sources: %v", err)
	}
	for _, row := range listMarkdownSources(t, st) {
		job, err := markdownFactory(st, mdCfg, nil)(row)
		if err != nil {
			t.Fatalf("markdown factory: %v", err)
		}
		if _, err := job.Run(ctx, scheduler.TriggerManual); err != nil {
			t.Fatalf("markdown sync: %v", err)
		}
	}

	// The provider answers with the type "note", which the profile allows.
	prov := &mdLifeProvider{}
	crd := carder.New(st, prov, carder.WithClock(newFakeExportClock()), carder.WithProfile(profiles.Profile))
	for range 10 {
		took, err := crd.RunOnce(ctx)
		if err != nil {
			t.Fatalf("carder RunOnce: %v", err)
		}
		if !took {
			break
		}
	}
	if got := prov.calls.Load(); got != 1 {
		t.Fatalf("LLM calls = %d, want 1 (the runbook file)", got)
	}

	// A fresh runner parses again, so persist and the re-queue pass see the new card.
	again := newProfileRunner(newFakeExportClock(), bundleDir, discardLog())
	again.st = st
	again.reload(ctx)
	state, err = st.ProfileState(ctx)
	if err != nil {
		t.Fatalf("ProfileState: %v", err)
	}
	if state.RequeuedTotal != 0 {
		t.Errorf("requeued_total = %d, want 0: the runbook card already has its profile", state.RequeuedTotal)
	}
}

// controlCheckProfileCard checks the card of the runbook file: it carries the profile runbook v1
// and the type note, it is team, and the team scope still returns no personal card.
//
// @created-by phase-8-review
// @spec SC-007
func controlCheckProfileCard(t *testing.T, dataDir string, personalIDs []int64) {
	t.Helper()
	id := mdControlCardID(t, dataDir, controlRunbookMarker)

	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(dataDir)))
	if err != nil {
		t.Fatalf("open raw database: %v", err)
	}
	defer func() { _ = db.Close() }()
	var cardType, profileID string
	var profileVersion int
	if err := db.QueryRowContext(t.Context(),
		`SELECT card_type, profile_id, profile_version FROM cards WHERE id = ?`, id).
		Scan(&cardType, &profileID, &profileVersion); err != nil {
		t.Fatalf("read runbook card: %v", err)
	}
	if cardType != "note" || profileID != "runbook" || profileVersion != 1 {
		t.Errorf("runbook card = type %q, profile %s v%d; want type note, profile runbook v1",
			cardType, profileID, profileVersion)
	}

	// The runbook card is the only card with the word "lifecycle"; it is team.
	mdControlCheckTeam(t, dataDir, []int64{id}, personalIDs)
}
