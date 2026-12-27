package codex

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
)

const (
	markerContent = "FIXTURE_NEW_FILE_BODY"
	markerDiff    = "FIXTURE_DIFF_BODY"
)

// itemHarness feeds a session_meta line and then one entry to a fresh parser.
// It returns the events of the entry and its line kind.
//
// @created-by T014
func itemHarness(t *testing.T, e entry) ([]claudecode.Event, claudecode.LineKind) {
	t.Helper()
	r := newRollout(fixtureStart)
	r.add(sessionMeta(uuid(1), fixtureCwd, fixtureOrig, fixtureSource, fixtureVersion, []string{fixtureCwd}), e)
	p := newParser(claudecode.ParserSeed{})
	if _, kind := p.Parse(r.lines[0], 0); kind != claudecode.LineIgnored {
		t.Fatalf("session_meta kind = %v, want LineIgnored", kind)
	}
	return p.Parse(r.lines[1], int64(len(r.lines[0])+1))
}

// requireEvents requires n events with exactly one block each.
//
// @created-by T014
func requireEvents(t *testing.T, events []claudecode.Event, n int) {
	t.Helper()
	if len(events) != n {
		t.Fatalf("got %d events, want %d: %+v", len(events), n, events)
	}
	for i, ev := range events {
		if len(ev.Blocks) != 1 {
			t.Fatalf("event %d has %d blocks, want 1: %+v", i, len(ev.Blocks), ev)
		}
	}
}

// inputString reads a string key of the tool input of a block.
//
// @created-by T014
func inputString(b claudecode.Block, key string) string {
	v, _ := b.ToolInput[key].(string)
	return v
}

// assertNoFileBody fails when a file body or diff marker is anywhere in the
// events: block texts, labels, tool names or tool inputs (FR-015).
//
// @created-by T014
func assertNoFileBody(t *testing.T, events []claudecode.Event) {
	t.Helper()
	dump := fmt.Sprintf("%+v", events)
	for _, m := range []string{markerContent, markerDiff} {
		if strings.Contains(dump, m) {
			t.Fatalf("file body marker %q found in events: %s", m, dump)
		}
	}
}

// @created-by T014
func TestItemUserAndAgentMessages(t *testing.T) {
	t.Run("user text", func(t *testing.T) {
		events, kind := itemHarness(t, userItem("Please add a retry."))
		if kind != claudecode.LineOK {
			t.Fatalf("kind = %v, want LineOK", kind)
		}
		requireEvents(t, events, 1)
		b := events[0].Blocks[0]
		if events[0].Type != "user" || events[0].Role != "user" || b.Kind != "text" || b.Text != "Please add a retry." {
			t.Fatalf("unexpected user event: %+v", events[0])
		}
	})

	t.Run("user text parts are joined", func(t *testing.T) {
		e := item(map[string]any{"type": "UserMessage", "content": []map[string]any{
			{"type": "text", "text": "first part"}, {"type": "text", "text": "second part"},
		}})
		events, _ := itemHarness(t, e)
		requireEvents(t, events, 1)
		got := events[0].Blocks[0].Text
		if !strings.Contains(got, "first part") || !strings.Contains(got, "second part") ||
			strings.Index(got, "first part") > strings.Index(got, "second part") {
			t.Fatalf("parts not joined in order: %q", got)
		}
	})

	for _, text := range []string{
		"<environment_context>\n  <cwd>x</cwd>\n</environment_context>",
		"<user_instructions>\nbe brief\n</user_instructions>",
		"<turn_aborted>\nstopped\n</turn_aborted>",
		"# AGENTS.md instructions for the project",
	} {
		t.Run("injected "+text[:12], func(t *testing.T) {
			events, kind := itemHarness(t, userItem(text))
			if kind != claudecode.LineOK {
				t.Fatalf("kind = %v, want LineOK", kind)
			}
			if len(events) != 0 {
				t.Fatalf("injected user text gave events: %+v", events)
			}
		})
	}

	for _, phase := range []string{"commentary", "final_answer"} {
		t.Run("agent "+phase, func(t *testing.T) {
			events, _ := itemHarness(t, agentItem(phase, "Done with "+phase))
			requireEvents(t, events, 1)
			b := events[0].Blocks[0]
			if events[0].Type != "assistant" || events[0].Role != "assistant" || b.Kind != "text" || b.Text != "Done with "+phase {
				t.Fatalf("unexpected assistant event: %+v", events[0])
			}
		})
	}
}

// @created-by T014
func TestItemCommandExecution(t *testing.T) {
	tests := []struct {
		name string
		exit int
		out  string
	}{
		{"success", 0, "ok output"},
		{"failure", 2, "boom output"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, _ := itemHarness(t, commandItem(shell("go test ./..."), cwdURI(fixtureCwd), tt.exit, tt.out))
			requireEvents(t, events, 2)
			use, res := events[0].Blocks[0], events[1].Blocks[0]
			if events[0].Type != "assistant" || use.Kind != "tool_use" || use.ToolName != "Bash" {
				t.Fatalf("bad tool_use event: %+v", events[0])
			}
			if got := inputString(use, "command"); got != "go test ./..." {
				t.Fatalf("command = %q, want the script", got)
			}
			if events[1].Type != "user" || res.Kind != "tool_result" {
				t.Fatalf("bad tool_result event: %+v", events[1])
			}
			if res.IsError != (tt.exit != 0) {
				t.Fatalf("IsError = %v for exit %d", res.IsError, tt.exit)
			}
			if res.Text != tt.out {
				t.Fatalf("result text = %q, want %q", res.Text, tt.out)
			}
			if use.ToolUseID == "" || use.ToolUseID != res.ToolUseID {
				t.Fatalf("tool ids do not match: %q vs %q", use.ToolUseID, res.ToolUseID)
			}
			if events[0].UUID != "o1" || events[1].UUID != "o1#2" {
				t.Fatalf("event ids = %q, %q; want o1, o1#2", events[0].UUID, events[1].UUID)
			}
		})
	}
}

// @created-by T014
func TestCommandText(t *testing.T) {
	tests := []struct {
		name string
		argv []string
		want string
	}{
		{"powershell", []string{"powershell.exe", "-Command", "Get-ChildItem -Force"}, "Get-ChildItem -Force"},
		{"pwsh", []string{"pwsh", "-Command", "Get-Date"}, "Get-Date"},
		{"bash", []string{"bash", "-c", "ls -la | wc -l"}, "ls -la | wc -l"},
		{"cmd", []string{"cmd", "/c", "dir /b"}, "dir /b"},
		{"other argv", []string{"git", "status", "--short"}, "git status --short"},
		{"single arg", []string{"make"}, "make"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandText(tt.argv); got != tt.want {
				t.Fatalf("commandText(%q) = %q, want %q", tt.argv, got, tt.want)
			}
		})
	}
}

// @created-by T014
func TestItemCommandOtherArgvThroughParser(t *testing.T) {
	events, _ := itemHarness(t, commandItem([]string{"git", "status", "--short"}, cwdURI(fixtureCwd), 0, "clean"))
	requireEvents(t, events, 2)
	if got := inputString(events[0].Blocks[0], "command"); got != "git status --short" {
		t.Fatalf("command = %q, want the joined argv", got)
	}
}

// @created-by T014
func TestItemFileChange(t *testing.T) {
	pathA := `C:\Projects\demo-app\a.go`
	pathB := `C:\Projects\demo-app\b.go`
	pathC := `C:\Projects\demo-app\old.go`

	t.Run("add and update give one Edit per path", func(t *testing.T) {
		e := fileChangeItem(map[string]fileChange{
			pathA: {Type: "add", Content: markerContent},
			pathB: {Type: "update", Content: markerDiff},
		}, "completed", "")
		events, _ := itemHarness(t, e)
		requireEvents(t, events, 2)
		var paths []string
		for _, ev := range events {
			b := ev.Blocks[0]
			if ev.Type != "assistant" || b.Kind != "tool_use" || b.ToolName != "Edit" {
				t.Fatalf("bad Edit event: %+v", ev)
			}
			paths = append(paths, inputString(b, "file_path"))
		}
		sort.Strings(paths)
		if paths[0] != pathA || paths[1] != pathB {
			t.Fatalf("file_path values = %q", paths)
		}
		assertNoFileBody(t, events)
	})

	t.Run("delete gives Delete with the path relative to cwd as label", func(t *testing.T) {
		events, _ := itemHarness(t, fileChangeItem(map[string]fileChange{pathC: {Type: "delete"}}, "completed", ""))
		requireEvents(t, events, 1)
		b := events[0].Blocks[0]
		if b.Kind != "tool_use" || b.ToolName != "Delete" || b.Label != "old.go" {
			t.Fatalf("bad Delete block: %+v", b)
		}
	})

	t.Run("failed change adds an error result with stderr", func(t *testing.T) {
		e := fileChangeItem(map[string]fileChange{pathA: {Type: "update", Content: markerDiff}},
			"failed", "patch rejected: context mismatch")
		events, _ := itemHarness(t, e)
		requireEvents(t, events, 2)
		res := events[1].Blocks[0]
		if events[1].Type != "user" || res.Kind != "tool_result" || !res.IsError ||
			!strings.Contains(res.Text, "patch rejected: context mismatch") {
			t.Fatalf("bad error result: %+v", events[1])
		}
		if use := events[0].Blocks[0]; use.ToolUseID == "" || use.ToolUseID != res.ToolUseID {
			t.Fatalf("tool ids do not match: %q vs %q", use.ToolUseID, res.ToolUseID)
		}
		assertNoFileBody(t, events)
	})

	t.Run("completed change has no result", func(t *testing.T) {
		events, _ := itemHarness(t, fileChangeItem(map[string]fileChange{pathA: {Type: "add", Content: markerContent}}, "completed", ""))
		if len(events) == 0 {
			t.Fatal("completed change gave no events")
		}
		for _, ev := range events {
			for _, b := range ev.Blocks {
				if b.Kind == "tool_result" {
					t.Fatalf("completed change gave a tool_result: %+v", b)
				}
			}
		}
	})
}

// @created-by T014
func TestItemWebSearchAndUnknown(t *testing.T) {
	t.Run("web search", func(t *testing.T) {
		events, _ := itemHarness(t, webSearchItem("go json decoder limits"))
		requireEvents(t, events, 1)
		b := events[0].Blocks[0]
		if events[0].Type != "assistant" || b.Kind != "tool_use" || b.ToolName != "WebSearch" || b.Label != "go json decoder limits" {
			t.Fatalf("bad WebSearch block: %+v", b)
		}
	})

	for _, typ := range []string{"MysteryItem", "ContextCompaction", "Compaction"} {
		t.Run("unknown "+typ, func(t *testing.T) {
			events, kind := itemHarness(t, unknownItem(typ))
			if kind != claudecode.LineOK {
				t.Fatalf("kind = %v, want LineOK", kind)
			}
			requireEvents(t, events, 1)
			b := events[0].Blocks[0]
			if events[0].Type != "assistant" || b.Kind != "tool_use" || b.ToolName != typ {
				t.Fatalf("bad generic marker: %+v", events[0])
			}
			if events[0].IsCompactSummary {
				t.Fatal("an unknown item must not become a compact summary")
			}
			if strings.Contains(fmt.Sprintf("%+v", events), "fixture") {
				t.Fatalf("item detail leaked into the event: %+v", events)
			}
		})
	}

	t.Run("reasoning gives no event", func(t *testing.T) {
		events, kind := itemHarness(t, reasoningItem())
		if kind != claudecode.LineOK || len(events) != 0 {
			t.Fatalf("kind = %v, events = %+v", kind, events)
		}
	})
}

// @created-by T014
func TestItemEventsCarryParserState(t *testing.T) {
	events, _ := itemHarness(t, agentItem("final_answer", "Hello"))
	requireEvents(t, events, 1)
	ev := events[0]
	wantTime := fixtureStart.Add(3 * time.Second)
	if ev.SessionID != uuid(1) || ev.Cwd != fixtureCwd || ev.Version != fixtureVersion {
		t.Fatalf("state not filled: session=%q cwd=%q version=%q", ev.SessionID, ev.Cwd, ev.Version)
	}
	if !ev.Timestamp.Equal(wantTime) {
		t.Fatalf("Timestamp = %v, want %v", ev.Timestamp, wantTime)
	}
}

// @created-by T014
func TestItemIDWithoutOrdinal(t *testing.T) {
	r := newRollout(fixtureStart).withoutOrdinal()
	r.add(agentItem("final_answer", "Hello"))
	events, _ := newParser(claudecode.ParserSeed{}).Parse(bytes.TrimRight(r.lines[0], "\n"), 42)
	requireEvents(t, events, 1)
	if events[0].UUID != "b42" {
		t.Fatalf("UUID = %q, want b42", events[0].UUID)
	}
}

// A legacy plan_update becomes a TodoWrite call with content/status todos, and
// a PowerShell-wrapped git commit keeps its -m text in the Bash command.
//
// @created-by T029
func TestItemPlanUpdateAndCommitCommand(t *testing.T) {
	events, kind := itemHarness(t, planUpdate([]planStep{{"Write the code", "completed"}, {"Commit", "pending"}}))
	if kind != claudecode.LineOK {
		t.Fatalf("kind = %v, want LineOK", kind)
	}
	requireEvents(t, events, 1)
	b := events[0].Blocks[0]
	if events[0].Type != "assistant" || b.Kind != "tool_use" || b.ToolName != "TodoWrite" {
		t.Fatalf("bad TodoWrite block: %+v", events[0])
	}
	todos, _ := b.ToolInput["todos"].([]any)
	if len(todos) != 2 {
		t.Fatalf("todos = %d, want 2: %+v", len(todos), b.ToolInput)
	}
	first, _ := todos[0].(map[string]any)
	if first["content"] != "Write the code" || first["status"] != "completed" {
		t.Fatalf("bad todos: %+v", b.ToolInput)
	}

	if events, _ := itemHarness(t, planUpdate(nil)); len(events) != 0 {
		t.Fatalf("an empty plan gave events: %+v", events)
	}

	events, _ = itemHarness(t, commandItem(shell(`git commit -m "feat: add it"`), cwdURI(fixtureCwd), 0, "ok"))
	requireEvents(t, events[:1], 1)
	if got := inputString(events[0].Blocks[0], "command"); got != `git commit -m "feat: add it"` {
		t.Fatalf("command = %q", got)
	}
}

// Edge cases of a legacy plan_update: the parser copies the step text and the
// status as they are (no status check, no empty-step filter, no step cap).
//
// @created-by T029
func TestItemPlanUpdateEdgeCases(t *testing.T) {
	many := make([]planStep, 0, 35)
	for i := 0; i < 35; i++ {
		many = append(many, planStep{fmt.Sprintf("Step %d", i), "pending"})
	}
	tests := []struct {
		name       string
		plan       []planStep
		wantCount  int
		wantFirst  string
		wantStatus string
	}{
		{"unknown status is kept raw", []planStep{{"Do it", "blocked"}}, 1, "Do it", "blocked"},
		{"missing status stays empty", []planStep{{"Do it", ""}}, 1, "Do it", ""},
		{"empty step is kept", []planStep{{"", "completed"}}, 1, "", "completed"},
		{"35 steps are not capped", many, 35, "Step 0", "pending"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, kind := itemHarness(t, planUpdate(tt.plan))
			if kind != claudecode.LineOK {
				t.Fatalf("kind = %v, want LineOK", kind)
			}
			requireEvents(t, events, 1)
			todos, _ := events[0].Blocks[0].ToolInput["todos"].([]any)
			if len(todos) != tt.wantCount {
				t.Fatalf("todos = %d, want %d", len(todos), tt.wantCount)
			}
			first, _ := todos[0].(map[string]any)
			if first["content"] != tt.wantFirst || first["status"] != tt.wantStatus {
				t.Fatalf("first todo = %+v, want content %q status %q", first, tt.wantFirst, tt.wantStatus)
			}
		})
	}
}
