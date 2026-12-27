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

// recordNoteDescription is the tool description of the contract.
//
// @created-by T015
const recordNoteDescription = "Save one short decision or note in memortex right now. Use it for a fact that no " +
	"session holds, for example 'we chose X because Y'. For the result of a whole implementation use record_outcome."

// noteStructured is the structured content of a record_note answer.
//
// @created-by T015
type noteStructured struct {
	CardID    int64  `json:"card_id"`
	Type      string `json:"type"`
	Project   string `json:"project"`
	Duplicate bool   `json:"duplicate"`
}

// noteSchema is the input schema of record_note.
//
// @created-by T015
func noteSchema() map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []any{"text"},
		"properties": map[string]any{
			"text": map[string]any{"type": "string", "description": "the note or decision, 1-2000 characters", "minLength": 1, "maxLength": 2000},
			"type": map[string]any{"type": "string", "description": "note (default) or decision", "enum": []any{"note", "decision"}},
			"reason": map[string]any{
				"type": "string", "description": "why; only for a decision, up to 1000 characters", "maxLength": 1000,
			},
			"project": map[string]any{
				"type": "string", "description": "project slug; default is the project of the server working folder",
			},
			"tags": map[string]any{
				"type": "array", "description": "up to 10 short words", "maxItems": 10,
				"items": map[string]any{"type": "string"},
			},
		},
	}
}

// recordNoteTool is the handler of the record_note tool. It sends the note to
// the daemon and never opens the store.
//
// @created-by T015
// @spec FR-001
// @spec FR-004
// @spec FR-011
func (s *Server) recordNoteTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var in NoteInput
	if raw := req.Params.Arguments; len(bytes.TrimSpace(raw)) > 0 {
		var w struct {
			Text    string   `json:"text"`
			Type    string   `json:"type"`
			Reason  string   `json:"reason"`
			Project string   `json:"project"`
			Tags    []string `json:"tags"`
		}
		if err := json.Unmarshal(raw, &w); err != nil {
			return errorResult("note not saved: invalid arguments: " + err.Error()), nil
		}
		in = NoteInput{Text: w.Text, Type: w.Type, Reason: w.Reason, Project: w.Project, Tags: w.Tags}
	}
	if in.Project == "" {
		in.Project = s.curProject
	}
	if s.daemon == nil {
		// No daemon configured: the same as a daemon that does not run.
		return errorResult(NoteErrorText(ErrDaemonNotRunning)), nil
	}
	res, err := s.daemon.RecordNote(ctx, in)
	if err != nil {
		return errorResult(NoteErrorText(err)), nil
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: NoteAnswerText(res)}},
		StructuredContent: noteStructured(res),
	}, nil
}

// NoteAnswerText builds the answer text of a saved note. The MCP tool and the
// CLI use it, so both say the same.
//
// @created-by T015
// @spec FR-001
func NoteAnswerText(res NoteResult) string {
	lead := "Saved"
	if res.Duplicate {
		lead = "Already saved:"
	}
	text := fmt.Sprintf("%s %s #%d", lead, res.Type, res.CardID)
	if res.Project != "" {
		text += " in project " + res.Project
	}
	return text + "."
}

// codeTeamOnly is the daemon error code of a write that team-only mode refuses (403), and
// teamOnlyText is the fixed text of the MCP tools and the CLI for it (spec 034 FR-021).
//
// @created-by T031
// @spec FR-021
const (
	codeTeamOnly = "team_only"
	teamOnlyText = "this instance holds team knowledge only; personal notes and outcomes are not stored"
)

// NoteErrorText maps a daemon error to the text of the contract table. The MCP
// tool and the CLI use it.
//
// @created-by T015
// @spec FR-011
func NoteErrorText(err error) string {
	var de *DaemonError
	switch {
	case errors.Is(err, ErrDaemonNotRunning):
		return "the memortex daemon does not run; start it. The note was not saved"
	case errors.As(err, &de):
		switch {
		case de.Code == codeTeamOnly:
			return teamOnlyText
		case de.Code == "bad_request" && len(de.Fields) > 0:
			parts := make([]string, 0, len(de.Fields))
			for _, f := range de.Fields {
				parts = append(parts, f.Name+": "+f.Problem)
			}
			return "note not saved: " + strings.Join(parts, "; ")
		case de.Code == "unavailable":
			return fmt.Sprintf("the memortex daemon API is not available (%s); check memortex status. The note was not saved", de.Reason)
		default:
			return fmt.Sprintf("note not saved: the memortex daemon answered %s; check memortex status", de.Code)
		}
	default:
		return "note not saved: the memortex daemon answered an unexpected error; check memortex status"
	}
}
