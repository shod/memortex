package app

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeRejectDaemon is a rejectLinker with a fixed answer. It records the calls.
type fakeRejectDaemon struct {
	got [][2]int64
	ans apiproto.RejectLinkAnswer
	err error
}

func (f *fakeRejectDaemon) RejectLink(_ context.Context, a, b int64) (apiproto.RejectLinkAnswer, error) {
	f.got = append(f.got, [2]int64{a, b})
	return f.ans, f.err
}

// runRejectCLI runs rejectLinkCommand with a fake daemon.
func runRejectCLI(t *testing.T, d rejectLinker, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	old := rejectLinkerFor
	rejectLinkerFor = func(config.Config) rejectLinker { return d }
	t.Cleanup(func() { rejectLinkerFor = old })

	fs := flag.NewFlagSet("reject-link", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerRejectLinkFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs}
	code = rejectLinkCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

// TestRejectLinkCommandOutput checks the text output and the request.
//
// @created-by T027
// @spec FR-011
func TestRejectLinkCommandOutput(t *testing.T) {
	d := &fakeRejectDaemon{ans: apiproto.RejectLinkAnswer{Removed: 1, CardA: 812, CardB: 1290}}

	code, stdout, stderr := runRejectCLI(t, d, "812", "1290")

	if code != ExitOK {
		t.Fatalf("exit = %d, want 0; stderr %q", code, stderr)
	}
	want := "Removed 1 link between #812 and #1290. The pair will not be linked again.\n"
	if stdout != want {
		t.Errorf("stdout = %q, want %q", stdout, want)
	}
	if len(d.got) != 1 || d.got[0] != [2]int64{812, 1290} {
		t.Errorf("calls = %v, want [[812 1290]]", d.got)
	}
}

// TestRejectLinkCommandJSON checks that --json prints the API answer.
//
// @created-by T027
// @spec FR-011
func TestRejectLinkCommandJSON(t *testing.T) {
	d := &fakeRejectDaemon{ans: apiproto.RejectLinkAnswer{Removed: 2, CardA: 5, CardB: 9}}

	code, stdout, _ := runRejectCLI(t, d, "--json", "5", "9")

	if code != ExitOK {
		t.Fatalf("exit = %d, want 0", code)
	}
	var got apiproto.RejectLinkAnswer
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || got != d.ans {
		t.Errorf("stdout = %q (%v), want the answer %+v", stdout, err, d.ans)
	}
}

// TestRejectLinkCommandBadArgs checks exit 2 with usage and no daemon call.
//
// @created-by T027
// @spec FR-011
func TestRejectLinkCommandBadArgs(t *testing.T) {
	cases := map[string][]string{
		"none":         {},
		"one":          {"5"},
		"three":        {"1", "2", "3"},
		"not a number": {"1", "x"},
		"zero":         {"0", "2"},
		"negative":     {"1", "-4"},
		"equal":        {"7", "7"},
		"late flag":    {"1", "2", "--json"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			d := &fakeRejectDaemon{}
			code, stdout, stderr := runRejectCLIRaw(t, d, args...)
			if code != ExitUsage {
				t.Errorf("exit = %d, want %d", code, ExitUsage)
			}
			if !strings.Contains(stderr, "usage: memortex reject-link") {
				t.Errorf("stderr = %q, want the usage line", stderr)
			}
			if stdout != "" || len(d.got) != 0 {
				t.Errorf("stdout %q, calls %v; want nothing", stdout, d.got)
			}
		})
	}
}

// runRejectCLIRaw calls rejectLinkCommand with the arguments as they are, with no
// flag parsing. It lets a test pass a flag-like word as a positional argument.
func runRejectCLIRaw(t *testing.T, d rejectLinker, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	old := rejectLinkerFor
	rejectLinkerFor = func(config.Config) rejectLinker { return d }
	t.Cleanup(func() { rejectLinkerFor = old })

	fs := flag.NewFlagSet("reject-link", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerRejectLinkFlags(fs)
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs}
	code = rejectLinkCommand(context.Background(), env, args)
	return code, out.String(), errOut.String()
}

// TestRejectLinkCommandFailures checks the exit 1 texts for no link and no daemon.
//
// @created-by T027
// @spec FR-011
func TestRejectLinkCommandFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{
			"no link", &mcpserver.DaemonError{Code: apiproto.CodeNotFound},
			"no automatic link between #812 and #1290",
		},
		{
			"no daemon", mcpserver.ErrDaemonNotRunning,
			"the memortex daemon does not run; start it. Nothing was changed",
		},
		{
			"unavailable", &mcpserver.DaemonError{Code: apiproto.CodeUnavailable},
			"Nothing was changed",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := &fakeRejectDaemon{err: tc.err}
			code, stdout, stderr := runRejectCLI(t, d, "812", "1290")
			if code != ExitFailure {
				t.Errorf("exit = %d, want %d", code, ExitFailure)
			}
			if !strings.Contains(stderr, tc.want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, tc.want)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want empty", stdout)
			}
		})
	}
}

// TestRejectLinkRegistered checks that the command is in the table.
//
// @created-by T027
func TestRejectLinkRegistered(t *testing.T) {
	for _, c := range commands() {
		if c.name == "reject-link" {
			if !c.needsConfig || c.run == nil || c.flags == nil {
				t.Errorf("reject-link entry is incomplete: %+v", c)
			}
			return
		}
	}
	t.Error("reject-link is not in the command table")
}

// TestRejectLinkEndToEnd runs the daemon with a fake provider that always
// answers "supersedes". Two decision notes give an automatic link. The
// reject-link command removes it. A third decision note makes the Runner scan
// again; its own link appears, and the rejected pair does not come back.
//
// @created-by T027
// @spec FR-011
func TestRejectLinkEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	cfg := apiTestConfig(t, loopbackPort(t))
	provider := answerProvider{text: `{"verdict":"supersedes","reason":"gRPC replaces REST for the public API."}`}

	runCtx, cancelRun := context.WithCancel(t.Context())
	defer cancelRun()
	var stderr bytes.Buffer
	done := make(chan int, 1)
	ready := make(chan struct{}, 1)
	hooks := &runHooks{
		tick: 20 * time.Millisecond, provider: provider, contradictClock: fastClock{},
		afterReady: func(*slog.Logger) { ready <- struct{}{} },
	}
	go func() { done <- runDaemonWith(runCtx, cfg, &stderr, hooks) }()
	select {
	case <-ready:
	case code := <-done:
		t.Fatalf("runDaemon returned %d before ready\nstderr: %s", code, stderr.String())
	case <-time.After(10 * time.Second):
		t.Fatal("daemon was not ready within 10s")
	}
	t.Cleanup(func() {
		cancelRun()
		select {
		case code := <-done:
			if code != ExitOK {
				t.Errorf("daemon exit code = %d, want 0\nstderr: %s", code, stderr.String())
			}
		case <-time.After(10 * time.Second):
			t.Error("daemon did not stop within 10s")
		}
	})

	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	c := apiclient.New(ep)
	record := func(text string, tags ...string) int64 {
		t.Helper()
		ans, rerr := c.RecordNote(t.Context(), apiproto.NoteRequest{
			Text: text, Type: "decision", Reason: "a reason", Project: "demo", Tags: tags,
		})
		if rerr != nil {
			t.Fatalf("record note %q: %v", text, rerr)
		}
		return ans.CardID
	}
	hasLink := func(a, b int64) bool {
		for _, l := range cardLinks(t, cfg.DataDir, a) {
			if l.Origin == "auto" && (l.Relation == "supersedes" || l.Relation == "conflicts") && ((l.SrcCardID == a && l.DstCardID == b) || (l.SrcCardID == b && l.DstCardID == a)) {
				return true
			}
		}
		return false
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen within 15s\nstderr: %s", what, stderr.String())
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	older := record("Use REST for the public API", "public", "api", "rest")
	time.Sleep(20 * time.Millisecond)
	newer := record("Switch the public API to gRPC and remove REST", "public", "api", "rest", "grpc")
	waitFor("the automatic link", func() bool { return hasLink(newer, older) })

	idA, idB := strconv.FormatInt(older, 10), strconv.FormatInt(newer, 10)
	code, stdout, errText := rejectRunCLI(t, cfg, idA, idB)
	if code != ExitOK {
		t.Fatalf("reject-link exit = %d; stdout %q stderr %q", code, stdout, errText)
	}
	if !strings.HasPrefix(stdout, "Removed 1 link between #") {
		t.Errorf("stdout = %q", stdout)
	}
	if hasLink(newer, older) {
		t.Fatal("the link is still there after reject-link")
	}
	code, _, errText = rejectRunCLI(t, cfg, idA, idB)
	if code != ExitFailure || !strings.Contains(errText, "no automatic link between") {
		t.Errorf("second reject-link: exit %d, stderr %q; want exit 1 and the no-link text", code, errText)
	}

	// A third note makes the Runner scan again; the provider answers supersedes
	// for every pair it checks. The new card links to a candidate, which proves
	// the scan ran. The rejected pair must stay without a link.
	third := record("Publish the gRPC API on a separate port", "public", "api", "grpc")
	waitFor("the scan of the third card", func() bool {
		return hasLink(third, newer) || hasLink(third, older)
	})
	time.Sleep(300 * time.Millisecond)
	if hasLink(newer, older) {
		t.Error("the rejected pair was linked again")
	}
}

// rejectRunCLI runs the real reject-link command against the daemon of cfg.
//
// @created-by T027
func rejectRunCLI(t *testing.T, cfg config.Config, args ...string) (int, string, string) {
	t.Helper()
	fs := flag.NewFlagSet("reject-link", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerRejectLinkFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Config: cfg, Flags: fs}
	code := rejectLinkCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}
