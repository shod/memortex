package claudecode

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// update makes TestGenerateFixtures rewrite the files in testdata/.
// Other tests in this package reuse the flag.
var update = flag.Bool("update", false, "rewrite the generated fixture files in testdata/")

const (
	fixtureCwd     = `C:\Projects\demo`
	fixtureBranch  = "main"
	fixtureVersion = "2.1.0"
	timeLayout     = "2006-01-02T15:04:05.000Z"
)

// sessionBuilder writes Claude Code JSONL lines (research R14 shape).
// All ids and timestamps are deterministic: no randomness, no time.Now.
// Every method that adds a line moves the clock by step and returns the
// builder, so calls can be chained.
type sessionBuilder struct {
	sessionID string
	cwd       string
	gitBranch string
	version   string
	now       time.Time
	step      time.Duration
	newline   string

	seq      int
	toolSeq  int
	lastUUID string
	lastTool string
	lines    [][]byte
}

// newSession starts a session whose first line has the timestamp start.
func newSession(id, cwd string, start time.Time) *sessionBuilder {
	return &sessionBuilder{
		sessionID: id,
		cwd:       cwd,
		gitBranch: fixtureBranch,
		version:   fixtureVersion,
		now:       start.UTC(),
		step:      5 * time.Second,
		newline:   "\n",
	}
}

// crlf switches the line ending to CRLF for the whole file.
func (b *sessionBuilder) crlf() *sessionBuilder {
	b.newline = "\r\n"
	return b
}

// at sets the timestamp of the next line.
func (b *sessionBuilder) at(t time.Time) *sessionBuilder {
	b.now = t.UTC()
	return b
}

// advance moves the clock forward without adding a line.
func (b *sessionBuilder) advance(d time.Duration) *sessionBuilder {
	b.now = b.now.Add(d)
	return b
}

// toolID returns the id of the last tool_use block.
func (b *sessionBuilder) toolID() string {
	return b.lastTool
}

// envelope builds the fields every dialog line has.
func (b *sessionBuilder) envelope(typ string) map[string]any {
	b.seq++
	uuid := fmt.Sprintf("u-%04d", b.seq)
	var parent any
	if b.lastUUID != "" {
		parent = b.lastUUID
	}
	b.lastUUID = uuid
	m := map[string]any{
		"type":        typ,
		"uuid":        uuid,
		"parentUuid":  parent,
		"sessionId":   b.sessionID,
		"timestamp":   b.now.Format(timeLayout),
		"cwd":         b.cwd,
		"gitBranch":   b.gitBranch,
		"version":     b.version,
		"isSidechain": false,
		"userType":    "external",
	}
	b.now = b.now.Add(b.step)
	return m
}

func (b *sessionBuilder) add(m map[string]any) *sessionBuilder {
	b.lines = append(b.lines, encodeLine(m))
	return b
}

func (b *sessionBuilder) user(content any) map[string]any {
	m := b.envelope("user")
	m["message"] = map[string]any{"role": "user", "content": content}
	return m
}

func (b *sessionBuilder) assistant(blocks ...map[string]any) map[string]any {
	m := b.envelope("assistant")
	m["message"] = map[string]any{
		"id":          fmt.Sprintf("msg-%04d", b.seq),
		"type":        "message",
		"role":        "assistant",
		"model":       "claude-sonnet-4-5",
		"content":     blocks,
		"stop_reason": nil,
	}
	return m
}

// userText adds a real user message with string content.
func (b *sessionBuilder) userText(text string) *sessionBuilder {
	return b.add(b.user(text))
}

// userToolResult adds a tool_result line for the tool_use id.
func (b *sessionBuilder) userToolResult(id, text string, isError bool) *sessionBuilder {
	block := map[string]any{
		"type":        "tool_result",
		"tool_use_id": id,
		"content":     text,
	}
	if isError {
		block["is_error"] = true
	}
	return b.add(b.user([]map[string]any{block}))
}

// assistantText adds an assistant text block.
func (b *sessionBuilder) assistantText(text string) *sessionBuilder {
	return b.add(b.assistant(map[string]any{"type": "text", "text": text}))
}

// assistantThinking adds an assistant thinking block.
func (b *sessionBuilder) assistantThinking(text string) *sessionBuilder {
	return b.add(b.assistant(map[string]any{"type": "thinking", "thinking": text}))
}

// assistantToolUse adds a tool_use block. Read the new id with toolID.
func (b *sessionBuilder) assistantToolUse(name string, input map[string]any) *sessionBuilder {
	b.toolSeq++
	b.lastTool = fmt.Sprintf("toolu_%04d", b.toolSeq)
	return b.add(b.assistant(map[string]any{
		"type":  "tool_use",
		"id":    b.lastTool,
		"name":  name,
		"input": input,
	}))
}

// metaLine adds a user line with isMeta: true (not a real user message).
func (b *sessionBuilder) metaLine(text string) *sessionBuilder {
	m := b.user(text)
	m["isMeta"] = true
	return b.add(m)
}

// sidechainLine adds an assistant line of a sub-agent (isSidechain: true).
func (b *sessionBuilder) sidechainLine(text string) *sessionBuilder {
	m := b.assistant(map[string]any{"type": "text", "text": text})
	m["isSidechain"] = true
	return b.add(m)
}

// slashCommand adds the user line Claude Code writes for /name.
func (b *sessionBuilder) slashCommand(name string) *sessionBuilder {
	text := fmt.Sprintf("<command-name>/%s</command-name>\n<command-message>%s</command-message>\n<command-args></command-args>", name, name)
	return b.add(b.user(text))
}

// compactSummary adds the summary line written after /compact.
func (b *sessionBuilder) compactSummary(text string) *sessionBuilder {
	m := b.user(text)
	m["isCompactSummary"] = true
	return b.add(m)
}

// systemLine adds a known, ignored line of type "system".
func (b *sessionBuilder) systemLine(text string) *sessionBuilder {
	m := b.envelope("system")
	m["content"] = text
	m["level"] = "info"
	return b.add(m)
}

// snapshotLine adds a known, ignored "file-history-snapshot" line.
func (b *sessionBuilder) snapshotLine() *sessionBuilder {
	b.seq++
	id := fmt.Sprintf("u-%04d", b.seq)
	return b.add(map[string]any{
		"type":      "file-history-snapshot",
		"messageId": id,
		"snapshot": map[string]any{
			"messageId":          id,
			"trackedFileBackups": map[string]any{},
			"timestamp":          b.now.Format(timeLayout),
		},
		"isSnapshotUpdate": false,
	})
}

// rawLine adds text as it is. Use it for invalid lines.
func (b *sessionBuilder) rawLine(text string) *sessionBuilder {
	b.lines = append(b.lines, []byte(text))
	return b
}

// snapshotCopy returns a builder with a copy of the lines added so far.
func (b *sessionBuilder) snapshotCopy() *sessionBuilder {
	c := *b
	c.lines = append([][]byte(nil), b.lines...)
	return &c
}

// bytes returns the whole file; every line ends with the line ending.
func (b *sessionBuilder) bytes() []byte {
	var buf bytes.Buffer
	for _, l := range b.lines {
		buf.Write(l)
		buf.WriteString(b.newline)
	}
	return buf.Bytes()
}

// bytesPartial returns the file where the last line is cut in the middle
// and has no line ending (a writer that is still writing).
func (b *sessionBuilder) bytesPartial() []byte {
	var buf bytes.Buffer
	for i, l := range b.lines {
		if i == len(b.lines)-1 {
			buf.Write(l[:len(l)/2])
			break
		}
		buf.Write(l)
		buf.WriteString(b.newline)
	}
	return buf.Bytes()
}

// writeTo writes the whole file to path and creates missing folders.
func (b *sessionBuilder) writeTo(path string) error {
	return writeFile(path, b.bytes())
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// encodeLine marshals one JSON line without HTML escaping. Map keys are
// sorted by encoding/json, so the output is deterministic.
func encodeLine(m map[string]any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		panic(err) // fixture data is built in code; this is a programming error
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// ---- fixture content ----

func fixtureStart() time.Time {
	return time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
}

func buildDialogShort() *sessionBuilder {
	return newSession("sess-short", fixtureCwd, fixtureStart()).
		userText("hello").
		assistantText("Hello! How can I help?")
}

// buildDialogBugfix has CRLF line endings, like a file written on Windows.
func buildDialogBugfix() *sessionBuilder {
	b := newSession("sess-bugfix", fixtureCwd, fixtureStart()).crlf()
	b.snapshotLine().
		userText("The parser crashes on an empty line. Look at internal/parser/parse.go").
		assistantText("I will open the file and find where the index goes out of range.").
		assistantToolUse("Read", map[string]any{"file_path": `C:\Projects\demo\internal\parser\parse.go`})
	b.userToolResult(b.toolID(), "func Parse(s string) string {\n\treturn string(s[0])\n}", false).
		systemLine("Context window usage: 12%").
		userText("Run the tests").
		assistantToolUse("Bash", map[string]any{"command": "go test ./internal/parser/"})
	b.userToolResult(b.toolID(), "--- FAIL: TestParseEmpty (0.00s)\npanic: runtime error: index out of range [0] with length 0\nFAIL\tdemo/internal/parser\t0.004s", true).
		assistantText("The test fails: Parse does not check for an empty string.").
		userText("Fix it").
		assistantToolUse("Edit", map[string]any{
			"file_path":  `C:\Projects\demo\internal\parser\parse.go`,
			"old_string": "return string(s[0])",
			"new_string": "if s == \"\" {\n\t\treturn \"\"\n\t}\n\treturn string(s[0])",
		})
	b.userToolResult(b.toolID(), "The file C:\\Projects\\demo\\internal\\parser\\parse.go has been updated.", false).
		assistantToolUse("Bash", map[string]any{"command": "go test ./internal/parser/"})
	b.userToolResult(b.toolID(), "ok  \tdemo/internal/parser\t0.003s", false).
		snapshotLine().
		userText("Great, thanks").
		assistantText("Done: Parse now returns an empty string for empty input.")
	return b
}

// buildRunNight builds a long autonomous run: one user message, 300 tool
// calls (TodoWrite at the start and at the end, 3 git commits, 5 errors that
// are retried), long notes and a final message. It spans 3h40m.
func buildRunNight() *sessionBuilder {
	const (
		calls = 300
		span  = 3*time.Hour + 40*time.Minute
	)
	start := time.Date(2026, 11, 5, 1, 0, 0, 0, time.UTC)
	b := newSession("sess-night", fixtureCwd, start)
	b.snapshotLine().userText("implement tasks.md")

	errorAt := map[int]bool{40: true, 80: true, 120: true, 160: true, 240: true}
	commitAt := map[int]bool{100: true, 200: true, 290: true}
	retry := false

	for i := 0; i < calls; i++ {
		// Spread the calls evenly; the last result lands before the end.
		b.at(start.Add(time.Duration(i+1) * (span - 10*time.Minute) / time.Duration(calls+1)))
		pkg := fmt.Sprintf("pkg%02d", i%25)
		file := fmt.Sprintf(`C:\Projects\demo\internal\%s\file%03d.go`, pkg, i)
		switch {
		case i == 0:
			b.assistantText("Starting work: I will make a plan from tasks.md and follow the items.")
			b.assistantToolUse("TodoWrite", todos("pending"))
			b.userToolResult(b.toolID(), "Todos have been modified successfully.", false)
		case i == calls-1:
			b.assistantToolUse("TodoWrite", todos("completed"))
			b.userToolResult(b.toolID(), "Todos have been modified successfully.", false)
		case commitAt[i]:
			b.assistantToolUse("Bash", map[string]any{"command": fmt.Sprintf("git commit -am \"feat: step %d\"", i)})
			b.userToolResult(b.toolID(), "[main abc1234] feat: step\n 3 files changed, 42 insertions(+)", false)
		case errorAt[i]:
			b.assistantToolUse("Bash", map[string]any{"command": "go test ./internal/" + pkg + "/"})
			b.userToolResult(b.toolID(), "--- FAIL: TestCase (0.01s)\n    case_test.go:12: got 1, want 2\nFAIL\tdemo/internal/"+pkg+"\t0.010s", true)
			retry = true
		case retry:
			b.assistantToolUse("Bash", map[string]any{"command": "go test ./internal/" + pkg + "/"})
			b.userToolResult(b.toolID(), "ok  \tdemo/internal/"+pkg+"\t0.012s", false)
			retry = false
		default:
			switch i % 3 {
			case 0:
				b.assistantToolUse("Read", map[string]any{"file_path": file})
				b.userToolResult(b.toolID(), "package "+pkg+"\n\nfunc Run() {}", false)
			case 1:
				b.assistantToolUse("Edit", map[string]any{"file_path": file, "old_string": "func Run() {}", "new_string": "func Run() error { return nil }"})
				b.userToolResult(b.toolID(), "The file "+file+" has been updated.", false)
			default:
				b.assistantToolUse("Write", map[string]any{"file_path": file, "content": "package " + pkg + "\n"})
				b.userToolResult(b.toolID(), "File created successfully at: "+file, false)
			}
		}
		if i%20 == 10 {
			b.assistantText(longNote(i))
		}
		if i == 150 {
			b.systemLine("Auto-compact is close: 80% of the context window is used")
		}
	}
	b.at(start.Add(span)).
		assistantText("Done. All tasks from tasks.md are complete, 3 commits are created, the tests pass. Some naming remarks remain in pkg07.")
	return b
}

func todos(status string) map[string]any {
	items := make([]map[string]any, 0, 4)
	for _, name := range []string{"parser", "storage", "watcher", "tests"} {
		items = append(items, map[string]any{
			"content":    "Implement " + name,
			"status":     status,
			"activeForm": "Implementing " + name,
		})
	}
	return map[string]any{"todos": items}
}

func longNote(i int) string {
	return fmt.Sprintf("Note %d. I checked the current state of the package and made sure that the new functions "+
		"agree with the existing interfaces. The next step is to update the tests and run the "+
		"checks again. If the tests fail, I will look at the first error and fix the cause, not the symptom. "+
		"I will also note that some code repeats between packages, but it is too early to extract it: "+
		"there is no second real use yet. I continue with the task list.", i)
}

// buildResume returns the session before and after a resume. The second
// file starts with the exact bytes of the first one, so a test can append
// the difference to a copy of the first file.
func buildResume() (before, after *sessionBuilder) {
	b := newSession("sess-resume", fixtureCwd, fixtureStart())
	b.userText("Add the status command").
		assistantText("I will add the command and a test for it.").
		assistantToolUse("Write", map[string]any{"file_path": `C:\Projects\demo\cmd\status.go`, "content": "package cmd\n"})
	b.userToolResult(b.toolID(), "File created successfully at: C:\\Projects\\demo\\cmd\\status.go", false)
	before = b.snapshotCopy()

	// The user comes back the next day, compacts and goes on.
	b.advance(26 * time.Hour)
	b.slashCommand("compact").
		compactSummary("The user asked for a status command. The file cmd/status.go was created.").
		metaLine("Caveat: the messages below were generated by the user while running local commands.").
		userText("Now add a test for status").
		assistantThinking("The test must call the command and check the output.").
		sidechainLine("Sub-agent: searching for existing command tests.").
		assistantText("The test for status is added to cmd/status_test.go.")
	return before, b
}

// buildPartial builds a file whose last line stops in the middle.
func buildPartial() []byte {
	b := newSession("sess-partial", fixtureCwd, fixtureStart()).
		userText("What does the Parse function do?").
		assistantText("It reads a string and returns the first character.").
		userText("Show a call example, please").
		assistantText("Example: Parse(\"abc\") returns \"a\".")
	return b.bytesPartial()
}

// buildGarbage builds a file of total lines where every index in bad holds
// a line that is not JSON.
func buildGarbage(id string, total int, bad map[int]bool) *sessionBuilder {
	junk := []string{
		"<<<< merge marker, not json >>>>",
		`{"type":"user","uuid":`,
		"plain log line: worker restarted",
		"]]] broken [[[",
	}
	b := newSession(id, fixtureCwd, fixtureStart())
	for i := 0; i < total; i++ {
		switch {
		case bad[i]:
			b.rawLine(junk[i%len(junk)])
		case i%2 == 0:
			b.userText(fmt.Sprintf("Question number %d", i))
		default:
			b.assistantText(fmt.Sprintf("Answer number %d", i))
		}
	}
	return b
}

func buildGarbage5() *sessionBuilder {
	return buildGarbage("sess-garbage5", 40, map[int]bool{9: true, 27: true}) // 2 of 40 = 5%
}

func buildGarbage25() *sessionBuilder {
	bad := map[int]bool{}
	for i := 3; i < 40; i += 4 {
		bad[i] = true // 10 of 40 = 25%
	}
	return buildGarbage("sess-garbage25", 40, bad)
}

// TestGenerateFixtures rewrites testdata/*.jsonl. It runs only with -update:
//
//	go test ./internal/collector/claudecode/ -run TestGenerateFixtures -update
func TestGenerateFixtures(t *testing.T) {
	if !*update {
		t.Skip("run with -update to regenerate the fixtures")
	}
	before, after := buildResume()
	builders := map[string]*sessionBuilder{
		"dialog_short.jsonl":    buildDialogShort(),
		"dialog_bugfix.jsonl":   buildDialogBugfix(),
		"run_night.jsonl":       buildRunNight(),
		"resume.jsonl":          before,
		"resume_appended.jsonl": after,
		"garbage_5pct.jsonl":    buildGarbage5(),
		"garbage_25pct.jsonl":   buildGarbage25(),
	}
	for name, b := range builders {
		if err := b.writeTo(filepath.Join("testdata", name)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := writeFile(filepath.Join("testdata", "partial_line.jsonl"), buildPartial()); err != nil {
		t.Fatalf("write partial_line.jsonl: %v", err)
	}
}

// slashOutput adds the user line Claude Code writes for the output of a
// slash command (not a real user message).
func (b *sessionBuilder) slashOutput(text string) *sessionBuilder {
	return b.add(b.user("<local-command-stdout>" + text + "</local-command-stdout>"))
}
