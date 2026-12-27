package app

import (
	"strings"
	"testing"
)

// teamOnlyNoteMessage is the text that the note command prints when the daemon refuses
// the write in team-only mode (contracts/mcp-tools.md, the same as the MCP tools).
const teamOnlyNoteMessage = "this instance holds team knowledge only; personal notes and outcomes are not stored"

// TestNoteCommandTeamOnlyRefused runs the real note command against a real daemon in
// team-only mode. The command must print the fixed message, exit non-zero and store nothing
// (spec 034 Edge Cases, FR-021).
//
// @created-by T027
// @spec FR-021
func TestNoteCommandTeamOnlyRefused(t *testing.T) {
	if testing.Short() {
		t.Skip("end-to-end test starts the daemon runtime")
	}
	const marker = "zq-teamonly-note-marker"
	cfg := apiTestConfig(t, loopbackPort(t))
	cfg.InstanceMode = "team-only"
	run := startAPIRun(t, cfg)

	code, stdout, stderr := noteRunCLI(t, cfg, "--project", "team-only-check", marker)

	if code == ExitOK {
		t.Errorf("exit = %d, want non-zero; stdout %q stderr %q", code, stdout, stderr)
	}
	if !strings.Contains(stderr, teamOnlyNoteMessage) {
		t.Errorf("stderr = %q, want the text %q", stderr, teamOnlyNoteMessage)
	}
	if stdout != "" {
		t.Errorf("stdout = %q, want empty", stdout)
	}
	if got := run.stop(t); got != ExitOK {
		t.Fatalf("daemon exit code = %d, want 0", got)
	}
	if strings.Contains(dumpAllText(t, cfg.DataDir), marker) {
		t.Errorf("the note text is in the database; team-only mode must store nothing")
	}
}
