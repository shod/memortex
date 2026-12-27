package example_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/shod/memortex-example-module/example"
	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/ext/exttest"
)

// commandSummary is the summary of the example command in the help.
const commandSummary = "list and add the notes of the example module"

// TestCommandListPrintsRows checks `memortex example list`: it reads the database through
// c.Read, prints one row for each note and exits 0.
//
// @created-by T022
// @spec FR-007
func TestCommandListPrintsRows(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	if ans := kit.CallTool("example_add", map[string]any{"card_id": ids[0], "text": "hello note"}); ans.IsError {
		t.Fatalf("example_add: %s", ans.Text)
	}

	res := kit.CLI("example", "list")
	if res.Code != ext.ExitOK {
		t.Fatalf("example list exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	row := strconv.FormatInt(ids[0], 10) + "\thello note"
	if !strings.Contains(res.Stdout, row) {
		t.Fatalf("example list stdout = %q, want a row with %q", res.Stdout, row)
	}
}

// TestCommandAppearsInHelp checks that `memortex --help` lists the command with its summary,
// and that `example -h` prints the usage.
//
// @created-by T022
// @spec FR-007
func TestCommandAppearsInHelp(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})

	res := kit.CLI("--help")
	if res.Code != ext.ExitOK {
		t.Fatalf("--help exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	found := false
	for _, line := range strings.Split(res.Stdout, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "example ") && strings.Contains(line, commandSummary) {
			found = true
		}
	}
	if !found {
		t.Fatalf("--help stdout has no line of the example command:\n%s", res.Stdout)
	}

	res = kit.CLI("example", "-h")
	if res.Code != ext.ExitOK {
		t.Fatalf("example -h exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	for _, want := range []string{"Usage: memortex [global flags] example list", "add <card-id> <text...>", "--limit", "-config"} {
		if !strings.Contains(res.Stdout, want) {
			t.Fatalf("example -h stdout = %q, want %q in it", res.Stdout, want)
		}
	}
}

// TestCommandWrongInputExitsWithUsageCode checks that a wrong flag, a wrong subcommand and a
// wrong card id exit with ext.ExitUsage, as the core commands do.
//
// @created-by T022
// @spec FR-007
func TestCommandWrongInputExitsWithUsageCode(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	for _, args := range [][]string{
		{"example", "list", "--bogus"},
		{"example", "--bogus"},
		{"example", "unknown"},
		{"example"},
		{"example", "add", "x", "text"},
		{"example", "add", "1"},
		{"example", "add", "1", "--"},
	} {
		res := kit.CLI(args...)
		if res.Code != ext.ExitUsage {
			t.Fatalf("memortex %v exit code = %d, want %d; stderr: %s", args, res.Code, ext.ExitUsage, res.Stderr)
		}
		if res.Stderr == "" {
			t.Fatalf("memortex %v wrote no usage text to stderr", args)
		}
	}
}

// TestCommandAddWritesThroughDaemon checks that `example add` writes through the daemon API
// and that the global flags work after the command name.
//
// @created-by T022
// @spec FR-007
func TestCommandAddWritesThroughDaemon(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})

	res := kit.CLI("example", "add", strconv.FormatInt(ids[0], 10), "from", "the", "command")
	if res.Code != ext.ExitOK {
		t.Fatalf("example add exit code = %d, stderr: %s", res.Code, res.Stderr)
	}
	rows := kit.Query(`SELECT text FROM example_notes`)
	if len(rows) != 1 || rows[0][0] != "from the command" {
		t.Fatalf("example_notes = %v, want one note %q", rows, "from the command")
	}

	// A card that does not exist is a failed run, not a usage error.
	res = kit.CLI("example", "add", "99999", "text")
	if res.Code != ext.ExitFailure {
		t.Fatalf("example add of a missing card exit code = %d, want %d; stderr: %s", res.Code, ext.ExitFailure, res.Stderr)
	}
}

// TestCommandAddTextAfterDoubleDash checks that `example add` drops a "--" directly after the
// card id and keeps a global flag name in the text, and that a text without "--" is unchanged.
//
// @created-by T022
// @spec FR-007
func TestCommandAddTextAfterDoubleDash(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	id := strconv.FormatInt(ids[0], 10)

	for _, args := range [][]string{
		{"example", "add", id, "--", "fix", "the", "--config", "path"},
		{"example", "add", id, "plain", "--", "text"},
	} {
		if res := kit.CLI(args...); res.Code != ext.ExitOK {
			t.Fatalf("memortex %v exit code = %d, stderr: %s", args, res.Code, res.Stderr)
		}
	}
	rows := kit.Query(`SELECT text FROM example_notes ORDER BY id`)
	if len(rows) != 2 || rows[0][0] != "fix the --config path" || rows[1][0] != "plain -- text" {
		t.Fatalf("example_notes = %v, want %q and %q", rows, "fix the --config path", "plain -- text")
	}
}

// TestCommandWithDaemonStopped checks that the write gives ext.ExitNotRunning while the daemon
// is stopped, and that the read still works because it does not use the daemon.
//
// @created-by T022
// @spec FR-007
func TestCommandWithDaemonStopped(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{Modules: []ext.Module{example.New()}})
	ids := kit.SeedCards(exttest.SeedCard{Title: "card"})
	if res := kit.CLI("example", "add", strconv.FormatInt(ids[0], 10), "before the stop"); res.Code != ext.ExitOK {
		t.Fatalf("example add exit code = %d, stderr: %s", res.Code, res.Stderr)
	}

	kit.Stop()

	res := kit.CLI("example", "add", strconv.FormatInt(ids[0], 10), "after the stop")
	if res.Code != ext.ExitNotRunning {
		t.Fatalf("example add with the daemon stopped exit code = %d, want %d; stderr: %s", res.Code, ext.ExitNotRunning, res.Stderr)
	}
	res = kit.CLI("example", "list")
	if res.Code != ext.ExitOK || !strings.Contains(res.Stdout, "before the stop") {
		t.Fatalf("example list with the daemon stopped: code %d, stdout %q, stderr %q", res.Code, res.Stdout, res.Stderr)
	}
	if strings.Contains(res.Stdout, "after the stop") {
		t.Fatalf("example list shows a note that was not stored: %q", res.Stdout)
	}
}

// TestCommandOfDisabledModuleIsUnknown checks the off-switch: with `enabled = false` the
// command does nothing and exits like an unknown command.
//
// @created-by T022
// @spec FR-007
func TestCommandOfDisabledModuleIsUnknown(t *testing.T) {
	kit := exttest.Start(t, exttest.Options{
		Modules: []ext.Module{example.New()},
		Config:  "[modules.example]\nenabled = false\n",
	})
	res := kit.CLI("example", "list")
	if res.Code != ext.ExitUsage {
		t.Fatalf("example list of a disabled module exit code = %d, want %d; stderr: %s", res.Code, ext.ExitUsage, res.Stderr)
	}
	if !strings.Contains(res.Stderr, "unknown command") {
		t.Fatalf("stderr = %q, want unknown command", res.Stderr)
	}
}
