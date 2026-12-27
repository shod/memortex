package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shod/memortex/internal/bundle"
	"github.com/shod/memortex/internal/carder"
	"github.com/shod/memortex/internal/search"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// profilesFixture is the bundle fixture with the rule runbooks/*.md -> runbook.
const profilesFixture = "../bundle/testdata/profiles-nopacks"

// profilesCopyFixture copies the fixture to a temp folder, so a test can change its files.
func profilesCopyFixture(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "bundle")
	if err := os.CopyFS(dst, os.DirFS(profilesFixture)); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	return dst
}

// startProfiles starts a profile runner on a fake clock and fires its first timer.
func startProfiles(t *testing.T, root string) (*fakeExportClock, *profileRunner) {
	t.Helper()
	clock := newFakeExportClock()
	r := newProfileRunner(clock, root, discardLog())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	return clock, r
}

// mdBatch is the context of a markdown segment with the item path rel.
func mdBatch(rel string) store.BatchContext {
	return store.BatchContext{SourceKind: markdownKind, ItemPath: rel}
}

// waitProfileVersion polls until the profile of bc has the wanted id and version.
func waitProfileVersion(t *testing.T, r *profileRunner, bc store.BatchContext, id string, version int) carder.Profile {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for {
		p := r.Profile(bc)
		if p.ID == id && p.Version == version {
			return p
		}
		if time.Now().After(deadline) {
			t.Fatalf("profile = %s v%d, want %s v%d", p.ID, p.Version, id, version)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestProfileForMarkdownRule checks that a markdown segment whose path matches a rule gets the
// catalog profile.
//
// @created-by T018
// @spec FR-010
func TestProfileForMarkdownRule(t *testing.T) {
	_, r := startProfiles(t, profilesCopyFixture(t))

	p := waitProfileVersion(t, r, mdBatch("runbooks/deploy.md"), "runbook", 1)
	if !slices.Equal(p.Types, []string{"howto", "note"}) {
		t.Errorf("Types = %v, want [howto note] (the order of the profile file)", p.Types)
	}
}

// TestProfileDefaultCases checks that everything that is not a matching markdown segment gets the
// default profile (FR-010).
//
// @created-by T018
// @spec FR-010
func TestProfileDefaultCases(t *testing.T) {
	clock, r := startProfiles(t, profilesCopyFixture(t))
	// Wait for the load: the matching path must give the runbook profile first.
	waitProfileVersion(t, r, mdBatch("runbooks/deploy.md"), "runbook", 1)
	_ = clock

	cases := []struct {
		name string
		bc   store.BatchContext
	}{
		{"markdown, no rule matches", mdBatch("notes/deploy.md")},
		{"claude-code session with a matching path", store.BatchContext{SourceKind: "claude-code", ItemPath: "runbooks/deploy.md"}},
		{"manual note with a matching path", store.BatchContext{SourceKind: "manual", ItemPath: "runbooks/deploy.md"}},
		{"markdown, empty path", mdBatch("")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, want := r.Profile(c.bc), carder.DefaultProfile()
			if got.ID != want.ID || got.Version != want.Version || got.Block != "" || !slices.Equal(got.Types, want.Types) {
				t.Fatalf("profile = %+v, want the default profile %+v", got, want)
			}
		})
	}
}

// TestProfileNoBundleIsDefault checks that a runner without a bundle gives the default profile.
//
// @created-by T018
// @spec FR-010
func TestProfileNoBundleIsDefault(t *testing.T) {
	_, r := startProfiles(t, "")

	got := r.Profile(mdBatch("runbooks/deploy.md"))
	if got.ID != "default" || got.Block != "" {
		t.Fatalf("profile = %+v, want the default profile", got)
	}
}

// TestProfileBlock checks the profile block against contracts/prompt-and-validation.md: the
// header, the instructions, and the allowed types with the base prompt descriptions.
//
// @created-by T018
// @spec FR-011
// @spec FR-012
func TestProfileBlock(t *testing.T) {
	_, r := startProfiles(t, profilesCopyFixture(t))
	p := waitProfileVersion(t, r, mdBatch("runbooks/deploy.md"), "runbook", 1)

	const header = "PROFILE runbook v1 (from the settings bundle; it adds rules to the text above):\n"
	if !strings.HasPrefix(p.Block, header) {
		t.Fatalf("Block does not start with the header %q:\n%s", header, p.Block)
	}
	if !strings.Contains(p.Block, "The record is a runbook. Make one card per procedure.") {
		t.Errorf("Block lacks the instructions:\n%s", p.Block)
	}

	const list = "\n\nALLOWED card_type VALUES (use only these):\n"
	_, allowed, ok := strings.Cut(p.Block, list)
	if !ok {
		t.Fatalf("Block lacks the list heading %q:\n%s", list, p.Block)
	}
	lines := strings.Split(strings.TrimSpace(allowed), "\n")
	wantStart := []string{
		"- howto - how to do something (a recipe, a command, a setting)",
		"- note - anything else that is useful",
	}
	if len(lines) != len(wantStart) {
		t.Fatalf("allowed list has %d lines, want %d:\n%s", len(lines), len(wantStart), allowed)
	}
	for i, want := range wantStart {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("allowed line %d = %q, want it to start with %q", i, lines[i], want)
		}
	}
}

// TestProfileReloadWithinInterval checks FR-030 and SC-006: a change of a profile file reaches the
// profile function within one scopeInterval, and the next change at once after Wake, with no restart.
//
// @created-by T018
// @spec FR-030
// @spec SC-006
func TestProfileReloadWithinInterval(t *testing.T) {
	root := profilesCopyFixture(t)
	clock, r := startProfiles(t, root)
	bc := mdBatch("runbooks/deploy.md")
	waitProfileVersion(t, r, bc, "runbook", 1)

	file := filepath.Join(root, "profiles", "runbook.yaml")
	write := func(version string) {
		t.Helper()
		text := "version: 1\nid: runbook\nprofile_version: " + version + "\n" +
			"instructions: |\n  The record is a runbook. Make one card per procedure.\ncard_types: [howto, note]\n"
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The next timer is pending. One interval later the new version is in use.
	waitTimers(t, clock, 1)
	write("2")
	clock.advance(scopeInterval)
	waitProfileVersion(t, r, bc, "runbook", 2)

	// A Wake applies a change without any time passing.
	write("3")
	r.Wake()
	waitProfileVersion(t, r, bc, "runbook", 3)
}

// TestProfileUnchangedSkipsParse checks that an unchanged fingerprint skips the parse, and that a
// changed file parses again.
//
// @created-by T018
// @spec FR-030
func TestProfileUnchangedSkipsParse(t *testing.T) {
	root := profilesCopyFixture(t)
	clock := newFakeExportClock()
	r := newProfileRunner(clock, root, discardLog())
	var mu sync.Mutex
	calls := 0
	r.load = func(path string) *bundle.Catalog {
		mu.Lock()
		calls++
		mu.Unlock()
		return bundle.LoadCatalog(path)
	}
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return calls
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	bc := mdBatch("runbooks/deploy.md")
	waitProfileVersion(t, r, bc, "runbook", 1)
	if got := count(); got != 1 {
		t.Fatalf("parser calls after the first cycle = %d, want 1", got)
	}

	// Two more cycles with unchanged files must not parse.
	for range 2 {
		waitTimers(t, clock, 1)
		clock.advance(scopeInterval)
	}
	r.Wake()
	time.Sleep(exportSettle)
	if got := count(); got != 1 {
		t.Fatalf("parser calls after unchanged cycles = %d, want 1", got)
	}

	// A change parses again.
	text := "version: 1\nid: runbook\nprofile_version: 2\ninstructions: |\n  The record is a runbook.\ncard_types: [howto]\n"
	if err := os.WriteFile(filepath.Join(root, "profiles", "runbook.yaml"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Wake()
	waitProfileVersion(t, r, bc, "runbook", 2)
	if got := count(); got != 2 {
		t.Fatalf("parser calls after a change = %d, want 2", got)
	}
}

// profileSpyProvider is the fake carder provider of the markdown tests. It also records the system
// prompt of each call.
type profileSpyProvider struct {
	*mdLifeProvider
	mu      sync.Mutex
	systems []string
}

// Call records the system prompt and answers like mdLifeProvider.
func (p *profileSpyProvider) Call(ctx context.Context, req carder.Request) (carder.Response, error) {
	p.mu.Lock()
	p.systems = append(p.systems, req.System)
	p.mu.Unlock()
	return p.mdLifeProvider.Call(ctx, req)
}

// TestProfileKeepsSegmentScope checks FR-014: a profile does not change the scope of a card. A team
// folder and a personal folder each hold a file that matches the same rule. Both are carded with
// the runbook profile, and each card has the scope of its segment.
//
// @created-by T018
// @spec FR-014
func TestProfileKeepsSegmentScope(t *testing.T) {
	st, base := openCollectorsStore(t)
	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}

	bundleDir := profilesCopyFixture(t)
	teamFolder, personalFolder := mdControlLongDir(t), mdLifeRoot(t)
	sources := "version: 1\nrepos:\n  - github.com/acme/team-kb\nfolders:\n  - " + folderTeamName + "\n"
	if err := os.WriteFile(filepath.Join(bundleDir, "sources.yaml"), []byte(sources), 0o644); err != nil {
		t.Fatal(err)
	}
	_, profiles := startProfiles(t, bundleDir)
	waitProfileVersion(t, profiles, mdBatch("runbooks/a.md"), "runbook", 1)

	prov := &profileSpyProvider{mdLifeProvider: &mdLifeProvider{}}
	env := &mdLifeEnv{
		st: st, clk: clk, prov: prov.mdLifeProvider,
		card:  carder.New(st, prov, carder.WithClock(clk), carder.WithProfile(profiles.Profile)),
		calls: func() int { return int(prov.calls.Load()) },
	}
	mdLifeWrite(t, teamFolder, "runbooks/a.md", "zqteam1")
	mdLifeWrite(t, personalFolder, "runbooks/a.md", "zqpersonal1")

	cfg := mdLifeConfig(t, map[string]string{"team": teamFolder, "mine": personalFolder})
	cfg.DataDir = base.DataDir
	rows := env.start(t, cfg)
	for _, name := range []string{"team", "mine"} {
		env.run(t, env.job(t, cfg, rows[name]))
	}
	env.drain(t)

	if got := env.calls(); got != 2 {
		t.Fatalf("LLM calls = %d, want 2 (one per file)", got)
	}
	prov.mu.Lock()
	for i, sys := range prov.systems {
		if !strings.Contains(sys, "PROFILE runbook v1") {
			t.Errorf("call %d did not use the runbook profile", i)
		}
	}
	prov.mu.Unlock()

	runner := newScopeRunner(newFakeExportClock(), st, bundleDir,
		map[string]string{folderTeamName: teamFolder}, discardLog())
	runner.recompute(t.Context())

	teamCard := mdControlCardID(t, cfg.DataDir, "zqteam1")
	personalCard := mdControlCardID(t, cfg.DataDir, "zqpersonal1")
	mdControlCheckTeam(t, cfg.DataDir, []int64{teamCard}, []int64{personalCard})
	rowsPersonal := controlSearch(t, cfg.DataDir, "personal", mdControlWord)
	if got := sortedScopeIDs(rowsPersonal); !slices.Equal(got, []int64{personalCard}) {
		t.Errorf("search --scope personal %q: card ids = %v, want [%d]", mdControlWord, got, personalCard)
	}
}

// profilesCustomFixture is the bundle fixture with the custom type incident and the profile
// incident-review. It has no rule for that profile: the tests add one.
const profilesCustomFixture = "../bundle/testdata/profiles-custom"

// profilesCustomBundle copies the custom fixture to a temp folder and adds the rule
// incidents/*.md -> incident-review.
func profilesCustomBundle(t *testing.T) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "bundle")
	if err := os.CopyFS(dst, os.DirFS(profilesCustomFixture)); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	rules := "version: 1\nrules:\n  - glob: \"incidents/*.md\"\n    profile: incident-review\n"
	if err := os.WriteFile(filepath.Join(dst, "profiles", "rules.yaml"), []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

// profileAnswerProvider is a carder provider that answers every call with a fixed text. It counts
// the calls.
type profileAnswerProvider struct {
	answer string
	calls  atomic.Int64
}

// Name returns the fake name.
func (*profileAnswerProvider) Name() string { return "fake" }

// Ready always reports a ready provider.
func (*profileAnswerProvider) Ready(context.Context) error { return nil }

// Call counts the call and returns the fixed answer.
func (p *profileAnswerProvider) Call(_ context.Context, req carder.Request) (carder.Response, error) {
	p.calls.Add(1)
	return carder.Response{Text: p.answer, Model: req.Model, TokensIn: 10, TokensOut: 10, CostUSD: 0.0001, CostReported: true}, nil
}

// profileCustomRun cards one markdown file incidents/a.md under the incident-review profile with
// the fixed LLM answer from the fixture file. It returns the provider and the search results for
// the word "incident" after the carder drained.
func profileCustomRun(t *testing.T, answerFile string) (*profileAnswerProvider, []search.Result) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "carder", "testdata", "profiles", answerFile))
	if err != nil {
		t.Fatalf("read answer: %v", err)
	}

	st, base := openCollectorsStore(t)
	clk := &mdLifeClock{now: time.Now().UTC().Truncate(time.Second)}
	_, profiles := startProfiles(t, profilesCustomBundle(t))
	waitProfileVersion(t, profiles, mdBatch("incidents/a.md"), "incident-review", 1)

	prov := &profileAnswerProvider{answer: string(raw)}
	env := &mdLifeEnv{
		st: st, clk: clk,
		card: carder.New(st, prov, carder.WithClock(clk), carder.WithProfile(profiles.Profile)),
		srch: search.New(st, search.WithClock(clk.Now)),
	}
	folder := mdLifeRoot(t)
	mdLifeWrite(t, folder, "incidents/a.md", "zqincident1")

	cfg := mdLifeConfig(t, map[string]string{"mine": folder})
	cfg.DataDir = base.DataDir
	rows := env.start(t, cfg)
	env.run(t, env.job(t, cfg, rows["mine"]))
	env.drain(t)

	return prov, env.find(t, "incident")
}

// TestProfileBlockListsCustomType checks FR-011 and FR-012 for a custom type: the block lists the
// type with the description from card-types/, and the built-in type with the base prompt text.
//
// @created-by T027
// @spec FR-011
// @spec FR-012
func TestProfileBlockListsCustomType(t *testing.T) {
	_, r := startProfiles(t, profilesCustomBundle(t))
	p := waitProfileVersion(t, r, mdBatch("incidents/a.md"), "incident-review", 1)

	_, allowed, ok := strings.Cut(p.Block, "\n\nALLOWED card_type VALUES (use only these):\n")
	if !ok {
		t.Fatalf("Block lacks the list heading:\n%s", p.Block)
	}
	lines := strings.Split(strings.TrimSpace(allowed), "\n")
	wantStart := []string{
		"- incident - A production incident with its cause, impact and fix.",
		"- note - anything else that is useful",
	}
	if len(lines) != len(wantStart) {
		t.Fatalf("allowed list has %d lines, want %d:\n%s", len(lines), len(wantStart), allowed)
	}
	for i, want := range wantStart {
		if !strings.HasPrefix(lines[i], want) {
			t.Errorf("allowed line %d = %q, want it to start with %q", i, lines[i], want)
		}
	}
}

// TestProfileCustomTypeCardIsSaved checks that a batch answer with the custom type of the profile
// saves a card of that type.
//
// @created-by T027
// @spec FR-011
func TestProfileCustomTypeCardIsSaved(t *testing.T) {
	prov, res := profileCustomRun(t, "custom.json")

	if got := prov.calls.Load(); got != 1 {
		t.Errorf("LLM calls = %d, want 1 (the answer is valid)", got)
	}
	if len(res) != 1 || res[0].Type != "incident" {
		t.Fatalf("cards = %+v, want one card of the type incident", res)
	}
}

// TestProfileUndeclaredTypeFollowsRetryRules checks that an answer with a type that no layer
// declares fails the validation: the carder retries once, then saves no card.
//
// @created-by T027
// @spec FR-011
func TestProfileUndeclaredTypeFollowsRetryRules(t *testing.T) {
	prov, res := profileCustomRun(t, "undeclared.json")

	if got := prov.calls.Load(); got != 2 {
		t.Errorf("LLM calls = %d, want 2 (the first answer and one retry)", got)
	}
	if len(res) != 0 {
		t.Errorf("cards = %+v, want none (the type outage is not allowed)", res)
	}
}

// profilesLogged is a profile runner on a fake clock with a JSON log sink.
//
// @created-by T041
type profilesLogged struct {
	r    *profileRunner
	logs *exportLogBuffer
}

// startProfilesLogged starts a profile runner that logs JSON into a buffer and fires its first
// timer. s, the store of the profile state, may be nil.
//
// @created-by T041
func startProfilesLogged(t *testing.T, root string, s *store.Store) profilesLogged {
	t.Helper()
	logs := &exportLogBuffer{}
	clock := newFakeExportClock()
	r := newProfileRunner(clock, root, slog.New(slog.NewJSONHandler(logs, nil)))
	r.st = s
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	return profilesLogged{r: r, logs: logs}
}

// waitProblems polls until the runner has logged at least n problems and returns the records.
//
// @created-by T041
func (p profilesLogged) waitProblems(t *testing.T, n int) []map[string]any {
	t.Helper()
	deadline := time.Now().Add(exportWait)
	for {
		recs := p.logs.records(t, "bundle profile problem")
		if len(recs) >= n {
			return recs
		}
		if time.Now().After(deadline) {
			t.Fatalf("logged problems = %d, want at least %d; log:\n%s", len(recs), n, p.logs.text())
		}
		time.Sleep(time.Millisecond)
	}
}

// profilesWrite writes the file rel (a slash path) of the bundle folder root.
//
// @created-by T041
func profilesWrite(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// profileYAML returns a profile file with the given id and card type list.
//
// @created-by T041
func profileYAML(id, types string) string {
	return "version: 1\nid: " + id + "\nprofile_version: 1\ninstructions: |\n  Instructions of " + id + ".\ncard_types: " + types + "\n"
}

// TestProfileBrokenFileStillGivesFunction checks FR-021: a bundle with a broken profile file
// still gives a working profile function. The broken profile is not used, the good one is, and
// the problem is logged with its file and position.
//
// @created-by T041
// @spec FR-021
func TestProfileBrokenFileStillGivesFunction(t *testing.T) {
	root := profilesCopyFixture(t)
	profilesWrite(t, root, "profiles/broken.yaml", "version: 1\nid: broken\nprofile_version: 1\ninstructions: x\ncard_types: [outage]\n")
	profilesWrite(t, root, "profiles/rules.yaml",
		"version: 1\nrules:\n  - glob: \"broken/*.md\"\n    profile: broken\n  - glob: \"runbooks/*.md\"\n    profile: runbook\n")
	p := startProfilesLogged(t, root, nil)

	waitProfileVersion(t, p.r, mdBatch("runbooks/deploy.md"), "runbook", 1)
	got := p.r.Profile(mdBatch("broken/a.md"))
	if got.ID != "default" || got.Block != "" {
		t.Fatalf("profile of the broken profile path = %+v, want the default profile", got)
	}
	var found bool
	for _, rec := range p.waitProblems(t, 1) {
		if rec["error"] == `card type "outage" is not declared` {
			found = true
			if rec["file"] != "profiles/broken.yaml" || rec["line"] != float64(5) {
				t.Errorf("problem position = %v:%v, want profiles/broken.yaml:5", rec["file"], rec["line"])
			}
			// T043: the log line has the contract form file:line:col: msg.
			text, _ := rec["problem"].(string)
			if !strings.HasPrefix(text, "profiles/broken.yaml:5:") ||
				!strings.HasSuffix(text, `: card type "outage" is not declared`) {
				t.Errorf("problem text = %q, want file:line:col: msg form", text)
			}
		}
	}
	if !found {
		t.Errorf("no problem for the undeclared type; log:\n%s", p.logs.text())
	}
}

// TestProfileDisabledRuleFallsThrough checks FR-021: a markdown path that matches the rule of a
// disabled profile gets the profile of the next matching rule, or the default profile when there
// is none. A warning names the skipped rule.
//
// @created-by T041
// @spec FR-021
func TestProfileDisabledRuleFallsThrough(t *testing.T) {
	root := profilesCopyFixture(t)
	profilesWrite(t, root, "profiles/broken.yaml", profileYAML("broken", "[outage]"))
	profilesWrite(t, root, "profiles/rules.yaml", "version: 1\nrules:\n"+
		"  - glob: \"runbooks/*.md\"\n    profile: broken\n"+
		"  - glob: \"runbooks/*.md\"\n    profile: runbook\n"+
		"  - glob: \"only-broken/*.md\"\n    profile: broken\n")
	p := startProfilesLogged(t, root, nil)

	waitProfileVersion(t, p.r, mdBatch("runbooks/deploy.md"), "runbook", 1)
	if got := p.r.Profile(mdBatch("only-broken/a.md")); got.ID != "default" {
		t.Errorf("profile of a path with only a disabled rule = %q, want default", got.ID)
	}

	var rules []map[string]any
	for _, rec := range p.waitProblems(t, 3) {
		if rec["error"] == `rule profile "broken" is not active` {
			rules = append(rules, rec)
		}
	}
	if len(rules) != 2 {
		t.Fatalf("rule warnings = %d, want 2 (one per rule); log:\n%s", len(rules), p.logs.text())
	}
	for i, wantLine := range []float64{3, 7} {
		if rules[i]["file"] != "profiles/rules.yaml" || rules[i]["line"] != wantLine {
			t.Errorf("rule warning %d at %v:%v, want profiles/rules.yaml:%v", i, rules[i]["file"], rules[i]["line"], wantLine)
		}
	}
}

// TestProfileBrokenFileKeepsScopeState checks FR-021 and the contract of 030: a broken profile
// file does not change the scope state. The scope runner gives the same input before and after
// the profile file breaks.
//
// @created-by T041
// @spec FR-021
func TestProfileBrokenFileKeepsScopeState(t *testing.T) {
	repo := makeGitRepo(t, "team", "git@github.com:Acme/KB.git")
	bundleDir := makeBundle(t, filepath.Join(t.TempDir(), "bundle"), "github.com/acme/*")
	profilesWrite(t, bundleDir, "profiles/runbook.yaml", profileYAML("runbook", "[howto]"))
	st := newFakeScopeStore(store.ScopeRepo{ID: 1, RootPath: repo, Scope: "personal", Reason: "no match"})
	_, runner, before := runScopeOnce(t, st, bundleDir, discardLog())
	if before.BundleState != "ok" {
		t.Fatalf("BundleState = %q, want ok", before.BundleState)
	}

	profilesWrite(t, bundleDir, "profiles/runbook.yaml", "version: 1\nid: runbook\nunknown_key: 1\n")
	profilesWrite(t, bundleDir, "profiles/other.yaml", "id: [unclosed\n")
	runner.Wake()
	after := waitScopeInput(t, st)

	if !reflect.DeepEqual(before, after) {
		t.Errorf("scope input changed after a profile file broke:\nbefore %+v\nafter  %+v", before, after)
	}
}

// TestProfileProblemsAreRedacted checks FR-022: a secret inside a problem message is redacted in
// the log and in the problems that the runner stores for status.
//
// @created-by T041
// @spec FR-022
func TestProfileProblemsAreRedacted(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, t.TempDir()+"/brain.sqlite", store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	root := profilesCopyFixture(t)
	profilesWrite(t, root, "profiles/leaky.yaml", profileYAML("leaky", "["+seededToken+"]"))
	p := startProfilesLogged(t, root, s)

	recs := p.waitProblems(t, 1)
	if strings.Contains(p.logs.text(), seededToken) {
		t.Errorf("the log holds the token:\n%s", p.logs.text())
	}
	if msg, _ := recs[0]["error"].(string); !strings.Contains(msg, "[REDACTED:") {
		t.Errorf("logged message has no [REDACTED:...] marker: %q", msg)
	}

	deadline := time.Now().Add(exportWait)
	for {
		st, err := s.ProfileState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.CheckedAt != nil {
			if len(st.Problems) == 0 {
				t.Fatal("no stored problem")
			}
			for _, pr := range st.Problems {
				if strings.Contains(pr.Message, seededToken) || !strings.Contains(pr.Message, "[REDACTED:") {
					t.Errorf("stored message = %q, want a redacted message", pr.Message)
				}
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the runner stored no state")
		}
		time.Sleep(time.Millisecond)
	}
}

// TestProfileBrokenBundleYAMLStillLoadsOwnFiles checks FR-021: a broken bundle.yaml (a pack list
// that cannot be read) still loads the profiles/ and card-types/ of the bundle itself.
//
// @created-by T041
// @spec FR-021
func TestProfileBrokenBundleYAMLStillLoadsOwnFiles(t *testing.T) {
	root := profilesCustomBundle(t)
	profilesWrite(t, root, "bundle.yaml", "version: 1\nid: [unclosed\npacks: {\n")
	_, r := startProfiles(t, root)

	p := waitProfileVersion(t, r, mdBatch("incidents/a.md"), "incident-review", 1)
	if !strings.Contains(p.Block, "- incident - A production incident with its cause, impact and fix.") {
		t.Errorf("Block lacks the type of card-types/ of the bundle:\n%s", p.Block)
	}
}
