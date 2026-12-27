package app

import (
	"context"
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

// rateUsage is the usage line of the rate command.
//
// @created-by T026
const rateUsage = `usage: memortex rate <card-id> useful|wrong [--reason "<text>"]`

// registerRateFlags registers the flags of the rate command.
//
// @created-by T026
func registerRateFlags(fs *flag.FlagSet) {
	fs.String("reason", "", "short reason for the mark")
}

// rateCommand marks a card as useful or wrong through the running daemon
// (contracts/cli.md "rate"). Bad arguments give exit 2. No daemon, an unknown
// card or an API error give exit 1. Errors go to stderr.
//
// @created-by T026
// @modified-by T032
func rateCommand(ctx context.Context, env cmdEnv, args []string) int {
	reason := ""
	if env.Flags != nil {
		if f := env.Flags.Lookup("reason"); f != nil {
			reason = f.Value.String()
		}
	}
	id, verdict, reason, ok := parseRateArgs(env, args, reason)
	if !ok {
		return ExitUsage
	}
	req := apiproto.FeedbackRequest{CardID: id, Verdict: verdict, Reason: reason, Source: "user", Client: "cli"}
	ans, err := rateCard(ctx, env.Config, req)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, rateErrorText(err, id))
		return ExitFailure
	}
	if ans.Duplicate {
		_, _ = fmt.Fprintf(env.Stdout, "Card %d: already marked %s in the last 10 minutes.\n", ans.CardID, verdict)
		return ExitOK
	}
	_, _ = fmt.Fprintf(env.Stdout, "Card %d marked %s (useful %d, wrong %d).\n", ans.CardID, verdict, ans.Useful, ans.Wrong)
	return ExitOK
}

// parseRateArgs splits args into the card id, the verdict and the reason. The
// --reason flag works before and after the positional words (the flag package
// stops at the first positional word, so a late flag is read here). It prints
// the reason and the usage line to stderr and reports false for bad input.
//
// @created-by T032
func parseRateArgs(env cmdEnv, args []string, reason string) (id int64, verdict, outReason string, ok bool) {
	fail := func(msg string) (int64, string, string, bool) {
		_, _ = fmt.Fprintf(env.Stderr, "rate: %s; %s\n", msg, rateUsage)
		return 0, "", "", false
	}
	var pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		name := strings.TrimLeft(a, "-")
		if name != a && len(a)-len(name) <= 2 {
			switch {
			case name == "reason":
				if i+1 >= len(args) {
					return fail("flag --reason needs a value")
				}
				i++
				reason = args[i]
				continue
			case strings.HasPrefix(name, "reason="):
				reason = strings.TrimPrefix(name, "reason=")
				continue
			}
		}
		pos = append(pos, a)
	}
	if len(pos) != 2 {
		return fail("need a card id and a verdict")
	}
	n, err := strconv.ParseInt(pos[0], 10, 64)
	if err != nil || n < 1 {
		return fail("the card id must be a positive number")
	}
	if pos[1] != "useful" && pos[1] != "wrong" {
		return fail(`the verdict must be "useful" or "wrong"`)
	}
	return n, pos[1], reason, true
}

// rateCard sends the mark to POST /feedback. It runs apiclient.Discover on every
// call, so a daemon started later is found. Errors are mapped by mapDaemonError.
//
// @created-by T032
func rateCard(ctx context.Context, cfg config.Config, req apiproto.FeedbackRequest) (apiproto.FeedbackAnswer, error) {
	overrides := config.Overrides{ConfigPath: cfg.ConfigPath, DataDir: cfg.DataDir}
	ep, err := apiclient.Discover(apiclient.DiscoverOptions{ConfigPath: overrides.ConfigPath, DataDir: overrides.DataDir, Getenv: func(string) string { return "" }})
	if err != nil {
		return apiproto.FeedbackAnswer{}, mapDaemonError(err)
	}
	ans, err := apiclient.New(ep).RateCard(ctx, req)
	if err != nil {
		return apiproto.FeedbackAnswer{}, mapDaemonError(err)
	}
	return ans, nil
}

// rateErrorText maps a daemon error to the stderr text of contracts/cli.md.
//
// @created-by T032
func rateErrorText(err error, id int64) string {
	var de *mcpserver.DaemonError
	switch {
	case errors.Is(err, mcpserver.ErrDaemonNotRunning):
		return "the memortex daemon does not run; start it. Nothing was changed"
	case errors.As(err, &de) && (de.Code == apiproto.CodeCardNotFound || de.Code == apiproto.CodeNotFound):
		return fmt.Sprintf("card %d not found", id)
	case errors.As(err, &de) && de.Code == apiproto.CodeBadRequest:
		parts := make([]string, 0, len(de.Fields))
		for _, f := range de.Fields {
			parts = append(parts, f.Name+": "+f.Problem)
		}
		if len(parts) == 0 {
			return "the daemon rejected the mark. Nothing was changed"
		}
		return "the daemon rejected the mark (" + strings.Join(parts, "; ") + "). Nothing was changed"
	case errors.As(err, &de):
		return fmt.Sprintf("the memortex daemon API is not available (%s). Nothing was changed", de.Code)
	default:
		return "rate: the daemon request failed. Nothing was changed"
	}
}
