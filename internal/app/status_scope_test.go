package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
	"github.com/shod/memortex/pkg/apiproto"
)

// scopeLine returns the "Scope:" line of the status text and all lines that
// start with "!" (problem lines).
//
// @created-by T027
// @spec FR-025
func scopeLine(text string) (line string, problems []string) {
	for l := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(l, "Scope:"):
			line = l
		case strings.HasPrefix(strings.TrimSpace(l), "!"):
			problems = append(problems, l)
		}
	}
	return line, problems
}

// requireNoBundleScope checks the scope block of a status answer that has no bundle:
// the state is "none", problems is an empty array and the personal count is 1
// (seedStatusStore creates one card).
//
// @created-by T027
// @spec FR-025
func requireNoBundleScope(t *testing.T, raw map[string]any) {
	t.Helper()
	scope, ok := raw["scope"].(map[string]any)
	if !ok {
		t.Fatalf("scope block missing or not an object: %v", raw["scope"])
	}
	if got := scope["bundle_state"]; got != "none" {
		t.Errorf("bundle_state = %v, want none", got)
	}
	problems, ok := scope["problems"].([]any)
	if !ok {
		t.Errorf("problems = %#v, want an empty array (not null)", scope["problems"])
	} else if len(problems) != 0 {
		t.Errorf("problems = %v, want empty", problems)
	}
	cards, ok := scope["cards"].(map[string]any)
	if !ok {
		t.Fatalf("cards = %#v, want an object", scope["cards"])
	}
	if got := cards["personal"]; got != float64(1) {
		t.Errorf("cards.personal = %v, want 1", got)
	}
	if got := cards["team"]; got != float64(0) {
		t.Errorf("cards.team = %v, want 0", got)
	}
}

// TestStatusScopeTextNoBundle checks the status text with no bundle: one
// "Scope:" line and no "!" line.
//
// @created-by T027
// @spec FR-025
func TestStatusScopeTextNoBundle(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	line, problems := scopeLine(statusText(t, cfg))
	// The key column is as wide as the longest key (TestStatusReportWriteTextAligned),
	// so compare the line with its spaces collapsed.
	line = strings.Join(strings.Fields(line), " ")
	if want := "Scope: no bundle · personal 1"; line != want {
		t.Errorf("scope line = %q, want %q", line, want)
	}
	if len(problems) != 0 {
		t.Errorf("problem lines = %q, want none", problems)
	}
}

// TestStatusScopeJSONNoBundle checks the scope object of `status --json` with no bundle.
//
// @created-by T027
// @spec FR-025
func TestStatusScopeJSONNoBundle(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	requireNoBundleScope(t, reportJSON(t, r))
}

// TestStatusScopeAPINoBundle checks the scope block of GET /status with no bundle.
//
// @created-by T027
// @spec FR-025
func TestStatusScopeAPINoBundle(t *testing.T) {
	src := infoSource(t, false)
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Scope == nil {
		t.Fatal("Scope is nil, want the scope block")
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	requireNoBundleScope(t, raw)
}

// seedBundleScope seeds the status store of cfg (one personal card), applies in to the
// scope state and, when teamCards is above 0, adds that many team cards. It returns the
// stored scope state.
//
// @created-by T031
// @spec FR-025
func seedBundleScope(t *testing.T, cfg config.Config, in store.ScopeInput, teamCards int) store.ScopeStatus {
	t.Helper()
	seedStatusStore(t, cfg)
	ctx := t.Context()
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.ApplyScope(ctx, in); err != nil {
		t.Fatalf("ApplyScope: %v", err)
	}
	if teamCards > 0 {
		cards := make([]store.Card, teamCards)
		for i := range cards {
			cards[i] = store.Card{Type: "note", Title: "team", Summary: "s", Importance: 2}
		}
		seeded := storetest.SeedCards(t, s, cards)
		db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
		if err != nil {
			t.Fatalf("open raw db: %v", err)
		}
		defer func() { _ = db.Close() }()
		for _, c := range seeded {
			if _, err := db.ExecContext(ctx, `UPDATE cards SET scope = 'team' WHERE id = ?`, c.ID); err != nil {
				t.Fatalf("set scope of card %d: %v", c.ID, err)
			}
		}
	}
	st, err := s.ScopeState(ctx)
	if err != nil {
		t.Fatalf("ScopeState: %v", err)
	}
	return st
}

// scopeProblems builds n problems at sources.yaml:<i+2>:5 with the message "<msg> <i>".
//
// @created-by T031
func scopeProblems(n int, msg string) []store.ScopeProblem {
	out := make([]store.ScopeProblem, n)
	for i := range out {
		out[i] = store.ScopeProblem{File: "sources.yaml", Line: i + 3, Column: 5, Message: fmt.Sprintf("%s %d", msg, i+1)}
	}
	return out
}

// collapse joins the fields of s with single spaces (the status key column is padded).
//
// @created-by T031
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// requireScopeText checks the "Scope:" line and the "!" lines of the status text.
//
// @created-by T031
// @spec FR-025
func requireScopeText(t *testing.T, text, wantLine string, wantProblems []string) {
	t.Helper()
	line, problems := scopeLine(text)
	if got := collapse(line); got != wantLine {
		t.Errorf("scope line = %q, want %q", got, wantLine)
	}
	got := make([]string, len(problems))
	for i, p := range problems {
		got[i] = collapse(p)
	}
	if !slices.Equal(got, wantProblems) {
		t.Errorf("problem lines = %q, want %q", got, wantProblems)
	}
}

// TestStatusScopeTextInvalid checks the status text of an invalid bundle
// (contracts/cli-status-search.md): "bundle INVALID", no good read yet, and one "!" line.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTextInvalid(t *testing.T) {
	cfg := statusConfig(t)
	seedBundleScope(t, cfg, store.ScopeInput{
		BundleState: "invalid",
		BundlePath:  "bundle",
		Message:     "bundle is invalid",
		Problems:    []store.ScopeProblem{{File: "sources.yaml", Line: 3, Column: 1, Message: "unknown field \"color\""}},
	}, 0)

	requireScopeText(t, statusText(t, cfg),
		"Scope: bundle INVALID · team 0 · personal 1 · last good read never",
		[]string{`! bundle error: sources.yaml:3:1: unknown field "color"`})
}

// TestStatusScopeTextWarnings checks the status text of a valid bundle with warnings:
// the bundle id, the plural "3 warnings" and one "!" line per problem in order.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTextWarnings(t *testing.T) {
	cfg := statusConfig(t)
	st := seedBundleScope(t, cfg, store.ScopeInput{
		BundleState: "ok", BundleID: "test-team", BundlePath: "bundle",
		Problems: scopeProblems(3, "pattern is too wide"),
	}, 2)
	if st.LastOKReadAt == nil {
		t.Fatal("LastOKReadAt is nil after an ok read")
	}

	requireScopeText(t, statusText(t, cfg),
		"Scope: bundle test-team ok, 3 warnings · team 2 · personal 1 · read "+st.LastOKReadAt.UTC().Format("2006-01-02 15:04"),
		[]string{
			"! bundle error: sources.yaml:3:5: pattern is too wide 1",
			"! bundle error: sources.yaml:4:5: pattern is too wide 2",
			"! bundle error: sources.yaml:5:5: pattern is too wide 3",
		})
}

// TestStatusScopeTextOneWarning checks the singular "1 warning".
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTextOneWarning(t *testing.T) {
	cfg := statusConfig(t)
	st := seedBundleScope(t, cfg, store.ScopeInput{
		BundleState: "ok", BundleID: "acme-team", BundlePath: "bundle",
		Problems: scopeProblems(1, "pattern is too wide"),
	}, 0)
	if st.LastOKReadAt == nil {
		t.Fatal("LastOKReadAt is nil after an ok read")
	}

	requireScopeText(t, statusText(t, cfg),
		"Scope: bundle acme-team ok, 1 warning · team 0 · personal 1 · read "+st.LastOKReadAt.UTC().Format("2006-01-02 15:04"),
		[]string{"! bundle error: sources.yaml:3:5: pattern is too wide 1"})
}

// TestStatusScopeTextOKNoWarnings checks that a clean valid bundle shows its id, no
// warning count and no "!" line.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTextOKNoWarnings(t *testing.T) {
	cfg := statusConfig(t)
	st := seedBundleScope(t, cfg, store.ScopeInput{BundleState: "ok", BundleID: "acme-team", BundlePath: "bundle"}, 0)
	if st.LastOKReadAt == nil {
		t.Fatal("LastOKReadAt is nil after an ok read")
	}

	requireScopeText(t, statusText(t, cfg),
		"Scope: bundle acme-team ok · team 0 · personal 1 · read "+st.LastOKReadAt.UTC().Format("2006-01-02 15:04"),
		[]string{})
}

// seededToken is a GitHub token that the redactor masks. It is built at run
// time, so the source holds no token literal for the secrets scanner.
var seededToken = "ghp_" + strings.Repeat("A1b2", 9)

// seedTokenScope seeds an invalid bundle whose problem message holds seededToken.
//
// @created-by T031
func seedTokenScope(t *testing.T, cfg config.Config) {
	t.Helper()
	seedBundleScope(t, cfg, store.ScopeInput{
		BundleState: "invalid", BundlePath: "bundle",
		Problems: []store.ScopeProblem{{File: "sources.yaml", Line: 3, Column: 1, Message: "bad value " + seededToken}},
	}, 0)
}

// TestStatusScopeTokenMaskedText checks that a token in a problem message never
// reaches the status text and that the mask marker appears instead.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTokenMaskedText(t *testing.T) {
	cfg := statusConfig(t)
	seedTokenScope(t, cfg)

	text := statusText(t, cfg)
	if strings.Contains(text, seededToken) {
		t.Errorf("status text holds the token:\n%s", text)
	}
	_, problems := scopeLine(text)
	if len(problems) != 1 || !strings.Contains(problems[0], "[REDACTED:") {
		t.Errorf("problem lines = %q, want one line with a [REDACTED:...] marker", problems)
	}
}

// TestStatusScopeTokenMaskedJSON checks the same for `status --json` and GET /status.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeTokenMaskedJSON(t *testing.T) {
	cfg := statusConfig(t)
	seedTokenScope(t, cfg)

	r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
	if err != nil {
		t.Fatalf("BuildStatus: %v", err)
	}
	cli := reportJSONString(t, r)

	src := statusSource{cfg: cfg, addr: "127.0.0.1:1", started: time.Now()}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	api, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"status --json": cli, "GET /status": string(api)} {
		if strings.Contains(body, seededToken) {
			t.Errorf("%s holds the token: %s", name, body)
		}
		if !strings.Contains(body, "[REDACTED:") {
			t.Errorf("%s has no [REDACTED:...] marker: %s", name, body)
		}
	}
}

// TestStatusScopeJSONProblems checks the problems array and the bundle id of
// `status --json`: one object per problem, bundle_id for ok and none for invalid.
//
// @created-by T031
// @spec FR-025
func TestStatusScopeJSONProblems(t *testing.T) {
	tests := []struct {
		name    string
		in      store.ScopeInput
		wantID  string
		wantLen int
	}{
		{"ok with warnings", store.ScopeInput{
			BundleState: "ok", BundleID: "test-team", BundlePath: "bundle", Problems: scopeProblems(3, "too wide"),
		}, "test-team", 3},
		{"invalid", store.ScopeInput{
			BundleState: "invalid", BundlePath: "bundle", Problems: scopeProblems(1, "broken"),
		}, "", 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := statusConfig(t)
			seedBundleScope(t, cfg, tc.in, 0)
			r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
			if err != nil {
				t.Fatalf("BuildStatus: %v", err)
			}
			scope, ok := reportJSON(t, r)["scope"].(map[string]any)
			if !ok {
				t.Fatal("scope block missing")
			}
			id, has := scope["bundle_id"]
			if tc.wantID == "" && has && id != "" {
				t.Errorf("bundle_id = %v, want absent for an invalid bundle", id)
			}
			if tc.wantID != "" && id != tc.wantID {
				t.Errorf("bundle_id = %v, want %q", id, tc.wantID)
			}
			problems, ok := scope["problems"].([]any)
			if !ok || len(problems) != tc.wantLen {
				t.Fatalf("problems = %#v, want %d objects", scope["problems"], tc.wantLen)
			}
			first, ok := problems[0].(map[string]any)
			if !ok {
				t.Fatalf("problems[0] = %#v, want an object", problems[0])
			}
			if first["file"] != "sources.yaml" || first["line"] != float64(3) || first["column"] != float64(tc.in.Problems[0].Column) {
				t.Errorf("problems[0] = %v, want file sources.yaml, line 3, column %d", first, tc.in.Problems[0].Column)
			}
			if first["message"] != tc.in.Problems[0].Message {
				t.Errorf("problems[0].message = %v, want %q", first["message"], tc.in.Problems[0].Message)
			}
		})
	}
}

// seedScopeDeletions writes scope_deletions rows into the status store of cfg. A row is
// written at each of the given ages before now; the store clock is fixed for each write.
//
// @created-by T041
// @spec FR-033
func seedScopeDeletions(t *testing.T, cfg config.Config, now time.Time, ages ...time.Duration) {
	t.Helper()
	ctx := t.Context()
	at := now
	s, err := store.Open(ctx, config.StorePath(cfg.DataDir), store.ReadWrite,
		storetest.WithInstance(), store.WithClock(func() time.Time { return at }))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	for i, age := range ages {
		at = now.Add(-age)
		p := store.PurgedSource{Kind: "repo", Key: fmt.Sprintf("example.test/org/repo%d", i), Reason: "no match", Items: 2, Cards: 1}
		if err := s.RecordScopeDeletion(ctx, p); err != nil {
			t.Fatalf("RecordScopeDeletion: %v", err)
		}
	}
}

// countItemsByScope counts the rows of the items table per scope with raw SQL, so the
// expected numbers do not depend on the store code under test.
//
// @created-by T041
// @spec FR-031
func countItemsByScope(t *testing.T, cfg config.Config) (personal, team int) {
	t.Helper()
	db, err := sql.Open("sqlite", rawStoreDSN(config.StorePath(cfg.DataDir)))
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = db.Close() }()
	err = db.QueryRowContext(t.Context(),
		`SELECT COALESCE(SUM(scope = 'personal'), 0), COALESCE(SUM(scope = 'team'), 0) FROM items`).
		Scan(&personal, &team)
	if err != nil {
		t.Fatalf("count items: %v", err)
	}
	return personal, team
}

// requireScopeModeAndItems checks scope.mode and scope.items of a status JSON object.
//
// @created-by T041
// @spec FR-031
func requireScopeModeAndItems(t *testing.T, raw map[string]any, wantMode string, wantPersonal, wantTeam int) {
	t.Helper()
	scope, ok := raw["scope"].(map[string]any)
	if !ok {
		t.Fatalf("scope block missing or not an object: %v", raw["scope"])
	}
	if got := scope["mode"]; got != wantMode {
		t.Errorf("scope.mode = %v, want %q", got, wantMode)
	}
	items, ok := scope["items"].(map[string]any)
	if !ok {
		t.Fatalf("scope.items = %#v, want an object", scope["items"])
	}
	if got := items["personal"]; got != float64(wantPersonal) {
		t.Errorf("scope.items.personal = %v, want %d", got, wantPersonal)
	}
	if got := items["team"]; got != float64(wantTeam) {
		t.Errorf("scope.items.team = %v, want %d", got, wantTeam)
	}
}

// TestStatusScopeModeItemsJSON checks scope.mode and scope.items of `status --json` in
// normal mode (the default) and in team-only mode.
//
// @created-by T041
// @spec FR-031
func TestStatusScopeModeItemsJSON(t *testing.T) {
	for _, tc := range []struct{ name, mode, want string }{
		{"default", "", "normal"},
		{"normal", "normal", "normal"},
		{"team-only", "team-only", "team-only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := statusConfig(t)
			cfg.InstanceMode = tc.mode
			seedStatusStore(t, cfg)
			personal, team := countItemsByScope(t, cfg)
			if personal+team == 0 {
				t.Fatal("the seed has no items; the test needs at least one")
			}

			r, err := BuildStatus(t.Context(), cfg, fakeProbe{held: false}, testAutostart)
			if err != nil {
				t.Fatalf("BuildStatus: %v", err)
			}
			requireScopeModeAndItems(t, reportJSON(t, r), tc.want, personal, team)
		})
	}
}

// TestStatusScopeModeItemsAPI checks scope.mode and scope.items of GET /status.
//
// @created-by T041
// @spec FR-031
func TestStatusScopeModeItemsAPI(t *testing.T) {
	src := infoSource(t, false)
	src.cfg.InstanceMode = "team-only"
	personal, team := countItemsByScope(t, src.cfg)
	if personal+team == 0 {
		t.Fatal("the seed has no items; the test needs at least one")
	}
	st, err := src.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.Scope == nil {
		t.Fatal("Scope is nil, want the scope block")
	}
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	requireScopeModeAndItems(t, raw, "team-only", personal, team)
}

// TestStatusScopeTextTeamOnlyDeletions checks that the status text in team-only mode shows
// "mode: team-only" and the number of scope_deletions rows of the last 7 days. Rows older
// than 7 days are not counted.
//
// @created-by T041
// @spec FR-033
func TestStatusScopeTextTeamOnlyDeletions(t *testing.T) {
	cfg := statusConfig(t)
	cfg.InstanceMode = "team-only"
	seedStatusStore(t, cfg)
	const day = 24 * time.Hour
	// Two rows inside the window, two outside it. The clock is the real one, because the
	// status build reads the window from the current time.
	seedScopeDeletions(t, cfg, time.Now().UTC(), 1*day, 6*day, 8*day, 30*day)

	line := collapse(firstScopeLine(t, statusText(t, cfg)))
	if !strings.Contains(line, "mode: team-only") {
		t.Errorf("scope line = %q, want it to contain %q", line, "mode: team-only")
	}
	if !regexp.MustCompile(`scope_deletions\D+2\b`).MatchString(line) {
		t.Errorf("scope line = %q, want scope_deletions with the count 2 (last 7 days)", line)
	}
}

// TestStatusScopeTextNormalNoModeNoDeletions checks that normal mode shows neither the mode
// nor the scope_deletions count, even when the table has rows.
//
// @created-by T041
// @spec FR-033
func TestStatusScopeTextNormalNoModeNoDeletions(t *testing.T) {
	cfg := statusConfig(t)
	seedStatusStore(t, cfg)
	seedScopeDeletions(t, cfg, time.Now().UTC(), 24*time.Hour)

	line := collapse(firstScopeLine(t, statusText(t, cfg)))
	if strings.Contains(line, "mode:") || strings.Contains(line, "scope_deletions") {
		t.Errorf("scope line = %q, want no mode and no scope_deletions in normal mode", line)
	}
}

// firstScopeLine returns the "Scope:" line of the status text or fails the test.
//
// @created-by T041
func firstScopeLine(t *testing.T, text string) string {
	t.Helper()
	line, _ := scopeLine(text)
	if line == "" {
		t.Fatalf("no Scope line in the status text:\n%s", text)
	}
	return line
}

// TestStatusSourceScopeBrokenAllowlist is the app-level test of quickstart Scenario 6 step 3.
// The collector, the store and the scope runner are real; the status source of GET /status
// reads the store. A valid bundle gives bundle_state ok with a last_ok_read_at, the mode and the
// item counts. After sources.yaml is broken and one more recompute runs, the state is invalid,
// the item counts do not change and last_ok_read_at keeps the time of the last good read.
//
// @created-by T049
// @spec FR-025
// @spec FR-017
func TestStatusSourceScopeBrokenAllowlist(t *testing.T) {
	e := newFailClosedEnv(t)
	src := statusSource{cfg: config.Config{DataDir: e.dataDir, BundlePath: e.bundleDir, InstanceMode: "normal"}}
	read := func() *apiproto.ScopeStatus {
		t.Helper()
		st, err := src.Status(t.Context())
		if err != nil {
			t.Fatalf("Status: %v", err)
		}
		if st.Scope == nil {
			t.Fatal("Scope is nil, want the scope block")
		}
		return st.Scope
	}

	good := read()
	if good.BundleState != "ok" || good.LastOKReadAt == nil {
		t.Fatalf("valid bundle: state %q, last_ok_read_at %v; want ok and a time", good.BundleState, good.LastOKReadAt)
	}
	if good.Mode != "normal" {
		t.Errorf("mode = %q, want normal", good.Mode)
	}
	if good.Items.Team != 1 || good.Items.Personal != 1 {
		t.Fatalf("items = %+v, want team 1 and personal 1", good.Items)
	}

	e.setBundle(t, "bad-yaml")
	e.cycle()
	bad := read()
	if bad.BundleState != "invalid" {
		t.Errorf("broken allowlist: bundle_state = %q, want invalid", bad.BundleState)
	}
	if bad.LastOKReadAt == nil || !bad.LastOKReadAt.Equal(good.LastOKReadAt.Time) {
		t.Errorf("last_ok_read_at = %v, want the old time %v", bad.LastOKReadAt, good.LastOKReadAt)
	}
	// Fail closed: no item is deleted, and every item is hidden as personal.
	if want := (apiproto.ScopeCards{Personal: good.Items.Personal + good.Items.Team}); bad.Items != want {
		t.Errorf("items = %+v after the break, want %+v (no deletion, all personal)", bad.Items, want)
	}
	if len(bad.Problems) == 0 {
		t.Error("problems is empty, want the bundle problems")
	}
}
