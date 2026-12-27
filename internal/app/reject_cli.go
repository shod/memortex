package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// rejectLinkUsage is the usage line of the reject-link command.
const rejectLinkUsage = "usage: memortex reject-link [--json] <id> <id>"

// rejectLinker is the daemon call that the reject-link command needs.
//
// @created-by T027
// @spec FR-011
type rejectLinker interface {
	RejectLink(ctx context.Context, a, b int64) (apiproto.RejectLinkAnswer, error)
}

// rejectLinkerFor builds the daemon client of the reject-link command. Tests
// replace it with a fake.
//
// @created-by T027
// @spec FR-011
var rejectLinkerFor = newRejectLinker

// daemonRejectLinker calls POST /links/reject. It runs apiclient.Discover on
// every call, so a daemon started later is found.
//
// @created-by T027
type daemonRejectLinker struct {
	overrides config.Overrides
}

// newRejectLinker builds the client for the folders of a config.
//
// @created-by T027
// @spec FR-011
func newRejectLinker(cfg config.Config) rejectLinker {
	return &daemonRejectLinker{overrides: config.Overrides{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir}}
}

// RejectLink sends the request to the daemon and maps the errors like the other
// daemon calls do (mapDaemonError).
//
// @created-by T027
// @spec FR-011
func (d *daemonRejectLinker) RejectLink(ctx context.Context, a, b int64) (apiproto.RejectLinkAnswer, error) {
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: d.overrides.ConfigPath, DataDir: d.overrides.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		return apiproto.RejectLinkAnswer{}, mapDaemonError(err)
	}
	ans, err := apiclient.New(ep).RejectLink(ctx, a, b)
	if err != nil {
		return apiproto.RejectLinkAnswer{}, mapDaemonError(err)
	}
	return ans, nil
}

// registerRejectLinkFlags registers the flags of the reject-link command.
//
// @created-by T027
// @spec FR-011
func registerRejectLinkFlags(fs *flag.FlagSet) {
	fs.Bool("json", false, "print the API answer as JSON")
}

// rejectLinkCommand removes the automatic contradiction links between two cards
// through the running daemon (contracts/cli.md "reject-link"). Bad arguments give
// exit 2. No link, no daemon or an API error give exit 1. Errors go to stderr.
//
// @created-by T027
// @spec FR-011
func rejectLinkCommand(ctx context.Context, env cmdEnv, args []string) int {
	a, b, ok := parseRejectIDs(env, args)
	if !ok {
		return ExitUsage
	}
	ans, err := rejectLinkerFor(env.Config).RejectLink(ctx, a, b)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, rejectLinkErrorText(err, a, b))
		return ExitFailure
	}
	if boolFlag(env.Flags, "json") {
		out, mErr := json.Marshal(ans)
		if mErr != nil {
			_, _ = fmt.Fprintln(env.Stderr, "reject-link: encode the answer: "+mErr.Error())
			return ExitFailure
		}
		_, _ = fmt.Fprintln(env.Stdout, string(out))
		return ExitOK
	}
	noun := "links"
	if ans.Removed == 1 {
		noun = "link"
	}
	_, _ = fmt.Fprintf(env.Stdout, "Removed %d %s between #%d and #%d. The pair will not be linked again.\n",
		ans.Removed, noun, a, b)
	return ExitOK
}

// parseRejectIDs checks that args are two different positive card ids. It prints
// the reason and the usage line to stderr and reports false when they are not.
// A word that looks like a flag is refused: flag parsing stops at the first
// non-flag word, so a late flag would otherwise be dropped without a message.
//
// @created-by T027
// @spec FR-011
func parseRejectIDs(env cmdEnv, args []string) (a, b int64, ok bool) {
	fail := func(reason string) (int64, int64, bool) {
		_, _ = fmt.Fprintf(env.Stderr, "reject-link: %s; %s\n", reason, rejectLinkUsage)
		return 0, 0, false
	}
	if len(args) != 2 {
		return fail("need exactly two card ids")
	}
	ids := make([]int64, 2)
	for i, s := range args {
		if name := strings.TrimLeft(s, "-"); name != s && env.Flags != nil && env.Flags.Lookup(name) != nil {
			return fail("flag -" + name + " after the ids; put flags before the ids")
		}
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil || id < 1 {
			return fail("the ids must be positive numbers")
		}
		ids[i] = id
	}
	if ids[0] == ids[1] {
		return fail("the two ids must differ")
	}
	return ids[0], ids[1], true
}

// rejectLinkErrorText maps a daemon error to the text of contracts/cli.md.
//
// @created-by T027
// @spec FR-011
func rejectLinkErrorText(err error, a, b int64) string {
	var de *mcpserver.DaemonError
	switch {
	case errors.Is(err, mcpserver.ErrDaemonNotRunning):
		return "the memortex daemon does not run; start it. Nothing was changed"
	case errors.As(err, &de) && de.Code == apiproto.CodeNotFound:
		return fmt.Sprintf("no automatic link between #%d and #%d", a, b)
	case errors.As(err, &de) && de.Code == apiproto.CodeBadRequest:
		parts := make([]string, 0, len(de.Fields))
		for _, f := range de.Fields {
			parts = append(parts, f.Name+": "+f.Problem)
		}
		return "reject-link: the daemon refused the ids (" + strings.Join(parts, "; ") + "). Nothing was changed"
	case errors.As(err, &de):
		return fmt.Sprintf("the memortex daemon API is not available (%s). Nothing was changed", de.Code)
	default:
		return "reject-link: the daemon request failed. Nothing was changed"
	}
}
