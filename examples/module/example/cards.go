package example

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/shod/memortex/ext"
)

// cardsSchema is the input schema of example_cards.
const cardsSchema = `{"type":"object","properties":{"limit":{"type":"integer","description":"number of cards, 1-100"}}}`

// defaultCardsLimit is the number of cards that example_cards reads without a limit.
const defaultCardsLimit = 20

// maxCardsLimit is the largest number of cards that example_cards reads.
const maxCardsLimit = 100

// cardItem is one card in the answer of example_cards.
type cardItem struct {
	ID       int64               `json:"id"`
	Title    string              `json:"title"`
	Project  string              `json:"project"`
	Entities map[string][]string `json:"entities"`
}

// noteProject is one note with the project of its card.
type noteProject struct {
	ID      int64  `json:"id"`
	CardID  int64  `json:"card_id"`
	Project string `json:"project"`
}

// cardsAnswer is the answer of example_cards.
type cardsAnswer struct {
	Cards []cardItem    `json:"cards"`
	Notes []noteProject `json:"notes"`
}

// errScopeUnclear is the error of a scope that is not personal, team or all. The tool fails
// closed: it reads nothing.
var errScopeUnclear = errors.New("example: the scope of the call is not clear")

// allowedScopes returns the card scopes of an effective scope. An unknown scope gives an error,
// so the caller reads nothing.
func allowedScopes(scope string) ([]string, error) {
	switch scope {
	case "all":
		return []string{"personal", "team"}, nil
	case "personal", "team":
		return []string{scope}, nil
	default:
		return nil, errScopeUnclear
	}
}

// readCards reads the oldest cards by update time and the notes with the project of their
// card. It uses only the read-only paths of the context: the card reader and Read. A card and a
// note outside the allowed scopes are left out; the SQL of the notes filters by the scope of
// ext_cards too.
//
// @created-by T026
// @modified-by T020
func readCards(ctx context.Context, cards ext.CardReader,
	read func(ctx context.Context, fn func(q ext.Queryer) error) error, limit int, scopes []string,
) (cardsAnswer, error) {
	page, err := cards.Page(ctx, ext.CardPageQuery{Order: ext.ByUpdated, Limit: limit})
	if err != nil {
		return cardsAnswer{}, err
	}
	out := cardsAnswer{Cards: make([]cardItem, 0, len(page)), Notes: []noteProject{}}
	for _, c := range page {
		if !slices.Contains(scopes, c.Scope) {
			continue
		}
		out.Cards = append(out.Cards, cardItem{ID: c.ID, Title: c.Title, Project: c.Project, Entities: c.Entities})
	}
	list, err := json.Marshal(scopes)
	if err != nil {
		return cardsAnswer{}, err
	}
	err = read(ctx, func(q ext.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT n.id, n.card_id, c.project FROM example_notes n `+
			`JOIN ext_cards c ON c.id = n.card_id `+
			`WHERE c.scope IN (SELECT value FROM json_each(?)) ORDER BY n.id LIMIT 100`, string(list))
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var n noteProject
			if err := rows.Scan(&n.ID, &n.CardID, &n.Project); err != nil {
				return err
			}
			out.Notes = append(out.Notes, n)
		}
		return rows.Err()
	})
	return out, err
}

// cardsTool returns the handler of example_cards. It answers the oldest cards and the notes
// with their project. It is read-only. Without a limit in the input it reads defaultLimit
// cards (the config key `limit`).
//
// @created-by T026
// @modified-by T030
func cardsTool(defaultLimit int) func(context.Context, ext.ToolContext, json.RawMessage) (ext.ToolResult, error) {
	return func(ctx context.Context, c ext.ToolContext, args json.RawMessage) (ext.ToolResult, error) {
		return cardsAnswerFor(ctx, c, args, defaultLimit)
	}
}

// cardsAnswerFor is the body of the example_cards handler.
//
// @created-by T030
func cardsAnswerFor(ctx context.Context, c ext.ToolContext, args json.RawMessage, defaultLimit int) (ext.ToolResult, error) {
	in := struct {
		Limit int `json:"limit"`
	}{Limit: defaultLimit}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil || in.Limit < 1 || in.Limit > maxCardsLimit {
			return ext.ToolResult{Text: "limit must be 1-100", IsError: true}, nil
		}
	}
	dec, err := c.ResolveScope(ctx, "")
	if err != nil {
		// A scope error keeps the core text; the server maps it.
		return ext.ToolResult{}, err
	}
	scopes, err := allowedScopes(dec.Scope)
	if err != nil {
		return ext.ToolResult{}, &ext.SafeError{Text: "could not read the cards", Err: err}
	}
	out, err := readCards(ctx, c.Cards(), c.Read, in.Limit, scopes)
	if err != nil {
		return ext.ToolResult{}, &ext.SafeError{Text: "could not read the cards", Err: err}
	}
	text, err := json.Marshal(out)
	if err != nil {
		return ext.ToolResult{}, err
	}
	return ext.ToolResult{Text: string(text)}, nil
}

// runCards prints the oldest cards: id, project and title. It reads the read-only database
// and needs no daemon.
//
// @created-by T026
// @modified-by T030
func runCards(ctx context.Context, c ext.CommandContext, args []string, defaultLimit int) int {
	limit := defaultLimit
	if len(args) == 2 && args[0] == "--limit" {
		if _, err := fmt.Sscanf(args[1], "%d", &limit); err != nil || limit < 1 || limit > maxCardsLimit {
			_, _ = fmt.Fprintln(c.Stderr(), "example cards: the limit must be 1-100; usage: memortex "+commandUsage)
			return ext.ExitUsage
		}
	} else if len(args) != 0 {
		_, _ = fmt.Fprintln(c.Stderr(), "example cards: wrong arguments; usage: memortex "+commandUsage)
		return ext.ExitUsage
	}
	dec, err := c.ResolveScope(ctx, "")
	var scopes []string
	if err == nil {
		scopes, err = allowedScopes(dec.Scope)
	}
	if err != nil {
		_, _ = fmt.Fprintln(c.Stderr(), "example cards: could not resolve the scope")
		return ext.ExitFailure
	}
	out, err := readCards(ctx, c.Cards(), c.Read, limit, scopes)
	if err != nil {
		_, _ = fmt.Fprintln(c.Stderr(), "example cards: could not read the cards; start the daemon once to update the database")
		return ext.ExitFailure
	}
	for _, card := range out.Cards {
		_, _ = fmt.Fprintf(c.Stdout(), "%d\t%s\t%s\n", card.ID, card.Project, oneLine(strings.TrimSpace(card.Title)))
	}
	return ext.ExitOK
}
