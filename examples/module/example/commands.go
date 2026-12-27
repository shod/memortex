package example

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/pkg/apiclient"
	"github.com/shod/memortex/pkg/apiproto"
)

// commandSummary is the line of the command in `memortex --help`.
const commandSummary = "list and add the notes of the example module"

// commandUsage is the synopsis after "memortex [global flags]".
//
// @modified-by T026
const commandUsage = "example list [--limit N] [--scope personal|team|all] | add <card-id> <text...> | cards [--limit N]" +
	". Put -- before a text that holds a word that starts with --"

// defaultListLimit is the number of rows that `example list` prints without --limit.
const defaultListLimit = 20

// exampleCommand is the `memortex example` command. The core parses the global flags and
// answers -h; the command parses its own flags.
//
// @created-by T022
//
// @modified-by T030
func exampleCommand(cardsLimit int) ext.Command {
	run := func(ctx context.Context, c ext.CommandContext, args []string) int {
		return runExample(ctx, c, args, cardsLimit)
	}
	return ext.Command{Name: moduleName, Summary: commandSummary, Usage: commandUsage, Run: run}
}

// runExample dispatches the subcommand.
//
// @created-by T022
// @modified-by T026
// @modified-by T030
func runExample(ctx context.Context, c ext.CommandContext, args []string, cardsLimit int) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(c.Stderr(), "example: need a subcommand; usage: memortex "+commandUsage)
		return ext.ExitUsage
	}
	switch args[0] {
	case "list":
		return runList(ctx, c, args[1:])
	case "add":
		return runAdd(ctx, c, args[1:])
	case "cards":
		return runCards(ctx, c, args[1:], cardsLimit)
	}
	_, _ = fmt.Fprintf(c.Stderr(), "example: unknown subcommand %q; usage: memortex %s\n", args[0], commandUsage)
	return ext.ExitUsage
}

// runList prints the newest notes. It reads the read-only database and needs no daemon.
//
// @created-by T022
func runList(ctx context.Context, c ext.CommandContext, args []string) int {
	fs := flag.NewFlagSet("example list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	limit := fs.Int("limit", defaultListLimit, "maximum number of rows")
	scope := fs.String("scope", "", "personal, team or all; the client profile can narrow it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || *limit < 1 {
		_, _ = fmt.Fprintln(c.Stderr(), "example list: wrong arguments; usage: memortex "+commandUsage)
		return ext.ExitUsage
	}
	dec, err := c.ResolveScope(ctx, *scope)
	if err != nil {
		_, _ = fmt.Fprintln(c.Stderr(), "example list: the scope is not allowed")
		return ext.ExitFailure
	}
	query, qargs := `SELECT id, card_id, text FROM example_notes ORDER BY id DESC LIMIT ?`, []any{*limit}
	if dec.Scope != "all" {
		query = `SELECT n.id, n.card_id, n.text FROM example_notes n JOIN ext_cards c ON c.id = n.card_id ` +
			`WHERE c.scope = ? ORDER BY n.id DESC LIMIT ?`
		qargs = []any{dec.Scope, *limit}
	}
	var rows []noteItem
	err = c.Read(ctx, func(q ext.Queryer) error {
		res, err := q.QueryContext(ctx, query, qargs...)
		if err != nil {
			return err
		}
		defer func() { _ = res.Close() }()
		for res.Next() {
			var n noteItem
			if err := res.Scan(&n.ID, &n.CardID, &n.Text); err != nil {
				return err
			}
			rows = append(rows, n)
		}
		return res.Err()
	})
	if err != nil {
		_, _ = fmt.Fprintln(c.Stderr(), "example list: could not read the notes; start the daemon once to update the database")
		return ext.ExitFailure
	}
	for _, n := range rows {
		_, _ = fmt.Fprintf(c.Stdout(), "%d\t%d\t%s\n", n.ID, n.CardID, oneLine(n.Text))
	}
	return ext.ExitOK
}

// runAdd adds a note through the route of the module: the command process has no write access.
// A "--" directly after the card id is not part of the text.
//
// @created-by T022
func runAdd(ctx context.Context, c ext.CommandContext, args []string) int {
	if len(args) >= 2 && args[1] == "--" {
		args = append(args[:1:1], args[2:]...)
	}
	if len(args) < 2 {
		_, _ = fmt.Fprintln(c.Stderr(), "example add: need a card id and a text; usage: memortex "+commandUsage)
		return ext.ExitUsage
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || id < 1 {
		_, _ = fmt.Fprintln(c.Stderr(), "example add: the card id must be a positive number; usage: memortex "+commandUsage)
		return ext.ExitUsage
	}
	var out noteAnswer
	err = c.Daemon().Do(ctx, http.MethodPost, "/example/notes", nil,
		noteRequest{CardID: id, Text: strings.Join(args[1:], " ")}, &out)
	var ae *apiproto.APIError
	switch {
	case errors.As(err, &ae):
		_, _ = fmt.Fprintln(c.Stderr(), "example add: the daemon refused the note: "+ae.Code)
		return ext.ExitFailure
	case errors.Is(err, apiclient.ErrNotRunning):
		_, _ = fmt.Fprintln(c.Stderr(), "example add: memortex is not running; start it: memortex run")
		return ext.ExitNotRunning
	case err != nil:
		_, _ = fmt.Fprintln(c.Stderr(), "example add: the request failed")
		return ext.ExitFailure
	}
	_, _ = fmt.Fprintf(c.Stdout(), "note %d added\n", out.ID)
	return ext.ExitOK
}

// oneLine replaces the line breaks of a text, so one note is one row.
func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(s)
}
