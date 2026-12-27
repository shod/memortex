package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shod/memortex/internal/store"
)

// RecordNote records the input and returns the set answer.
//
// @created-by T009
func (f *fakeDaemon) RecordNote(_ context.Context, in NoteInput) (NoteResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.noteCalls = append(f.noteCalls, in)
	return f.noteRes, f.noteErr
}

// connectNote starts a server with the fake daemon and the given options. The
// store opener fails the test when it is called.
//
// @created-by T009
func connectNote(t *testing.T, d Daemon, opts ...Option) *mcp.ClientSession {
	t.Helper()
	open := func(context.Context) (*store.Store, error) {
		t.Errorf("record_note opened the store; the server must not write to it")
		return nil, errors.New("store must not be opened")
	}
	opts = append([]Option{WithDaemon(d)}, opts...)
	srv := New(open, "brain.sqlite", "test", opts...)
	serverT, clientT := mcp.NewInMemoryTransports()
	go func() { _ = srv.Run(t.Context(), serverT) }()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1"}, nil)
	cs, err := client.Connect(t.Context(), clientT, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// TestRecordNoteSaved checks the answer text, the structured content and the
// daemon input of a new decision.
//
// @created-by T009
// @spec FR-001
func TestRecordNoteSaved(t *testing.T) {
	d := &fakeDaemon{noteRes: NoteResult{CardID: 512, Type: "decision", Project: "acme-store"}}
	cs := connectNote(t, d)

	res := callTool(t, cs, "record_note", map[string]any{
		"text":    "Use SQLite FTS5",
		"type":    "decision",
		"reason":  "no extra service",
		"project": "acme-store",
		"tags":    []any{"storage"},
	})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "Saved decision #512 in project acme-store."; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		CardID    int64  `json:"card_id"`
		Type      string `json:"type"`
		Project   string `json:"project"`
		Duplicate bool   `json:"duplicate"`
	}
	decodeStructured(t, res, &sc)
	if sc.CardID != 512 || sc.Type != "decision" || sc.Project != "acme-store" || sc.Duplicate {
		t.Errorf("structured = %+v", sc)
	}
	want := NoteInput{Text: "Use SQLite FTS5", Type: "decision", Reason: "no extra service", Project: "acme-store", Tags: []string{"storage"}}
	if len(d.noteCalls) != 1 || !reflect.DeepEqual(d.noteCalls[0], want) {
		t.Errorf("daemon input = %+v; want [%+v]", d.noteCalls, want)
	}
}

// TestRecordNoteDuplicate checks the text and the flag of a duplicate.
//
// @created-by T009
// @spec FR-001
func TestRecordNoteDuplicate(t *testing.T) {
	d := &fakeDaemon{noteRes: NoteResult{CardID: 498, Type: "note", Project: "acme-store", Duplicate: true}}
	cs := connectNote(t, d)

	res := callTool(t, cs, "record_note", map[string]any{"text": "A fact", "project": "acme-store"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if got, want := resultText(t, res), "Already saved: note #498 in project acme-store."; got != want {
		t.Errorf("text = %q; want %q", got, want)
	}
	var sc struct {
		Duplicate bool `json:"duplicate"`
	}
	decodeStructured(t, res, &sc)
	if !sc.Duplicate {
		t.Errorf("duplicate = false; want true")
	}
}

// TestRecordNoteDefaultProject checks that the server sends the slug of its
// working folder when the call has no project.
//
// @created-by T009
// @spec FR-004
func TestRecordNoteDefaultProject(t *testing.T) {
	d := &fakeDaemon{noteRes: NoteResult{CardID: 1, Type: "note", Project: "stargazer"}}
	cs := connectNote(t, d, WithCurrentProject("stargazer"))

	res := callTool(t, cs, "record_note", map[string]any{"text": "A fact"})
	if res.IsError {
		t.Fatalf("isError; text %q", resultText(t, res))
	}
	if len(d.noteCalls) != 1 || d.noteCalls[0].Project != "stargazer" {
		t.Errorf("daemon input = %+v; want project stargazer", d.noteCalls)
	}
}

// TestRecordNoteErrors checks the error texts of the contract table.
//
// @created-by T009
// @spec FR-011
func TestRecordNoteErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{
			name: "daemon not running",
			err:  ErrDaemonNotRunning,
			want: "the memortex daemon does not run; start it. The note was not saved",
		},
		{
			name: "wrapped daemon not running",
			err:  fmt.Errorf("dial: %w", ErrDaemonNotRunning),
			want: "the memortex daemon does not run; start it. The note was not saved",
		},
		{
			name: "field problems",
			err: &DaemonError{Code: "bad_request", Fields: []FieldProblem{
				{Name: "text", Problem: "is required"},
				{Name: "reason", Problem: "is only allowed for a decision"},
			}},
			want: "note not saved: text: is required; reason: is only allowed for a decision",
		},
		{
			name: "api not available",
			err:  &DaemonError{Code: "unavailable", Reason: "token rejected"},
			want: "the memortex daemon API is not available (token rejected); check memortex status. The note was not saved",
		},
		{
			name: "other api error",
			err:  &DaemonError{Code: "internal"},
			want: "note not saved: the memortex daemon answered internal; check memortex status",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cs := connectNote(t, &fakeDaemon{noteErr: tc.err})
			res := callTool(t, cs, "record_note", map[string]any{"text": "A fact"})
			if !res.IsError {
				t.Fatalf("isError = false; text %q", resultText(t, res))
			}
			if got := resultText(t, res); got != tc.want {
				t.Errorf("text = %q; want %q", got, tc.want)
			}
		})
	}
}

// TestRecordNoteInToolList checks that the server lists ten tools and that
// record_note has a description and an input schema.
//
// @created-by T009
// @modified-by T028
// @spec FR-001
func TestRecordNoteInToolList(t *testing.T) {
	cs := connectNote(t, &fakeDaemon{})
	res, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	var names []string
	var found *mcp.Tool
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		if tool.Name == "record_note" {
			found = tool
		}
	}
	slices.Sort(names)
	if len(names) != 14 {
		t.Errorf("tool count = %d; want 14 (%v)", len(names), names)
	}
	if found == nil {
		t.Fatalf("record_note is not in the tool list %v", names)
	}
	if strings.TrimSpace(found.Description) == "" {
		t.Errorf("record_note: empty description")
	}
	if found.InputSchema == nil {
		t.Errorf("record_note: no input schema")
	}
}
