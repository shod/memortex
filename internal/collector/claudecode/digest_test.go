package claudecode

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// @created-by T033
// @spec FR-016 FR-017

func TestSegmentKind(t *testing.T) {
	cfg := defaultDigestConfig()
	cases := []struct {
		name  string
		calls int
		min   int
		want  string
	}{
		{"no calls", 0, 0, kindDialog},
		{"39 calls short", 39, 5, kindDialog},
		{"40 calls short", 40, 5, kindRun},
		{"41 calls short", 41, 5, kindRun},
		{"9 calls long", runMinLongCalls - 1, 120, kindDialog},
		{"10 calls long", runMinLongCalls, 120, kindRun},
		{"10 calls 29 minutes", 10, 29, kindDialog},
		{"10 calls 30 minutes", 10, 30, kindRun},
		{"10 calls 31 minutes", 10, 31, kindRun},
		{"39 calls 30 minutes", 39, 30, kindRun},
		{"39 calls 29 minutes", 39, 29, kindDialog},
		{"300 calls", 300, 220, kindRun},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := segmentKind(dialogStats{ToolCalls: c.calls, DurationMin: c.min}, cfg)
			if got != c.want {
				t.Errorf("segmentKind(calls=%d, min=%d) = %q, want %q", c.calls, c.min, got, c.want)
			}
		})
	}
}

func TestSegmentKindUsesConfig(t *testing.T) {
	cfg := digestConfig{RunMinToolCalls: 5, RunMinMinutes: 10, MaxChars: 12000}
	if got := segmentKind(dialogStats{ToolCalls: 5}, cfg); got != kindRun {
		t.Errorf("5 calls with limit 5 = %q, want run", got)
	}
	if got := segmentKind(dialogStats{ToolCalls: 4}, cfg); got != kindDialog {
		t.Errorf("4 calls with limit 5 = %q, want dialog", got)
	}
	if got := segmentKind(dialogStats{ToolCalls: 10, DurationMin: 10}, cfg); got != kindRun {
		t.Errorf("10 calls, 10 minutes with limit 10 = %q, want run", got)
	}
}

// blockMarkers are the labels at the start of a digest line, in contract order.
var blockMarkers = []string{
	"TASK: ", "PLAN AT START:\n", "PLAN AT END:\n", "COMMITS:\n", "FILES CHANGED (",
	"ERRORS (", "AGENT NOTES:\n", "FINAL MESSAGE: ", "STATS: ",
}

// blockOf returns the text of one block: from the end of label to the start
// of the next block label (or to the end of the text).
func blockOf(text, label string) string {
	i := strings.Index(text, label)
	if i < 0 {
		return ""
	}
	rest := text[i+len(label):]
	cut := len(rest)
	for _, m := range blockMarkers {
		if j := strings.Index(rest, "\n"+m); j >= 0 && j < cut {
			cut = j + 1
		}
	}
	return rest[:cut]
}

// countItems counts the "  - " lines of a block body.
func countItems(body string) int {
	n := 0
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "  - ") {
			n++
		}
	}
	return n
}

func runStart() time.Time {
	return time.Date(2026, 11, 5, 1, 0, 0, 0, time.UTC)
}

// smallRun builds a short run with every block filled.
func smallRun() *sessionBuilder {
	b := newSession("sess-small", fixtureCwd, runStart())
	b.userText("implement the parser")
	b.assistantToolUse("TodoWrite", todos("pending"))
	b.userToolResult(b.toolID(), "ok", false)
	b.assistantText("ok, starting")
	b.assistantText("I decided to use simple parsing instead of regular expressions.")
	for _, f := range []string{`\internal\parser\a.go`, `\internal\parser\b.go`, `\internal\store\c.go`} {
		b.assistantToolUse("Edit", map[string]any{"file_path": fixtureCwd + f})
		b.userToolResult(b.toolID(), "updated", false)
	}
	b.assistantToolUse("Bash", map[string]any{"command": "go test ./..."})
	b.userToolResult(b.toolID(), "--- FAIL: TestX\nFAIL\tdemo\t0.1s", true)
	b.assistantToolUse("Bash", map[string]any{"command": "go test ./..."})
	b.userToolResult(b.toolID(), "ok demo 0.1s", false)
	b.assistantToolUse("Bash", map[string]any{"command": `git commit -am "feat: parser"`})
	b.userToolResult(b.toolID(), "[main abc] feat: parser", false)
	b.assistantToolUse("TodoWrite", todos("completed"))
	b.userToolResult(b.toolID(), "ok", false)
	b.advance(time.Hour).assistantText("Done: the parser is written.")
	return b
}

func TestDigestBlockOrderAndFormat(t *testing.T) {
	text, stats := buildDigest(eventsOf(t, smallRun()), defaultDigestConfig())

	last := -1
	for _, m := range blockMarkers {
		idx := strings.Index(text, "\n"+m)
		if strings.HasPrefix(text, m) {
			idx = 0
		}
		if idx < 0 {
			t.Fatalf("block %q is missing in:\n%s", m, text)
		}
		if idx <= last {
			t.Errorf("block %q is out of order in:\n%s", m, text)
		}
		last = idx
	}
	for _, want := range []string{
		"TASK: implement the parser\n",
		"PLAN AT START:\n  - Implement parser\n  - Implement storage\n",
		"PLAN AT END:\n  - [x] Implement parser\n",
		"COMMITS:\n  - feat: parser\n",
		"FILES CHANGED (3): ",
		"internal/parser (2)",
		"internal/store (1)",
		"ERRORS (1):\n  - --- FAIL: TestX — attempts until fix: 1 — ",
		"AGENT NOTES:\n  - I decided to use simple parsing instead of regular expressions.\n",
		"FINAL MESSAGE: Done: the parser is written.\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("digest does not contain %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "ok, starting") {
		t.Errorf("a short note without a key word must not be selected:\n%s", text)
	}
	if got := strings.TrimRight(blockOf(text, "STATS: "), "\n"); got != "tool_calls=8 duration=1h1m commits=1" {
		t.Errorf("STATS = %q", got)
	}
	if stats.ToolCalls != 8 || stats.Commits != 1 || stats.Errors != 1 || stats.FilesChanged != 3 || stats.UserTurns != 1 {
		t.Errorf("stats = %+v", stats)
	}
	if stats.TodoFirst != "0/4" || stats.TodoLast != "4/4" {
		t.Errorf("todo stats = %q..%q, want 0/4..4/4", stats.TodoFirst, stats.TodoLast)
	}
}

func TestDigestEmptyBlocksLeftOut(t *testing.T) {
	b := newSession("sess-bare", fixtureCwd, runStart())
	b.userText("do something")
	b.assistantToolUse("Read", map[string]any{"file_path": fixtureCwd + `\a.go`})
	b.userToolResult(b.toolID(), "package a", false)
	b.assistantText("Done.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	for _, m := range []string{"PLAN AT START:", "PLAN AT END:", "COMMITS:", "FILES CHANGED", "ERRORS", "AGENT NOTES:"} {
		if strings.Contains(text, m) {
			t.Errorf("empty block %q must be left out:\n%s", m, text)
		}
	}
	for _, m := range []string{"TASK: do something\n", "FINAL MESSAGE: Done.\n", "STATS: tool_calls=1 "} {
		if !strings.Contains(text, m) {
			t.Errorf("block %q must stay:\n%s", m, text)
		}
	}
}

func TestDigestNoTaskNoFinalKeepsBlocks(t *testing.T) {
	b := newSession("sess-idle", fixtureCwd, runStart())
	b.assistantToolUse("Read", map[string]any{"file_path": fixtureCwd + `\a.go`})
	b.userToolResult(b.toolID(), "package a", false)

	text, stats := buildDigest(eventsOf(t, b), defaultDigestConfig())
	for _, m := range []string{"TASK:", "FINAL MESSAGE:", "STATS: tool_calls=1 "} {
		if !strings.Contains(text, m) {
			t.Errorf("block %q must stay even when empty:\n%s", m, text)
		}
	}
	if stats.UserTurns != 0 {
		t.Errorf("user_turns = %d, want 0 for a segment without a user message", stats.UserTurns)
	}
}

func TestDigestNoteSelection(t *testing.T) {
	b := newSession("sess-notes", fixtureCwd, runStart())
	b.userText("task")
	long := strings.TrimSpace(strings.Repeat("quite long note ", 15)) // 239 chars
	exactly200 := strings.Repeat("x", 200)
	b.assistantText("a short text without any keywords")
	b.assistantText(exactly200)
	b.assistantText(long)
	// Cyrillic on purpose: noteKeywords also holds Russian keywords ("решил" = "decided").
	// This is the only Russian note; the check of the notes below uses the same word.
	b.assistantText("Решил оставить как есть.")
	b.assistantText("Used a map instead of a slice.")
	b.assistantText("We decided to wait.")
	b.assistantText("The call is blocked by the lock.")
	b.assistantText("The tests are blocked by the CI queue.")
	b.assistantText("I chose a channel instead of a lock.")
	b.assistantText("Final.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	notes := blockOf(text, "AGENT NOTES:\n")
	for _, want := range []string{
		long, "Решил оставить", "instead of a slice", "decided to wait",
		"blocked by the lock", "blocked by the CI", "instead of a lock",
	} {
		if !strings.Contains(notes, want) {
			t.Errorf("notes must contain %q:\n%s", want, notes)
		}
	}
	for _, not := range []string{"a short text", exactly200} {
		if strings.Contains(notes, not) {
			t.Errorf("notes must not contain %q:\n%s", not, notes)
		}
	}
}

func TestDigestNoteBoundary201(t *testing.T) {
	b := newSession("sess-note201", fixtureCwd, runStart())
	b.userText("task")
	b.assistantText(strings.Repeat("y", 201))
	b.assistantText("Final.")
	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	if !strings.Contains(blockOf(text, "AGENT NOTES:\n"), strings.Repeat("y", 201)) {
		t.Errorf("a note of 201 characters must be selected:\n%s", text)
	}
}

func TestDigestAttemptsUntilFix(t *testing.T) {
	b := newSession("sess-attempts", fixtureCwd, runStart())
	b.userText("task")
	fail := func(tool, firstLine string) {
		b.assistantToolUse(tool, map[string]any{"command": "x"})
		b.userToolResult(b.toolID(), firstLine+"\nmore detail", true)
	}
	pass := func(tool string) {
		b.assistantToolUse(tool, map[string]any{"command": "x"})
		b.userToolResult(b.toolID(), "fine", false)
	}
	fail("Bash", "Error: same problem")
	fail("Bash", "Error: same problem")
	fail("Bash", "Error: same problem")
	pass("Bash")
	fail("Read", "Error: other problem")
	pass("Read")
	b.assistantText("Final.")

	text, stats := buildDigest(eventsOf(t, b), defaultDigestConfig())
	if stats.Errors != 4 {
		t.Errorf("errors = %d, want 4", stats.Errors)
	}
	if !strings.Contains(text, "Error: same problem — attempts until fix: 3") {
		t.Errorf("want 3 attempts for the repeated error:\n%s", text)
	}
	if !strings.Contains(text, "Error: other problem — attempts until fix: 1") {
		t.Errorf("want 1 attempt for the single error:\n%s", text)
	}
}

func TestDigestLimitCommits(t *testing.T) {
	b := newSession("sess-commits", fixtureCwd, runStart())
	b.userText("task")
	for i := 1; i <= 25; i++ {
		msg := fmt.Sprintf("feat: change %02d %s", i, strings.Repeat("z", 300))
		b.assistantToolUse("Bash", map[string]any{"command": fmt.Sprintf("git commit -m %q", msg)})
		b.userToolResult(b.toolID(), "[main abc] done", false)
	}
	b.assistantText("Final.")

	text, stats := buildDigest(eventsOf(t, b), defaultDigestConfig())
	body := blockOf(text, "COMMITS:\n")
	if n := countItems(body); n != 20 {
		t.Errorf("commit items = %d, want 20 (limit)", n)
	}
	if stats.Commits != 25 {
		t.Errorf("stats.commits = %d, want the real count 25", stats.Commits)
	}
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if n := utf8.RuneCountInString(strings.TrimPrefix(line, "  - ")); n > 200 {
			t.Errorf("commit line has %d characters, limit is 200", n)
		}
	}
}

func TestDigestLimitErrors(t *testing.T) {
	b := newSession("sess-errors", fixtureCwd, runStart())
	b.userText("task")
	for i := 1; i <= 14; i++ {
		b.assistantToolUse("Bash", map[string]any{"command": fmt.Sprintf("run %d", i)})
		b.userToolResult(b.toolID(), fmt.Sprintf("Error: problem %02d %s", i, strings.Repeat("q", 300)), true)
	}
	b.assistantText("Final.")

	text, stats := buildDigest(eventsOf(t, b), defaultDigestConfig())
	if !strings.Contains(text, "ERRORS (14):") {
		t.Errorf("header must show the real count 14:\n%s", text)
	}
	body := blockOf(text, "ERRORS (14):\n")
	if n := countItems(body); n != 10 {
		t.Errorf("error items = %d, want 10 (limit)", n)
	}
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if !strings.HasPrefix(line, "  - ") {
			continue
		}
		first := strings.SplitN(strings.TrimPrefix(line, "  - "), " — ", 2)[0]
		if n := utf8.RuneCountInString(first); n > 200 {
			t.Errorf("error first line has %d characters, limit is 200", n)
		}
	}
	if stats.Errors != 14 {
		t.Errorf("stats.errors = %d, want 14", stats.Errors)
	}
}

func TestDigestErrorTailMaxThreeLines(t *testing.T) {
	b := newSession("sess-tail", fixtureCwd, runStart())
	b.userText("task")
	b.assistantToolUse("Bash", map[string]any{"command": "x"})
	b.userToolResult(b.toolID(), "Error: boom\nl1\nl2\nl3\nl4\nl5", true)
	b.assistantText("Final.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	if strings.Contains(text, "l1") || strings.Contains(text, "l2") {
		t.Errorf("tail must keep only the last 3 lines:\n%s", text)
	}
	for _, want := range []string{"l3", "l4", "l5"} {
		if !strings.Contains(text, want) {
			t.Errorf("tail must contain %q:\n%s", want, text)
		}
	}
}

func TestDigestLimitNotes(t *testing.T) {
	b := newSession("sess-manynotes", fixtureCwd, runStart())
	b.userText("task")
	for i := 1; i <= 20; i++ {
		b.assistantText(fmt.Sprintf("Note %02d: ", i) + strings.Repeat("é", 600))
	}
	b.assistantText("Final.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	body := blockOf(text, "AGENT NOTES:\n")
	if n := countItems(body); n != 15 {
		t.Errorf("note items = %d, want 15 (limit)", n)
	}
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if n := utf8.RuneCountInString(strings.TrimPrefix(line, "  - ")); n > 400 {
			t.Errorf("note has %d characters, limit is 400", n)
		}
	}
}

func TestDigestLimitPlanItems(t *testing.T) {
	b := newSession("sess-plan", fixtureCwd, runStart())
	b.userText("task")
	items := make([]map[string]any, 0, 40)
	for i := 1; i <= 40; i++ {
		items = append(items, map[string]any{
			"content": fmt.Sprintf("item %02d %s", i, strings.Repeat("p", 200)),
			"status":  "pending",
		})
	}
	b.assistantToolUse("TodoWrite", map[string]any{"todos": items})
	b.userToolResult(b.toolID(), "ok", false)
	b.assistantText("Final.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	body := blockOf(text, "PLAN AT START:\n")
	if n := countItems(body); n != 30 {
		t.Errorf("plan items = %d, want 30 (limit)", n)
	}
	for _, line := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		if n := utf8.RuneCountInString(strings.TrimPrefix(line, "  - ")); n > 120 {
			t.Errorf("plan item has %d characters, limit is 120", n)
		}
	}
}

func TestDigestFilesTopTenFolders(t *testing.T) {
	b := newSession("sess-folders", fixtureCwd, runStart())
	b.userText("task")
	for i := 1; i <= 14; i++ {
		for j := 0; j < i; j++ {
			b.assistantToolUse("Write", map[string]any{"file_path": fmt.Sprintf(`%s\dir%02d\f%02d.go`, fixtureCwd, i, j)})
			b.userToolResult(b.toolID(), "created", false)
		}
	}
	b.assistantText("Final.")

	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	line := blockOf(text, "FILES CHANGED (")
	if got := strings.Count(line, "dir"); got != 10 {
		t.Errorf("folders listed = %d, want 10:\n%s", got, line)
	}
	if !strings.Contains(line, "dir14 (14)") || strings.Contains(line, "dir01 ") {
		t.Errorf("the 10 biggest folders must be listed, the small ones not:\n%s", line)
	}
	if !strings.HasPrefix(line, "105): ") {
		t.Errorf("the count must be the real number of files (105):\n%s", line)
	}
}

func TestDigestCutsTaskAndFinalThenNotes(t *testing.T) {
	cfg := defaultDigestConfig()
	b := newSession("sess-big", fixtureCwd, runStart())
	b.userText("T" + strings.Repeat("é", 9000))
	for i := 1; i <= 15; i++ {
		b.assistantText(fmt.Sprintf("Note %02d: ", i) + strings.Repeat("é", 600))
	}
	b.assistantText("F" + strings.Repeat("ü", 9000))

	text, _ := buildDigest(eventsOf(t, b), cfg)
	if n := utf8.RuneCountInString(text); n == 0 || n > cfg.MaxChars {
		t.Fatalf("digest has %d characters, want 1..%d", n, cfg.MaxChars)
	}
	task := strings.TrimRight(blockOf(text, "TASK: "), "\n")
	if n := utf8.RuneCountInString(task); n > 3000 {
		t.Errorf("TASK has %d characters, want at most 3000", n)
	}
	final := strings.TrimRight(blockOf(text, "FINAL MESSAGE: "), "\n")
	if n := utf8.RuneCountInString(final); n > 3000 {
		t.Errorf("FINAL MESSAGE has %d characters, want at most 3000", n)
	}
	if !strings.HasPrefix(task, "T") || !strings.HasPrefix(final, "F") {
		t.Errorf("the cut must keep the start of TASK and FINAL MESSAGE")
	}
	// 15 notes of 400 characters plus two cut blocks of 3000 do not fit: notes go from the end.
	if notes := countItems(blockOf(text, "AGENT NOTES:\n")); notes >= 15 || notes == 0 {
		t.Errorf("notes = %d, want some but not all 15 (cut from the end)", notes)
	}
	if !strings.Contains(text, "Note 01:") || strings.Contains(text, "Note 15:") {
		t.Errorf("the first note must stay and the last note must be cut first")
	}
}

func TestDigestKeepsTaskWholeWhenItFits(t *testing.T) {
	b := newSession("sess-whole", fixtureCwd, runStart())
	taskText := "T" + strings.Repeat("é", 4000)
	b.userText(taskText)
	b.assistantText("Final.")
	text, _ := buildDigest(eventsOf(t, b), defaultDigestConfig())
	if !strings.Contains(text, "TASK: "+taskText+"\n") {
		t.Errorf("TASK must stay whole while the digest fits the limit")
	}
}

func TestDigestUsesMaxCharsFromConfig(t *testing.T) {
	cfg := digestConfig{RunMinToolCalls: 40, RunMinMinutes: 30, MaxChars: 2000}
	b := newSession("sess-small-limit", fixtureCwd, runStart())
	b.userText("T" + strings.Repeat("é", 5000))
	b.assistantText("F" + strings.Repeat("ü", 5000))
	text, _ := buildDigest(eventsOf(t, b), cfg)
	if n := utf8.RuneCountInString(text); n == 0 || n > cfg.MaxChars {
		t.Errorf("digest has %d characters, want 1..%d", n, cfg.MaxChars)
	}
}

func TestDigestStatsMatchDialogStats(t *testing.T) {
	events := eventsOf(t, buildRunNight())
	_, want := normalizeDialog(events)
	_, got := buildDigest(events, defaultDigestConfig())
	if got != want {
		t.Errorf("digest stats = %+v, want the stats of normalizeDialog %+v", got, want)
	}
	if got.ToolCalls != 300 || got.Commits != 3 || got.Errors != 5 || got.UserTurns != 1 {
		t.Errorf("run_night stats = %+v", got)
	}
}

func TestDigestRunNightBlocks(t *testing.T) {
	text, _ := buildDigest(eventsOf(t, buildRunNight()), defaultDigestConfig())
	for _, m := range []string{
		"TASK: implement tasks.md\n", "PLAN AT START:\n", "PLAN AT END:\n  - [x] ",
		"COMMITS:\n", "ERRORS (5):\n", "AGENT NOTES:\n", "FINAL MESSAGE: Done.", "STATS: tool_calls=300 duration=3h40m commits=3",
	} {
		if !strings.Contains(text, m) {
			t.Errorf("digest does not contain %q", m)
		}
	}
}

func TestDigestRunNightGolden(t *testing.T) {
	cfg := defaultDigestConfig()
	text, _ := buildDigest(eventsOf(t, buildRunNight()), cfg)
	if n := utf8.RuneCountInString(text); n == 0 || n > cfg.MaxChars {
		t.Fatalf("digest has %d characters, want 1..%d", n, cfg.MaxChars)
	}
	path := filepath.Join("testdata", "run_night.digest.golden")
	if *update {
		if err := writeFile(path, []byte(text)); err != nil {
			t.Fatalf("write golden: %v", err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden (run with -update to create it): %v", err)
	}
	if string(want) != text {
		t.Errorf("digest differs from %s (run with -update after a deliberate change):\n%s", path, text)
	}
}

// TestRunSegmentRedactsBeforeJoinAndCut checks that secrets in the raw run
// events do not survive the digest: a line-anchored env secret must not be
// joined into one line before redaction, and a token must not be cut in the
// middle before redaction (constitution II, research R17).
//
// @created-by T035
// @spec FR-016 FR-021
func TestRunSegmentRedactsBeforeJoinAndCut(t *testing.T) {
	const (
		envTail = "hunter2tail"
		envNote = "s3cr3tnote"
		ghBody  = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789"
	)
	b := newSession("sess-secret", fixtureCwd, runStart())
	b.userText("task")
	for i := 0; i < 5; i++ {
		b.assistantToolUse("Bash", map[string]any{"command": "true"})
		b.userToolResult(b.toolID(), "ok", false)
	}
	// Line-anchored secret in the tail of a failed result.
	b.assistantToolUse("Bash", map[string]any{"command": "make deploy"})
	b.userToolResult(b.toolID(), "Error: deploy failed\nline a\nDB_PASS"+"WORD="+envTail+"\nline c", true)
	// A token that crosses the 200-rune cut of the error first line.
	b.assistantToolUse("Read", map[string]any{"file_path": "x"})
	b.userToolResult(b.toolID(), "Error: "+strings.Repeat("w", 168)+" ghp_"+ghBody, true)
	// Line-anchored secret in a multi-line agent note.
	b.assistantText("I decided to change the key.\nexport API_TO" + "KEN=" + envNote + "\nnext")
	b.assistantText("Final.")

	cfg := digestConfig{RunMinToolCalls: 5, RunMinMinutes: 30, MaxChars: 12000}
	seg := segment{Seq: 1, Kind: kindDialog, Events: eventsOf(t, b)}
	g, ok, _, _ := buildSegment(seg, cfg, true)
	if !ok || g.Kind != kindRun {
		t.Fatalf("segment ok=%v kind=%q, want a run segment", ok, g.Kind)
	}
	for _, secret := range []string{envTail, envNote, ghBody[:10]} {
		if strings.Contains(g.Text, secret) {
			t.Errorf("stored text contains secret part %q:\n%s", secret, g.Text)
		}
	}
	if !strings.Contains(g.Text, "[REDACTED:env_secret]") {
		t.Errorf("stored text has no env_secret marker:\n%s", g.Text)
	}
	if g.Redactions != 3 {
		t.Errorf("redactions = %d, want 3 (two env secrets, one token):\n%s", g.Redactions, g.Text)
	}
}
