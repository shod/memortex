package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// rateCardDescription is the tool description of the contract.
//
// @created-by T025
const rateCardDescription = "Mark a card from this brain as useful or wrong after you used it. " +
	"Use `wrong` when the card states an old or false fact; add a short reason. Marks change the search " +
	"rank. Requires the running daemon."

// codeCardNotFound is the daemon error code of an unknown card (404). The
// mcpserver component cannot import apiproto, so it keeps the literal.
//
// @created-by T031
const codeCardNotFound = "card_not_found"

// rateStructured is the structured content of a rate_card answer.
//
// @created-by T031
type rateStructured struct {
	CardID    int64  `json:"card_id"`
	Verdict   string `json:"verdict"`
	Duplicate bool   `json:"duplicate"`
	Useful    int    `json:"useful"`
	Wrong     int    `json:"wrong"`
}

// rateCardSchema is the input schema of rate_card.
//
// @created-by T025
// @modified-by T031
func rateCardSchema() map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []any{"id", "verdict"},
		"properties": map[string]any{
			"id": map[string]any{
				"type": "integer", "description": "card id from a search or get_card, at least 1", "minimum": 1,
			},
			"verdict": map[string]any{
				"type": "string", "description": "useful or wrong", "enum": []any{"useful", "wrong"},
			},
			"reason": map[string]any{
				"type": "string", "description": "why; up to 500 characters", "maxLength": 500,
			},
		},
	}
}

// rateCardTool is the handler of the rate_card tool. It reads the card with the effective scope
// first, so a hidden card gets the same reply as a missing one and no mark reaches the daemon.
// Then it sends the mark to the daemon.
//
// @created-by T025
// @modified-by T031
// @modified-by T014
// @spec FR-006
// @spec FR-012
// @spec FR-013
func (s *Server) rateCardTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var w struct {
		ID      *int64 `json:"id"`
		Verdict string `json:"verdict"`
		Reason  string `json:"reason"`
	}
	if raw := req.Params.Arguments; len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &w); err != nil {
			return errorResult("invalid input: " + err.Error() + " (id: integer, verdict: useful or wrong, reason: text)"), nil
		}
	}
	if problems := checkRateInput(w.ID, w.Verdict, w.Reason); len(problems) > 0 {
		return errorResult("invalid input: " + strings.Join(problems, "; ")), nil
	}
	if s.daemon == nil {
		// No daemon configured: the same as a daemon that does not run.
		return errorResult(RateErrorText(ErrDaemonNotRunning, *w.ID)), nil
	}
	if hidden, err := s.cardHiddenFromScope(ctx, *w.ID); err != nil {
		return errorResult(s.errorText(err)), nil
	} else if hidden {
		// Same text as the daemon gives for an unknown card (FR-013).
		return errorResult(RateErrorText(&DaemonError{Code: codeCardNotFound}, *w.ID)), nil
	}
	in := RateInput{CardID: *w.ID, Verdict: w.Verdict, Reason: w.Reason, Source: "agent"}
	if req.Session != nil {
		if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
			in.Client = p.ClientInfo.Name
		}
	}
	res, err := s.daemon.RateCard(ctx, in)
	if err != nil {
		return errorResult(RateErrorText(err, *w.ID)), nil
	}
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: RateAnswerText(res, w.Verdict)}},
		StructuredContent: rateStructured{
			CardID: res.CardID, Verdict: w.Verdict, Duplicate: res.Duplicate, Useful: res.Useful, Wrong: res.Wrong,
		},
	}, nil
}

// cardHiddenFromScope reports whether a card is missing or outside the effective scope of the
// server profile. rate_card has no scope argument, so it checks the card against the profile
// ceiling (max_scope), not the default scope: a card the client may see can be rated. When the
// store cannot be opened, the card cannot be checked: under the ceiling all the daemon decides,
// as before; under personal or team the card counts as hidden (fail closed).
//
// @created-by T014
// @modified-by T019
// @spec FR-012
func (s *Server) cardHiddenFromScope(ctx context.Context, id int64) (bool, error) {
	st, err := s.getStore(ctx)
	if err != nil {
		// No store: only the scope all keeps the daemon-only behavior.
		p := s.profile()
		return p.MaxScope != scopeAll, nil //nolint:nilerr // fail closed below all
	}
	sc, err := s.resolveScope(ctx, st, s.profile().MaxScope)
	if err != nil {
		return false, err
	}
	if sc.HideAll {
		// Team-only mode without a valid allowlist: every card is hidden (FR-025, T032).
		return true, nil
	}
	rows, err := st.ShortCardsByID(ctx, sc.Effective, []int64{id})
	if err != nil {
		return false, err
	}
	return len(rows) == 0, nil
}

// RateAnswerText builds the answer text of a card mark.
//
// @created-by T031
// @spec FR-006
func RateAnswerText(res RateResult, verdict string) string {
	if res.Duplicate {
		return "Already saved in the last 10 minutes."
	}
	return fmt.Sprintf("Saved: card %d marked %s (useful %d, wrong %d).", res.CardID, verdict, res.Useful, res.Wrong)
}

// RateErrorText maps a daemon error to the text of the contract.
//
// @created-by T031
// @spec FR-006
func RateErrorText(err error, cardID int64) string {
	var de *DaemonError
	switch {
	case errors.Is(err, ErrDaemonNotRunning):
		return "the memortex daemon is not running; nothing was saved"
	case errors.As(err, &de):
		switch {
		case de.Code == codeCardNotFound:
			return fmt.Sprintf("card %d not found", cardID)
		case de.Code == "bad_request" && len(de.Fields) > 0:
			parts := make([]string, 0, len(de.Fields))
			for _, f := range de.Fields {
				parts = append(parts, f.Name+": "+f.Problem)
			}
			return "invalid input: " + strings.Join(parts, "; ")
		case de.Code == "unavailable":
			return fmt.Sprintf("the memortex daemon API is not available (%s); nothing was saved", de.Reason)
		default:
			return fmt.Sprintf("the memortex daemon answered %s; nothing was saved", de.Code)
		}
	default:
		return "the memortex daemon answered an unexpected error; nothing was saved"
	}
}
