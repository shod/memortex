package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"reflect"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiproto"
)

// fakeNoteDaemon records the note input and returns a fixed answer.
type fakeNoteDaemon struct {
	mcpserver.Daemon
	got    []mcpserver.NoteInput
	result mcpserver.NoteResult
	err    error
}

func (f *fakeNoteDaemon) RecordNote(_ context.Context, in mcpserver.NoteInput) (mcpserver.NoteResult, error) {
	f.got = append(f.got, in)
	return f.result, f.err
}

// runNoteCLI runs noteCommand with a fake daemon and a fixed working folder.
// args are the flags and the text, for example "--decision", "use", "SQLite".
func runNoteCLI(t *testing.T, d *fakeNoteDaemon, cwd string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	oldD, oldCwd := noteDaemonFor, noteGetwd
	noteDaemonFor = func(config.Config) mcpserver.Daemon { return d }
	noteGetwd = func() (string, error) { return cwd, nil }
	t.Cleanup(func() { noteDaemonFor, noteGetwd = oldD, oldCwd })

	fs := flag.NewFlagSet("note", flag.ContinueOnError)
	fs.SetOutput(&bytes.Buffer{})
	registerNoteFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatalf("parse flags: %v", err)
	}
	var out, errOut bytes.Buffer
	env := cmdEnv{Stdout: &out, Stderr: &errOut, Getenv: func(string) string { return "" }, Flags: fs}
	code = noteCommand(context.Background(), env, fs.Args())
	return code, out.String(), errOut.String()
}

func savedNote() *fakeNoteDaemon {
	return &fakeNoteDaemon{result: mcpserver.NoteResult{CardID: 512, Type: "decision", Project: "acme-store"}}
}

// TestNoteCommandSendsRequest checks that the text and the flags reach the request.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandSendsRequest(t *testing.T) {
	d := savedNote()
	code, stdout, stderr := runNoteCLI(t, d, `C:\Projects\stargazer`,
		"--decision", "--reason", "it is simple", "--project", "acme-store",
		"--tag", "db", "--tag", "go", "use", "SQLite", "here")
	if code != ExitOK {
		t.Fatalf("exit = %d; want 0; stderr %q", code, stderr)
	}
	if len(d.got) != 1 {
		t.Fatalf("daemon calls = %d; want 1", len(d.got))
	}
	want := mcpserver.NoteInput{
		Text: "use SQLite here", Type: "decision", Reason: "it is simple",
		Project: "acme-store", Tags: []string{"db", "go"},
	}
	if !reflect.DeepEqual(d.got[0], want) {
		t.Errorf("request = %+v; want %+v", d.got[0], want)
	}
	if got := strings.TrimSpace(stdout); got != "Saved decision #512 in project acme-store." {
		t.Errorf("stdout = %q", stdout)
	}
	if !strings.HasSuffix(stdout, "\n") {
		t.Errorf("stdout %q has no final newline", stdout)
	}
}

// TestNoteCommandDefaultType checks the default type note.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandDefaultType(t *testing.T) {
	d := &fakeNoteDaemon{result: mcpserver.NoteResult{CardID: 7, Type: "note", Project: "acme-store"}}
	code, stdout, _ := runNoteCLI(t, d, "", "a", "fact")
	if code != ExitOK || len(d.got) != 1 {
		t.Fatalf("exit = %d, calls = %d", code, len(d.got))
	}
	if d.got[0].Type != "note" && d.got[0].Type != "" {
		t.Errorf("type = %q; want note", d.got[0].Type)
	}
	if got := strings.TrimSpace(stdout); got != "Saved note #7 in project acme-store." {
		t.Errorf("stdout = %q", stdout)
	}
}

// TestNoteCommandDuplicate checks the answer for a duplicate (exit 0).
//
// @created-by T010
// @spec FR-001
func TestNoteCommandDuplicate(t *testing.T) {
	d := &fakeNoteDaemon{result: mcpserver.NoteResult{CardID: 498, Type: "note", Project: "acme-store", Duplicate: true}}
	code, stdout, _ := runNoteCLI(t, d, "", "same", "text")
	if code != ExitOK {
		t.Fatalf("exit = %d; want 0", code)
	}
	if got := strings.TrimSpace(stdout); got != "Already saved: note #498 in project acme-store." {
		t.Errorf("stdout = %q", stdout)
	}
}

// TestNoteCommandDefaultProject checks the project of the working folder.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandDefaultProject(t *testing.T) {
	d := savedNote()
	if code, _, stderr := runNoteCLI(t, d, `C:\Projects\stargazer`, "text"); code != ExitOK {
		t.Fatalf("exit = %d; stderr %q", code, stderr)
	}
	if len(d.got) != 1 || d.got[0].Project != "stargazer" {
		t.Errorf("project = %+v; want stargazer", d.got)
	}
}

// TestNoteCommandNoProject checks that a folder without a project sends none.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandNoProject(t *testing.T) {
	d := &fakeNoteDaemon{result: mcpserver.NoteResult{CardID: 3, Type: "note"}}
	if code, _, stderr := runNoteCLI(t, d, "", "text"); code != ExitOK {
		t.Fatalf("exit = %d; stderr %q", code, stderr)
	}
	if len(d.got) != 1 || d.got[0].Project != "" {
		t.Errorf("project = %+v; want none", d.got)
	}
}

// TestNoteCommandUsageErrors checks exit 2 and that the daemon is not called.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"no text", nil},
		{"blank text", []string{"   "}},
		{"reason without decision", []string{"--reason", "because", "text"}},
		{"flag after the text", []string{"We keep FTS5", "--decision"}},
		{"flag with value after the text", []string{"--decision", "We keep FTS5", "--reason=x"}},
		{"single dash flag after the text", []string{"text", "-json"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := savedNote()
			code, stdout, stderr := runNoteCLI(t, d, "", tc.args...)
			if code != ExitUsage {
				t.Errorf("exit = %d; want 2", code)
			}
			if len(d.got) != 0 {
				t.Errorf("daemon called %d times; want 0", len(d.got))
			}
			if stdout != "" {
				t.Errorf("stdout = %q; want empty", stdout)
			}
			if strings.TrimSpace(stderr) == "" {
				t.Error("stderr is empty; want a usage message")
			}
		})
	}
}

// TestNoteCommandDaemonNotRunning checks the message and exit 1.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandDaemonNotRunning(t *testing.T) {
	d := &fakeNoteDaemon{err: mcpserver.ErrDaemonNotRunning}
	code, stdout, stderr := runNoteCLI(t, d, "", "text")
	if code != ExitFailure {
		t.Errorf("exit = %d; want 1", code)
	}
	const want = "the memortex daemon does not run; start it. The note was not saved"
	if !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q; want it to hold %q", stderr, want)
	}
	if stdout != "" {
		t.Errorf("stdout = %q; want empty", stdout)
	}
}

// TestNoteCommandInvalidField checks that the message names the field and the limit.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandInvalidField(t *testing.T) {
	d := &fakeNoteDaemon{err: &mcpserver.DaemonError{
		Code:   apiproto.CodeBadRequest,
		Fields: []mcpserver.FieldProblem{{Name: "text", Problem: "must be 1-2000 characters"}},
	}}
	code, stdout, stderr := runNoteCLI(t, d, "", "text")
	if code != ExitFailure {
		t.Errorf("exit = %d; want 1", code)
	}
	if !strings.Contains(stderr, "text") || !strings.Contains(stderr, "2000") {
		t.Errorf("stderr = %q; want the field and the limit", stderr)
	}
	if stdout != "" {
		t.Errorf("stdout = %q; want empty", stdout)
	}
}

// TestNoteCommandOtherError checks that any other daemon error exits 1 on stderr.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandOtherError(t *testing.T) {
	d := &fakeNoteDaemon{err: errors.New("boom")}
	code, stdout, stderr := runNoteCLI(t, d, "", "text")
	if code != ExitFailure || stdout != "" || strings.TrimSpace(stderr) == "" {
		t.Errorf("exit = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

// TestNoteCommandJSON checks that --json prints one JSON value only.
//
// @created-by T010
// @spec FR-001
func TestNoteCommandJSON(t *testing.T) {
	d := savedNote()
	code, stdout, stderr := runNoteCLI(t, d, "", "--json", "--decision", "text")
	if code != ExitOK {
		t.Fatalf("exit = %d; stderr %q", code, stderr)
	}
	dec := json.NewDecoder(strings.NewReader(stdout))
	var got map[string]any
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("stdout %q is not JSON: %v", stdout, err)
	}
	if dec.More() {
		t.Errorf("stdout %q holds more than one value", stdout)
	}
	want := map[string]any{"card_id": float64(512), "type": "decision", "project": "acme-store", "duplicate": false}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("json = %v; want %v", got, want)
	}
	if !strings.HasSuffix(stdout, "\n") {
		t.Errorf("stdout %q has no final newline", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q; want empty", stderr)
	}
}
