package app

import (
	"context"
	"flag"
	"fmt"
	"strings"

	"github.com/shod/memortex/internal/mcpserver"
)

// registerDueFlags registers the flags of the due command.
//
// @created-by T020
// @spec FR-021
func registerDueFlags(fs *flag.FlagSet) {
	fs.Int("days", 0, "number of days ahead (default [due].days, 0-365)")
	fs.String("owner", "", "show only the items of this owner")
	fs.String("scope", "all", "personal, team or all")
	fs.Int("limit", 0, "maximum number of items (default 20, 1-100)")
	fs.Bool("json", false, "print the answer as JSON")
}

// dueCommand prints the due items of the markdown notes (contracts/cli-due.md). It calls the
// same Server.Due as the list_due tool, so the CLI and MCP give the same items in the same order.
//
// The text output ends with exactly one newline, as "recent" does.
//
// @created-by T020
// @modified-by T001
// @spec FR-021
// @spec FR-022
// @spec FR-026
func dueCommand(ctx context.Context, env cmdEnv, args []string) int {
	if len(args) > 0 {
		_, _ = fmt.Fprintln(env.Stderr, "due: unexpected argument; usage: memortex due [--days N] [--owner NAME] [--scope personal|team|all] [--limit N] [--json]")
		return ExitUsage
	}
	srv, ok := openMemoryServer(env)
	if !ok {
		return ExitFailure
	}
	defer srv.Close()
	answer, text, err := srv.Due(ctx, mcpserver.DueArgs{
		Days:  memoryIntFlag(env, "days"),
		Owner: noteFlagValue(env.Flags, "owner"),
		Scope: noteFlagValue(env.Flags, "scope"),
		Limit: memoryIntFlag(env, "limit"),
	})
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, srv.ErrorText(err))
		return ExitFailure
	}
	// The tool text ends with a newline and printMemoryAnswer adds one more (issue #52).
	return printMemoryAnswer(env, "due", answer, strings.TrimRight(text, "\n"))
}
