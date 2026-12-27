package claudecode

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// dialogStats are the counters of one dialog segment (contracts/segment-text.md,
// "Statistics"). The JSON keys are the keys of segments.stats_json.
type dialogStats struct {
	ToolCalls    int    `json:"tool_calls"`
	FilesChanged int    `json:"files_changed"`
	Errors       int    `json:"errors"`
	Commits      int    `json:"commits"`
	TodoFirst    string `json:"todo_first"`
	TodoLast     string `json:"todo_last"`
	DurationMin  int    `json:"duration_min"`
	// UserTurns counts the real user messages of the segment. The collector
	// sums it over the stored segments for the session-wide filter (FR-019).
	UserTurns int `json:"user_turns"`
}

const (
	maxBashChars  = 160
	maxErrorLines = 20
)

var (
	commandNameRe = regexp.MustCompile(`<command-name>\s*(/[^<\s]+)\s*</command-name>`)
	gitCommitRe   = regexp.MustCompile(`\bgit\s+commit\b`)
	errorStarts   = []string{"Error", "Traceback", "panic:", "FAIL"}
)

// normalizeDialog turns the events of one segment into the dialog text
// (contracts/segment-text.md, research R15) and its statistics.
// Side-chain events are dropped from both.
func normalizeDialog(events []Event) (string, dialogStats) {
	var (
		sb          strings.Builder
		stats       dialogStats
		files       = map[string]bool{}
		first, last time.Time
	)
	for _, ev := range events {
		if ev.IsSidechain {
			continue
		}
		if !ev.Timestamp.IsZero() {
			if first.IsZero() {
				first = ev.Timestamp
			}
			last = ev.Timestamp
		}
		switch ev.Type {
		case "user":
			if isRealUserMessage(ev) {
				stats.UserTurns++
			}
			writeUserEvent(&sb, &stats, ev)
		case "assistant":
			writeAssistantEvent(&sb, &stats, files, ev)
		}
	}
	stats.FilesChanged = len(files)
	if !first.IsZero() {
		stats.DurationMin = int(last.Sub(first) / time.Minute)
	}
	return sb.String(), stats
}

func writeUserEvent(sb *strings.Builder, stats *dialogStats, ev Event) {
	var texts []string
	for _, b := range ev.Blocks {
		switch b.Kind {
		case "tool_result":
			if isToolError(b) {
				stats.Errors++
				sb.WriteString("TOOL ERROR: " + lastLines(b.Text, maxErrorLines) + "\n")
			}
		case "text":
			texts = append(texts, b.Text)
		}
	}
	if len(texts) == 0 {
		return
	}
	text := strings.Join(texts, "\n")
	switch {
	case ev.IsCompactSummary:
		sb.WriteString("SUMMARY: " + text + "\n")
	case ev.IsMeta:
	case strings.Contains(text, "<local-command-"):
	case commandNameRe.MatchString(text):
		sb.WriteString("[" + commandNameRe.FindStringSubmatch(text)[1] + "]\n")
	default:
		sb.WriteString("USER: " + text + "\n")
	}
}

func writeAssistantEvent(sb *strings.Builder, stats *dialogStats, files map[string]bool, ev Event) {
	for _, b := range ev.Blocks {
		switch b.Kind {
		case "text":
			if strings.TrimSpace(b.Text) != "" {
				sb.WriteString("ASSISTANT: " + b.Text + "\n")
			}
		case "tool_use":
			stats.ToolCalls++
			sb.WriteString(toolMarker(b, ev.Cwd, stats, files) + "\n")
		}
	}
}

// toolMarker renders one tool call and updates the counters for it.
func toolMarker(b Block, cwd string, stats *dialogStats, files map[string]bool) string {
	switch b.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		path := editedPath(b)
		if path == "" {
			return "[Edit]"
		}
		files[path] = true
		return "[Edit " + relativePath(path, cwd) + "]"
	case "Read":
		path := inputString(b.ToolInput, "file_path")
		if path == "" {
			return "[Read]"
		}
		return "[Read " + relativePath(path, cwd) + "]"
	case "Bash":
		cmd := inputString(b.ToolInput, "command")
		if gitCommitRe.MatchString(cmd) {
			stats.Commits++
		}
		return "[Bash: " + cutRunes(cmd, maxBashChars) + "]"
	case "Task", "Agent":
		return "[Task: " + inputString(b.ToolInput, "description") + "]"
	case "TodoWrite":
		return "[TodoWrite: " + todoProgress(b.ToolInput, stats) + " done]"
	default:
		if b.Label != "" {
			return "[" + b.ToolName + ": " + b.Label + "]"
		}
		return "[" + b.ToolName + "]"
	}
}

// editedPath returns the file a file-changing tool call writes to, or "" when
// the call has no path. Other tools return "".
func editedPath(b Block) string {
	switch b.ToolName {
	case "Edit", "Write", "MultiEdit", "NotebookEdit":
		if path := inputString(b.ToolInput, "file_path"); path != "" {
			return path
		}
		return inputString(b.ToolInput, "notebook_path")
	}
	return ""
}

// todoItem is one entry of a TodoWrite plan.
type todoItem struct {
	Content string
	Done    bool
}

// todoItems returns the plan entries of a TodoWrite call.
func todoItems(input map[string]any) []todoItem {
	todos, _ := input["todos"].([]any)
	items := make([]todoItem, 0, len(todos))
	for _, t := range todos {
		if m, ok := t.(map[string]any); ok {
			content, _ := m["content"].(string)
			items = append(items, todoItem{Content: content, Done: m["status"] == "completed"})
		}
	}
	return items
}

// todoProgress returns "<done>/<total>" and records it as the first or last plan state.
func todoProgress(input map[string]any, stats *dialogStats) string {
	items := todoItems(input)
	done := 0
	for _, it := range items {
		if it.Done {
			done++
		}
	}
	progress := strconv.Itoa(done) + "/" + strconv.Itoa(len(items))
	if stats.TodoFirst == "" {
		stats.TodoFirst = progress
	}
	stats.TodoLast = progress
	return progress
}

// isToolError reports a failed tool result: the error flag, or a line that
// starts with an error word (research R15).
func isToolError(b Block) bool {
	if b.IsError {
		return true
	}
	for _, line := range strings.Split(b.Text, "\n") {
		for _, p := range errorStarts {
			if strings.HasPrefix(line, p) {
				return true
			}
		}
	}
	return false
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func inputString(input map[string]any, key string) string {
	s, _ := input[key].(string)
	return s
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// relativePath removes the cwd prefix from path and keeps the separators of
// the transcript. A path outside cwd is returned unchanged.
func relativePath(path, cwd string) string {
	base := strings.TrimRight(cwd, `/\`)
	if base == "" || len(path) <= len(base)+1 {
		return path
	}
	prefix := path[:len(base)]
	windows := strings.Contains(cwd, `\`)
	same := prefix == base || (windows && strings.EqualFold(prefix, base))
	if !same {
		return path
	}
	if c := path[len(base)]; c == 0x5c || c == '/' {
		return path[len(base)+1:]
	}
	return path
}
