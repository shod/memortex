package brainsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Two valid ULIDs for the two test instances.
const (
	instanceAID = "01JTESTAAAAAAAAAAAAAAAAAA1"
	instanceBID = "01JTESTBBBBBBBBBBBBBBBBBB1"
)

// exchangeCardCount is the number of cards seeded on instance A.
const exchangeCardCount = 50

// seedInstanceA fills store A with exchangeCardCount cards of three projects
// and four card types, and returns them as the store reads them back.
func seedInstanceA(t *testing.T, a *store.Store) []store.Card {
	t.Helper()
	types := []string{"note", "decision", "task", "howto"}
	cards := make([]store.Card, 0, exchangeCardCount)
	slugs := make([]string, 0, exchangeCardCount)
	for i := 1; i <= exchangeCardCount; i++ {
		cards = append(cards, store.Card{
			Type:       types[i%len(types)],
			Title:      fmt.Sprintf("Zephyr%02d title", i),
			Summary:    fmt.Sprintf("Summary of zephyr%02d card.", i),
			Keywords:   fmt.Sprintf("kw%02d", i),
			AtomsJSON:  fmt.Sprintf(`[{"text":"atom of zephyr%02d"}]`, i),
			AtomsText:  fmt.Sprintf("atom of zephyr%02d", i),
			Importance: i%3 + 1,
			OccurredAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour),
		})
		slugs = append(slugs, fmt.Sprintf("proj-%d", i%3))
	}
	return storetest.SeedCards(t, a, cards, slugs...)
}

// exchangeDeps builds the Run dependencies of one test instance.
func exchangeDeps(s *store.Store, inst Instance, syncDir string) Deps {
	return Deps{
		Self:    inst,
		SyncDir: syncDir,
		Snapshot: func(ctx context.Context) (store.ExportSnapshot, error) {
			return s.ExportSnapshot(ctx, store.ExportOptions{OwnOnly: true})
		},
		Writer: s,
	}
}

// importedCards returns the cards of store s with the given origin, by uid.
func importedCards(t *testing.T, s *store.Store, origin string) map[string]store.Card {
	t.Helper()
	all, err := s.ListCards(t.Context(), store.CardFilter{})
	if err != nil {
		t.Fatalf("ListCards: %v", err)
	}
	out := map[string]store.Card{}
	for _, c := range all {
		if c.Origin == origin {
			out[c.UID] = c
		}
	}
	return out
}

// sameJSON reports whether two JSON texts hold the same value.
func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatalf("bad JSON %q: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatalf("bad JSON %q: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}

// TestOneWayExchange runs the exchange of two instances through one sync folder
// (US1 scenarios 1 to 4): A exports, B imports without an LLM call, and a
// changed summary reaches B as one update that keeps the uid.
//
// @created-by T024
// @spec FR-006, FR-010, FR-011
func TestOneWayExchange(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	seeded := seedInstanceA(t, a)

	// Scenario 1: A exports its cards; B imports them.
	if _, err := Run(ctx, exchangeDeps(a, instA, syncDir)); err != nil {
		t.Fatalf("Run on A: %v", err)
	}
	rep, err := Run(ctx, exchangeDeps(b, instB, syncDir))
	if err != nil {
		t.Fatalf("Run on B: %v", err)
	}
	if rep.Import.Created != exchangeCardCount || rep.Import.Updated != 0 || rep.Import.Unchanged != 0 {
		t.Errorf("first import on B = %+v, want created %d only", rep.Import, exchangeCardCount)
	}
	if len(rep.Warnings) != 0 {
		t.Errorf("first run on B warnings = %+v, want none", rep.Warnings)
	}

	// B holds 50 cards with origin A and the same content.
	got := importedCards(t, b, instA.ID)
	if len(got) != exchangeCardCount {
		t.Fatalf("B has %d cards with origin A, want %d", len(got), exchangeCardCount)
	}
	for _, want := range seeded {
		c, ok := got[want.UID]
		if !ok {
			t.Errorf("B misses the card with uid %s (%q)", want.UID, want.Title)
			continue
		}
		if c.Title != want.Title || c.Summary != want.Summary || c.Type != want.Type ||
			c.AtomsText != want.AtomsText || !c.OccurredAt.Equal(want.OccurredAt) {
			t.Errorf("card %s on B = {%q %q %q %q %v}, want {%q %q %q %q %v}", want.UID,
				c.Title, c.Summary, c.Type, c.AtomsText, c.OccurredAt,
				want.Title, want.Summary, want.Type, want.AtomsText, want.OccurredAt)
		}
		if !sameJSON(t, c.AtomsJSON, want.AtomsJSON) {
			t.Errorf("card %s atoms on B = %s, want %s", want.UID, c.AtomsJSON, want.AtomsJSON)
		}
	}

	// Search: B search finds the cards, with their project slug.
	for i, want := range seeded {
		match := fmt.Sprintf("zephyr%02d", i+1)
		cands, err := b.SearchCandidates(ctx, store.CandidateQuery{Match: match, Limit: 5})
		if err != nil {
			t.Fatalf("SearchCandidates %s: %v", match, err)
		}
		if len(cands) != 1 {
			t.Errorf("search %s on B = %d cards, want 1", match, len(cands))
			continue
		}
		if wantSlug := fmt.Sprintf("proj-%d", (i+1)%3); cands[0].ProjectSlug != wantSlug ||
			cands[0].Title != want.Title || cands[0].Type != want.Type {
			t.Errorf("search %s on B = {%q %q %q}, want {%q %q %q}", match,
				cands[0].Title, cands[0].ProjectSlug, cands[0].Type, want.Title, wantSlug, want.Type)
		}
	}

	// Scenario 2: B imports again and nothing changed: B changes nothing.
	beforeRows := importedCards(t, b, instA.ID)
	rep, err = Run(ctx, exchangeDeps(b, instB, syncDir))
	if err != nil {
		t.Fatalf("repeat Run on B: %v", err)
	}
	// The scan skips the known notes without opening them; they count as unchanged.
	if rep.Import.Unchanged != exchangeCardCount || rep.Import.Created != 0 || rep.Import.Updated != 0 {
		t.Errorf("repeat import on B = %+v, want unchanged %d only", rep.Import, exchangeCardCount)
	}
	if len(rep.Warnings) != 0 {
		t.Errorf("repeat run on B warnings = %+v, want none", rep.Warnings)
	}
	afterRows := importedCards(t, b, instA.ID)
	for uid, c := range beforeRows {
		if !afterRows[uid].UpdatedAt.Equal(c.UpdatedAt) {
			t.Errorf("card %s changed on B by the repeat import", uid)
		}
	}

	// Scenario 4: the import made no LLM call.
	cost, err := b.CostSummary(ctx, "2100-01-01", "2000-01-01", 1)
	if err != nil {
		t.Fatalf("CostSummary: %v", err)
	}
	if cost.Month.Cards != 0 || cost.Month.USD != 0 {
		t.Errorf("llm_calls on B = %+v, want empty", cost.Month)
	}

	// Scenario 3: a changed summary on A arrives as one update with the same uid.
	changed := seeded[7]
	before := got[changed.UID]
	changed.Summary = "A new summary of the changed card."
	if err := a.UpdateCard(ctx, changed); err != nil {
		t.Fatalf("UpdateCard on A: %v", err)
	}
	if _, err := Run(ctx, exchangeDeps(a, instA, syncDir)); err != nil {
		t.Fatalf("second Run on A: %v", err)
	}
	rep, err = Run(ctx, exchangeDeps(b, instB, syncDir))
	if err != nil {
		t.Fatalf("second Run on B: %v", err)
	}
	if rep.Import.Updated != 1 || rep.Import.Created != 0 {
		t.Errorf("second import on B = %+v, want updated 1 and created 0", rep.Import)
	}
	after := importedCards(t, b, instA.ID)
	if len(after) != exchangeCardCount {
		t.Errorf("B has %d cards with origin A after the update, want %d", len(after), exchangeCardCount)
	}
	c, ok := after[changed.UID]
	switch {
	case !ok:
		t.Errorf("the changed card %s is gone on B", changed.UID)
	case c.Summary != changed.Summary:
		t.Errorf("summary on B = %q, want %q", c.Summary, changed.Summary)
	case c.ID != before.ID:
		t.Errorf("local id on B changed from %d to %d, want the same", before.ID, c.ID)
	}
}

// TestFrontmatterOnlyChangeReachesB changes only importance and pinned on A.
// Neither field is in the note body, so the change must be found by the hash
// of the whole file (review finding: change detection).
//
// @created-by T033
// @spec FR-011, FR-019
func TestFrontmatterOnlyChangeReachesB(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	seeded := seedInstanceA(t, a)
	for _, inst := range []struct {
		s *store.Store
		i Instance
	}{{a, instA}, {b, instB}} {
		if _, err := Run(ctx, exchangeDeps(inst.s, inst.i, syncDir)); err != nil {
			t.Fatalf("Run on %s: %v", inst.i.Name, err)
		}
	}

	changed := seeded[3]
	wantImportance := changed.Importance%4 + 1
	changed.Importance = wantImportance
	changed.Pinned = !changed.Pinned
	if err := a.UpdateCard(ctx, changed); err != nil {
		t.Fatalf("UpdateCard on A: %v", err)
	}
	if _, err := Run(ctx, exchangeDeps(a, instA, syncDir)); err != nil {
		t.Fatalf("second Run on A: %v", err)
	}
	rep, err := Run(ctx, exchangeDeps(b, instB, syncDir))
	if err != nil {
		t.Fatalf("second Run on B: %v", err)
	}
	if rep.Import.Updated != 1 || rep.Import.Created != 0 {
		t.Errorf("import on B = %+v, want updated 1 and created 0", rep.Import)
	}
	got := importedCards(t, b, instA.ID)[changed.UID]
	if got.Importance != wantImportance || got.Pinned != changed.Pinned {
		t.Errorf("card on B = importance %d pinned %v, want %d and %v",
			got.Importance, got.Pinned, wantImportance, changed.Pinned)
	}
}

// twoWayCards is the number of cards each instance makes in TestTwoWayExchange.
const twoWayCards = 2

// seedSharedGraphCards makes twoWayCards cards on s in the project acme-b2c and
// links each of them to the entity "SQLite" (tech). It returns the cards.
func seedSharedGraphCards(t *testing.T, s *store.Store, prefix string) []store.Card {
	t.Helper()
	ctx := t.Context()
	cards := make([]store.Card, 0, twoWayCards)
	slugs := make([]string, 0, twoWayCards)
	for i := 1; i <= twoWayCards; i++ {
		cards = append(cards, store.Card{
			Type:       "note",
			Title:      fmt.Sprintf("%s card %d", prefix, i),
			Summary:    fmt.Sprintf("Summary of the %s card %d.", prefix, i),
			AtomsJSON:  `[]`,
			Importance: 2,
			OccurredAt: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * time.Hour),
		})
		slugs = append(slugs, "acme-b2c")
	}
	seeded := storetest.SeedCards(t, s, cards, slugs...)
	entityID, err := s.UpsertEntity(ctx, store.Entity{Kind: "tech", Name: "SQLite", DisplayName: "SQLite"})
	if err != nil {
		t.Fatalf("UpsertEntity: %v", err)
	}
	for _, c := range seeded {
		if err := s.LinkCardEntity(ctx, c.ID, entityID); err != nil {
			t.Fatalf("LinkCardEntity: %v", err)
		}
	}
	// The two own cards are related by their shared entity, like the carder does.
	if err := s.UpsertCardLink(ctx, store.CardLink{
		SrcCardID: seeded[0].ID, DstCardID: seeded[1].ID, Relation: "related", Origin: "auto",
	}); err != nil {
		t.Fatalf("UpsertCardLink: %v", err)
	}
	return seeded
}

// isOwnCard reports whether the card with the given local id has the own origin.
func isOwnCard(all []store.Card, id int64, self string) bool {
	for _, c := range all {
		if c.ID == id {
			return c.Origin == self
		}
	}
	return false
}

// checkMergedStore checks one store after the two-way exchange: all cards once,
// each with its origin, one entity, one project linked to all cards, and the
// automatic links between cards of the two machines.
func checkMergedStore(t *testing.T, name string, s *store.Store, self string, want map[string]string) {
	t.Helper()
	ctx := t.Context()
	all, err := s.ListCards(ctx, store.CardFilter{})
	if err != nil {
		t.Fatalf("%s: ListCards: %v", name, err)
	}
	seen := map[string]store.Card{}
	for _, c := range all {
		if _, dup := seen[c.UID]; dup {
			t.Errorf("%s: card %s exists twice", name, c.UID)
		}
		seen[c.UID] = c
	}
	if len(all) != len(want) {
		t.Errorf("%s has %d cards, want %d", name, len(all), len(want))
	}
	entityIDs := map[int64]bool{}
	projectIDs := map[int64]bool{}
	crossAuto := 0
	for uid, origin := range want {
		c, ok := seen[uid]
		if !ok {
			t.Errorf("%s misses the card %s", name, uid)
			continue
		}
		if c.Origin != origin {
			t.Errorf("%s: card %s origin = %q, want %q", name, uid, c.Origin, origin)
		}
		if c.ProjectID == nil {
			t.Errorf("%s: card %s has no project", name, uid)
		} else {
			projectIDs[*c.ProjectID] = true
		}
		ents, err := s.ListCardEntities(ctx, c.ID)
		if err != nil {
			t.Fatalf("%s: ListCardEntities: %v", name, err)
		}
		if len(ents) != 1 || ents[0].Kind != "tech" || ents[0].Name != "sqlite" {
			t.Errorf("%s: card %s entities = %+v, want one (tech, sqlite)", name, uid, ents)
		}
		for _, e := range ents {
			entityIDs[e.ID] = true
		}
		if origin == self {
			continue
		}
		links, err := s.ListCardLinks(ctx, c.ID)
		if err != nil {
			t.Fatalf("%s: ListCardLinks: %v", name, err)
		}
		for _, l := range links {
			other := l.SrcCardID
			if other == c.ID {
				other = l.DstCardID
			}
			if l.Origin == "auto" && isOwnCard(all, other, self) {
				crossAuto++
				break
			}
		}
	}
	if len(entityIDs) != 1 {
		t.Errorf("%s has %d entities over the cards, want 1", name, len(entityIDs))
	}
	if len(projectIDs) != 1 {
		t.Errorf("%s: the cards are in %d projects, want 1", name, len(projectIDs))
	}
	projects, err := s.ListProjects(ctx)
	if err != nil {
		t.Fatalf("%s: ListProjects: %v", name, err)
	}
	slugs := 0
	for _, p := range projects {
		if p.Slug == "acme-b2c" {
			slugs++
		}
	}
	if slugs != 1 {
		t.Errorf("%s has %d projects acme-b2c, want 1", name, slugs)
	}
	if crossAuto != twoWayCards {
		t.Errorf("%s: %d foreign cards have an automatic link to an own card, want %d",
			name, crossAuto, twoWayCards)
	}
}

// TestTwoWayExchange runs the exchange in both directions (US2 scenarios 1, 2
// and 4): A and B make cards with the same entity and project, both export and
// import, and each store holds all cards once with the origin kept. A never
// writes a note of origin B, and automatic links are never in a note.
//
// @created-by T034
// @spec FR-006, FR-012, FR-016, FR-017, FR-022
func TestTwoWayExchange(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	cardsA := seedSharedGraphCards(t, a, "alpha")
	cardsB := seedSharedGraphCards(t, b, "beta")

	// Scenario 1: both export, then both import (the last run on A brings B).
	for _, inst := range []struct {
		s *store.Store
		i Instance
	}{{a, instA}, {b, instB}, {a, instA}, {b, instB}} {
		if _, err := Run(ctx, exchangeDeps(inst.s, inst.i, syncDir)); err != nil {
			t.Fatalf("Run on %s: %v", inst.i.Name, err)
		}
	}

	want := map[string]string{}
	for _, c := range cardsA {
		want[c.UID] = instA.ID
	}
	for _, c := range cardsB {
		want[c.UID] = instB.ID
	}
	checkMergedStore(t, "A", a, instA.ID, want)
	checkMergedStore(t, "B", b, instB.ID, want)

	// Scenario 2: the folder of A holds no note with origin B, and no note
	// has a links key for an automatic link.
	folderA := filepath.Join(syncDir, FolderName(instA))
	parsed := 0
	err := filepath.WalkDir(folderA, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(data), instB.ID) {
			t.Errorf("%s mentions the instance B id; A must not write cards of origin B", path)
		}
		// The "## Related" section is only for a human reader. The machine
		// channel is the links key, and it holds manual links only.
		if filepath.Ext(path) != ".md" {
			return nil
		}
		note, perr := ParseCardNote(data, instA.ID)
		if perr != nil {
			return nil // not a card note (for example a project or entity note)
		}
		parsed++
		if len(note.Links) != 0 {
			t.Errorf("%s has links %+v; the automatic links are not exported", path, note.Links)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk folder of A: %v", err)
	}
	if parsed != twoWayCards {
		t.Errorf("folder of A holds %d card notes, want %d", parsed, twoWayCards)
	}
}

// step is one exchange run on one instance.
type step struct {
	s *store.Store
	i Instance
}

// runBoth runs the exchange on the given instances in order.
func runBoth(t *testing.T, syncDir string, steps ...step) {
	t.Helper()
	for _, st := range steps {
		if _, err := Run(t.Context(), exchangeDeps(st.s, st.i, syncDir)); err != nil {
			t.Fatalf("Run on %s: %v", st.i.Name, err)
		}
	}
}

// tombstoneFiles lists the tombstone files in the folder of an instance.
func tombstoneFiles(t *testing.T, syncDir string, inst Instance) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(syncDir, FolderName(inst), tombstonesDirName))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("list tombstones: %v", err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// TestRecardedCardStaysOnOtherInstance checks that a card made again on A (same
// uid, new local id) is not deleted on B (FR-018, review CRITICAL 1).
//
// @spec FR-018
func TestRecardedCardStaysOnOtherInstance(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	cards := seedInstanceA(t, a)

	type step = struct {
		s *store.Store
		i Instance
	}
	runBoth(t, syncDir, step{a, instA}, step{b, instB})
	if got := len(importedCards(t, b, instA.ID)); got != len(cards) {
		t.Fatalf("B holds %d cards of A, want %d", got, len(cards))
	}

	// Re-card: the card row is replaced, the uid and origin stay, the id changes.
	old := cards[0]
	if err := a.DeleteCard(ctx, old.ID); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	again := old
	again.ID = 0
	if _, err := a.CreateCard(ctx, again); err != nil {
		t.Fatalf("CreateCard: %v", err)
	}

	runBoth(t, syncDir, step{a, instA}, step{b, instB}, step{a, instA}, step{b, instB})
	if tombs := tombstoneFiles(t, syncDir, instA); len(tombs) != 0 {
		t.Errorf("tombstones %v for a live card", tombs)
	}
	if _, ok := importedCards(t, b, instA.ID)[old.UID]; !ok {
		t.Error("B lost the re-carded card")
	}
	if got := len(importedCards(t, b, instA.ID)); got != len(cards) {
		t.Errorf("B holds %d cards of A, want %d", got, len(cards))
	}
}

// TestDeletedCardGoesFromOtherInstance checks that a card deleted on A is gone
// on B after both runs, and that a later run on B stays consistent (FR-018).
//
// @spec FR-018
func TestDeletedCardGoesFromOtherInstance(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instA := Instance{ID: instanceAID, Name: "alpha"}
	instB := Instance{ID: instanceBID, Name: "beta"}
	a := storetest.NewWithInstance(t, instA.ID)
	b := storetest.NewWithInstance(t, instB.ID)
	cards := seedInstanceA(t, a)

	type step = struct {
		s *store.Store
		i Instance
	}
	runBoth(t, syncDir, step{a, instA}, step{b, instB})
	gone := cards[0]
	if err := a.DeleteCard(ctx, gone.ID); err != nil {
		t.Fatalf("DeleteCard: %v", err)
	}
	runBoth(t, syncDir, step{a, instA}, step{b, instB})

	check := func(label string) {
		t.Helper()
		got := importedCards(t, b, instA.ID)
		if _, ok := got[gone.UID]; ok {
			t.Errorf("%s: B still has the deleted card", label)
		}
		if len(got) != len(cards)-1 {
			t.Errorf("%s: B holds %d cards of A, want %d", label, len(got), len(cards)-1)
		}
	}
	check("after delete")
	if tombs := tombstoneFiles(t, syncDir, instA); len(tombs) != 1 || tombs[0] != gone.UID+".json" {
		t.Errorf("tombstones = %v, want only %s.json", tombs, gone.UID)
	}
	runBoth(t, syncDir, step{b, instB}, step{a, instA}, step{b, instB})
	check("after more runs")
}

// TestImportFilter runs the exchange with an import filter on B (FR-014, US3
// scenarios 1 to 3, SC-007). A has six cards: two projects and no project,
// in the namespaces personal and work. The filter drops cards on B only: the
// export of A always holds all cards, and a dropped card is a skipped card,
// not a warning.
//
// @created-by T045
// @spec FR-014
func TestImportFilter(t *testing.T) {
	cases := []struct {
		project, namespace string
	}{
		{"acme-b2c", "personal"},
		{"acme-b2c", "work"},
		{"scribe", "personal"},
		{"scribe", "work"},
		{"", "personal"},
		{"", "work"},
	}
	tests := []struct {
		name         string
		filter       Filter
		want         []int // indexes into cases that reach B
		wantFiltered int
	}{
		{"no filter imports all", Filter{}, []int{0, 1, 2, 3, 4, 5}, 0},
		{"one project", Filter{Projects: []string{"acme-b2c"}}, []int{0, 1}, 4},
		{"card without project needs an empty list", Filter{Projects: []string{"acme-b2c", "scribe"}}, []int{0, 1, 2, 3}, 2},
		{"one namespace", Filter{Namespaces: []string{"work"}}, []int{1, 3, 5}, 3},
		{"project and namespace", Filter{Projects: []string{"scribe"}, Namespaces: []string{"work"}}, []int{3}, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			syncDir := t.TempDir()
			instA := Instance{ID: instanceAID, Name: "alpha"}
			instB := Instance{ID: instanceBID, Name: "beta"}
			a := storetest.NewWithInstance(t, instA.ID)
			b := storetest.NewWithInstance(t, instB.ID)

			cards := make([]store.Card, 0, len(cases))
			slugs := make([]string, 0, len(cases))
			for i, c := range cases {
				cards = append(cards, store.Card{
					Type:       "note",
					Namespace:  c.namespace,
					Title:      fmt.Sprintf("Filter card %d", i),
					Summary:    "Summary.",
					AtomsJSON:  `[{"text":"atom"}]`,
					AtomsText:  "atom",
					Importance: 2,
					OccurredAt: time.Date(2026, 3, 1, i, 0, 0, 0, time.UTC),
				})
				slugs = append(slugs, c.project)
			}
			seeded := storetest.SeedCards(t, a, cards, slugs...)

			if _, err := Run(ctx, exchangeDeps(a, instA, syncDir)); err != nil {
				t.Fatalf("Run on A: %v", err)
			}
			deps := exchangeDeps(b, instB, syncDir)
			deps.Filter = tt.filter
			rep, err := Run(ctx, deps)
			if err != nil {
				t.Fatalf("Run on B: %v", err)
			}

			got := importedCards(t, b, instA.ID)
			if len(got) != len(tt.want) {
				t.Errorf("B has %d imported cards, want %d", len(got), len(tt.want))
			}
			for _, i := range tt.want {
				if _, ok := got[seeded[i].UID]; !ok {
					t.Errorf("card %d (%q/%q) is missing on B", i, cases[i].project, cases[i].namespace)
				}
			}
			if rep.Filtered != tt.wantFiltered {
				t.Errorf("Filtered = %d, want %d", rep.Filtered, tt.wantFiltered)
			}
			if rep.Import.Created != len(tt.want) {
				t.Errorf("import created = %d, want %d", rep.Import.Created, len(tt.want))
			}
			if len(rep.Warnings) != 0 {
				t.Errorf("warnings = %+v, want none", rep.Warnings)
			}
		})
	}
}

// TestImportFilterWidens runs the exchange on B with a narrow filter and then
// with a wider one. The cards that the first run dropped must arrive in the
// second run, and cards imported before stay (contracts/sync-config.md).
//
// @created-by T049
// @spec FR-014
func TestImportFilterWidens(t *testing.T) {
	cases := []struct{ project, namespace string }{
		{"a", "work"}, {"a", "personal"}, {"b", "work"}, {"b", "personal"}, {"", "work"},
	}
	tests := []struct {
		name        string
		first, next Filter
		wantFirst   int
		wantNext    int
		wantCreated int
	}{
		{"empty filter after a project", Filter{Projects: []string{"a"}}, Filter{}, 2, 5, 3},
		{"second project added", Filter{Projects: []string{"a"}}, Filter{Projects: []string{"a", "b"}}, 2, 4, 2},
		{"narrower filter keeps cards", Filter{}, Filter{Projects: []string{"a"}}, 5, 5, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			syncDir := t.TempDir()
			instA := Instance{ID: instanceAID, Name: "alpha"}
			instB := Instance{ID: instanceBID, Name: "beta"}
			a := storetest.NewWithInstance(t, instA.ID)
			b := storetest.NewWithInstance(t, instB.ID)
			cards := make([]store.Card, 0, len(cases))
			slugs := make([]string, 0, len(cases))
			for i, c := range cases {
				cards = append(cards, store.Card{
					Type: "note", Namespace: c.namespace, Title: fmt.Sprintf("Widen card %d", i),
					Summary: "Summary.", AtomsJSON: `[{"text":"atom"}]`, AtomsText: "atom", Importance: 2,
					OccurredAt: time.Date(2026, 3, 1, i, 0, 0, 0, time.UTC),
				})
				slugs = append(slugs, c.project)
			}
			storetest.SeedCards(t, a, cards, slugs...)
			if _, err := Run(ctx, exchangeDeps(a, instA, syncDir)); err != nil {
				t.Fatalf("Run on A: %v", err)
			}

			deps := exchangeDeps(b, instB, syncDir)
			deps.Filter = tt.first
			if _, err := Run(ctx, deps); err != nil {
				t.Fatalf("first Run on B: %v", err)
			}
			if got := len(importedCards(t, b, instA.ID)); got != tt.wantFirst {
				t.Fatalf("B has %d cards after the first run, want %d", got, tt.wantFirst)
			}

			deps.Filter = tt.next
			rep, err := Run(ctx, deps)
			if err != nil {
				t.Fatalf("second Run on B: %v", err)
			}
			if got := len(importedCards(t, b, instA.ID)); got != tt.wantNext {
				t.Errorf("B has %d cards after the filter change, want %d", got, tt.wantNext)
			}
			if rep.Import.Created != tt.wantCreated {
				t.Errorf("second run created %d cards, want %d", rep.Import.Created, tt.wantCreated)
			}

			// The same filter again reads nothing: the rows are in place.
			rep, err = Run(ctx, deps)
			if err != nil {
				t.Fatalf("third Run on B: %v", err)
			}
			if rep.Import.Created != 0 || rep.Import.Updated != 0 {
				t.Errorf("third run changed cards: %+v, want none", rep.Import)
			}
		})
	}
}

// seedProjectCards makes two cards of each project in slugs on s and returns
// the cards by project slug. The titles start with the prefix and the slug.
func seedProjectCards(t *testing.T, s *store.Store, prefix string, slugs []string) map[string][]store.Card {
	t.Helper()
	const perProject = 2
	var cards []store.Card
	var cardSlugs []string
	for i, slug := range slugs {
		for j := 0; j < perProject; j++ {
			cards = append(cards, store.Card{
				Type:       "note",
				Title:      fmt.Sprintf("%s %q card %d", prefix, slug, j),
				Summary:    "Summary.",
				AtomsJSON:  `[{"text":"atom"}]`,
				AtomsText:  "atom",
				Importance: 2,
				OccurredAt: time.Date(2026, 4, 1, i*perProject+j, 0, 0, 0, time.UTC),
			})
			cardSlugs = append(cardSlugs, slug)
		}
	}
	seeded := storetest.SeedCards(t, s, cards, cardSlugs...)
	out := map[string][]store.Card{}
	for i, c := range seeded {
		out[cardSlugs[i]] = append(out[cardSlugs[i]], c)
	}
	return out
}

// TestExportFilterReachesOtherInstance checks that the export filter of X
// decides what Y receives (US1 scenario 4): Y imports without a filter and
// gets only the cards of project a. The own export of Y is not filtered.
//
// @created-by T010
// @spec FR-001
func TestExportFilterReachesOtherInstance(t *testing.T) {
	ctx := t.Context()
	syncDir := t.TempDir()
	instX := Instance{ID: instanceAID, Name: "alpha"}
	instY := Instance{ID: instanceBID, Name: "beta"}
	x := storetest.NewWithInstance(t, instX.ID)
	y := storetest.NewWithInstance(t, instY.ID)
	slugs := []string{"a", "b", ""}
	cardsX := seedProjectCards(t, x, "X", slugs)
	cardsY := seedProjectCards(t, y, "Y", slugs)

	// X exports with the filter; Y runs the exchange with no filter of any kind.
	depsX := exchangeDeps(x, instX, syncDir)
	depsX.ExportFilter = ExportFilter{Projects: []string{"a"}}
	if _, err := Run(ctx, depsX); err != nil {
		t.Fatalf("Run on X: %v", err)
	}
	rep, err := Run(ctx, exchangeDeps(y, instY, syncDir))
	if err != nil {
		t.Fatalf("Run on Y: %v", err)
	}
	if len(rep.Warnings) != 0 {
		t.Errorf("Run on Y warnings = %+v, want none", rep.Warnings)
	}

	// Y has the X cards of project a, and no X card of project b or without a project.
	got := importedCards(t, y, instX.ID)
	for _, c := range cardsX["a"] {
		if _, ok := got[c.UID]; !ok {
			t.Errorf("Y misses the X card %q of project a", c.Title)
		}
	}
	for _, slug := range []string{"b", ""} {
		for _, c := range cardsX[slug] {
			if _, ok := got[c.UID]; ok {
				t.Errorf("Y has the X card %q of project %q, want it filtered out", c.Title, slug)
			}
		}
	}
	if len(got) != len(cardsX["a"]) {
		t.Errorf("Y has %d cards of origin X, want %d", len(got), len(cardsX["a"]))
	}

	// The own export of Y is not filtered: it holds the Y cards of every project.
	folderY := filepath.Join(syncDir, FolderName(instY))
	notesBySlug := map[string]int{}
	err = filepath.WalkDir(folderY, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".md" {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		note, perr := ParseCardNote(data, instY.ID)
		if perr != nil {
			return nil // not a card note
		}
		notesBySlug[note.ProjectSlug]++
		return nil
	})
	if err != nil {
		t.Fatalf("walk folder of Y: %v", err)
	}
	for _, slug := range slugs {
		if notesBySlug[slug] != len(cardsY[slug]) {
			t.Errorf("folder of Y has %d notes of project %q, want %d",
				notesBySlug[slug], slug, len(cardsY[slug]))
		}
	}
}
