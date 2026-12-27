package claudecode

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// eventsOf parses the lines of a built session. Ignored line types (system,
// snapshots) never reach the normalizer, so they are left out here too.
func eventsOf(t *testing.T, b *sessionBuilder) []Event {
	t.Helper()
	var events []Event
	for _, l := range b.lines {
		ev, kind := parseLine(l)
		if kind != LineOK {
			continue
		}
		events = append(events, ev)
	}
	return events
}

func newTestSession() *sessionBuilder {
	return newSession("sess-norm", fixtureCwd, fixtureStart())
}

// numberedLines returns n distinct lines "line 1" ... "line n".
func numberedLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = "line " + strings.Repeat("x", i+1)
	}
	return lines
}

func todoInput(statuses ...string) map[string]any {
	items := make([]any, len(statuses))
	for i, s := range statuses {
		items[i] = map[string]any{"content": "item " + strings.Repeat("a", i+1), "status": s, "activeForm": "doing"}
	}
	return map[string]any{"todos": items}
}

// Paths relative to cwd keep the separators of the transcript: the cwd of
// the fixtures is a Windows path, so the relative part has backslashes.
func TestNormalizeDialogText(t *testing.T) {
	longCmd := strings.Repeat("a", 200)
	errLines := numberedLines(30)
	longErr := strings.Join(errLines, "\n")
	errTail := strings.Join(errLines[10:], "\n")

	tests := []struct {
		name  string
		build func(b *sessionBuilder)
		want  string
	}{
		{
			name:  "user text in full",
			build: func(b *sessionBuilder) { b.userText("first line\nsecond line") },
			want:  "USER: first line\nsecond line\n",
		},
		{
			name:  "assistant text in full",
			build: func(b *sessionBuilder) { b.userText("hi").assistantText("line one\nline two") },
			want:  "USER: hi\nASSISTANT: line one\nline two\n",
		},
		{
			name: "thinking dropped",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantThinking("secret reasoning").assistantText("answer")
			},
			want: "USER: hi\nASSISTANT: answer\n",
		},
		{
			name: "successful tool result dropped",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Read", map[string]any{"file_path": `C:\Projects\demo\a.go`})
				b.userToolResult(b.toolID(), "package a", false)
			},
			want: "USER: hi\n[Read a.go]\n",
		},
		{
			name: "failed tool result by flag keeps last 20 lines",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "make"})
				b.userToolResult(b.toolID(), longErr, true)
			},
			want: "USER: hi\n[Bash: make]\nTOOL ERROR: " + errTail + "\n",
		},
		{
			name: "short failed result is kept whole",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "make"})
				b.userToolResult(b.toolID(), "boom", true)
			},
			want: "USER: hi\n[Bash: make]\nTOOL ERROR: boom\n",
		},
		{
			name: "error detected by line start: Error",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "x"})
				b.userToolResult(b.toolID(), "starting\nError: no such file", false)
			},
			want: "USER: hi\n[Bash: x]\nTOOL ERROR: starting\nError: no such file\n",
		},
		{
			name: "error detected by line start: Traceback",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "x"})
				b.userToolResult(b.toolID(), "Traceback (most recent call last):\n  File x", false)
			},
			want: "USER: hi\n[Bash: x]\nTOOL ERROR: Traceback (most recent call last):\n  File x\n",
		},
		{
			name: "error detected by line start: panic",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "x"})
				b.userToolResult(b.toolID(), "panic: boom", false)
			},
			want: "USER: hi\n[Bash: x]\nTOOL ERROR: panic: boom\n",
		},
		{
			name: "error detected by line start: FAIL",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "x"})
				b.userToolResult(b.toolID(), "FAIL\tdemo\t0.1s", false)
			},
			want: "USER: hi\n[Bash: x]\nTOOL ERROR: FAIL\tdemo\t0.1s\n",
		},
		{
			name: "error word inside a line is not an error",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": "x"})
				b.userToolResult(b.toolID(), "0 errors, no Error here\nall good", false)
			},
			want: "USER: hi\n[Bash: x]\n",
		},
		{
			name: "Edit marker with path relative to cwd",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Edit", map[string]any{"file_path": `C:\Projects\demo\internal\parser\parse.go`})
			},
			want: "USER: hi\n[Edit internal\\parser\\parse.go]\n",
		},
		{
			name: "Write marker is named Edit",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Write", map[string]any{"file_path": `C:\Projects\demo\new.go`})
			},
			want: "USER: hi\n[Edit new.go]\n",
		},
		{
			name: "MultiEdit and NotebookEdit markers",
			build: func(b *sessionBuilder) {
				b.userText("hi").
					assistantToolUse("MultiEdit", map[string]any{"file_path": `C:\Projects\demo\m.go`}).
					assistantToolUse("NotebookEdit", map[string]any{"file_path": `C:\Projects\demo\n.ipynb`})
			},
			want: "USER: hi\n[Edit m.go]\n[Edit n.ipynb]\n",
		},
		{
			name: "path outside cwd stays absolute",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Edit", map[string]any{"file_path": `C:\Other\x.go`})
			},
			want: "USER: hi\n[Edit C:\\Other\\x.go]\n",
		},
		{
			name: "Read marker with path relative to cwd",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Read", map[string]any{"file_path": `C:\Projects\demo\a\b.go`})
			},
			want: "USER: hi\n[Read a\\b.go]\n",
		},
		{
			name: "Bash command cut to 160 characters",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": longCmd})
			},
			want: "USER: hi\n[Bash: " + strings.Repeat("a", 160) + "]\n",
		},
		{
			name: "Bash command of 160 characters is not cut",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Bash", map[string]any{"command": strings.Repeat("b", 160)})
			},
			want: "USER: hi\n[Bash: " + strings.Repeat("b", 160) + "]\n",
		},
		{
			name: "Task marker",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Task", map[string]any{"description": "find callers", "prompt": "long prompt"})
			},
			want: "USER: hi\n[Task: find callers]\n",
		},
		{
			name: "Agent marker is named Task",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Agent", map[string]any{"description": "review diff"})
			},
			want: "USER: hi\n[Task: review diff]\n",
		},
		{
			name: "TodoWrite marker counts done items",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("TodoWrite", todoInput("completed", "completed", "in_progress", "pending"))
			},
			want: "USER: hi\n[TodoWrite: 2/4 done]\n",
		},
		{
			name: "other tool is named only",
			build: func(b *sessionBuilder) {
				b.userText("hi").assistantToolUse("Grep", map[string]any{"pattern": "x"})
			},
			want: "USER: hi\n[Grep]\n",
		},
		{
			name: "slash command and its output",
			build: func(b *sessionBuilder) {
				b.slashCommand("compact").
					userText("<local-command-stdout>Compacted</local-command-stdout>").
					userText("next question")
			},
			want: "[/compact]\nUSER: next question\n",
		},
		{
			name: "meta, side-chain and system lines dropped",
			build: func(b *sessionBuilder) {
				b.userText("hi").
					metaLine("Caveat: injected by the harness").
					sidechainLine("sub-agent talk").
					systemLine("Context window usage: 12%").
					snapshotLine().
					assistantText("answer")
			},
			want: "USER: hi\nASSISTANT: answer\n",
		},
		{
			name: "compact summary",
			build: func(b *sessionBuilder) {
				b.compactSummary("The user asked for X.\nWe did Y.").userText("go on")
			},
			want: "SUMMARY: The user asked for X.\nWe did Y.\nUSER: go on\n",
		},
		{
			name: "order follows the transcript",
			build: func(b *sessionBuilder) {
				b.userText("fix it").
					assistantText("looking").
					assistantToolUse("Read", map[string]any{"file_path": `C:\Projects\demo\a.go`})
				b.userToolResult(b.toolID(), "ok", false).
					assistantToolUse("Edit", map[string]any{"file_path": `C:\Projects\demo\a.go`}).
					assistantText("done")
			},
			want: "USER: fix it\nASSISTANT: looking\n[Read a.go]\n[Edit a.go]\nASSISTANT: done\n",
		},
		{
			name:  "no events give empty text",
			build: func(_ *sessionBuilder) {},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newTestSession()
			tt.build(b)
			got, _ := normalizeDialog(eventsOf(t, b))
			if got != tt.want {
				t.Errorf("text mismatch\n got: %q\nwant: %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeDialogStats(t *testing.T) {
	b := newTestSession()
	b.userText("do the work").
		assistantToolUse("TodoWrite", todoInput("pending", "pending", "pending"))
	b.userToolResult(b.toolID(), "Todos updated", false).
		assistantToolUse("Read", map[string]any{"file_path": `C:\Projects\demo\a.go`}).
		assistantToolUse("Edit", map[string]any{"file_path": `C:\Projects\demo\a.go`}).
		assistantToolUse("Edit", map[string]any{"file_path": `C:\Projects\demo\a.go`}).
		assistantToolUse("Write", map[string]any{"file_path": `C:\Projects\demo\b.go`}).
		assistantToolUse("Bash", map[string]any{"command": "go test ./..."})
	b.userToolResult(b.toolID(), "FAIL\tdemo\t0.1s", true).
		assistantToolUse("Bash", map[string]any{"command": "git add -A && git commit -m fix"})
	b.userToolResult(b.toolID(), "[main abc] fix", false).
		assistantToolUse("TodoWrite", todoInput("completed", "completed", "in_progress"))
	b.userToolResult(b.toolID(), "Todos updated", false).
		advance(10 * time.Minute).
		assistantText("finished")

	events := eventsOf(t, b)
	_, got := normalizeDialog(events)

	wantMin := int(events[len(events)-1].Timestamp.Sub(events[0].Timestamp) / time.Minute)
	if wantMin < 10 {
		t.Fatalf("fixture error: duration %d min, want >= 10", wantMin)
	}
	want := dialogStats{
		ToolCalls:    8, // TodoWrite, Read, Edit, Edit, Write, Bash, Bash, TodoWrite
		FilesChanged: 2, // unique Edit/Write paths: a.go, b.go
		Errors:       1,
		Commits:      1,
		TodoFirst:    "0/3",
		TodoLast:     "2/3",
		DurationMin:  wantMin,
		UserTurns:    1, // "do the work"
	}
	if got != want {
		t.Errorf("stats mismatch\n got: %+v\nwant: %+v", got, want)
	}
}

func TestNormalizeDialogStatsNoPlan(t *testing.T) {
	b := newTestSession().userText("hi").assistantText("hello")
	_, got := normalizeDialog(eventsOf(t, b))
	if got.TodoFirst != "" || got.TodoLast != "" {
		t.Errorf("todo_first/todo_last = %q/%q, want empty strings", got.TodoFirst, got.TodoLast)
	}
	if got.ToolCalls != 0 || got.FilesChanged != 0 || got.Errors != 0 || got.Commits != 0 {
		t.Errorf("counters = %+v, want zeros", got)
	}
}

func TestNormalizeDialogStatsSkipSidechain(t *testing.T) {
	b := newTestSession().userText("hi")
	m := b.assistant(map[string]any{
		"type": "tool_use", "id": "toolu_x", "name": "Bash",
		"input": map[string]any{"command": "git commit -m x"},
	})
	m["isSidechain"] = true
	b.add(m)
	_, got := normalizeDialog(eventsOf(t, b))
	if got.ToolCalls != 0 || got.Commits != 0 {
		t.Errorf("side-chain tool calls were counted: %+v", got)
	}
}

func TestDialogStatsJSON(t *testing.T) {
	data, err := json.Marshal(dialogStats{
		ToolCalls: 120, FilesChanged: 34, Errors: 5, Commits: 3,
		TodoFirst: "0/7", TodoLast: "7/7", DurationMin: 220, UserTurns: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"tool_calls":120,"files_changed":34,"errors":5,"commits":3,` +
		`"todo_first":"0/7","todo_last":"7/7","duration_min":220,"user_turns":4}`
	if string(data) != want {
		t.Errorf("json = %s, want %s", data, want)
	}
}

func TestNormalizeDialogFixtures(t *testing.T) {
	t.Run("dialog_short", func(t *testing.T) {
		got, _ := normalizeDialog(eventsOf(t, buildDialogShort()))
		want := "USER: hello\nASSISTANT: Hello! How can I help?\n"
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})
	t.Run("dialog_bugfix", func(t *testing.T) {
		got, stats := normalizeDialog(eventsOf(t, buildDialogBugfix()))
		for _, line := range []string{
			"USER: The parser crashes on an empty line. Look at internal/parser/parse.go\n",
			"[Read internal\\parser\\parse.go]\n",
			"TOOL ERROR: --- FAIL: TestParseEmpty (0.00s)\n",
			"[Edit internal\\parser\\parse.go]\n",
			"ASSISTANT: Done: Parse now returns an empty string for empty input.\n",
		} {
			if !strings.Contains(got, line) {
				t.Errorf("text misses %q\ntext: %q", line, got)
			}
		}
		if strings.Contains(got, "func Parse") || strings.Contains(got, "Context window") {
			t.Errorf("text has dropped content: %q", got)
		}
		if stats.Errors != 1 || stats.FilesChanged != 1 || stats.ToolCalls != 4 {
			t.Errorf("stats = %+v, want errors=1 files_changed=1 tool_calls=4", stats)
		}
	})
}
