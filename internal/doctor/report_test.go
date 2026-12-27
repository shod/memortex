package doctor

import (
	"bytes"
	"strings"
	"testing"
)

// sampleReport returns a report with every status, in the order of contracts/cli.md.
//
// @created-by T005
func sampleReport() Report {
	return Report{
		Version: "0.2.0",
		Results: []Result{
			{ID: "daemon", Name: "daemon", Status: StatusOK, Message: "running, API answers (v0.2.0)"},
			{
				ID: "write_probe", Name: "write probe", Status: StatusFail,
				Message: "the daemon refused the write: permission denied",
				Hint:    "check the data folder rights, then restart the daemon (`memortex run`).",
			},
			{
				ID: "hook", Name: "claude-code: session hook", Status: StatusWarn,
				Message: "not found in ~/.claude/settings.json",
				Hint:    "see docs/session-start-hook.md (optional).",
			},
			{ID: "llm", Name: "llm provider", Status: StatusSkip, Message: "not checked; use --llm"},
		},
		Summary:  Summary{OK: 1, Warn: 1, Fail: 1, Skip: 1},
		ExitCode: 1,
	}
}

// renderText runs WriteText into a buffer, which is not a terminal.
//
// @created-by T005
func renderText(t *testing.T, r Report) string {
	t.Helper()
	var buf bytes.Buffer
	WriteText(&buf, r)
	return buf.String()
}

// @created-by T005
func TestWriteTextLayout(t *testing.T) {
	out := renderText(t, sampleReport())
	want := []string{
		"OK    daemon",
		"FAIL  write probe",
		"WARN  claude-code: session hook",
		"SKIP  llm provider",
	}
	for _, w := range want {
		if !strings.Contains(out, "\n"+w) && !strings.HasPrefix(out, w) {
			t.Errorf("no line starts with %q in:\n%s", w, out)
		}
	}
}

// @created-by T005
func TestWriteTextMessageColumn(t *testing.T) {
	out := renderText(t, sampleReport())
	msgs := map[string]string{
		"daemon":                    "running, API answers",
		"write probe":               "the daemon refused",
		"claude-code: session hook": "not found in",
		"llm provider":              "not checked",
	}
	col := -1
	for name, msg := range msgs {
		var line string
		for _, l := range strings.Split(out, "\n") {
			if strings.Contains(l, name) && strings.Contains(l, msg) {
				line = l
			}
		}
		if line == "" {
			t.Errorf("no line with %q and %q in:\n%s", name, msg, out)
			continue
		}
		idx := strings.Index(line, msg)
		if col == -1 {
			col = idx
		} else if idx != col {
			t.Errorf("message of %q starts at column %d, want %d", name, idx, col)
		}
	}
}

// @created-by T005
func TestWriteTextHintLines(t *testing.T) {
	out := renderText(t, sampleReport())
	lines := strings.Split(out, "\n")
	hints := map[string]string{
		"write probe":               "      Fix: check the data folder rights, then restart the daemon (`memortex run`).",
		"claude-code: session hook": "      Fix: see docs/session-start-hook.md (optional).",
	}
	for name, hint := range hints {
		found := false
		for i, l := range lines {
			if strings.Contains(l, name) {
				found = i+1 < len(lines) && lines[i+1] == hint
			}
		}
		if !found {
			t.Errorf("the line after %q is not %q in:\n%s", name, hint, out)
		}
	}
	if n := strings.Count(out, "Fix: "); n != 2 {
		t.Errorf("got %d Fix: lines, want 2 (only WARN and FAIL)", n)
	}
}

// @created-by T005
func TestWriteTextSummaryLine(t *testing.T) {
	out := renderText(t, sampleReport())
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	last := lines[len(lines)-1]
	if want := "Result: 1 ok, 1 warn, 1 fail, 1 skipped"; last != want {
		t.Errorf("last line = %q, want %q", last, want)
	}
	if n := strings.Count(out, "Result:"); n != 1 {
		t.Errorf("got %d Result: lines, want 1", n)
	}
}

// @created-by T005
func TestWriteTextNoColorOutsideTerminal(t *testing.T) {
	out := renderText(t, sampleReport())
	if out == "" {
		t.Fatal("output is empty")
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("output has color escape codes:\n%q", out)
	}
}

// @created-by T005
func TestWriteTextMasksSecrets(t *testing.T) {
	// Built at run time from parts, so no secret scanner flags this file.
	anthropic := "sk-" + "ant-" + strings.Repeat("aB3dE5fG7h", 3)
	github := "ghp_" + strings.Repeat("Ab1Cd2Ef3G", 3) + "Ab1Cd2"
	r := Report{
		Results: []Result{
			{
				ID: "a", Name: "mcp entry", Status: StatusFail,
				Message: "key " + anthropic + " rejected",
				Hint:    "token " + github + " must be replaced",
			},
		},
		Summary:  Summary{Fail: 1},
		ExitCode: 1,
	}
	out := renderText(t, r)
	for _, secret := range []string{anthropic, github} {
		if strings.Contains(out, secret) {
			t.Errorf("secret %q appears in the output:\n%s", secret, out)
		}
	}
	for _, marker := range []string{"[REDACTED:anthropic_key]", "[REDACTED:github_token]"} {
		if !strings.Contains(out, marker) {
			t.Errorf("masked form %q is missing in:\n%s", marker, out)
		}
	}
}
