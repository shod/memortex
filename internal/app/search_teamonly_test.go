package app

import (
	"bytes"
	"flag"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
)

// setSearchBundleState stores the allowlist state of the seeded data folder.
//
// @created-by T032
func setSearchBundleState(t *testing.T, dataDir, state string) {
	t.Helper()
	s, err := store.Open(t.Context(), config.StorePath(dataDir), store.ReadWrite)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.ApplyScope(t.Context(), store.ScopeInput{BundleState: state}); err != nil {
		t.Fatalf("ApplyScope %s: %v", state, err)
	}
}

// runSearchCommand runs the search command with a config of the given mode.
//
// @created-by T032
func runSearchCommand(t *testing.T, dataDir, mode string, asJSON bool, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	fs.Bool("json", asJSON, "")
	env := cmdEnv{
		Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs,
		Config: config.Config{DataDir: dataDir, LogLevel: "info", InstanceMode: mode},
	}
	code = searchCommand(t.Context(), env, args)
	return code, out.String(), errOut.String()
}

// TestSearchCommandTeamOnlyHidesAll checks the CLI search in team-only mode: while the allowlist
// state is not ok (a missing allowlist included) it prints no result and the warning; with the
// state ok and in normal mode it prints the results (FR-025).
//
// @created-by T032
// @spec FR-025
func TestSearchCommandTeamOnlyHidesAll(t *testing.T) {
	cases := []struct {
		mode, state string
		wantHidden  bool
	}{
		{"team-only", "ok", false},
		{"team-only", "none", true},
		{"team-only", "invalid", true},
		{"normal", "none", false},
		{"normal", "invalid", false},
	}
	for _, tc := range cases {
		t.Run(tc.mode+"/"+tc.state, func(t *testing.T) {
			e := seedSearchEnv(t)
			setSearchBundleState(t, e.dataDir, tc.state)
			code, stdout, stderr := runSearchCommand(t, e.dataDir, tc.mode, false, "nginx")
			if code != ExitOK {
				t.Fatalf("exit = %d; stderr %q", code, stderr)
			}
			hasWarning := strings.Contains(stderr, mcpserver.ScopeWarningAllowlist)
			if tc.wantHidden {
				if stdout != "" || !hasWarning {
					t.Errorf("stdout %q, stderr %q; want no result and the warning", stdout, stderr)
				}
				_, jsonOut, _ := runSearchCommand(t, e.dataDir, tc.mode, true, "nginx")
				if strings.TrimSpace(jsonOut) != "[]" {
					t.Errorf("json output %q; want an empty list", jsonOut)
				}
				return
			}
			if stdout == "" || hasWarning {
				t.Errorf("stdout %q, stderr %q; want results and no warning", stdout, stderr)
			}
		})
	}
}

// TestNewMCPServerPassesInstanceMode is the wiring test of T032: newMCPServer must hand the
// instance mode to the server. A team-only config with no allowlist gives no search result; the
// same data in normal mode gives results.
//
// @created-by T032
// @spec FR-025
func TestNewMCPServerPassesInstanceMode(t *testing.T) {
	e := seedSearchEnv(t)
	setSearchBundleState(t, e.dataDir, "none")
	cfg := config.Config{DataDir: e.dataDir, LogLevel: "info", InstanceMode: "normal"}

	normal := mcpServerSearch(t, newMCPServer(cfg), "nginx", "")
	if normal.Count == 0 {
		t.Fatalf("normal mode: count = 0; want results")
	}
	cfg.InstanceMode = "team-only"
	hidden := mcpServerSearch(t, newMCPServer(cfg), "nginx", "")
	if hidden.Count != 0 || len(hidden.Cards) != 0 {
		t.Errorf("team-only without allowlist: count %d, cards %d; want none", hidden.Count, len(hidden.Cards))
	}
	if hidden.ScopeWarning != mcpserver.ScopeWarningAllowlist {
		t.Errorf("scope_warning = %q; want %q", hidden.ScopeWarning, mcpserver.ScopeWarningAllowlist)
	}
}
