package codex

import (
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// @created-by T033
// @spec FR-015a

// segTexts returns the texts of the segment views.
func segTexts(v []segView) []string {
	out := make([]string, len(v))
	for i, g := range v {
		out[i] = g.Text
	}
	return out
}

// itemTwin builds the item stream session that has the same content as
// legacyRollout: the same messages, commands, plan and file changes.
func itemTwin(id, cwd string) *rollout {
	uri := cwdURI(cwd)
	r := newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(
		userItem("Fix the typo in the readme."),
		agentItem("commentary", "I will open the file."),
		commandItem(shell("Get-Content README.md"), uri, 0, "Hello world"),
		planUpdate([]planStep{{"Fix the typo", "in_progress"}, {"Run the tests", "pending"}}),
		fileChangeItem(map[string]fileChange{cwd + `\README.md`: {Type: "update", Content: "-Hello\n+Hello"}}, "completed", ""),
		commandItem(shell("go test ./..."), uri, 1, "FAIL"),
		fileChangeItem(map[string]fileChange{cwd + `\old.txt`: {Type: "delete"}}, "failed", "cannot delete"),
		agentItem("final_answer", "The typo is fixed."),
	)
	return r
}

// The legacy stream gives the same segment text as the item stream (US5, FR-015a).
func TestLegacyStreamTextEqualsItemStream(t *testing.T) {
	legacy := oneShot(t, uuid(10), legacyRollout(uuid(10), fixtureCwd).all(), fixtureStart)
	twin := oneShot(t, uuid(10), itemTwin(uuid(10), fixtureCwd).all(), fixtureStart)
	if len(legacy) == 0 {
		t.Fatal("the legacy session made no segments")
	}
	if got, want := segTexts(legacy), segTexts(twin); !slices.Equal(got, want) {
		t.Errorf("legacy text differs from the item stream text:\n got %q\nwant %q", got, want)
	}
	text := strings.Join(segTexts(legacy), "\n")
	for _, want := range []string{
		"USER: Fix the typo in the readme.", "ASSISTANT: I will open the file.",
		"[Bash: Get-Content README.md]", "[Edit README.md]", "[Delete: old.txt]",
		"TOOL ERROR: FAIL", "TOOL ERROR: cannot delete", "ASSISTANT: The typo is fixed.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("legacy text has no %q:\n%s", want, text)
		}
	}
	for _, body := range []string{"-Hello", "+Hello"} {
		if strings.Contains(text, body) {
			t.Errorf("legacy text holds file content %q", body)
		}
	}
}

// legacyHarness feeds a session_meta line and then entries to one parser and
// returns the events of the last entry.
func legacyHarness(t *testing.T, seed claudecode.ParserSeed, entries ...entry) []claudecode.Event {
	t.Helper()
	r := newRollout(fixtureStart)
	r.add(sessionMeta(uuid(1), fixtureCwd, fixtureOrig, fixtureSource, fixtureVersion, []string{fixtureCwd}))
	r.add(entries...)
	p := newParser(seed)
	var off int64
	var events []claudecode.Event
	for _, l := range r.lines {
		events, _ = p.Parse(l, off)
		off += int64(len(l)) + 1
	}
	return events
}

// The legacy messages give events of the same shape as the item messages.
func TestLegacyMessageEvents(t *testing.T) {
	ev := legacyHarness(t, claudecode.ParserSeed{}, userMessageEvent("Hello there."))
	requireEvents(t, ev, 1)
	if ev[0].Role != "user" || ev[0].Blocks[0].Kind != "text" || ev[0].Blocks[0].Text != "Hello there." {
		t.Errorf("user_message event = %+v", ev[0])
	}
	ev = legacyHarness(t, claudecode.ParserSeed{}, agentMessageEvent("Hi."))
	requireEvents(t, ev, 1)
	if ev[0].Role != "assistant" || ev[0].Blocks[0].Text != "Hi." {
		t.Errorf("agent_message event = %+v", ev[0])
	}
	for _, text := range []string{"<environment_context>x</environment_context>", "# AGENTS.md instructions for x", ""} {
		if ev := legacyHarness(t, claudecode.ParserSeed{}, userMessageEvent(text)); len(ev) != 0 {
			t.Errorf("user_message %q gave events: %+v", text, ev)
		}
	}
	if ev := legacyHarness(t, claudecode.ParserSeed{}, agentMessageEvent("")); len(ev) != 0 {
		t.Errorf("empty agent_message gave events: %+v", ev)
	}
}

// The legacy command takes the output from stdout and stderr when there is no
// aggregated_output, and an unusual command gives the joined argv.
func TestLegacyExecCommandOutputFallback(t *testing.T) {
	e := entry{"event_msg", map[string]any{
		"type": "exec_command_end", "command": []string{"git", "status"}, "exit_code": 2,
		"stdout": "out line", "stderr": "err line",
	}}
	ev := legacyHarness(t, claudecode.ParserSeed{}, e)
	requireEvents(t, ev, 2)
	if got := inputString(ev[0].Blocks[0], "command"); got != "git status" {
		t.Errorf("command = %q, want %q", got, "git status")
	}
	res := ev[1].Blocks[0]
	if res.Kind != "tool_result" || !res.IsError || res.ToolUseID != ev[0].Blocks[0].ToolUseID {
		t.Errorf("result = %+v", res)
	}
	if !strings.Contains(res.Text, "out line") || !strings.Contains(res.Text, "err line") {
		t.Errorf("result text = %q, want stdout and stderr", res.Text)
	}
}

// A patch_apply_end never carries a file body into an event.
func TestLegacyPatchHasNoFileBody(t *testing.T) {
	e := patchApplyEnd(map[string]fileChange{
		fixtureCwd + `\a.txt`: {Type: "add", Content: markerContent},
		fixtureCwd + `\b.txt`: {Type: "update", Content: markerDiff},
	}, true, "")
	ev := legacyHarness(t, claudecode.ParserSeed{}, e)
	requireEvents(t, ev, 2)
	assertNoFileBody(t, ev)
}

// With a failed patch the result links to the first call.
func TestLegacyPatchFailedAddsError(t *testing.T) {
	e := patchApplyEnd(map[string]fileChange{fixtureCwd + `\a.txt`: {Type: "update"}}, false, "no space")
	ev := legacyHarness(t, claudecode.ParserSeed{}, e)
	requireEvents(t, ev, 2)
	res := ev[1].Blocks[0]
	if res.Kind != "tool_result" || !res.IsError || res.Text != "no space" || res.ToolUseID != ev[0].Blocks[0].ToolUseID {
		t.Errorf("result = %+v", res)
	}
}

// count counts the occurrences of s in all segment texts.
func count(v []segView, s string) int {
	return strings.Count(strings.Join(segTexts(v), "\n"), s)
}

// A file that has an item_completed line and later legacy message events
// counts each message once (FR-015a).
func TestLegacyMessagesAfterItemStreamCountOnce(t *testing.T) {
	r := newRollout(fixtureStart)
	header(r, uuid(11), fixtureCwd)
	r.add(
		userItem("Question one."),
		agentItem("final_answer", "Answer one."),
		userMessageEvent("Question one."),
		agentMessageEvent("Answer one."),
	)
	v := oneShot(t, uuid(11), r.all(), fixtureStart)
	if n := count(v, "USER: Question one."); n != 1 {
		t.Errorf("user message counted %d times, want 1", n)
	}
	if n := count(v, "ASSISTANT: Answer one."); n != 1 {
		t.Errorf("agent message counted %d times, want 1", n)
	}
}

// The legacy events come in a later pass: the stored item_stream flag still
// stops the double count (research R3).
func TestLegacyMessagesInLaterPassCountOnce(t *testing.T) {
	id := uuid(12)
	r := newRollout(fixtureStart)
	header(r, id, fixtureCwd)
	r.add(userItem("Question one."), agentItem("final_answer", "Answer one."))
	first := r.count()
	r.add(userMessageEvent("Question one."), agentMessageEvent("Answer one."))
	full := r.all()
	part := r.bytes(first)

	e := newE2EEnv(t, "")
	e.lowThresholds()
	e.useClock(fixtureStart)
	e.put(incrDateDir, id, part)
	e.syncRes()
	appendBytes(t, e.pathOf(incrDateDir, id), full[len(part):])
	if res := e.syncRes(); res.LinesTotal == 0 {
		t.Fatal("the appended lines were not read")
	}
	v := viewSegs(e.segments(e.item(id)))
	if n := count(v, "USER: Question one."); n != 1 {
		t.Errorf("user message counted %d times, want 1", n)
	}
	if n := count(v, "ASSISTANT: Answer one."); n != 1 {
		t.Errorf("agent message counted %d times, want 1", n)
	}
}

// Without an item_completed line the legacy messages count once each.
func TestLegacyMessagesAloneCountOnce(t *testing.T) {
	v := oneShot(t, uuid(10), legacyRollout(uuid(10), fixtureCwd).all(), fixtureStart)
	if n := count(v, "USER: Fix the typo in the readme."); n != 1 {
		t.Errorf("user message counted %d times, want 1", n)
	}
}
