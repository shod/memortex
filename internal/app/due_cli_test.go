package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/internal/store"
	"github.com/shod/memortex/internal/store/storetest"
)

// Tests of the "due" command (contracts/cli-due.md). The command prints the answer of the
// shared Server.Due call over the same store, so the tests compare its output with that call.
//
// @created-by T018
// @spec FR-021
// @spec FR-022
// @spec FR-026

// dueCLIEnv returns the environment lookup of the "due" tests: the data folder is fixed and the
// base folders point at an empty temp folder, so no real config file is read.
//
// @created-by T018
func dueCLIEnv(dataDir string) func(string) string {
	base := filepath.Join(filepath.Dir(dataDir), "cfg-base")
	return func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return dataDir
		case "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return base
		}
		return ""
	}
}

// runDueCLI runs "memortex due" with the given arguments through the generic CLI entry point.
//
// @created-by T018
func runDueCLI(dataDir string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Main(append([]string{"due"}, args...), &out, &errOut, dueCLIEnv(dataDir))
	return code, out.String(), errOut.String()
}

// dueCLISeed creates a data folder with a store that holds a markdown source and the given
// notes. The due date of a note is days from today. The store is closed before it returns.
//
// @created-by T018
func dueCLISeed(t *testing.T, notes []dueCLINote) string {
	t.Helper()
	ctx := t.Context()
	dataDir := t.TempDir()
	s, err := store.Open(ctx, config.StorePath(dataDir), store.ReadWrite, storetest.WithInstance())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = s.Close() }()
	srcID, err := s.UpsertSource(ctx, store.Source{Kind: "markdown", Name: "notes", Enabled: true})
	if err != nil {
		t.Fatalf("UpsertSource: %v", err)
	}
	today := time.Now() // local date, like Server.Due; a UTC date fails near midnight
	for _, n := range notes {
		meta, err := json.Marshal(map[string]any{"frontmatter": map[string]any{
			"next_action_date": today.AddDate(0, 0, n.days).Format(time.DateOnly),
			"owner":            n.owner,
			"next_action":      "do " + n.title,
		}})
		if err != nil {
			t.Fatalf("encode frontmatter: %v", err)
		}
		_, err = s.ApplyDocUpdate(ctx, store.DocUpdate{
			SourceID: srcID, Path: n.path, Title: n.title, MetaJSON: string(meta), OccurredAt: today,
			File:  store.SourceFile{SourceID: srcID, Path: n.path, SizeBytes: 64, State: "active", FileHash: "sha256:" + n.path},
			Parts: []store.DocPart{{Text: "Body of " + n.path, Heading: "Doc", Part: 1, Parts: 1}},
		})
		if err != nil {
			t.Fatalf("ApplyDocUpdate %s: %v", n.path, err)
		}
	}
	return dataDir
}

// dueCLINote is one markdown note of the "due" tests.
//
// @created-by T018
type dueCLINote struct {
	path  string
	title string
	owner string
	days  int // due date: days from today; negative means late
}

// dueCLINotes returns three notes: two late and one coming up.
//
// @created-by T018
func dueCLINotes() []dueCLINote {
	return []dueCLINote{
		{"late-a.md", "Late A", "Anna", -3},
		{"late-b.md", "Late B", "Boris", -1},
		{"soon.md", "Soon C", "Anna", 2},
	}
}

// dueCLIReference calls the shared Server.Due over the same data folder, with the config that
// Main resolves for it.
//
// @created-by T018
func dueCLIReference(t *testing.T, dataDir string, args mcpserver.DueArgs) (mcpserver.DueAnswer, string) {
	t.Helper()
	home, _ := os.UserHomeDir()
	cfg, err := config.Resolve(config.Overrides{}, dueCLIEnv(dataDir), runtime.GOOS, home)
	if err != nil {
		t.Fatalf("resolve config: %v", err)
	}
	srv := newMCPServer(cfg)
	defer srv.Close()
	ans, text, err := srv.Due(t.Context(), args)
	if err != nil {
		t.Fatalf("Server.Due %+v: %v", args, err)
	}
	return ans, text
}

// dueCLIInt returns a pointer to n.
//
// @created-by T018
func dueCLIInt(n int) *int { return &n }

// TestDueCLIMatchesSharedCall checks that for several filter sets the plain output is the text
// of Server.Due and the --json output is one line with the same DueAnswer (FR-021, FR-022).
//
// @created-by T018
// @spec FR-021
// @spec FR-022
func TestDueCLIMatchesSharedCall(t *testing.T) {
	dataDir := dueCLISeed(t, dueCLINotes())
	cases := []struct {
		name string
		cli  []string
		want mcpserver.DueArgs
	}{
		{"defaults", nil, mcpserver.DueArgs{Scope: "all"}},
		{"days", []string{"--days", "1"}, mcpserver.DueArgs{Scope: "all", Days: dueCLIInt(1)}},
		{"days zero", []string{"--days", "0"}, mcpserver.DueArgs{Scope: "all", Days: dueCLIInt(0)}},
		{"days max", []string{"--days", "365"}, mcpserver.DueArgs{Scope: "all", Days: dueCLIInt(365)}},
		{"owner", []string{"--owner", "anna"}, mcpserver.DueArgs{Scope: "all", Owner: "anna"}},
		{"owner none", []string{"--owner", "nobody"}, mcpserver.DueArgs{Scope: "all", Owner: "nobody"}},
		{"scope personal", []string{"--scope", "personal"}, mcpserver.DueArgs{Scope: "personal"}},
		{"scope team", []string{"--scope", "team"}, mcpserver.DueArgs{Scope: "team"}},
		{"limit", []string{"--limit", "1"}, mcpserver.DueArgs{Scope: "all", Limit: dueCLIInt(1)}},
		{
			"all flags",
			[]string{"--days", "30", "--owner", "Anna", "--scope", "all", "--limit", "2"},
			mcpserver.DueArgs{Scope: "all", Owner: "Anna", Days: dueCLIInt(30), Limit: dueCLIInt(2)},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantAns, wantText := dueCLIReference(t, dataDir, tc.want)

			code, stdout, stderr := runDueCLI(dataDir, tc.cli...)
			if code != ExitOK || stderr != "" {
				t.Fatalf("plain: exit = %d, stderr %q; want 0 and empty", code, stderr)
			}
			if !strings.HasSuffix(stdout, "\n") || strings.TrimRight(stdout, "\n") != strings.TrimRight(wantText, "\n") {
				t.Errorf("plain stdout = %q; want the Server.Due text %q", stdout, wantText)
			}

			code, stdout, stderr = runDueCLI(dataDir, append([]string{"--json"}, tc.cli...)...)
			if code != ExitOK || stderr != "" {
				t.Fatalf("json: exit = %d, stderr %q; want 0 and empty", code, stderr)
			}
			if strings.Count(strings.TrimRight(stdout, "\n"), "\n") != 0 || !strings.HasSuffix(stdout, "\n") {
				t.Fatalf("json stdout is not one line with a newline: %q", stdout)
			}
			var got mcpserver.DueAnswer
			if err := json.Unmarshal([]byte(stdout), &got); err != nil {
				t.Fatalf("json stdout is not a DueAnswer: %v; %q", err, stdout)
			}
			if !reflect.DeepEqual(got, wantAns) {
				t.Errorf("json answer = %+v; want %+v", got, wantAns)
			}
		})
	}
}

// TestDueCLIFiltersReachSharedCall checks that each flag changes the answer, so the flags are
// not dropped on the way to the shared call.
//
// @created-by T018
// @spec FR-021
func TestDueCLIFiltersReachSharedCall(t *testing.T) {
	dataDir := dueCLISeed(t, dueCLINotes())
	answer := func(args ...string) mcpserver.DueAnswer {
		t.Helper()
		code, stdout, stderr := runDueCLI(dataDir, append([]string{"--json"}, args...)...)
		if code != ExitOK {
			t.Fatalf("due %v: exit = %d, stderr %q", args, code, stderr)
		}
		var a mcpserver.DueAnswer
		if err := json.Unmarshal([]byte(stdout), &a); err != nil {
			t.Fatalf("decode %q: %v", stdout, err)
		}
		return a
	}

	if a := answer("--days", "1"); a.Days != 1 || a.Total != 2 {
		t.Errorf("--days 1: days %d total %d; want 1 and 2 (the two late notes)", a.Days, a.Total)
	}
	if a := answer("--days", "3"); a.Days != 3 || a.Total != 3 {
		t.Errorf("--days 3: days %d total %d; want 3 and 3", a.Days, a.Total)
	}
	if a := answer("--owner", "boris"); a.Total != 1 || len(a.Items) != 1 || a.Items[0].Title != "Late B" {
		t.Errorf("--owner boris: %+v; want only Late B", a)
	}
	if a := answer("--scope", "team"); a.Scope != "team" || a.Total != 0 {
		t.Errorf("--scope team: scope %q total %d; want team and 0", a.Scope, a.Total)
	}
	if a := answer("--limit", "1"); a.Total != 3 || len(a.Items) != 1 {
		t.Errorf("--limit 1: total %d items %d; want 3 and 1", a.Total, len(a.Items))
	}
}

// TestDueCLIErrors checks the exit codes and the messages of the bad input (contracts/cli-due.md).
//
// @created-by T018
// @spec FR-021
// @spec FR-026
func TestDueCLIErrors(t *testing.T) {
	dataDir := dueCLISeed(t, dueCLINotes())
	for _, asJSON := range []bool{false, true} {
		for _, tc := range []struct {
			name     string
			args     []string
			wantCode int
			wantErr  string // substring of stderr
		}{
			{"days above range", []string{"--days", "400"}, ExitFailure, "invalid days: must be 0–365"},
			{"limit zero", []string{"--limit", "0"}, ExitFailure, "invalid limit: must be 1–100"},
			{"unknown scope", []string{"--scope", "public"}, ExitFailure, "invalid scope: must be personal, team or all"},
			{"extra argument", []string{"extra"}, ExitUsage, "usage: memortex due"},
		} {
			args := tc.args
			if asJSON {
				args = append([]string{"--json"}, tc.args...)
			}
			t.Run(tc.name+" json="+strconv.FormatBool(asJSON), func(t *testing.T) {
				code, stdout, stderr := runDueCLI(dataDir, args...)
				if code != tc.wantCode {
					t.Errorf("exit = %d; want %d; stderr %q", code, tc.wantCode, stderr)
				}
				if !strings.Contains(stderr, tc.wantErr) {
					t.Errorf("stderr = %q; want it to contain %q", stderr, tc.wantErr)
				}
				if stdout != "" {
					t.Errorf("stdout = %q; want empty", stdout)
				}
			})
		}
	}
}

// TestDueCLIMissingStore checks that a missing database gives the same message as "recent".
//
// @created-by T018
// @spec FR-021
func TestDueCLIMissingStore(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "none")
	want := "store not found: " + config.StorePath(dataDir)
	for _, args := range [][]string{nil, {"--json"}} {
		code, stdout, stderr := runDueCLI(dataDir, args...)
		if code != ExitFailure {
			t.Errorf("due %v: exit = %d; want 1", args, code)
		}
		if strings.TrimSpace(stderr) != want {
			t.Errorf("due %v: stderr = %q; want %q", args, stderr, want)
		}
		if stdout != "" {
			t.Errorf("due %v: stdout = %q; want empty", args, stdout)
		}
	}
}

// TestDueCLIEmptyList checks that an empty list is a success: exit 0, the "nothing is due" text
// and an empty items array in the JSON.
//
// @created-by T018
// @spec FR-021
// @spec FR-022
func TestDueCLIEmptyList(t *testing.T) {
	dataDir := dueCLISeed(t, nil)

	code, stdout, stderr := runDueCLI(dataDir)
	if code != ExitOK || stderr != "" {
		t.Fatalf("plain: exit = %d, stderr %q; want 0 and empty", code, stderr)
	}
	if !strings.Contains(stdout, "Nothing is due") {
		t.Errorf("plain stdout = %q; want it to say that nothing is due", stdout)
	}

	code, stdout, stderr = runDueCLI(dataDir, "--json")
	if code != ExitOK || stderr != "" {
		t.Fatalf("json: exit = %d, stderr %q; want 0 and empty", code, stderr)
	}
	var a mcpserver.DueAnswer
	if err := json.Unmarshal([]byte(stdout), &a); err != nil {
		t.Fatalf("decode %q: %v", stdout, err)
	}
	if a.Total != 0 || len(a.Items) != 0 || !strings.Contains(stdout, `"items":[]`) {
		t.Errorf("json answer = %q; want total 0 and an empty items array", stdout)
	}
}

// TestDueCLIEndsWithOneNewline checks that the plain output of "due" ends with exactly one
// newline, as "recent" does, for a list with items and for an empty list. The --json output is
// one JSON value and one newline (issue #52).
//
// @created-by T001
func TestDueCLIEndsWithOneNewline(t *testing.T) {
	for _, tc := range []struct {
		name  string
		notes []dueCLINote
	}{
		{"with items", dueCLINotes()},
		{"empty list", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := dueCLISeed(t, tc.notes)
			for _, args := range [][]string{nil, {"--json"}} {
				code, stdout, stderr := runDueCLI(dataDir, args...)
				if code != ExitOK || stderr != "" {
					t.Fatalf("due %v: exit = %d, stderr %q; want 0 and empty", args, code, stderr)
				}
				if !strings.HasSuffix(stdout, "\n") || strings.HasSuffix(stdout, "\n\n") {
					t.Errorf("due %v: stdout = %q; want exactly one newline at the end", args, stdout)
				}
			}
		})
	}
}
