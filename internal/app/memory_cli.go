package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
)

// memoryGetwd returns the working folder. It decides the default project of the
// decisions command (use currentProjectSlug). Tests replace it.
//
// @created-by T019
// @spec FR-020
var memoryGetwd = os.Getwd

// registerDecisionsFlags registers the flags of the decisions command.
//
// @created-by T019
// @spec FR-020
func registerDecisionsFlags(fs *flag.FlagSet) {
	fs.String("project", "", "project slug (default: project of the working folder)")
	fs.String("module", "", "module name")
	fs.Int("limit", 0, "maximum number of decisions (default 7, 1-50)")
	fs.Bool("json", false, "print the answer as JSON")
}

// registerRecentFlags registers the flags of the recent command.
//
// @created-by T019
// @spec FR-020
func registerRecentFlags(fs *flag.FlagSet) {
	fs.String("project", "", "project slug (default: all projects)")
	fs.Int("days", 0, "number of days back (default 7)")
	fs.Int("limit", 0, "maximum number of cards (default 8)")
	fs.Bool("json", false, "print the answer as JSON")
}

// registerCardFlags registers the flags of the card command.
//
// @created-by T019
// @spec FR-020
func registerCardFlags(fs *flag.FlagSet) {
	fs.Bool("json", false, "print the answer as JSON")
}

// openMemoryServer checks that the store file exists and builds the MCP server
// over it. The server opens the store read-only on the first call, so the
// commands need no daemon. The caller closes the server. On an error it prints
// the message and returns false.
//
// @created-by T021
// @spec FR-024
func openMemoryServer(env cmdEnv) (*mcpserver.Server, bool) {
	path := config.StorePath(env.Config.DataDir)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			_, _ = fmt.Fprintf(env.Stderr, "store not found: %s\n", path)
		} else {
			fail(env.Stderr, fmt.Errorf("stat store %s: %w", path, err))
		}
		return nil, false
	}
	return newMCPServer(env.Config), true
}

// memoryIntFlag returns a pointer to an int flag, or nil when the user did not
// set it. A set value, also 0, goes to the shared logic, which rejects a bad
// value with the same text as the MCP tool.
//
// @created-by T021
func memoryIntFlag(env cmdEnv, name string) *int {
	if env.Flags == nil {
		return nil
	}
	set := false
	env.Flags.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	if !set {
		return nil
	}
	n, err := strconv.Atoi(noteFlagValue(env.Flags, name))
	if err != nil {
		return nil
	}
	return &n
}

// printMemoryAnswer prints the text, or the answer as one JSON value, and
// returns the exit code.
//
// @created-by T021
// @spec FR-023
func printMemoryAnswer(env cmdEnv, name string, answer any, text string) int {
	if w, ok := answer.(interface{ ScopeWarningText() string }); ok && w.ScopeWarningText() != "" {
		// The warning goes to stderr, so the JSON output stays valid (FR-025).
		_, _ = fmt.Fprintln(env.Stderr, w.ScopeWarningText())
	}
	if noteFlagValue(env.Flags, "json") == "true" {
		out, err := json.Marshal(answer)
		if err != nil {
			_, _ = fmt.Fprintf(env.Stderr, "%s: encode the answer: %v\n", name, err)
			return ExitFailure
		}
		_, _ = fmt.Fprintln(env.Stdout, string(out))
		return ExitOK
	}
	_, _ = fmt.Fprintln(env.Stdout, text)
	return ExitOK
}

// decisionsCommand prints the decisions of a project (contracts/cli.md
// "decisions"). Without --project it uses the project of the working folder.
//
// @created-by T021
// @spec FR-020
// @spec FR-024
func decisionsCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(env.Stderr, "decisions: unexpected argument; usage: memortex decisions [flags]")
		return ExitUsage
	}
	project := noteFlagValue(env.Flags, "project")
	if project == "" {
		if cwd, err := memoryGetwd(); err == nil {
			home, _ := os.UserHomeDir()
			project = currentProjectSlug(cwd, env.Config, home)
		}
	}
	if project == "" {
		_, _ = fmt.Fprintln(env.Stderr, "decisions: no project; use --project <slug>")
		return ExitUsage
	}
	srv, ok := openMemoryServer(env)
	if !ok {
		return ExitFailure
	}
	defer srv.Close()
	answer, text, err := srv.Decisions(ctx, mcpserver.DecisionsArgs{
		Project: project,
		Module:  noteFlagValue(env.Flags, "module"),
		Limit:   memoryIntFlag(env, "limit"),
	})
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, srv.ErrorText(err))
		return ExitFailure
	}
	return printMemoryAnswer(env, "decisions", answer, text)
}

// recentCommand prints the latest cards (contracts/cli.md "recent"). Without
// --project it covers all projects.
//
// @created-by T021
// @spec FR-020
// @spec FR-024
func recentCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(env.Stderr, "recent: unexpected argument; usage: memortex recent [flags]")
		return ExitUsage
	}
	srv, ok := openMemoryServer(env)
	if !ok {
		return ExitFailure
	}
	defer srv.Close()
	answer, text, err := srv.Recent(ctx, mcpserver.RecentArgs{
		Project: noteFlagValue(env.Flags, "project"),
		Days:    memoryIntFlag(env, "days"),
		Limit:   memoryIntFlag(env, "limit"),
	})
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, srv.ErrorText(err))
		return ExitFailure
	}
	return printMemoryAnswer(env, "recent", answer, text)
}

// cardCommand prints one full card by id (contracts/cli.md "card").
//
// @created-by T021
// @spec FR-020
// @spec FR-024
func cardCommand(ctx context.Context, env cmdEnv, args []string) int {
	const usage = "card: need one card id; usage: memortex card [--json] <id>"
	if len(args) != 1 {
		_, _ = fmt.Fprintln(env.Stderr, usage)
		return ExitUsage
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id < 1 {
		_, _ = fmt.Fprintln(env.Stderr, "card: the id must be a positive number; usage: memortex card [--json] <id>")
		return ExitUsage
	}
	srv, ok := openMemoryServer(env)
	if !ok {
		return ExitFailure
	}
	defer srv.Close()
	answer, text, err := srv.Card(ctx, id)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, srv.ErrorText(err))
		return ExitFailure
	}
	return printMemoryAnswer(env, "card", answer, text)
}
