package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	testStart  = time.Date(2027, 1, 6, 0, 0, 0, 0, time.UTC)
	testMiddle = time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)
	testEnd    = time.Date(2027, 2, 3, 0, 0, 0, 0, time.UTC)
	testBefore = testMiddle.Add(-48 * time.Hour)
	testAfter  = testMiddle.Add(48 * time.Hour)
)

type obj = map[string]any

// writeSession is the shared helper that writes a session file. A string line is written
// as it is; any other line is written as JSON. modified is the change time of the file.
func writeSession(t *testing.T, root, name string, modified time.Time, lines ...any) {
	t.Helper()
	var b strings.Builder
	for _, line := range lines {
		text, ok := line.(string)
		if !ok {
			data, err := json.Marshal(line)
			if err != nil {
				t.Fatal(err)
			}
			text = string(data)
		}
		b.WriteString(text + "\n")
	}
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

func message(kind string, at time.Time, content ...any) obj {
	return obj{"type": kind, "timestamp": at.Format(time.RFC3339Nano), "message": obj{"content": content}}
}

func use(id, tool string) obj {
	return obj{"type": "tool_use", "id": id, "name": tool, "input": obj{}}
}

func mcp(id, tool string) obj { return use(id, toolPrefix+tool) }

func answer(id string, content any) obj {
	return obj{"type": "tool_result", "tool_use_id": id, "content": content}
}

func textList(texts ...string) []any {
	var list []any
	for _, text := range texts {
		list = append(list, obj{"type": "text", "text": text})
	}
	return list
}

func testScan(t *testing.T, root string, maxLine int) scanResult {
	t.Helper()
	result, err := scan(scanOptions{
		root:    root,
		periods: [periodCount]span{{testStart, testMiddle}, {testMiddle, testEnd}},
		maxLine: maxLine,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func wantCalls(t *testing.T, got, want []callRecord) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("calls:\n got %+v\nwant %+v", got, want)
	}
}

func TestScanCalls(t *testing.T) {
	root := t.TempDir()
	blob := message("assistant", testBefore, mcp("blob", "search"))
	blob["type"] = "api-request-blob"
	delete(blob, "timestamp")
	failed := answer("c3", "boom")
	failed["is_error"] = true

	writeSession(t, root, "proj/main.jsonl", testAfter,
		blob,
		message("assistant", testBefore, use("b1", "Read")),
		message("assistant", testBefore, mcp("c1", "search")),
		// The same ID again counts once.
		message("assistant", testBefore, mcp("c1", "search")),
		message("user", testBefore, answer("c1", `{"count":2,"cards":[{"id":7},{"id":9}]}`)),
		message("assistant", testBefore,
			mcp("c2", "find_similar_features"), mcp("c3", "get_card"), mcp("c4", "get_decisions")),
		message("user", testBefore,
			answer("c2", textList("note", `{"groups":[{"cards":[{"id":1}]},{"cards":[{"id":2}]}]}`)),
			failed,
			answer("c4", textList(`{"project":"alpha","items":[]}`))),
		// The answer comes after the middle and stays with its call.
		message("assistant", testBefore, mcp("c5", "search_context")),
		message("user", testAfter, answer("c5", "not JSON")),
		message("assistant", testAfter, mcp("c6", "search")),
		message("user", testAfter, answer("c6", `{"cards":[]}`)),
		// JSON with spaces.
		`{ "type" : "assistant" , "timestamp" : "2027-01-22T00:00:00.5Z" , "message" : { "content" : [ `+
			`{ "type" : "tool_use" , "id" : "c7" , "name" : "mcp__memortex__record_note" } ] } }`,
		message("assistant", testEnd, mcp("late", "search")),
	)

	result := testScan(t, root, 0)
	if len(result.sessions) != 1 || result.skippedLines != 0 || result.skippedFiles != 0 {
		t.Fatalf("result: %+v", result)
	}
	s := result.sessions[0]
	if s.subagent || !s.periods[0].active || !s.periods[1].active {
		t.Errorf("session: %+v", s)
	}
	if s.periods[0].toolCalls != 6 || s.periods[1].toolCalls != 2 {
		t.Errorf("tool calls: %d, %d", s.periods[0].toolCalls, s.periods[1].toolCalls)
	}
	wantCalls(t, s.periods[0].calls, []callRecord{
		{tool: "search", position: 2, read: true, answered: true, cardIDs: []int64{7, 9}},
		{tool: "find_similar_features", position: 3, read: true, answered: true, cardIDs: []int64{1, 2}},
		{tool: "get_card", position: 4, read: true, answered: true, failed: true},
		{tool: "get_decisions", position: 5, read: true, answered: true, project: "alpha"},
		{tool: "search_context", position: 6, read: true, answered: true, unreadable: true},
	})
	wantCalls(t, s.periods[1].calls, []callRecord{
		{tool: "search", position: 1, read: true, answered: true},
		{tool: "record_note", position: 2},
	})
}

func TestScanFiles(t *testing.T) {
	root := t.TempDir()
	call := message("assistant", testBefore, mcp("c1", "recent"))
	writeSession(t, root, "proj/id.jsonl", testAfter, message("assistant", testBefore))
	writeSession(t, root, "proj/id/subagents/workflows/agent-1.jsonl", testAfter, call)
	writeSession(t, root, "proj/old.jsonl", testStart.Add(-time.Hour), call, "{broken")
	writeSession(t, root, "proj/quiet.jsonl", testAfter, message("user", testBefore))
	writeSession(t, root, "proj/notes.txt", testAfter, call)

	result := testScan(t, root, 0)
	if len(result.sessions) != 2 || result.skippedLines != 0 || result.skippedFiles != 0 {
		t.Fatalf("result: %+v", result)
	}
	// Walk order: the folder "id" comes before the file "id.jsonl".
	var subagents, calls []int
	for _, s := range result.sessions {
		n := 0
		if s.subagent {
			n = 1
		}
		subagents = append(subagents, n)
		calls = append(calls, len(s.periods[0].calls))
	}
	if !reflect.DeepEqual(subagents, []int{1, 0}) {
		t.Errorf("subagents: %v", subagents)
	}
	if !reflect.DeepEqual(calls, []int{1, 0}) {
		t.Errorf("calls: %v", calls)
	}
}

func TestScanBadLines(t *testing.T) {
	const limit = 4096
	root := t.TempDir()
	long := message("assistant", testBefore, mcp("long", "search"),
		obj{"type": "text", "text": strings.Repeat("x", 200<<10)})
	writeSession(t, root, "proj/id.jsonl", testAfter,
		`{"type":"assistant","timestamp":`,
		`{"type":"assistant",}`,
		long,
		"",
		message("assistant", testBefore, mcp("c1", "recent")),
	)

	result := testScan(t, root, limit)
	if len(result.sessions) != 1 || result.skippedLines != 3 {
		t.Fatalf("result: %+v", result)
	}
	wantCalls(t, result.sessions[0].periods[0].calls, []callRecord{{tool: "recent", position: 1, read: true}})
}

func TestScanSkippedFile(t *testing.T) {
	dir := t.TempDir()
	writeSession(t, dir, "proj/good.jsonl", testAfter, message("assistant", testBefore, mcp("c1", "recent")))
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }() // read-only handle

	periods := [periodCount]span{{testStart, testMiddle}, {testMiddle, testEnd}}
	result := readFiles(root, []string{"proj/missing.jsonl", "proj/good.jsonl"},
		scanOptions{periods: periods})
	if len(result.sessions) != 1 || result.skippedFiles != 1 || result.skippedLines != 0 {
		t.Fatalf("result: %+v", result)
	}
	wantCalls(t, result.sessions[0].periods[0].calls, []callRecord{{tool: "recent", position: 1, read: true}})

	var out bytes.Buffer
	if err := write(&out, periods, result, testEnd); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Skipped files: 1\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestScanBadContentList(t *testing.T) {
	root := t.TempDir()
	// A block with an object as its text makes the whole list fail to decode.
	bad := obj{"type": "text", "text": obj{}}
	noContent := message("assistant", testBefore)
	noContent["message"] = obj{}
	nullContent := message("assistant", testBefore)
	nullContent["message"] = obj{"content": nil}
	stringContent := func(kind, text string) obj {
		line := message(kind, testBefore)
		line["message"] = obj{"content": text}
		return line
	}
	writeSession(t, root, "proj/id.jsonl", testAfter,
		message("assistant", testAfter, mcp("lost", "search"), bad),
		stringContent("assistant", "text"),
		noContent,
		nullContent,
		message("assistant", testBefore, mcp("c1", "search")),
		// The bytes "assistant" make the reader decode this user line.
		stringContent("user", "assistant"),
		message("user", testBefore, answer("c1", `{"cards":[{"id":1}]}`), bad),
		message("user", testBefore, answer("c1", []any{bad})),
	)

	result := testScan(t, root, 0)
	if len(result.sessions) != 1 || result.skippedLines != 2 {
		t.Fatalf("result: %+v", result)
	}
	s := result.sessions[0]
	if s.periods[1].active || s.periods[1].toolCalls != 0 {
		t.Errorf("the bad line counts in its period: %+v", s.periods[1])
	}
	wantCalls(t, s.periods[0].calls, []callRecord{
		{tool: "search", position: 1, read: true, answered: true, unreadable: true},
	})
}

func TestScanNoRoot(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "secret-project")
	_, err := scan(scanOptions{root: missing})
	if !errors.Is(err, errScan) || strings.Contains(err.Error(), "secret-project") {
		t.Fatalf("error: %v", err)
	}
}

// marker is planted in every text of the files and arguments that must not be printed.
const marker = "SECRET"

// report runs the command and returns the exit code and both outputs. It fails the test
// when an output holds the marker.
func report(t *testing.T, now time.Time, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut, now)
	if text := out.String() + errOut.String(); strings.Contains(text, marker) {
		t.Errorf("output holds private text for %q:\n%s", args, text)
	}
	return code, out.String(), errOut.String()
}

var columnGap = regexp.MustCompile(`\s{2,}`)

// wantRows checks the two columns of the rows with the given labels.
func wantRows(t *testing.T, output string, want map[string][periodCount]string) {
	t.Helper()
	got := map[string][periodCount]string{}
	for _, line := range strings.Split(output, "\n") {
		if parts := columnGap.Split(strings.TrimSpace(line), -1); len(parts) == periodCount+1 {
			got[parts[0]] = [periodCount]string{parts[1], parts[2]}
		}
	}
	for label, values := range want {
		if got[label] != values {
			t.Errorf("row %q: got %q, want %q\n%s", label, got[label], values, output)
		}
	}
}

// query is a memortex call with a query that must not be printed.
func query(id, tool string) obj {
	call := mcp(id, tool)
	call["input"] = obj{"query": marker + " query"}
	return call
}

func cards(ids ...int) string {
	list := []obj{}
	for _, id := range ids {
		list = append(list, obj{"id": id, "title": marker + " title"})
	}
	data, _ := json.Marshal(obj{"count": len(list), "cards": list})
	return string(data)
}

func decisions(project string) string {
	data, _ := json.Marshal(obj{"project": marker + project, "items": []obj{{"title": marker + " decision"}}})
	return string(data)
}

// writeReportSessions writes three main sessions and two subagents before testMiddle,
// and two main sessions after it.
func writeReportSessions(t *testing.T, root string) {
	t.Helper()
	at, later := testBefore, testAfter
	failed := answer("s3", marker+" error")
	failed["is_error"] = true
	dir := marker + "-project/"

	writeSession(t, root, dir+"m1.jsonl", later,
		message("assistant", at, use("b1", "Read"),
			query("s1", "search"), query("s2", "search_context"),
			query("d1", "get_decisions"), query("d2", "get_decisions"),
			query("f1", "find_similar_features"), query("s3", "search"), query("s4", "search"),
			query("x1", "Bad-"+marker+"-tool"), query("n1", "record_note")),
		message("user", at,
			// The same ID twice in one answer is not a repeat.
			answer("s1", cards(1, 2, 2)), answer("s2", textList(cards(2, 3))),
			answer("d1", decisions("one")), answer("d2", decisions("one")),
			answer("f1", `{"groups":[]}`), failed, answer("s4", marker+" not JSON")),
		// A card of the first period is not a repeat in the second period.
		message("assistant", later, query("s5", "search")),
		message("user", later, answer("s5", cards(1))),
	)
	writeSession(t, root, dir+"m2.jsonl", later, message("assistant", at))
	writeSession(t, root, dir+"m3.jsonl", later,
		message("assistant", at, use("b1", "Bash"), use("b2", "Bash"), use("b3", "Bash"),
			query("r1", "recent"),
			query("d1", "get_decisions"), query("d2", "get_decisions"), query("d3", "get_decisions")),
		message("user", at, answer("d1", decisions("one")), answer("d2", decisions("two")),
			answer("d3", marker+" not JSON")),
	)
	writeSession(t, root, dir+"m1/subagents/agent-1.jsonl", later,
		message("assistant", at,
			query("d1", "get_decisions"), query("d2", "get_decisions"), query("s1", "search")),
		// The card of another session is not a repeat.
		message("user", at, answer("d1", decisions("one")), answer("d2", decisions("one")),
			answer("s1", cards(1))),
	)
	writeSession(t, root, dir+"m1/subagents/agent-2.jsonl", later,
		message("assistant", at, query("n1", "record_note")))
	writeSession(t, root, dir+"m4.jsonl", later,
		message("assistant", later, use("b1", "Read"), query("s1", "search")),
		message("user", later, answer("s1", cards(9))),
		"{"+marker,
	)
}

func TestReport(t *testing.T) {
	root := filepath.Join(t.TempDir(), marker+"-root")
	writeReportSessions(t, root)

	code, out, errOut := report(t, testEnd, "-date", "2027-01-20", "-root", root)
	if code != 0 || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	wantRows(t, out, map[string][periodCount]string{
		"period":                                  {"before", "after"},
		"days":                                    {"2027-01-06 to 2027-01-19", "2027-01-20 to 2027-02-02"},
		"main sessions":                           {"3", "2"},
		"main sessions with a read call":          {"2 (66.7%)", "2 (100.0%)"},
		"subagent sessions":                       {"2", "0"},
		"subagent sessions with a read call":      {"1 (50.0%)", "0 (n/a)"},
		"all sessions":                            {"5", "2"},
		"all sessions with a read call":           {"3 (60.0%)", "2 (100.0%)"},
		"median position of the first read call":  {"2", "1.5"},
		"find_similar_features":                   {"1 (0 failed)", "0 (0 failed)"},
		"get_decisions":                           {"7 (0 failed)", "0 (0 failed)"},
		"other":                                   {"1 (0 failed)", "0 (0 failed)"},
		"recent":                                  {"1 (0 failed)", "0 (0 failed)"},
		"record_note":                             {"2 (0 failed)", "0 (0 failed)"},
		"search":                                  {"4 (1 failed)", "2 (0 failed)"},
		"search_context":                          {"1 (0 failed)", "0 (0 failed)"},
		"main sessions, share of main sessions":   {"1 (33.3%)", "0 (0.0%)"},
		"all sessions, share of all sessions":     {"2 (40.0%)", "0 (0.0%)"},
		"cards in readable search answers":        {"6", "2"},
		"repeated cards":                          {"1 (16.7%)", "0 (0.0%)"},
		"readable search answers":                 {"4", "2"},
		"empty search answers":                    {"1", "0"},
		"unreadable search and decisions answers": {"2", "0"},
	})
	var last int
	for _, name := range []string{"find_similar_features", "get_decisions", "other", "recent", "record_note", "search", "search_context"} {
		i := strings.Index(out, "\n  "+name+" ")
		if i <= last {
			t.Errorf("tool %s is out of order:\n%s", name, out)
		}
		last = i
	}
	for _, text := range []string{
		"Skipped lines: 1\n", "Skipped files: 0\n",
		"Claude Desktop", "Codex", "CLAUDE.md", "compaction",
	} {
		if !strings.Contains(out, text) {
			t.Errorf("no %q in:\n%s", text, out)
		}
	}
	if strings.Contains(out, "Warning") {
		t.Errorf("warning for a complete period:\n%s", out)
	}
}

func TestReportEmpty(t *testing.T) {
	code, out, errOut := report(t, testEnd, "-date=2027-01-20", "-days=7", "-root", t.TempDir())
	if code != 0 || errOut != "" {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	both := func(v string) [periodCount]string { return [periodCount]string{v, v} }
	wantRows(t, out, map[string][periodCount]string{
		"days":                                   {"2027-01-13 to 2027-01-19", "2027-01-20 to 2027-01-26"},
		"main sessions":                          both("0"),
		"main sessions with a read call":         both("0 (n/a)"),
		"all sessions with a read call":          both("0 (n/a)"),
		"median position of the first read call": both("n/a"),
		"main sessions, share of main sessions":  both("0 (n/a)"),
		"all sessions, share of all sessions":    both("0 (n/a)"),
		"repeated cards":                         both("0 (n/a)"),
	})
}

func TestReportIncompletePeriod(t *testing.T) {
	root := t.TempDir()
	for name, c := range map[string]struct {
		now  time.Time
		want bool
	}{
		"running":  {testAfter, true},
		"future":   {testStart, true},
		"one left": {testEnd.Add(-time.Second), true},
		"complete": {testEnd, false},
	} {
		code, out, _ := report(t, c.now, "-date", "2027-01-20", "-root", root)
		got := strings.Contains(out, "Warning: the second period is not complete")
		if code != 0 || got != c.want {
			t.Errorf("%s: code %d, warning %v", name, code, got)
		}
	}
}

func TestReportDefaultRoot(t *testing.T) {
	home := filepath.Join(t.TempDir(), marker+"-home")
	writeSession(t, home, ".claude/projects/p/id.jsonl", testAfter, message("assistant", testBefore))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	code, out, _ := report(t, testEnd, "-date", "2027-01-20")
	if code != 0 {
		t.Fatalf("code %d", code)
	}
	wantRows(t, out, map[string][periodCount]string{"main sessions": {"1", "0"}})

	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	if code, _, errOut := report(t, testEnd, "-date", "2027-01-20"); code != 1 || errOut == "" {
		t.Errorf("no home: code %d, stderr %q", code, errOut)
	}
	if code, _, _ := report(t, testEnd, "-date", "2027-01-20", "-root", t.TempDir()); code != 0 {
		t.Errorf("root without home: code %d", code)
	}
}

func TestReportBadArguments(t *testing.T) {
	root := t.TempDir()
	date := []string{"-date", "2027-01-20", "-root", root}
	with := func(args ...string) []string { return append(append([]string{}, date...), args...) }
	for name, c := range map[string]struct {
		args []string
		code int
	}{
		"no date":       {[]string{"-root", root}, 2},
		"bad date":      {[]string{"-date", marker, "-root", root}, 2},
		"text days":     {with("-days", marker), 2},
		"zero days":     {with("-days", "0"), 2},
		"negative days": {with("-days", "-1"), 2},
		"too many days": {with("-days", "3651"), 2},
		"extra":         {with(marker), 2},
		"unknown flag":  {with("-" + marker), 2},
		"bad syntax":    {with("---" + marker), 2},
		"no value":      {with("-days"), 2},
		"bad root":      {[]string{"-date", "2027-01-20", "-root", filepath.Join(root, marker)}, 1},
	} {
		code, out, errOut := report(t, testEnd, c.args...)
		if code != c.code || out != "" || errOut == "" {
			t.Errorf("%s: code %d, stdout %q, stderr %q", name, code, out, errOut)
		}
		if c.code == 2 && !strings.Contains(errOut, "Usage:") {
			t.Errorf("%s: no usage in %q", name, errOut)
		}
	}
	if code, out, _ := report(t, testEnd, "-h"); code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("-h: code %d, stdout %q", code, out)
	}
	if code, _, _ := report(t, testEnd, with("-days", "3650")...); code != 0 {
		t.Errorf("most days: code %d", code)
	}
}
