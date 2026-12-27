package claudecode

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseLineUserString(t *testing.T) {
	b := newSession("s1", fixtureCwd, fixtureStart()).userText("hello")
	ev, kind := parseLine(b.lines[0])
	if kind != LineOK {
		t.Fatalf("kind = %v, want LineOK", kind)
	}
	if ev.Type != "user" || ev.Role != "user" || ev.UUID != "u-0001" || ev.SessionID != "s1" {
		t.Errorf("envelope wrong: %+v", ev)
	}
	if ev.Cwd != fixtureCwd || ev.GitBranch != fixtureBranch || ev.Version != fixtureVersion {
		t.Errorf("meta wrong: %+v", ev)
	}
	if !ev.Timestamp.Equal(fixtureStart()) {
		t.Errorf("timestamp = %v, want %v", ev.Timestamp, fixtureStart())
	}
	if len(ev.Blocks) != 1 || ev.Blocks[0].Kind != "text" || ev.Blocks[0].Text != "hello" {
		t.Errorf("blocks = %+v", ev.Blocks)
	}
}

func TestParseLineAssistantBlocks(t *testing.T) {
	b := newSession("s1", fixtureCwd, fixtureStart())
	b.assistantText("hello")
	b.assistantThinking("hmm")
	b.assistantToolUse("Bash", map[string]any{"command": "ls"})
	toolID := b.toolID()

	ev, kind := parseLine(b.lines[0])
	if kind != LineOK || ev.Role != "assistant" || len(ev.Blocks) != 1 || ev.Blocks[0].Kind != "text" || ev.Blocks[0].Text != "hello" {
		t.Errorf("text: kind=%v ev=%+v", kind, ev)
	}
	ev, _ = parseLine(b.lines[1])
	if len(ev.Blocks) != 1 || ev.Blocks[0].Kind != "thinking" || ev.Blocks[0].Text != "hmm" {
		t.Errorf("thinking: %+v", ev.Blocks)
	}
	ev, _ = parseLine(b.lines[2])
	if len(ev.Blocks) != 1 {
		t.Fatalf("tool_use blocks = %+v", ev.Blocks)
	}
	blk := ev.Blocks[0]
	if blk.Kind != "tool_use" || blk.ToolName != "Bash" || blk.ToolUseID != toolID || blk.ToolInput["command"] != "ls" {
		t.Errorf("tool_use = %+v", blk)
	}
}

func TestParseLineToolResult(t *testing.T) {
	b := newSession("s1", fixtureCwd, fixtureStart())
	b.userToolResult("toolu_1", "boom", true)
	b.userToolResult("toolu_2", "fine", false)
	b.add(b.user([]map[string]any{{
		"type":        "tool_result",
		"tool_use_id": "toolu_3",
		"content":     []map[string]any{{"type": "text", "text": "a"}, {"type": "text", "text": "b"}},
	}}))

	ev, kind := parseLine(b.lines[0])
	if kind != LineOK || len(ev.Blocks) != 1 {
		t.Fatalf("kind=%v ev=%+v", kind, ev)
	}
	if blk := ev.Blocks[0]; blk.Kind != "tool_result" || blk.Text != "boom" || !blk.IsError || blk.ToolUseID != "toolu_1" {
		t.Errorf("error result = %+v", blk)
	}
	ev, _ = parseLine(b.lines[1])
	if ev.Blocks[0].IsError || ev.Blocks[0].Text != "fine" {
		t.Errorf("ok result = %+v", ev.Blocks[0])
	}
	ev, _ = parseLine(b.lines[2])
	if got := ev.Blocks[0].Text; !strings.Contains(got, "a") || !strings.Contains(got, "b") {
		t.Errorf("block-array result text = %q", got)
	}
}

func TestParseLineFlags(t *testing.T) {
	b := newSession("s1", fixtureCwd, fixtureStart())
	b.metaLine("caveat").sidechainLine("sub").compactSummary("sum")
	ev, _ := parseLine(b.lines[0])
	if !ev.IsMeta || ev.IsSidechain || ev.IsCompactSummary {
		t.Errorf("meta flags = %+v", ev)
	}
	ev, _ = parseLine(b.lines[1])
	if !ev.IsSidechain || ev.IsMeta {
		t.Errorf("sidechain flags = %+v", ev)
	}
	ev, _ = parseLine(b.lines[2])
	if !ev.IsCompactSummary {
		t.Errorf("compact flag = %+v", ev)
	}
}

func TestParseLineIgnoredTypes(t *testing.T) {
	types := []string{
		"system", "summary", "file-history-snapshot", "queue-operation", "progress", "attachment",
		// Service lines of Claude Code 2.1: metadata, never conversation text.
		"api-request", "api-request-blob", "api-request-shape", "cost-state", "ai-title",
		"last-prompt", "mode", "permission-mode", "atis-latch", "session-owner", "tools-used",
		"file-history-delta", "pr-link",
	}
	for _, typ := range types {
		if !ignoredTypes[typ] {
			t.Errorf("ignoredTypes misses %q", typ)
		}
		_, kind := parseLine([]byte(`{"type":"` + typ + `","uuid":"x"}`))
		if kind != LineIgnored {
			t.Errorf("%s: kind = %v, want LineIgnored", typ, kind)
		}
	}
}

// TestParseLineRequestBlobWithMessage checks that an api-request-blob line is
// ignored although it has a message field: it is a copy of the API request, and
// the conversation comes from the user and assistant lines only.
func TestParseLineRequestBlobWithMessage(t *testing.T) {
	line := `{"type":"api-request-blob","hash":"h1","sessionId":"s1",` +
		`"message":{"role":"user","content":[{"type":"text","text":"hello"}]}}`
	if _, kind := parseLine([]byte(line)); kind != LineIgnored {
		t.Errorf("kind = %v, want LineIgnored", kind)
	}
}

func TestParseLineUnrecognized(t *testing.T) {
	for _, in := range []string{`{"type":"brand-new"}`, `{"uuid":"x"}`, `{"type":""}`, `{"type":5}`, `{}`} {
		_, kind := parseLine([]byte(in))
		if kind != LineUnrecognized {
			t.Errorf("%s: kind = %v, want LineUnrecognized", in, kind)
		}
	}
}

func TestParseLineErrors(t *testing.T) {
	for _, in := range []string{
		``, `not json`, `{"type":"user",`, `[1,2]`, `"str"`, `null`,
		`{"type":"user","message":"oops"}`,
		`{"type":"assistant","message":{"role":"assistant","content":42}}`,
		`{"type":"user","message":{"role":"user","content":[1,2]}}`,
	} {
		_, kind := parseLine([]byte(in))
		if kind != LineParseError {
			t.Errorf("%q: kind = %v, want LineParseError", in, kind)
		}
	}
}

func TestParseLineMissingFields(t *testing.T) {
	ev, kind := parseLine([]byte(`{"type":"user"}`))
	if kind != LineOK {
		t.Fatalf("kind = %v", kind)
	}
	if ev.UUID != "" || !ev.Timestamp.IsZero() || len(ev.Blocks) != 0 || ev.IsMeta {
		t.Errorf("not zero: %+v", ev)
	}
	ev, kind = parseLine([]byte(`{"type":"assistant","timestamp":"garbage","message":{"content":[{"type":"tool_use"},{"type":"mystery"}]}}`))
	if kind != LineOK || !ev.Timestamp.IsZero() {
		t.Errorf("kind=%v ts=%v", kind, ev.Timestamp)
	}
	if len(ev.Blocks) < 1 || ev.Blocks[0].ToolName != "" || ev.Blocks[0].ToolInput != nil {
		t.Errorf("blocks = %+v", ev.Blocks)
	}
}

func TestParseLineWrongFieldTypes(t *testing.T) {
	if _, kind := parseLine([]byte(`{"type":"system","uuid":42,"isMeta":"yes"}`)); kind != LineIgnored {
		t.Errorf("system line: kind = %v, want LineIgnored", kind)
	}
	ev, kind := parseLine([]byte(`{"type":"user","uuid":7,"timestamp":1,"isMeta":"no","cwd":["x"],` +
		`"message":{"role":5,"content":[{"type":"text","text":3},{"type":"tool_result","is_error":"x","tool_use_id":1}]}}`))
	if kind != LineOK {
		t.Fatalf("user line: kind = %v, want LineOK", kind)
	}
	if ev.UUID != "" || ev.IsMeta || ev.Cwd != "" || ev.Role != "" || len(ev.Blocks) != 2 || ev.Blocks[1].IsError {
		t.Errorf("wrong types not zeroed: %+v", ev)
	}
}

func TestParseLineNoEventOnError(t *testing.T) {
	ev, kind := parseLine([]byte(`{"type":"user","message":"SECRET-TOKEN"}`))
	if kind != LineParseError {
		t.Fatalf("kind = %v", kind)
	}
	if len(ev.Blocks) != 0 {
		t.Errorf("blocks on error: %+v", ev.Blocks)
	}
}

func TestParseLineFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "*.jsonl"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	counts := map[LineKind]int{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range bytes.Split(data, []byte("\n")) {
			if len(bytes.TrimSpace(l)) == 0 {
				continue
			}
			_, kind := parseLine(bytes.TrimRight(l, "\r"))
			counts[kind]++
		}
	}
	if counts[LineOK] == 0 || counts[LineIgnored] == 0 || counts[LineParseError] == 0 {
		t.Errorf("fixture kinds = %v", counts)
	}
}

func TestParseLineCRLFTolerated(t *testing.T) {
	b := newSession("s1", fixtureCwd, fixtureStart()).userText("x")
	_, kind := parseLine(append(append([]byte(nil), b.lines[0]...), '\r'))
	if kind != LineOK {
		t.Errorf("kind = %v", kind)
	}
}

func FuzzParseLine(f *testing.F) {
	files, _ := filepath.Glob(filepath.Join("testdata", "*.jsonl"))
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		n := 0
		for _, l := range bytes.Split(data, []byte("\n")) {
			f.Add(bytes.TrimRight(l, "\r"))
			if n++; n >= 40 {
				break
			}
		}
	}
	f.Add([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","content":[{"type":"text","text":"x"}]}]}}`))
	f.Fuzz(func(t *testing.T, line []byte) {
		ev, kind := parseLine(line)
		if kind != LineOK && len(ev.Blocks) != 0 {
			t.Errorf("blocks set for kind %v", kind)
		}
	})
}

// @created-by T046
func TestParseLineMessageOfWrongType(t *testing.T) {
	cases := []struct {
		name string
		line string
		want LineKind
	}{
		{"user line", `{"type":"user","message":"oops"}`, LineParseError},
		{"assistant line", `{"type":"assistant","message":[1]}`, LineParseError},
		{"ignored line", `{"type":"progress","message":"oops"}`, LineIgnored},
		{"unknown line", `{"type":"brand-new","message":"oops"}`, LineUnrecognized},
		{"no type", `{"message":"oops"}`, LineUnrecognized},
		{"null message", `{"type":"user","message":null}`, LineOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, kind := parseLine([]byte(tc.line)); kind != tc.want {
				t.Errorf("kind = %v, want %v", kind, tc.want)
			}
		})
	}
}

// @created-by T046
func TestResultTextShapes(t *testing.T) {
	cases := []struct {
		name    string
		content any
		want    string
	}{
		{"absent", nil, ""},
		{"string", "out", "out"},
		{"text items", []any{map[string]any{"type": "text", "text": "a"}, nil, map[string]any{"type": "image"}, map[string]any{"type": "text", "text": "b"}}, "a\nb"},
		{"item of another type", []any{map[string]any{"type": "text", "text": "a"}, 5.0}, ""},
		{"number", 5.0, ""},
		{"object", map[string]any{"type": "text"}, ""},
	}
	for _, tc := range cases {
		if got := resultText(tc.content); got != tc.want {
			t.Errorf("%s: resultText = %q, want %q", tc.name, got, tc.want)
		}
	}
}
