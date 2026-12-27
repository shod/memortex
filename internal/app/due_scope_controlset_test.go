package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// dueControlNote is one note of the due control set.
type dueControlNote struct {
	rel   string
	owner string
	days  int // due date: days from today (local); negative means late
}

// dueControlNotes returns the notes of every source. All sources get the same owners and the
// same dates, so only the scope of the source can tell their items apart.
func dueControlNotes() []dueControlNote {
	return []dueControlNote{
		{"late.md", "Anna", -2},
		{"soon.md", "Boris", 1},
	}
}

// dueControlWrite writes the notes of one source with frontmatter. The due date uses the LOCAL
// date, because the server also uses the local date for "today".
func dueControlWrite(t *testing.T, root string) {
	t.Helper()
	now := time.Now()
	for _, n := range dueControlNotes() {
		body := "---\nnext_action_date: \"" + now.AddDate(0, 0, n.days).Format(time.DateOnly) + "\"\n" +
			"owner: " + n.owner + "\nnext_action: do " + n.rel + "\n---\n# Note " + n.rel + "\n\nBody of " + n.rel + ".\n"
		abs := filepath.Join(root, n.rel)
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(abs, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// dueControlCLI runs "memortex due --json" with the scope and decodes the answer.
func dueControlCLI(t *testing.T, dataDir, scope string) mcpserver.DueAnswer {
	t.Helper()
	args := []string{"--json", "--days", "30"}
	if scope != "" {
		args = append(args, "--scope", scope)
	}
	code, stdout, stderr := runDueCLI(dataDir, args...)
	if code != ExitOK {
		t.Fatalf("due --scope %q: exit = %d; stderr: %q", scope, code, stderr)
	}
	var ans mcpserver.DueAnswer
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout)), &ans); err != nil {
		t.Fatalf("due --scope %q: bad json: %v; %q", scope, err, stdout)
	}
	return ans
}

// dueControlMCP calls the list_due tool through an in-memory MCP client and decodes the
// structured answer.
func dueControlMCP(t *testing.T, cfg config.Config, scope string) mcpserver.DueAnswer {
	t.Helper()
	ctx := t.Context()
	// The test config has no [due] section, so set the defaults that config.Resolve sets.
	cfg.Due = config.Due{
		DateField:       config.DefaultDueDateField,
		OwnerField:      config.DefaultDueOwnerField,
		NextActionField: config.DefaultDueNextActionField,
		StatusField:     config.DefaultDueStatusField,
		ClosedStatuses:  config.DefaultDueClosedStatuses(),
		Days:            config.DefaultDueDays,
		StallDays:       config.DefaultDueStallDays,
	}
	srv := newMCPServer(cfg)
	st, ct := mcp.NewInMemoryTransports()
	srvCtx, stopSrv := context.WithCancel(ctx)
	srvDone := make(chan struct{})
	go func() {
		defer close(srvDone)
		_ = srv.Run(srvCtx, st)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() {
		_ = cs.Close()
		stopSrv()
		<-srvDone
	}()

	args := map[string]any{"days": 30}
	if scope != "" {
		args["scope"] = scope
	}
	text, isErr := callText(t, cs, "list_due", args)
	if isErr {
		t.Fatalf("list_due scope %q failed: %q", scope, text)
	}
	// The tool answers with text. Each item line ends with "path (source, scope)".
	var ans mcpserver.DueAnswer
	for line := range strings.SplitSeq(text, "\n") {
		if m := dueControlLineRe.FindStringSubmatch(line); m != nil {
			ans.Items = append(ans.Items, mcpserver.DueItem{Title: line, Path: m[1], Source: m[2], Scope: m[3]})
		}
	}
	return ans
}

// dueControlLineRe matches the end of an item line of the list_due text. The first line may end
// with the scope suffix " (scope: <s>)" (T013).
var dueControlLineRe = regexp.MustCompile(`(\S+) \(([^,()]+), (team|personal)\)(?: \| card \d+)?(?: \(scope: \w+\))?$`)

// dueControlPaths returns the sorted "source/path" keys of the items.
func dueControlPaths(ans mcpserver.DueAnswer) []string {
	out := make([]string, 0, len(ans.Items))
	for _, it := range ans.Items {
		out = append(out, it.Source+"/"+it.Path)
	}
	slices.Sort(out)
	return out
}

// dueControlCheck checks the number of team and personal items of one answer and that every
// item has the scope field set to team or personal.
func dueControlCheck(t *testing.T, label string, ans mcpserver.DueAnswer, wantTeam, wantPersonal int) {
	t.Helper()
	var team, personal int
	for _, it := range ans.Items {
		switch it.Scope {
		case "team":
			team++
		case "personal":
			personal++
		default:
			t.Errorf("%s: item %q has scope %q, want team or personal", label, it.Title, it.Scope)
		}
	}
	if team != wantTeam || personal != wantPersonal {
		t.Errorf("%s: team items = %d, personal items = %d; want %d and %d (%v)",
			label, team, personal, wantTeam, wantPersonal, dueControlPaths(ans))
	}
}

// TestDueScopeControlSet is the control-set test of the due items. Three markdown sources hold
// notes of the same owners and dates: a source in an allowlisted repository, a source whose root
// is the mapped path of an allowlisted folder, and a personal folder. The collector, the store,
// the scope runner, the list_due tool and the due command are real.
//
// A request with the scope team returns 0 personal items and a request with the scope personal
// returns 0 team items, on both surfaces. A request without a scope returns both, each with its
// scope field. With a broken sources.yaml no source is team, so a team request is empty.
//
// @created-by T025
// @spec SC-002
func TestDueScopeControlSet(t *testing.T) {
	env := newMdLifeEnv(t)

	repoRoot := makeGitRepo(t, mdControlLongName, "https://github.com/acme/team-kb.git")
	repoNotes := filepath.Join(repoRoot, "docs")
	teamFolder, personalFolder := mdControlLongDir(t), mdLifeRoot(t)
	for _, root := range []string{repoNotes, teamFolder, personalFolder} {
		dueControlWrite(t, root)
	}

	cfg := mdLifeConfig(t, map[string]string{"repo": repoNotes, "team": teamFolder, "mine": personalFolder})
	useConfigStore(t, env, cfg)
	rows := env.start(t, cfg)
	for _, name := range []string{"repo", "team", "mine"} {
		env.run(t, env.job(t, cfg, rows[name]))
	}

	bundleDir := filepath.Join(t.TempDir(), "bundle")
	mdControlWriteBundle(t, bundleDir, true)
	runner := newScopeRunner(newFakeExportClock(), env.st, bundleDir,
		map[string]string{folderTeamName: teamFolder}, discardLog())
	runner.recompute(t.Context())

	perSource := len(dueControlNotes())
	surfaces := map[string]func(scope string) mcpserver.DueAnswer{
		"due --json": func(scope string) mcpserver.DueAnswer { return dueControlCLI(t, cfg.DataDir, scope) },
		"list_due":   func(scope string) mcpserver.DueAnswer { return dueControlMCP(t, cfg, scope) },
	}
	for name, ask := range surfaces {
		t.Run(name, func(t *testing.T) {
			// The repository source and the folder source are team; the personal folder is not.
			team := ask("team")
			dueControlCheck(t, "scope team", team, 2*perSource, 0)
			for _, it := range team.Items {
				if strings.Contains(it.Source, "mine") {
					t.Errorf("scope team returned the personal item %q (%s)", it.Title, it.Source)
				}
			}
			personal := ask("personal")
			dueControlCheck(t, "scope personal", personal, 0, perSource)
			for _, it := range personal.Items {
				if !strings.Contains(it.Source, "mine") {
					t.Errorf("scope personal returned the team item %q (%s)", it.Title, it.Source)
				}
			}
			both := ask("")
			dueControlCheck(t, "no scope", both, 2*perSource, perSource)
		})
	}

	// A broken sources.yaml means no team source: a team request returns an empty list.
	if err := os.WriteFile(filepath.Join(bundleDir, "sources.yaml"), []byte("version: [broken\n  : :\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner.recompute(t.Context())
	for name, ask := range surfaces {
		t.Run(name+" broken sources", func(t *testing.T) {
			team := ask("team")
			if len(team.Items) != 0 {
				t.Errorf("scope team with a broken sources.yaml returned %d items %v, want 0",
					len(team.Items), dueControlPaths(team))
			}
		})
	}
}
