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

// recordOutcomeDescription is the tool description of the contract.
//
// @created-by T043
const recordOutcomeDescription = "Spec Kit after implementation: record the outcome of a feature in memortex — " +
	"summary, decisions with reasons, rejected options, problems with fixes, tags. Call once per finished " +
	"feature. The same content twice is stored once."

// outcomeStructured is the structured content of a record_outcome answer.
//
// @created-by T043
type outcomeStructured struct {
	OutcomeCardID   int64   `json:"outcome_card_id"`
	DecisionCardIDs []int64 `json:"decision_card_ids"`
	Duplicate       bool    `json:"duplicate"`
}

// outcomeSchema is the input schema of record_outcome. It is written by hand
// because a list item is an object or a plain string (anyOf).
//
// @created-by T043
func outcomeSchema() map[string]any {
	item := func(props map[string]any) map[string]any {
		return map[string]any{
			"anyOf": []any{
				map[string]any{"type": "string"},
				map[string]any{"type": "object", "properties": props},
			},
		}
	}
	str := func(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
	list := func(desc string, items map[string]any) map[string]any {
		return map[string]any{"type": "array", "description": desc, "maxItems": 20, "items": items}
	}
	return map[string]any{
		"type":     "object",
		"required": []any{"project", "summary"},
		"properties": map[string]any{
			"project": str("project slug; an unknown slug creates the project"),
			"summary": map[string]any{"type": "string", "description": "what was done, 1-2000 characters", "minLength": 1, "maxLength": 2000},
			"decisions": list("decisions: {text, reason?} or a string",
				item(map[string]any{"text": str("the decision"), "reason": str("why")})),
			"rejected": list("rejected options: {option, reason?} or a string",
				item(map[string]any{"option": str("the option"), "reason": str("why not")})),
			"problems": list("problems: {problem, fix?} or a string",
				item(map[string]any{"problem": str("the problem"), "fix": str("the fix")})),
			"tags": map[string]any{
				"type": "array", "description": "tags, 1-50 characters, no spaces", "maxItems": 20,
				"items": map[string]any{"type": "string"},
			},
		},
	}
}

// itemFields decodes a list item that is an object or a plain string: a string
// becomes the main field (first); the second field stays empty.
func itemFields(raw json.RawMessage, first, second string) (string, string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '"' {
		var s string
		err := json.Unmarshal(raw, &s)
		return s, "", err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", "", err
	}
	a, _ := m[first].(string)
	b, _ := m[second].(string)
	return a, b, nil
}

// parseOutcomeInput decodes the raw tool arguments into an OutcomeInput.
//
// @created-by T043
func parseOutcomeInput(raw json.RawMessage) (OutcomeInput, error) {
	var w struct {
		Project   string            `json:"project"`
		Summary   string            `json:"summary"`
		Decisions []json.RawMessage `json:"decisions"`
		Rejected  []json.RawMessage `json:"rejected"`
		Problems  []json.RawMessage `json:"problems"`
		Tags      []string          `json:"tags"`
	}
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &w); err != nil {
			return OutcomeInput{}, fmt.Errorf("invalid arguments: %w", err)
		}
	}
	in := OutcomeInput{Project: w.Project, Summary: w.Summary, Tags: w.Tags}
	for i, r := range w.Decisions {
		a, b, err := itemFields(r, "text", "reason")
		if err != nil {
			return in, fmt.Errorf("decisions[%d]: must be an object or a string", i)
		}
		in.Decisions = append(in.Decisions, OutcomeDecision{Text: a, Reason: b})
	}
	for i, r := range w.Rejected {
		a, b, err := itemFields(r, "option", "reason")
		if err != nil {
			return in, fmt.Errorf("rejected[%d]: must be an object or a string", i)
		}
		in.Rejected = append(in.Rejected, OutcomeRejected{Option: a, Reason: b})
	}
	for i, r := range w.Problems {
		a, b, err := itemFields(r, "problem", "fix")
		if err != nil {
			return in, fmt.Errorf("problems[%d]: must be an object or a string", i)
		}
		in.Problems = append(in.Problems, OutcomeProblem{Problem: a, Fix: b})
	}
	return in, nil
}

// recordOutcomeTool is the handler of the record_outcome tool. It sends the
// outcome to the daemon and never opens the store.
//
// @created-by T043
// @spec FR-040
// @spec FR-044
// @spec FR-046
func (s *Server) recordOutcomeTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	in, err := parseOutcomeInput(req.Params.Arguments)
	if err != nil {
		return errorResult("outcome not saved: " + err.Error()), nil
	}
	if s.daemon == nil {
		// No daemon configured: the same as a daemon that does not run.
		return errorResult(outcomeErrorText(ErrDaemonNotRunning)), nil
	}
	res, err := s.daemon.RecordOutcome(ctx, in)
	if err != nil {
		return errorResult(outcomeErrorText(err)), nil
	}
	ids := make([]string, 0, len(res.DecisionCardIDs))
	for _, id := range res.DecisionCardIDs {
		ids = append(ids, fmt.Sprintf("#%d", id))
	}
	lead := "Outcome recorded for"
	if res.Duplicate {
		lead = "This outcome is already recorded for"
	}
	text := fmt.Sprintf("%s %s: outcome card #%d", lead, in.Project, res.OutcomeCardID)
	if len(ids) > 0 {
		text += ", decision cards " + strings.Join(ids, ", ")
	}
	text += "."
	sc := outcomeStructured(res)
	if sc.DecisionCardIDs == nil {
		sc.DecisionCardIDs = []int64{}
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: text}},
		StructuredContent: sc,
	}, nil
}

// outcomeErrorText maps a daemon error to the text of the contract table.
//
// @created-by T043
// @spec FR-047
func outcomeErrorText(err error) string {
	var de *DaemonError
	switch {
	case errors.Is(err, ErrDaemonNotRunning):
		return "the memortex daemon does not run; start it. The outcome was not saved"
	case errors.As(err, &de):
		switch {
		case de.Code == codeTeamOnly:
			return teamOnlyText
		case de.Code == "bad_request" && len(de.Fields) > 0:
			parts := make([]string, 0, len(de.Fields))
			for _, f := range de.Fields {
				parts = append(parts, f.Name+": "+f.Problem)
			}
			return "outcome not saved: " + strings.Join(parts, "; ")
		case de.Code == "unavailable":
			return fmt.Sprintf("the memortex daemon API is not available (%s); check memortex status. The outcome was not saved", de.Reason)
		default:
			return fmt.Sprintf("outcome not saved: the memortex daemon answered %s; check memortex status", de.Code)
		}
	default:
		return "outcome not saved: the memortex daemon answered an unexpected error; check memortex status"
	}
}
