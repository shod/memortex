package codex

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// update makes TestGenerateFixtures rewrite the files in testdata/.
// Other tests in this package reuse the flag.
var update = flag.Bool("update", false, "rewrite the generated fixture files in testdata/")

const (
	fixtureCwd      = `C:\Projects\demo-app`
	fixtureUniCwd   = `C:\Projects\демо приложение`
	fixtureChatCwd  = `C:\Users\demo\Documents\Codex\2026-11-27\new-chat`
	fixtureVersion  = "0.99.0"
	fixtureOrig     = "Codex Desktop"
	fixtureSource   = "vscode"
	fixtureShell    = "powershell.exe"
	fixtureTimeFmt  = "2006-01-02T15:04:05.000Z"
	fixtureTestdata = "testdata"
)

// entry is one Codex line before the envelope is added: the top-level type
// and its payload (research R2).
type entry struct {
	typ     string
	payload map[string]any
}

// fileChange is one path of a FileChange item or a patch_apply_end event.
type fileChange struct {
	Type    string // add, update or delete
	Content string // new content (add) or diff (update); never read by the collector
}

// planStep is one step of a legacy plan_update event.
type planStep struct {
	Step   string
	Status string
}

// envelope is the line wrapper. The field order is the order on disk.
type envelope struct {
	Timestamp string         `json:"timestamp"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
	Ordinal   *int           `json:"ordinal,omitempty"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}

// rollout writes Codex JSONL lines (research R2 shape). All ids and
// timestamps are deterministic: no randomness, no time.Now. The ordinal counts
// the lines made by add from 0 without gaps, like a real file.
type rollout struct {
	now       time.Time
	step      time.Duration
	newline   string
	noOrdinal bool

	ordinal int
	lines   [][]byte
}

// newRollout starts a file whose first line has the timestamp start.
func newRollout(start time.Time) *rollout {
	return &rollout{now: start.UTC(), step: 3 * time.Second, newline: "\n"}
}

// crlf switches the line ending to CRLF for the whole file.
func (r *rollout) crlf() *rollout {
	r.newline = "\r\n"
	return r
}

// withoutOrdinal drops the ordinal field from the next lines (research R5).
func (r *rollout) withoutOrdinal() *rollout {
	r.noOrdinal = true
	return r
}

// advance moves the clock forward without adding a line.
func (r *rollout) advance(d time.Duration) *rollout {
	r.now = r.now.Add(d)
	return r
}

// add appends the entries as envelope lines and moves the clock by step for each.
func (r *rollout) add(entries ...entry) *rollout {
	for _, e := range entries {
		env := envelope{
			Timestamp: r.now.Format(fixtureTimeFmt),
			Type:      e.typ,
			Payload:   e.payload,
			Metadata:  map[string]any{"source": "fixture"},
		}
		if !r.noOrdinal {
			n := r.ordinal
			env.Ordinal = &n
		}
		r.ordinal++
		r.lines = append(r.lines, mustJSON(env))
		r.now = r.now.Add(r.step)
	}
	return r
}

// raw appends a line as it is. It does not use an ordinal. It builds garbage
// and cut lines.
func (r *rollout) raw(line string) *rollout {
	r.lines = append(r.lines, []byte(line))
	return r
}

// count returns the number of lines so far.
func (r *rollout) count() int { return len(r.lines) }

// bytes joins the first n lines. Every line ends with the newline.
func (r *rollout) bytes(n int) []byte {
	var buf bytes.Buffer
	for _, l := range r.lines[:n] {
		buf.Write(l)
		buf.WriteString(r.newline)
	}
	return buf.Bytes()
}

// all joins all lines.
func (r *rollout) all() []byte { return r.bytes(len(r.lines)) }

// cut joins all lines and cuts the last line after keep bytes, with no newline.
func (r *rollout) cut(keep int) []byte {
	out := r.bytes(len(r.lines) - 1)
	last := r.lines[len(r.lines)-1]
	return append(out, last[:keep]...)
}

// mustJSON marshals v without HTML escaping. A fixture value never fails.
func mustJSON(v any) []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n")
}

// cwdURI turns a local Windows path into the file:/// URI of a CommandExecution.
func cwdURI(path string) string {
	u := url.URL{Scheme: "file", Path: "/" + strings.ReplaceAll(path, `\`, "/")}
	return u.String()
}

// uuid returns a fixed session id for the number n.
func uuid(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }

// --- line helpers: meta and turn marks ---

// sessionMeta is the first line of a file.
func sessionMeta(id, cwd, originator, source, version string, workspaceRoots []string) entry {
	return entry{"session_meta", map[string]any{
		"id":                      id,
		"cwd":                     cwd,
		"originator":              originator,
		"source":                  source,
		"cli_version":             version,
		"runtime_workspace_roots": workspaceRoots,
		"base_instructions":       "Fixture base instructions.",
	}}
}

// turnContext opens the settings of a turn.
func turnContext(cwd string) entry {
	return entry{"turn_context", map[string]any{"cwd": cwd, "model": "fixture-model", "approval_policy": "never"}}
}

// taskStarted marks the start of a turn.
func taskStarted(turnID string) entry {
	return entry{"event_msg", map[string]any{"type": "task_started", "turn_id": turnID}}
}

// taskComplete marks the end of a turn.
func taskComplete(turnID string, durationMs int, last string) entry {
	return entry{"event_msg", map[string]any{
		"type": "task_complete", "turn_id": turnID, "duration_ms": durationMs, "last_agent_message": last,
	}}
}

// tokenCount is a token usage event.
func tokenCount() entry {
	return entry{"event_msg", map[string]any{"type": "token_count", "info": map[string]any{"total_tokens": 1234}}}
}

// worldState is a settings snapshot (full) or a partial update.
func worldState(full bool) entry {
	return entry{"world_state", map[string]any{"full": full, "settings": map[string]any{"sandbox": "workspace-write"}}}
}

// --- line helpers: response_item (what the model sees; always ignored) ---

// responseMsg is a response_item message. The phase is empty for non-assistant roles.
func responseMsg(role, phase, text string) entry {
	p := map[string]any{
		"type": "message", "role": role,
		"content": []map[string]any{{"type": "input_text", "text": text}},
	}
	if phase != "" {
		p["phase"] = phase
	}
	return entry{"response_item", p}
}

// developerMsg is injected developer context.
func developerMsg(text string) entry { return responseMsg("developer", "", text) }

// envContext is the injected user message with the environment context.
func envContext(cwd string) entry {
	return responseMsg("user", "", "<environment_context>\n  <cwd>"+cwd+"</cwd>\n</environment_context>")
}

// --- line helpers: item_completed (the main stream) ---

// item wraps an item into an item_completed event.
func item(it map[string]any) entry {
	return entry{"event_msg", map[string]any{"type": "item_completed", "item": it}}
}

// userItem is a UserMessage item.
func userItem(text string) entry {
	return item(map[string]any{"type": "UserMessage", "content": []map[string]any{{"type": "text", "text": text}}})
}

// agentItem is an AgentMessage item. The phase is commentary or final_answer.
func agentItem(phase, text string) entry {
	return item(map[string]any{
		"type": "AgentMessage", "phase": phase,
		"content": []map[string]any{{"type": "text", "text": text}},
	})
}

// commandItem is a CommandExecution item. The cwd is a file:/// URI.
func commandItem(argv []string, cwdURI string, exitCode int, output string) entry {
	return item(map[string]any{
		"type":              "CommandExecution",
		"command":           argv,
		"parsed_cmd":        []map[string]any{{"type": "unknown", "cmd": argv[len(argv)-1]}},
		"cwd":               cwdURI,
		"exit_code":         exitCode,
		"duration":          map[string]any{"secs": 1, "nanos": 0},
		"aggregated_output": output,
	})
}

// changesMap builds the changes field of a file change.
func changesMap(changes map[string]fileChange) map[string]any {
	out := make(map[string]any, len(changes))
	for path, c := range changes {
		v := map[string]any{"type": c.Type}
		switch c.Type {
		case "update":
			v["diff"] = c.Content
		case "add":
			v["content"] = c.Content
		}
		out[path] = v
	}
	return out
}

// fileChangeItem is a FileChange item. The status is completed or failed.
func fileChangeItem(changes map[string]fileChange, status, stderr string) entry {
	return item(map[string]any{
		"type": "FileChange", "changes": changesMap(changes),
		"status": status, "stdout": "", "stderr": stderr,
	})
}

// webSearchItem is an Extension item of kind web.search.
func webSearchItem(query string) entry {
	return item(map[string]any{
		"type": "Extension", "kind": "web.search", "query": query, "results": []string{},
	})
}

// reasoningItem is a Reasoning item (hidden reasoning, never an event).
func reasoningItem() entry {
	return item(map[string]any{"type": "Reasoning", "raw_content": []string{}, "summary_text": []string{"thinking"}})
}

// unknownItem is an item of a type the parser does not know. A compaction-like
// type uses it too (contracts/codex-format.md, task T014).
func unknownItem(typ string) entry {
	return item(map[string]any{"type": typ, "detail": "fixture"})
}

// unknownEvent is an event_msg of a type the parser does not know.
func unknownEvent(typ string) entry {
	return entry{"event_msg", map[string]any{"type": typ}}
}

// unknownTop is a line with an unknown top-level type.
func unknownTop(typ string) entry {
	return entry{typ, map[string]any{"note": "fixture"}}
}

// --- line helpers: legacy event_msg stream (research R3, synthetic) ---

// userMessageEvent is a legacy user_message event.
func userMessageEvent(text string) entry {
	return entry{"event_msg", map[string]any{"type": "user_message", "message": text}}
}

// agentMessageEvent is a legacy agent_message event.
func agentMessageEvent(text string) entry {
	return entry{"event_msg", map[string]any{"type": "agent_message", "message": text}}
}

// execCommandEnd is a legacy exec_command_end event.
func execCommandEnd(command []string, exitCode int, output string) entry {
	return entry{"event_msg", map[string]any{
		"type": "exec_command_end", "command": command, "exit_code": exitCode, "aggregated_output": output,
	}}
}

// patchApplyEnd is a legacy patch_apply_end event.
func patchApplyEnd(changes map[string]fileChange, success bool, stderr string) entry {
	return entry{"event_msg", map[string]any{
		"type": "patch_apply_end", "success": success, "changes": changesMap(changes), "stderr": stderr,
	}}
}

// planUpdate is a legacy plan_update event.
func planUpdate(steps []planStep) entry {
	plan := make([]map[string]any, 0, len(steps))
	for _, s := range steps {
		plan = append(plan, map[string]any{"step": s.Step, "status": s.Status})
	}
	return entry{"event_msg", map[string]any{"type": "plan_update", "plan": plan}}
}

// --- scenario helpers ---

// shell wraps a script in the PowerShell argv of a Windows session.
func shell(script string) []string { return []string{fixtureShell, "-Command", script} }

var fixtureStart = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

// header adds the lines every session starts with.
func header(r *rollout, id, cwd string) {
	r.add(
		sessionMeta(id, cwd, fixtureOrig, fixtureSource, fixtureVersion, []string{cwd}),
		turnContext(cwd),
	)
}

// dialogRollout is a Codex Desktop session of 3 turns: a read, a failed
// command with its retry, and a file change.
func dialogRollout(id, cwd string) *rollout {
	uri := cwdURI(cwd)
	r := newRollout(fixtureStart)
	header(r, id, cwd)

	r.add(taskStarted("turn-1"), envContext(cwd),
		responseMsg("user", "", "Show me the project layout."),
		userItem("Show me the project layout."),
		reasoningItem(),
		agentItem("commentary", "I will list the files first."),
		commandItem(shell("Get-ChildItem"), uri, 0, "README.md\nmain.go\ngo.mod"),
		webSearchItem("go module layout best practice"),
		agentItem("final_answer", "The project has a README, one main file and a module file."),
		tokenCount(),
		taskComplete("turn-1", 12000, "The project has a README, one main file and a module file."),
	)

	r.add(turnContext(cwd), taskStarted("turn-2"),
		responseMsg("user", "", "Run the tests."),
		userItem("Run the tests."),
		agentItem("commentary", "I will run the tests."),
		commandItem(shell("go test ./..."), uri, 1, "--- FAIL: TestSum\n    sum_test.go:9: got 3, want 4\nFAIL"),
		agentItem("commentary", "One test failed. I will try again with verbose output."),
		commandItem(shell("go test -v ./..."), uri, 0, "=== RUN TestSum\n--- PASS: TestSum\nPASS"),
		agentItem("final_answer", "The tests pass on the second run."),
		tokenCount(),
		taskComplete("turn-2", 18000, "The tests pass on the second run."),
	)

	r.add(turnContext(cwd), taskStarted("turn-3"),
		userItem("Add a greeting file."),
		agentItem("commentary", "I will add the file."),
		fileChangeItem(map[string]fileChange{
			cwd + `\greeting.txt`: {Type: "add", Content: "hello"},
		}, "completed", ""),
		agentItem("final_answer", "I added greeting.txt."),
		tokenCount(),
		taskComplete("turn-3", 9000, "I added greeting.txt."),
	)
	return r
}

// injectedRollout has developer and environment context at the start and a
// developer tool and skill update between turns. None of it may reach the text.
func injectedRollout(id, cwd string) *rollout {
	r := newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(
		worldState(true),
		developerMsg("You are a coding agent. Follow the rules."),
		envContext(cwd),
		taskStarted("turn-1"),
		userItem("Say hello."),
		agentItem("final_answer", "Hello."),
		taskComplete("turn-1", 2000, "Hello."),
		worldState(false),
		developerMsg("Tools updated: the skill list changed."),
		turnContext(cwd),
		taskStarted("turn-2"),
		responseMsg("user", "", "<user_instructions>Be short.</user_instructions>"),
		userItem("Say goodbye."),
		agentItem("final_answer", "Goodbye."),
		taskComplete("turn-2", 2000, "Goodbye."),
	)
	return r
}

// resumeRollout builds a session in two parts. The first n lines are the file
// before the resume; the whole content is the file after it. The file only grows.
func resumeRollout(id, cwd string) (r *rollout, firstLines int) {
	uri := cwdURI(cwd)
	r = newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(taskStarted("turn-1"), userItem("Start the work."),
		agentItem("commentary", "I will check the state."),
		commandItem(shell("git status"), uri, 0, "nothing to commit"),
		agentItem("final_answer", "Everything is clean."),
		taskComplete("turn-1", 5000, "Everything is clean."))
	firstLines = r.count()
	r.advance(2 * time.Hour)
	r.add(turnContext(cwd), taskStarted("turn-2"), userItem("Continue the work."),
		agentItem("commentary", "I will run the build."),
		commandItem(shell("go build ./..."), uri, 0, ""),
		agentItem("final_answer", "The build works."),
		taskComplete("turn-2", 6000, "The build works."))
	return r, firstLines
}

// nightRollout is an unattended run: one user message, 300 tool calls in
// total (287 planned commands, 5 failed attempts that run again, 2 plan
// updates, which count as tool calls like TodoWrite, and 6 file changes in
// 3 folders), 3 commits, plan updates at the start and the end, long agent
// notes and a final message.
func nightRollout(id, cwd string) *rollout {
	const total = 287 // planned commands; 5 retries, 2 plan updates and 6 file changes bring the tool calls to 300
	uri := cwdURI(cwd)
	commitAt := map[int]string{
		100: "feat: add the parser",
		200: "feat: add the writer",
		280: "docs: update the notes",
	}
	failAt := map[int]bool{20: true, 60: true, 130: true, 180: true, 250: true}
	// File changes in 3 folders (add, update, delete); each path is one tool call.
	changeAt := map[int]map[string]fileChange{
		50: {
			cwd + `\internal\parser\parser.go`:      {Type: "add", Content: "package parser"},
			cwd + `\internal\parser\parser_test.go`: {Type: "add", Content: "package parser"},
			cwd + `\docs\notes.md`:                  {Type: "update", Content: "-old\n+new"},
		},
		150: {
			cwd + `\internal\writer\writer.go`: {Type: "update", Content: "-old\n+new"},
			cwd + `\docs\old-notes.md`:         {Type: "delete"},
			cwd + `\internal\writer\legacy.go`: {Type: "delete"},
		},
	}

	r := newRollout(fixtureStart)
	r.step = time.Second
	header(r, id, cwd)
	r.add(taskStarted("turn-1"), userItem("implement tasks.md"),
		planUpdate([]planStep{
			{"Read the tasks", "in_progress"}, {"Write the code", "pending"}, {"Commit the work", "pending"},
		}))

	longNote := strings.Repeat("I check the next step of the plan and keep the change small. ", 12)
	for i := 1; i <= total; i++ {
		script := fmt.Sprintf("go test ./pkg%03d/...", i)
		if msg, ok := commitAt[i]; ok {
			script = fmt.Sprintf("git commit -m %q", msg)
		}
		if i%25 == 0 {
			r.add(agentItem("commentary", fmt.Sprintf("Step %d. %s", i, longNote)))
		}
		if changes, ok := changeAt[i]; ok {
			r.add(fileChangeItem(changes, "completed", ""))
		}
		if failAt[i] {
			r.add(commandItem(shell(script), uri, 2, fmt.Sprintf("pkg%03d: build failed\nexit status 2", i)),
				agentItem("commentary", "The command failed. I will retry it."))
		}
		r.add(commandItem(shell(script), uri, 0, "ok"))
	}

	r.add(planUpdate([]planStep{
		{"Read the tasks", "completed"}, {"Write the code", "completed"}, {"Commit the work", "completed"},
	}),
		agentItem("final_answer", "All tasks are done and committed in 3 commits."),
		tokenCount(),
		taskComplete("turn-1", 3600000, "All tasks are done and committed in 3 commits."))
	return r
}

// garbageRollout is a valid session of at least 60 lines. Every `every`-th
// line is replaced by a bad line: not JSON, a cut JSON, or JSON without type.
func garbageRollout(id, cwd string, bad int) *rollout {
	uri := cwdURI(cwd)
	good := newRollout(fixtureStart)
	header(good, id, cwd)
	good.add(taskStarted("turn-1"), userItem("Check the modules."))
	for i := 1; i <= 28; i++ {
		good.add(commandItem(shell(fmt.Sprintf("go vet ./m%02d", i)), uri, 0, "ok"),
			agentItem("commentary", fmt.Sprintf("Module %d is fine.", i)))
	}
	good.add(agentItem("final_answer", "All modules are fine."), taskComplete("turn-1", 1000, "done"))

	badLines := []string{
		"this is not json at all",
		`{"timestamp":"2026-11-27T09:00:00.000Z","type":"event_msg","payload":{"type":"item_comp`,
		`{"timestamp":"2026-11-27T09:00:00.000Z","payload":{"note":"no type"}}`,
	}
	every := len(good.lines) / bad
	out := newRollout(fixtureStart)
	n := 0
	for i, l := range good.lines {
		if i%every == every/2 && n < bad {
			out.raw(badLines[n%len(badLines)])
			n++
			continue
		}
		out.raw(string(l))
	}
	return out
}

// unknownRollout has an unknown item type, a compaction-like item, an unknown
// event_msg type and an unknown top-level type.
func unknownRollout(id, cwd string) *rollout {
	r := newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(taskStarted("turn-1"), userItem("Use the tools."),
		unknownItem("McpToolCall"),
		unknownEvent("future_event"),
		unknownTop("mystery_record"),
		unknownItem("ContextCompaction"),
		agentItem("final_answer", "Done."),
		taskComplete("turn-1", 1000, "Done."))
	return r
}

// legacyRollout has only the legacy event_msg stream (research R3).
func legacyRollout(id, cwd string) *rollout {
	r := newRollout(fixtureStart)
	header(r, id, cwd)
	r.add(
		userMessageEvent("Fix the typo in the readme."),
		agentMessageEvent("I will open the file."),
		execCommandEnd(shell("Get-Content README.md"), 0, "Hello world"),
		planUpdate([]planStep{{"Fix the typo", "in_progress"}, {"Run the tests", "pending"}}),
		patchApplyEnd(map[string]fileChange{cwd + `\README.md`: {Type: "update", Content: "-Hello\n+Hello"}}, true, ""),
		execCommandEnd(shell("go test ./..."), 1, "FAIL"),
		patchApplyEnd(map[string]fileChange{cwd + `\old.txt`: {Type: "delete"}}, false, "cannot delete"),
		agentMessageEvent("The typo is fixed."),
	)
	return r
}

// chatRollout is a Codex Desktop chat session with no project folder.
func chatRollout(id string) *rollout {
	r := newRollout(fixtureStart)
	header(r, id, fixtureChatCwd)
	r.add(taskStarted("turn-1"), userItem("Give me a short poem."),
		agentItem("final_answer", "Roses are red."),
		taskComplete("turn-1", 1500, "Roses are red."))
	return r
}

// writeFixture writes the bytes into testdata/<name>.
func writeFixture(t *testing.T, name string, data []byte) {
	t.Helper()
	path := filepath.Join(fixtureTestdata, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("create the folder of %s: %v", name, err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestGenerateFixtures writes the fixture files. It runs only with -update.
func TestGenerateFixtures(t *testing.T) {
	if !*update {
		t.Skip("run with -update to rewrite the fixtures in testdata/")
	}

	dialog := dialogRollout(uuid(1), fixtureCwd)
	writeFixture(t, "codex_dialog.jsonl", dialog.all())
	// The real layout: sessions/YYYY/MM/DD/rollout-<local time>-<uuid>.jsonl.
	writeFixture(t, "sessions/2026/11/27/rollout-2026-11-27T09-00-00-"+uuid(1)+".jsonl", dialog.all())

	writeFixture(t, "codex_injected.jsonl", injectedRollout(uuid(2), fixtureCwd).all())

	resume, first := resumeRollout(uuid(3), fixtureCwd)
	writeFixture(t, "codex_resume.jsonl", resume.bytes(first))
	writeFixture(t, "codex_resume_appended.jsonl", resume.all())

	writeFixture(t, "codex_run_night.jsonl", nightRollout(uuid(4), fixtureCwd).all())

	partial := dialogRollout(uuid(5), fixtureCwd)
	writeFixture(t, "codex_partial_line.jsonl", partial.cut(40))

	writeFixture(t, "codex_garbage_5pct.jsonl", garbageRollout(uuid(6), fixtureCwd, 3).all())
	writeFixture(t, "codex_garbage_25pct.jsonl", garbageRollout(uuid(7), fixtureCwd, 16).all())

	// CRLF line ends on purpose: the one file that tests the Windows line end.
	writeFixture(t, "codex_desktop_chat.jsonl", chatRollout(uuid(8)).crlf().all())

	writeFixture(t, "codex_unknown_items.jsonl", unknownRollout(uuid(9), fixtureCwd).all())
	writeFixture(t, "codex_legacy.jsonl", legacyRollout(uuid(10), fixtureCwd).all())

	// A root and a cwd with a space and non-Latin letters (spec Edge Cases).
	writeFixture(t, "codex_unicode_path.jsonl", dialogRollout(uuid(11), fixtureUniCwd).all())

	// An unnumbered file: the line id is the byte offset (research R5).
	noOrd := newRollout(fixtureStart).withoutOrdinal()
	header(noOrd, uuid(12), fixtureCwd)
	noOrd.add(taskStarted("turn-1"), userItem("Hello."), agentItem("final_answer", "Hi."))
	writeFixture(t, "codex_no_ordinal.jsonl", noOrd.all())
}
