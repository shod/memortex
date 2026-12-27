package claudecode

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/shod/memortex/pkg/redact"
)

// kindRun is the kind of a segment that holds an autonomous run (FR-016).
const kindRun = "run"

// runMinLongCalls is the minimum number of tool calls for the duration
// branch of the kind rule (a 30-minute segment with fewer calls is a dialog).
const runMinLongCalls = 10

// Limits of the run digest (research R16).
const (
	maxDigestNotes      = 15
	maxDigestNoteChars  = 400
	maxDigestErrors     = 10
	maxDigestErrorFirst = 200
	maxDigestErrorTail  = 3
	maxDigestCommits    = 20
	maxDigestCommitMsg  = 200
	maxDigestPlanItems  = 30
	maxDigestPlanChars  = 120
	maxDigestFolders    = 10
	// minNoteChars: an assistant text longer than this is an agent note.
	minNoteChars = 200
	// cutBlockChars is the first cap of TASK and FINAL MESSAGE when the digest is too long.
	cutBlockChars = 3000
	// minBlockChars stops the further halving of that cap.
	minBlockChars = 50
)

// noteKeywords mark a short assistant text as a decision note (lower case).
// The Russian words are kept on purpose: the sessions can be in Russian.
// They mean "decided", "instead of", "did not work" and "reject" (stem).
var noteKeywords = []string{"решил", "вместо", "не получилось", "отклон", "decided", "instead", "blocked"}

// redactMarkerRe finds a whole redaction marker in a digest.
var redactMarkerRe = regexp.MustCompile(`\[REDACTED:[a-z0-9_]+\]`)

// redactPart masks the secrets of one raw collected string. The digest calls it
// before it joins lines or cuts text: some rules match only at a line start
// or need the whole token (constitution II, research R17).
func redactPart(s string) string {
	return redact.Default().Redact(s).Text
}

// commitMessageRe finds the first -m argument of a git commit command.
var commitMessageRe = regexp.MustCompile(`(?:\s-[a-zA-Z]*m|\s--message)[\s=]+(?:"((?:[^"\\]|\\.)*)"|'([^']*)')`)

// digestConfig holds the limits of the kind rule and of the digest
// (research R16). The values come from the cc.* and llm.* settings.
type digestConfig struct {
	// RunMinToolCalls is cc.run_min_tool_calls: at or above it a segment is a run.
	RunMinToolCalls int
	// RunMinMinutes is cc.run_min_minutes: a segment at or above it is a run
	// when it also has at least runMinLongCalls tool calls.
	RunMinMinutes int
	// MaxChars is llm.max_card_chars: the hard upper bound of the digest.
	MaxChars int
}

// defaultDigestConfig returns the documented defaults: 40 calls, 30 minutes,
// 12 000 characters.
func defaultDigestConfig() digestConfig {
	return digestConfig{RunMinToolCalls: 40, RunMinMinutes: 30, MaxChars: 12000}
}

// segmentKind returns kindRun or kindDialog for the statistics of a segment.
//
// @created-by T033
// @modified-by T035
// @spec FR-016
func segmentKind(stats dialogStats, cfg digestConfig) string {
	if stats.ToolCalls >= cfg.RunMinToolCalls ||
		(stats.DurationMin >= cfg.RunMinMinutes && stats.ToolCalls >= runMinLongCalls) {
		return kindRun
	}
	return kindDialog
}

// errorEntry is one group of failed tool results with the same first line.
type errorEntry struct {
	first    string
	tail     string
	attempts int
}

// digestData is everything the digest text is rendered from.
type digestData struct {
	task, final string
	planStart   []todoItem
	planEnd     []todoItem
	commits     []string
	files       map[string]string // absolute path -> folder relative to cwd
	errors      []errorEntry
	notes       []string
	stats       dialogStats
}

// buildDigest turns the events of a run segment into the digest text of
// contracts/segment-text.md ("Run segment") and its statistics. The text is
// never longer than cfg.MaxChars (research R16). Every raw string is redacted
// before it is joined or cut, so the text holds no secret that a rule finds in
// the raw events.
//
// @created-by T033
// @modified-by T035
// @spec FR-016 FR-017
func buildDigest(events []Event, cfg digestConfig) (string, dialogStats) {
	_, stats := normalizeDialog(events)
	d := collectDigest(events)
	d.stats = stats
	return fitDigest(d, cfg.MaxChars), stats
}

// collectDigest walks the events once and gathers the digest data.
func collectDigest(events []Event) digestData {
	d := digestData{files: map[string]string{}}
	var (
		toolOf  = map[string]string{} // tool_use id -> tool name
		failing = map[string]int{}    // tool name -> 1-based index of its open error entry
		texts   []string
	)
	for _, ev := range events {
		if ev.IsSidechain {
			continue
		}
		switch ev.Type {
		case "user":
			collectUser(&d, ev, toolOf, failing)
		case "assistant":
			for _, b := range ev.Blocks {
				switch b.Kind {
				case "text":
					if strings.TrimSpace(b.Text) != "" {
						texts = append(texts, b.Text)
					}
				case "tool_use":
					toolOf[b.ToolUseID] = b.ToolName
					collectToolUse(&d, b, ev.Cwd)
				}
			}
		}
	}
	if len(texts) > 0 {
		d.final = redactPart(texts[len(texts)-1])
		for _, t := range texts[:len(texts)-1] {
			if isNote(t) {
				d.notes = append(d.notes, redactPart(t))
			}
		}
	}
	return d
}

func collectUser(d *digestData, ev Event, toolOf map[string]string, failing map[string]int) {
	var texts []string
	for _, b := range ev.Blocks {
		switch b.Kind {
		case "tool_result":
			collectResult(d, b, toolOf[b.ToolUseID], failing)
		case "text":
			texts = append(texts, b.Text)
		}
	}
	if d.task == "" && isRealUserMessage(ev) {
		text := strings.Join(texts, "\n")
		if m := commandNameRe.FindStringSubmatch(text); m != nil {
			text = "[" + m[1] + "]"
		}
		d.task = redactPart(text)
	}
}

// collectResult groups failed results of one tool with the same first line into
// one entry and counts the attempts until the first success of that tool.
func collectResult(d *digestData, b Block, tool string, failing map[string]int) {
	if !isToolError(b) {
		delete(failing, tool)
		return
	}
	first, rest, _ := strings.Cut(strings.TrimSpace(redactPart(b.Text)), "\n")
	first = cutRunes(oneLine(first), maxDigestErrorFirst)
	if i := failing[tool]; i > 0 && d.errors[i-1].first == first {
		d.errors[i-1].attempts++
		return
	}
	var tail []string
	for _, line := range strings.Split(lastLines(rest, maxDigestErrorTail), "\n") {
		if line = oneLine(line); line != "" {
			tail = append(tail, cutRunes(line, maxDigestErrorFirst))
		}
	}
	d.errors = append(d.errors, errorEntry{first: first, tail: strings.Join(tail, " | "), attempts: 1})
	failing[tool] = len(d.errors)
}

func collectToolUse(d *digestData, b Block, cwd string) {
	switch b.ToolName {
	case "TodoWrite":
		items := todoItems(b.ToolInput)
		for i := range items {
			items[i].Content = redactPart(items[i].Content)
		}
		if d.planStart == nil {
			d.planStart = items
		}
		d.planEnd = items
	case "Bash":
		cmd := inputString(b.ToolInput, "command")
		if gitCommitRe.MatchString(cmd) {
			d.commits = append(d.commits, commitMessage(redactPart(cmd)))
		}
	default:
		if p := editedPath(b); p != "" {
			d.files[p] = path.Dir(strings.ReplaceAll(relativePath(p, cwd), `\`, "/"))
		}
	}
}

// commitMessage returns the first line of the first -m message of a git commit
// command, or the command itself when it has none.
func commitMessage(cmd string) string {
	m := commitMessageRe.FindStringSubmatch(cmd)
	if m == nil {
		return cutRunes(oneLine(cmd), maxDigestCommitMsg)
	}
	msg := m[2]
	if m[1] != "" {
		msg = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(m[1])
	}
	lines := strings.Split(strings.TrimSpace(msg), "\n")
	line := lines[0]
	if strings.HasPrefix(line, "$(cat <<") && len(lines) > 1 {
		line = lines[1]
	}
	return cutRunes(oneLine(line), maxDigestCommitMsg)
}

// isNote reports whether an assistant text is long or holds a decision word.
func isNote(text string) bool {
	if utf8.RuneCountInString(strings.TrimSpace(text)) > minNoteChars {
		return true
	}
	lower := strings.ToLower(text)
	for _, k := range noteKeywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// fitDigest renders the digest and shrinks it until it has at most limit runes:
// first TASK and FINAL MESSAGE are cut, then the notes from the end (research R16).
// If the text is still too long, the cap of TASK and FINAL MESSAGE shrinks
// further and the last resort is a hard cut.
func fitDigest(d digestData, limit int) string {
	fits := func(s string) bool { return utf8.RuneCountInString(s) <= limit }
	text := renderDigest(d, -1, len(d.notes))
	if fits(text) {
		return text
	}
	text = renderDigest(d, cutBlockChars, len(d.notes))
	for n := len(d.notes); !fits(text) && n > 0; {
		n--
		text = renderDigest(d, cutBlockChars, n)
	}
	for c := cutBlockChars / 2; !fits(text) && c >= minBlockChars; c /= 2 {
		text = renderDigest(d, c, 0)
	}
	if !fits(text) {
		text = string([]rune(text)[:limit])
	}
	return text
}

// renderDigest writes the blocks in the contract order. cut < 0 keeps TASK and
// FINAL MESSAGE whole; notes is the number of notes to keep.
func renderDigest(d digestData, cut, notes int) string {
	var sb strings.Builder
	capText := func(s string) string {
		if cut < 0 {
			return s
		}
		return cutRunes(s, cut)
	}
	sb.WriteString("TASK: " + capText(d.task) + "\n")
	writePlan(&sb, "PLAN AT START:", d.planStart, false)
	writePlan(&sb, "PLAN AT END:", d.planEnd, true)
	writeList(&sb, "COMMITS:", d.commits, maxDigestCommits, maxDigestCommitMsg)
	writeFolders(&sb, d.files)
	if len(d.errors) > 0 {
		fmt.Fprintf(&sb, "ERRORS (%d):\n", d.stats.Errors)
		for _, e := range d.errors[:min(len(d.errors), maxDigestErrors)] {
			sb.WriteString("  - " + e.first + " — attempts until fix: " + strconv.Itoa(e.attempts))
			if e.tail != "" {
				sb.WriteString(" — " + e.tail)
			}
			sb.WriteString("\n")
		}
	}
	writeList(&sb, "AGENT NOTES:", d.notes[:min(notes, len(d.notes))], maxDigestNotes, maxDigestNoteChars)
	sb.WriteString("FINAL MESSAGE: " + capText(d.final) + "\n")
	fmt.Fprintf(&sb, "STATS: tool_calls=%d duration=%dh%dm commits=%d\n",
		d.stats.ToolCalls, d.stats.DurationMin/60, d.stats.DurationMin%60, d.stats.Commits)
	return sb.String()
}

func writePlan(sb *strings.Builder, label string, items []todoItem, marks bool) {
	if len(items) == 0 {
		return
	}
	sb.WriteString(label + "\n")
	for _, it := range items[:min(len(items), maxDigestPlanItems)] {
		box := ""
		if marks {
			box = "[ ] "
			if it.Done {
				box = "[x] "
			}
		}
		sb.WriteString("  - " + box + cutRunes(oneLine(it.Content), maxDigestPlanChars) + "\n")
	}
}

// writeList writes at most maxItems items, each on one line and cut to maxChars.
func writeList(sb *strings.Builder, label string, items []string, maxItems, maxChars int) {
	if len(items) == 0 {
		return
	}
	sb.WriteString(label + "\n")
	for _, it := range items[:min(len(items), maxItems)] {
		sb.WriteString("  - " + cutRunes(oneLine(it), maxChars) + "\n")
	}
}

// writeFolders writes the changed-files line: the real file count and the
// top folders by number of files.
func writeFolders(sb *strings.Builder, files map[string]string) {
	if len(files) == 0 {
		return
	}
	counts := map[string]int{}
	for _, dir := range files {
		counts[dir]++
	}
	dirs := make([]string, 0, len(counts))
	for dir := range counts {
		dirs = append(dirs, dir)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if counts[dirs[i]] != counts[dirs[j]] {
			return counts[dirs[i]] > counts[dirs[j]]
		}
		return dirs[i] < dirs[j]
	})
	parts := make([]string, 0, maxDigestFolders)
	for _, dir := range dirs[:min(len(dirs), maxDigestFolders)] {
		parts = append(parts, dir+" ("+strconv.Itoa(counts[dir])+")")
	}
	fmt.Fprintf(sb, "FILES CHANGED (%d): %s\n", len(files), strings.Join(parts, ", "))
}
