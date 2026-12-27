package mcpserver

import "testing"

// teamOnlyToolMessage is the MCP text of the team_only error (contracts/mcp-tools.md).
const teamOnlyToolMessage = "this instance holds team knowledge only; personal notes and outcomes are not stored"

// TestTeamOnlyWriteToolsShowMessage checks that record_note and record_outcome show the
// fixed team_only text when the daemon refuses the write with the team_only code.
//
// @created-by T027
// @spec FR-021
func TestTeamOnlyWriteToolsShowMessage(t *testing.T) {
	refusal := &DaemonError{Code: "team_only"}
	tests := []struct {
		name string
		tool string
		args map[string]any
	}{
		{"record_note", "record_note", map[string]any{"text": "A fact"}},
		{"record_outcome", "record_outcome", map[string]any{
			"project": "acme-store",
			"summary": "Feature 034 done.",
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs := connectNote(t, &fakeDaemon{noteErr: refusal, err: refusal})

			res := callTool(t, cs, tc.tool, tc.args)

			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got := resultText(t, res); got != teamOnlyToolMessage {
				t.Errorf("text = %q; want %q", got, teamOnlyToolMessage)
			}
		})
	}
}
