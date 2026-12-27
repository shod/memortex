package app

import (
	"bytes"
	"context"
	"flag"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// TestMemoryCommandsTeamOnlyHideAll checks FR-025 for the CLI commands recent, due, decisions,
// card and export. In team-only mode with the allowlist state none or invalid each command shows
// no item: it prints the allowlist warning (export: no file, exit 1; card: not found, exit 1).
// In normal mode the same data is visible.
//
// @created-by phase-5-review
// @spec FR-025
func TestMemoryCommandsTeamOnlyHideAll(t *testing.T) {
	cases := []struct{ mode, state string }{
		{"team-only", "none"},
		{"team-only", "invalid"},
		{"normal", "none"},
	}
	for _, tc := range cases {
		hidden := tc.mode == "team-only"
		t.Run(tc.mode+"/"+tc.state, func(t *testing.T) {
			e := seedSearchEnv(t)
			setSearchBundleState(t, e.dataDir, tc.state)
			var cardID int64
			for _, c := range e.byKey {
				cardID = c.ID
				break
			}
			exportDir := filepath.Join(t.TempDir(), "vault")

			run := func(name string, cmd func(context.Context, cmdEnv, []string) int, args ...string) (int, string, string) {
				var out, errOut bytes.Buffer
				fs := flag.NewFlagSet(name, flag.ContinueOnError)
				fs.String("project", "infra", "")
				fs.String("dir", exportDir, "")
				fs.Bool("json", false, "")
				env := cmdEnv{
					Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs,
					Config: config.Config{DataDir: e.dataDir, LogLevel: "info", InstanceMode: tc.mode},
				}
				code := cmd(t.Context(), env, args)
				return code, out.String(), errOut.String()
			}

			for _, c := range []struct {
				name string
				cmd  func(context.Context, cmdEnv, []string) int
				args []string
			}{
				{"recent", recentCommand, nil},
				{"decisions", decisionsCommand, nil},
				{"due", dueCommand, nil},
				{"card", cardCommand, []string{strconv.FormatInt(cardID, 10)}},
				{"export", exportCommand, nil},
			} {
				code, stdout, stderr := run(c.name, c.cmd, c.args...)
				warned := strings.Contains(stderr, mcpserver.ScopeWarningAllowlist)
				if !hidden {
					if warned {
						t.Errorf("%s: normal mode prints the allowlist warning: %q", c.name, stderr)
					}
					continue
				}
				if c.name == "card" || c.name == "export" {
					if code != ExitFailure {
						t.Errorf("%s: exit = %d, want %d; stdout %q stderr %q", c.name, code, ExitFailure, stdout, stderr)
					}
				}
				if c.name == "export" && !warned {
					t.Errorf("export: stderr %q, want the allowlist warning", stderr)
				}
				if c.name != "card" && c.name != "export" && !warned {
					t.Errorf("%s: stderr %q, want the allowlist warning", c.name, stderr)
				}
				if strings.Contains(stdout+stderr, "nginx") {
					t.Errorf("%s: output names an item: %q %q", c.name, stdout, stderr)
				}
			}
			if !hidden && len(globCount(t, exportDir)) == 0 {
				t.Error("normal mode: export wrote no note, so the empty check proves nothing")
			}
			if hidden {
				if n := len(globCount(t, exportDir)); n != 0 {
					t.Errorf("export wrote %d files, want 0: %v", n, globCount(t, exportDir))
				}
			}
		})
	}
}

// globCount lists the card notes under dir (none when it does not exist). The lock file is not a note.
func globCount(t *testing.T, dir string) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(dir, "*", "*.md"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	return got
}
