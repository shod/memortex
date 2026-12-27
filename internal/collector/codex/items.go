package codex

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// injectedPrefixes are the starts of user texts that the client injects. They
// are not user words and give no event (contracts/codex-format.md).
var injectedPrefixes = []string{
	"<environment_context>",
	"<user_instructions>",
	"<turn_aborted>",
	"# AGENTS.md instructions",
}

// contentPart is one text part of a message item.
//
// @created-by T017
type contentPart struct {
	Text string `json:"text"`
}

// planEntry is one step of a legacy plan_update event.
//
// @created-by T029
type planEntry struct {
	Step   string `json:"step"`
	Status string `json:"status"`
}

// itemLine decodes the payload of an item_completed line. The new content and
// the diff of a file change are not decoded: json skips fields that have no
// struct field, so file bodies never reach the events (FR-015).
//
// @created-by T017
type itemLine struct {
	Payload struct {
		Type string `json:"type"`
		Item struct {
			Type    string        `json:"type"`
			Kind    string        `json:"kind"`
			Query   string        `json:"query"`
			Content []contentPart `json:"content"`
			Command []string      `json:"command"`
			Output  string        `json:"aggregated_output"`
			Exit    int           `json:"exit_code"`
			Changes map[string]struct {
				Type string `json:"type"`
			} `json:"changes"`
			Status string `json:"status"`
			Stderr string `json:"stderr"`
		} `json:"item"`
		Plan []planEntry `json:"plan"`

		// Legacy event_msg fields (exec_command_end, patch_apply_end and the
		// message events). File bodies and diffs are not decoded here either.
		Message string   `json:"message"`
		Command []string `json:"command"`
		Exit    int      `json:"exit_code"`
		Output  string   `json:"aggregated_output"`
		Stdout  string   `json:"stdout"`
		Stderr  string   `json:"stderr"`
		Success *bool    `json:"success"`
		Changes map[string]struct {
			Type string `json:"type"`
		} `json:"changes"`
	} `json:"payload"`
}

// mapEvents maps an item_completed line or a legacy event_msg line to events.
// The legacy lines give the same events as the matching items (T033). The state
// of the line is already updated when it runs.
//
// @created-by T011
// @modified-by T017
// @modified-by T033
func (p *parser) mapEvents(env lineHead, line []byte, start int64) []claudecode.Event {
	var l itemLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	switch l.Payload.Type {
	case "plan_update":
		return p.planEvents(env, line, start, l.Payload.Plan)
	case "user_message", "agent_message", "exec_command_end", "patch_apply_end":
		return p.legacyEvents(env, line, start, &l)
	}
	if l.Payload.Type != "item_completed" {
		return nil
	}
	ts, _ := time.Parse(time.RFC3339Nano, env.Timestamp)
	b := &eventBuilder{p: p, ts: ts, line: line, start: start}
	it := l.Payload.Item
	switch it.Type {
	case "UserMessage":
		if text := joinText(it.Content); text != "" && !isInjected(text) {
			b.add("user", claudecode.Block{Kind: "text", Text: text})
		}
	case "AgentMessage":
		if text := joinText(it.Content); text != "" {
			b.add("assistant", claudecode.Block{Kind: "text", Text: text})
		}
	case "CommandExecution":
		id := b.nextToolID()
		b.add("assistant", claudecode.Block{
			Kind: "tool_use", ToolName: "Bash", ToolUseID: id,
			ToolInput: map[string]any{"command": commandText(it.Command)},
		})
		b.add("user", claudecode.Block{Kind: "tool_result", ToolUseID: id, Text: it.Output, IsError: it.Exit != 0})
	case "FileChange":
		b.fileChange(it.Changes, it.Status, it.Stderr)
	case "Reasoning":
	case "Extension":
		if it.Kind == "web.search" {
			b.add("assistant", claudecode.Block{Kind: "tool_use", ToolName: "WebSearch", Label: it.Query, ToolUseID: b.nextToolID()})
			break
		}
		name := it.Kind
		if name == "" {
			name = it.Type
		}
		b.add("assistant", claudecode.Block{Kind: "tool_use", ToolName: name, ToolUseID: b.nextToolID()})
	default:
		b.add("assistant", claudecode.Block{Kind: "tool_use", ToolName: it.Type, ToolUseID: b.nextToolID()})
	}
	return b.events
}

// legacyEvents maps the legacy event_msg types user_message, agent_message,
// exec_command_end and patch_apply_end to the events of the matching items, so
// the segment text has the same shape for both streams. The skip of messages
// after an item_completed line is done by the parser before this call.
//
// @created-by T033
// @spec FR-015a
func (p *parser) legacyEvents(env lineHead, line []byte, start int64, l *itemLine) []claudecode.Event {
	ts, _ := time.Parse(time.RFC3339Nano, env.Timestamp)
	b := &eventBuilder{p: p, ts: ts, line: line, start: start}
	pl := &l.Payload
	switch pl.Type {
	case "user_message":
		if pl.Message != "" && !isInjected(pl.Message) {
			b.add("user", claudecode.Block{Kind: "text", Text: pl.Message})
		}
	case "agent_message":
		if pl.Message != "" {
			b.add("assistant", claudecode.Block{Kind: "text", Text: pl.Message})
		}
	case "exec_command_end":
		out := pl.Output
		if out == "" {
			out = joinNonEmpty(pl.Stdout, pl.Stderr)
		}
		id := b.nextToolID()
		b.add("assistant", claudecode.Block{
			Kind: "tool_use", ToolName: "Bash", ToolUseID: id,
			ToolInput: map[string]any{"command": commandText(pl.Command)},
		})
		b.add("user", claudecode.Block{Kind: "tool_result", ToolUseID: id, Text: out, IsError: pl.Exit != 0})
	case "patch_apply_end":
		status := "completed"
		if pl.Success != nil && !*pl.Success {
			status = "failed"
		}
		b.fileChange(pl.Changes, status, pl.Stderr)
	}
	return b.events
}

// planEvents maps a legacy plan_update event to a TodoWrite tool_use, so the
// digest shows the plan progress like it does for Claude Code. An empty plan
// gives no event.
//
// @created-by T029
func (p *parser) planEvents(env lineHead, line []byte, start int64, plan []planEntry) []claudecode.Event {
	if len(plan) == 0 {
		return nil
	}
	todos := make([]any, 0, len(plan))
	for _, s := range plan {
		todos = append(todos, map[string]any{"content": s.Step, "status": s.Status})
	}
	ts, _ := time.Parse(time.RFC3339Nano, env.Timestamp)
	b := &eventBuilder{p: p, ts: ts, line: line, start: start}
	b.add("assistant", claudecode.Block{
		Kind: "tool_use", ToolName: "TodoWrite", ToolUseID: b.nextToolID(),
		ToolInput: map[string]any{"todos": todos},
	})
	return b.events
}

// eventBuilder collects the events of one line and fills the parser state
// fields into each of them.
//
// @created-by T017
type eventBuilder struct {
	p      *parser
	ts     time.Time
	line   []byte
	start  int64
	events []claudecode.Event
}

// add appends one event with one block. Its id is the line id for the first
// event and "#2", "#3" for the next ones.
//
// @created-by T017
func (b *eventBuilder) add(role string, block claudecode.Block) {
	b.events = append(b.events, claudecode.Event{
		Type:      role,
		Role:      role,
		UUID:      lineID(b.line, b.start, len(b.events)+1),
		SessionID: b.p.sessionID,
		Timestamp: b.ts,
		Cwd:       b.p.cwd,
		Version:   b.p.version,
		Meta:      b.p.clientMeta(),
		Blocks:    []claudecode.Block{block},
	})
}

// nextToolID returns the tool id for the event that add appends next.
//
// @created-by T017
func (b *eventBuilder) nextToolID() string {
	return "tool-" + lineID(b.line, b.start, len(b.events)+1)
}

// fileChange adds one Edit or Delete event per path, in path order. A change
// that did not complete adds one error result, linked to the first call.
//
// @created-by T017
func (b *eventBuilder) fileChange(changes map[string]struct {
	Type string `json:"type"`
}, status, stderr string,
) {
	paths := make([]string, 0, len(changes))
	for path := range changes {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	firstID := ""
	for _, path := range paths {
		id := b.nextToolID()
		if firstID == "" {
			firstID = id
		}
		blk := claudecode.Block{Kind: "tool_use", ToolName: "Edit", ToolUseID: id, ToolInput: map[string]any{"file_path": path}}
		if changes[path].Type == "delete" {
			blk = claudecode.Block{Kind: "tool_use", ToolName: "Delete", ToolUseID: id, Label: relativeToCwd(path, b.p.cwd)}
		}
		b.add("assistant", blk)
	}
	if firstID != "" && status != "" && status != "completed" {
		b.add("user", claudecode.Block{Kind: "tool_result", ToolUseID: firstID, Text: stderr, IsError: true})
	}
}

// relativeToCwd removes the cwd prefix from path and keeps the separators of the
// transcript. A path outside cwd is returned unchanged. It follows the rule of the
// engine, which renders the Edit path the same way (the engine function is not exported).
//
// @created-by T017
func relativeToCwd(path, cwd string) string {
	base := strings.TrimRight(cwd, `/\`)
	if base == "" || len(path) <= len(base)+1 {
		return path
	}
	prefix := path[:len(base)]
	windows := strings.Contains(cwd, `\`)
	if prefix != base && (!windows || !strings.EqualFold(prefix, base)) {
		return path
	}
	if c := path[len(base)]; c == '\\' || c == '/' {
		return path[len(base)+1:]
	}
	return path
}

// joinText joins the text parts of a message with a line break.
//
// @created-by T017
func joinText(parts []contentPart) string {
	texts := make([]string, 0, len(parts))
	for _, part := range parts {
		if t := part.Text; t != "" {
			texts = append(texts, t)
		}
	}
	return strings.Join(texts, "\n")
}

// isInjected tells whether a user text was injected by the client.
//
// @created-by T017
func isInjected(text string) bool {
	text = strings.TrimSpace(text)
	for _, prefix := range injectedPrefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// shellFlags maps a known shell name to the flag that precedes its script.
var shellFlags = map[string]string{
	"powershell": "-command", "pwsh": "-command", "bash": "-c", "sh": "-c", "zsh": "-c", "cmd": "/c",
}

// commandText returns the command string of a CommandExecution argv: the
// script of [<shell>, -Command|-c|/c, <script>] for a known shell, else the
// argv joined with spaces (research R12).
//
// @created-by T014
// @modified-by T017
func commandText(argv []string) string {
	if len(argv) == 3 {
		name := strings.ToLower(argv[0])
		if i := strings.LastIndexAny(name, `/\`); i >= 0 {
			name = name[i+1:]
		}
		name = strings.TrimSuffix(name, ".exe")
		if flag, ok := shellFlags[name]; ok && strings.ToLower(argv[1]) == flag {
			return argv[2]
		}
	}
	return strings.Join(argv, " ")
}

// joinNonEmpty joins the non-empty texts with a line break.
//
// @created-by T033
func joinNonEmpty(texts ...string) string {
	kept := make([]string, 0, len(texts))
	for _, t := range texts {
		if t != "" {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, "\n")
}
