package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// startProfilesWithStore is startProfiles for a runner that also writes its state to s.
//
// @created-by T023
func startProfilesWithStore(t *testing.T, root string, s *store.Store) (*fakeExportClock, *profileRunner) {
	t.Helper()
	clock := newFakeExportClock()
	r := newProfileRunner(clock, root, discardLog())
	r.st = s
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	waitTimers(t, clock, 1)
	clock.advance(scopeFirstDelay)
	return clock, r
}

// contractProfileRows are the three profiles of contracts/status-output.md.
var contractProfileRows = []store.ProfileRow{
	{ID: "default", Version: 1, ContentHash: "h1", Layer: "builtin", State: "active"},
	{ID: "meeting-notes", Version: 3, ContentHash: "h2", Layer: "bundle", State: "active"},
	{ID: "runbook", Version: 1, ContentHash: "h3", Layer: "pack:base", State: "disabled"},
}

// seedProfilesState seeds the status store of cfg, applies in to the profile state and sets the
// drift flag of the profiles in drifted (phase 5 owns the real drift count).
//
// @created-by T023
// @spec FR-017
func seedProfilesState(t *testing.T, cfg config.Config, in store.ProfilesInput, drifted ...string) {
	t.Helper()
	seedStatusStore(t, cfg)
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if err := s.ApplyProfiles(ctx, in); err != nil {
		t.Fatalf("ApplyProfiles: %v", err)
	}
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	for _, id := range drifted {
		if _, err := db.ExecContext(ctx, `UPDATE prompt_profiles SET drift = 1 WHERE id = ?`, id); err != nil {
			t.Fatalf("set drift of %s: %v", id, err)
		}
	}
}

// profilesBlock returns the "profiles:" line of the status text (spaces collapsed) and the
// detail lines that follow it: the indented profile lines and the "! profile error" lines.
//
// @created-by T023
func profilesBlock(text string) (head string, details []string) {
	in := false
	for l := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(l, "profiles:"):
			head, in = collapse(l), true
		case in && (strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "! profile error")):
			details = append(details, l)
		default:
			in = false
		}
	}
	return head, details
}

// TestStatusProfilesTextContract checks the status text against contracts/status-output.md: the
// summary line, one line per profile sorted by id (drift and disabled marks), and the problem line.
//
// @created-by T023
// @spec FR-017
func TestStatusProfilesTextContract(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	seedProfilesState(t, cfg, store.ProfilesInput{
		BundleState: "ok", Rows: contractProfileRows,
		Problems: []store.ProfileProblem{{File: "packs/base/profiles/runbook.yaml", Line: 7, Column: 3, Message: `card type "outage" is not declared`}},
	}, "meeting-notes")

	head, details := profilesBlock(statusText(t, cfg))
	if want := "profiles: 3 (2 active, 1 disabled) · packs: none · custom types: 0"; head != want {
		t.Errorf("profiles line = %q, want %q", head, want)
	}
	want := []string{
		"  default        v1  builtin",
		"  meeting-notes  v3  bundle     ! content changed, profile_version is the same",
		"  runbook        v1  pack:base  disabled",
		`! profile error: packs/base/profiles/runbook.yaml:7:3: card type "outage" is not declared`,
	}
	if !slices.Equal(details, want) {
		t.Errorf("detail lines =\n%q\nwant\n%q", details, want)
	}
}

// TestStatusProfilesJSONContract checks the profiles object of `status --json` and of GET /status.
//
// @created-by T023
// @spec FR-017
func TestStatusProfilesJSONContract(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	seedProfilesState(t, cfg, store.ProfilesInput{
		BundleState: "ok", Rows: contractProfileRows,
		Problems: []store.ProfileProblem{{File: "runbook.yaml", Line: 7, Column: 3, Message: "bad"}},
	}, "meeting-notes")

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	cli := reportJSON(t, r)

	src := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var api map[string]any
	if err := json.Unmarshal(body, &api); err != nil {
		t.Fatal(err)
	}

	for name, raw := range map[string]map[string]any{"status --json": cli, "GET /status": api} {
		p, ok := raw["profiles"].(map[string]any)
		if !ok {
			t.Errorf("%s: profiles block missing: %v", name, raw["profiles"])
			continue
		}
		if packs, ok := p["packs"].([]any); !ok || len(packs) != 0 {
			t.Errorf("%s: packs = %#v, want an empty array", name, p["packs"])
		}
		if p["custom_types"] != float64(0) || p["requeued_total"] != float64(0) {
			t.Errorf("%s: custom_types/requeued_total = %v/%v, want 0/0", name, p["custom_types"], p["requeued_total"])
		}
		if _, ok := p["checked_at"].(string); !ok {
			t.Errorf("%s: checked_at = %#v, want a time string", name, p["checked_at"])
		}
		items, ok := p["items"].([]any)
		if !ok || len(items) != 3 {
			t.Errorf("%s: items = %#v, want 3 objects", name, p["items"])
			continue
		}
		second, _ := items[1].(map[string]any)
		if second["id"] != "meeting-notes" || second["version"] != float64(3) || second["layer"] != "bundle" ||
			second["state"] != "active" || second["drift"] != true {
			t.Errorf("%s: items[1] = %v", name, second)
		}
		if first, _ := items[0].(map[string]any); first["drift"] != false {
			t.Errorf("%s: items[0].drift = %v, want false", name, first["drift"])
		}
		problems, ok := p["problems"].([]any)
		if !ok || len(problems) != 1 {
			t.Fatalf("%s: problems = %#v, want 1 object", name, p["problems"])
		}
		if pr, _ := problems[0].(map[string]any); pr["file"] != "runbook.yaml" || pr["line"] != float64(7) || pr["column"] != float64(3) || pr["message"] != "bad" {
			t.Errorf("%s: problems[0] = %v", name, problems[0])
		}
	}
}

// TestStatusProfilesAbsentWithoutBundle checks SC-9: with no bundle path the status text, the
// JSON and GET /status have no profiles line and no profiles block, even when the store has
// profile rows.
//
// @created-by T023
// @spec FR-017
func TestStatusProfilesAbsentWithoutBundle(t *testing.T) {
	cfg := statusConfig(t)
	seedProfilesState(t, cfg, store.ProfilesInput{BundleState: "ok", Rows: contractProfileRows})

	text := statusText(t, cfg)
	if strings.Contains(text, "profiles:") || strings.Contains(text, "profile error") {
		t.Errorf("status text has profile lines with no bundle:\n%s", text)
	}
	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := reportJSON(t, r)["profiles"]; has {
		t.Error("status --json has a profiles key with no bundle")
	}
	st, err := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Profiles != nil {
		t.Errorf("GET /status Profiles = %+v, want nil with no bundle", st.Profiles)
	}
}

// TestStatusProfilesBeforeFirstLoad checks that a bundle path with no stored load yet shows an
// empty block, not an error.
//
// @created-by T023
// @spec FR-017
func TestStatusProfilesBeforeFirstLoad(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	seedStatusStore(t, cfg)

	head, details := profilesBlock(statusText(t, cfg))
	if want := "profiles: 0 (0 active, 0 disabled) · packs: none · custom types: 0"; head != want {
		t.Errorf("profiles line = %q, want %q", head, want)
	}
	if len(details) != 0 {
		t.Errorf("detail lines = %q, want none", details)
	}
}

// TestStatusProfilesRedacted checks that a token in a profile problem never reaches the status
// text, the JSON or GET /status.
//
// @created-by T023
// @spec FR-017
func TestStatusProfilesRedacted(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	seedProfilesState(t, cfg, store.ProfilesInput{
		BundleState: "ok", Rows: contractProfileRows[:1],
		Problems: []store.ProfileProblem{{File: "runbook.yaml", Line: 2, Column: 1, Message: "bad value " + seededToken}},
	})

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatal(err)
	}
	st, err := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	api, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	bodies := map[string]string{"status text": statusText(t, cfg), "status --json": reportJSONString(t, r), "GET /status": string(api)}
	for name, body := range bodies {
		if strings.Contains(body, seededToken) {
			t.Errorf("%s holds the token: %s", name, body)
		}
		if !strings.Contains(body, "[REDACTED:") {
			t.Errorf("%s has no [REDACTED:...] marker: %s", name, body)
		}
	}
}

// TestProfileRunnerWritesState checks that the profile runner writes the prompt_profiles rows and
// the state row after a parse, so status can read them.
//
// @created-by T023
// @spec FR-017
func TestProfileRunnerWritesState(t *testing.T) {
	ctx := t.Context()
	s, err := store.Open(ctx, t.TempDir()+"/brain.sqlite", store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	_, r := startProfilesWithStore(t, profilesCopyFixture(t), s)
	waitProfileVersion(t, r, mdBatch("runbooks/deploy.md"), "runbook", 1)

	deadline := time.Now().Add(exportWait)
	for {
		st, err := s.ProfileState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.BundleState == "ok" && st.CheckedAt != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("state = %+v, want bundle_state ok", st)
		}
		time.Sleep(time.Millisecond)
	}
	rows, err := s.ListProfiles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if !slices.Equal(ids, []string{"default", "runbook"}) {
		t.Errorf("profile ids = %v, want [default runbook]", ids)
	}
	for _, row := range rows {
		if row.ID == "runbook" && (row.Layer != "bundle" || row.State != "active" || row.Version != 1 || row.ContentHash == "") {
			t.Errorf("runbook row = %+v", row)
		}
	}
}

// profilesLayersFixture is the bundle fixture with the pack "base" (one custom card type and two
// profiles) and a bundle layer (one custom card type, a profile that overrides the pack one).
const profilesLayersFixture = "../bundle/testdata/profiles-valid"

// loadLayeredProfilesState runs a profile runner on a copy of profilesLayersFixture against the
// status store of cfg and waits until the runner has written the profile state. The status
// command then reads that state through the same path as in production: the store.
//
// @created-by T035
// @spec FR-023
func loadLayeredProfilesState(t *testing.T, cfg config.Config) {
	t.Helper()
	seedStatusStore(t, cfg)
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	root := filepath.Join(t.TempDir(), "bundle")
	if err := os.CopyFS(root, os.DirFS(profilesLayersFixture)); err != nil {
		t.Fatalf("copy fixture: %v", err)
	}
	startProfilesWithStore(t, root, s)

	deadline := time.Now().Add(exportWait)
	for {
		st, err := s.ProfileState(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.CheckedAt != nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("profile state = %+v, want a stored load", st)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestStatusProfilesLayerLines checks that the text status prints one line per profile sorted by
// id, with its version and layer (builtin, pack:<id>, bundle), and the head line with the real
// pack list and the custom type count of the loaded bundle.
//
// @created-by T035
// @spec FR-023
func TestStatusProfilesLayerLines(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	loadLayeredProfilesState(t, cfg)

	head, details := profilesBlock(statusText(t, cfg))
	if want := "profiles: 3 (3 active, 0 disabled) · packs: base · custom types: 2"; head != want {
		t.Errorf("profiles line = %q, want %q", head, want)
	}
	want := []string{
		"  default        v1  builtin",
		"  meeting-notes  v3  bundle",
		"  runbook        v1  pack:base",
	}
	if !slices.Equal(details, want) {
		t.Errorf("detail lines =\n%q\nwant\n%q", details, want)
	}
}

// TestStatusProfilesPacksJSON checks that GET /status carries the pack list and the custom type
// count of the loaded bundle, not an empty list and 0.
//
// @created-by T035
// @spec FR-023
func TestStatusProfilesPacksJSON(t *testing.T) {
	cfg := statusConfig(t)
	cfg.BundlePath = "bundle"
	loadLayeredProfilesState(t, cfg)

	st, err := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Profiles == nil {
		t.Fatal("GET /status Profiles = nil, want the block")
	}
	if !slices.Equal(st.Profiles.Packs, []string{"base"}) {
		t.Errorf("Packs = %v, want [base]", st.Profiles.Packs)
	}
	if st.Profiles.CustomTypes != 2 {
		t.Errorf("CustomTypes = %d, want 2 (incident of the bundle, postmortem of the pack)", st.Profiles.CustomTypes)
	}
}
