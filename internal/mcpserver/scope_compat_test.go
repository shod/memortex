package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// The golden files of this test live in testdata/scope_compat/. They hold the replies of the MCP
// server as it was BEFORE feature 034 (commit 401363d, the base of the feature branch). Per call
// there are two files:
//
//   - <name>.text.golden: the first text block of the reply, byte for byte.
//   - <name>.json.golden: is_error and the structured content, as indented JSON.
//
// daemon.json.golden holds what the server sent to the fake daemon (usage posts, marks, notes and
// outcomes), in call order.
//
// To record the files again, copy this file, scopefixture_test.go and scope_tools_test.go into a
// checkout of the pre-feature commit (for example `git archive 401363d | tar -x -C <dir>`), then
// run in that checkout:
//
//	SCOPE_COMPAT_RECORD=<abs path of testdata/scope_compat> go test ./internal/mcpserver/ -run ScopeCompatGolden
//
// Never record on code that already has scope fields: the recorder refuses a reply with
// `effective_scope`.

// scopeCompatRecordEnv names the environment variable that switches the test into record mode.
//
// @created-by T021
const scopeCompatRecordEnv = "SCOPE_COMPAT_RECORD"

// scopeCompatCall is one call of the fixed call set of features 006 and 018.
//
// @created-by T021
type scopeCompatCall struct {
	name  string // golden file base name
	tool  string
	args  func(fx scopeFixture) map[string]any
	usage bool // the call posts one usage report to the daemon
}

// scopeCompatDaemon is a Daemon that records every interaction in call order and answers with
// fixed values.
//
// @created-by T021
type scopeCompatDaemon struct {
	mu  sync.Mutex
	log []map[string]any
}

// add appends one entry to the log.
//
// @created-by T021
func (d *scopeCompatDaemon) add(kind string, in any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.log = append(d.log, map[string]any{"kind": kind, "input": in})
}

// count returns the number of entries of the given kind.
//
// @created-by T021
func (d *scopeCompatDaemon) count(kind string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := 0
	for _, e := range d.log {
		if e["kind"] == kind {
			n++
		}
	}
	return n
}

// RecordOutcome records the input and returns a fixed answer.
//
// @created-by T021
func (d *scopeCompatDaemon) RecordOutcome(_ context.Context, in OutcomeInput) (OutcomeResult, error) {
	d.add("outcome", in)
	return OutcomeResult{OutcomeCardID: 9001, DecisionCardIDs: []int64{9002}}, nil
}

// RecordNote records the input and returns a fixed answer.
//
// @created-by T021
func (d *scopeCompatDaemon) RecordNote(_ context.Context, in NoteInput) (NoteResult, error) {
	d.add("note", in)
	return NoteResult{CardID: 9003, Type: "note", Project: in.Project}, nil
}

// RateCard records the input and returns a fixed answer.
//
// @created-by T021
func (d *scopeCompatDaemon) RateCard(_ context.Context, in RateInput) (RateResult, error) {
	d.add("rate", in)
	return RateResult{CardID: in.CardID, Useful: 1}, nil
}

// ReportFailure records the failure without its time (the clock is real in the middleware).
//
// @created-by T021
func (d *scopeCompatDaemon) ReportFailure(_ context.Context, f Failure) error {
	d.add("failure", map[string]any{"Tool": f.Tool, "Error": f.Error})
	return nil
}

// ReportUsage records the usage post.
//
// @created-by T021
func (d *scopeCompatDaemon) ReportUsage(_ context.Context, in UsageReport) error {
	d.add("usage", in)
	return nil
}

// scopeCompatCalls returns the fixed call set: the data tools of feature 006, the agent tools of
// feature 018 (usage posts, rate_card, record_note) and some error replies.
//
// @created-by T021
func scopeCompatCalls() []scopeCompatCall {
	none := func(scopeFixture) map[string]any { return map[string]any{} }
	lit := func(m map[string]any) func(scopeFixture) map[string]any {
		return func(scopeFixture) map[string]any { return m }
	}
	return []scopeCompatCall{
		{"search", "search", lit(map[string]any{"query": "deploy retry"}), true},
		{"search_limit", "search", lit(map[string]any{"query": "deploy retry", "limit": 2}), true},
		{"search_no_hit", "search", lit(map[string]any{"query": "zzzunknownword"}), false},
		{"search_bad_limit", "search", lit(map[string]any{"query": "deploy", "limit": 99}), false},
		{"search_context", "search_context", lit(map[string]any{"query": "deploy retry"}), true},
		{"get_card_team", "get_card", func(fx scopeFixture) map[string]any { return map[string]any{"id": fx.TeamCardID} }, true},
		{"get_card_personal", "get_card", func(fx scopeFixture) map[string]any { return map[string]any{"id": fx.PersonalCardID} }, true},
		{"get_card_profile", "get_card", func(fx scopeFixture) map[string]any { return map[string]any{"id": fx.ProfileCardID} }, true},
		{"get_card_missing", "get_card", lit(map[string]any{"id": 987654}), false},
		{"recent", "recent", lit(map[string]any{"days": 60, "limit": 50}), true},
		{"about_me", "about_me", none, false},
		{"get_project_summary", "get_project_summary", lit(map[string]any{"project": scopeToolsProject}), true},
		{"get_project_summary_unknown", "get_project_summary", lit(map[string]any{"project": "no-such-project"}), false},
		{"find_similar_features", "find_similar_features", lit(map[string]any{
			"query": "deploy retry", "exclude_project": "no-such-project",
		}), true},
		{"get_decisions", "get_decisions", lit(map[string]any{"project": scopeToolsProject}), true},
		{"list_due", "list_due", lit(map[string]any{"days": 30}), false},
		{"rate_card", "rate_card", func(fx scopeFixture) map[string]any {
			return map[string]any{"id": fx.TeamCardID, "verdict": "useful", "reason": "worked"}
		}, false},
		{"rate_card_bad_verdict", "rate_card", func(fx scopeFixture) map[string]any {
			return map[string]any{"id": fx.TeamCardID, "verdict": "maybe"}
		}, false},
		{"record_note", "record_note", lit(map[string]any{"text": "A fact about retries", "project": scopeToolsProject}), false},
		{"record_outcome", "record_outcome", lit(map[string]any{
			"project": scopeToolsProject, "summary": "Retry policy done",
			"decisions": []any{map[string]any{"text": "Use jitter", "reason": "less load"}},
		}), false},
	}
}

// scopeCompatReply is the part of one reply that this test compares.
//
// @created-by T021
type scopeCompatReply struct {
	text       string
	structured any // decoded structured content; nil when the reply has none
	isError    bool
}

// jsonGolden returns the content of a .json.golden file: the error flag and the structured
// content, as indented JSON with a final newline.
//
// @created-by T021
func (r scopeCompatReply) jsonGolden(t *testing.T) []byte {
	t.Helper()
	b, err := json.MarshalIndent(map[string]any{"is_error": r.isError, "structured": r.structured}, "", "  ")
	if err != nil {
		t.Fatalf("encode structured content: %v", err)
	}
	return append(b, '\n')
}

// scopeCompatAllowedNew reports whether a key that exists in the new reply but not in the old
// one is one of the fields that feature 034 adds: `effective_scope` with the value all at the
// root, or an item or card `scope` with the value personal or team.
//
// @created-by T021
func scopeCompatAllowedNew(key string, val any, root bool) bool {
	s, _ := val.(string)
	switch key {
	case "effective_scope":
		return root && s == "all"
	case "scope":
		return s == "personal" || s == "team"
	}
	return false
}

// scopeCompatStrip removes from a new value the fields that feature 034 adds, but only where the
// old value has no such key. Any other difference stays, so the later comparison fails on it.
// It counts the removed `scope` fields in scopes.
//
// @created-by T021
func scopeCompatStrip(newV, oldV any, root bool, scopes *int) any {
	switch n := newV.(type) {
	case map[string]any:
		o, _ := oldV.(map[string]any)
		out := make(map[string]any, len(n))
		for k, v := range n {
			ov, inOld := o[k]
			if !inOld && scopeCompatAllowedNew(k, v, root) {
				if k == "scope" {
					*scopes++
				}
				continue
			}
			out[k] = scopeCompatStrip(v, ov, false, scopes)
		}
		return out
	case []any:
		o, _ := oldV.([]any)
		out := make([]any, len(n))
		for i, v := range n {
			var ov any
			if i < len(o) {
				ov = o[i]
			}
			out[i] = scopeCompatStrip(v, ov, false, scopes)
		}
		return out
	}
	return newV
}

// goldenPath returns the path of a golden file of this test.
//
// @created-by T021
func scopeCompatPath(name string) string {
	return filepath.Join("testdata", "scope_compat", name)
}

// TestScopeCompatGolden is the SC-004 check. A server with no profile, no default scope and no
// [mcp] keys (so the ceiling and the default scope are all) answers a fixed call set of features
// 006 and 018 as the pre-feature server did, except the new `scope` and `effective_scope`
// fields. The text replies must be byte-equal: no "(scope: ...)" suffix appears under all.
//
// @created-by T021
// @spec SC-004
func TestScopeCompatGolden(t *testing.T) {
	recordDir := os.Getenv(scopeCompatRecordEnv)
	st := newStore(t)
	fx := seedScopeFixture(t, st)
	seedScopeProjectCards(t, st, fx)
	d := &scopeCompatDaemon{}
	cs := connectWith(t, st, WithDaemon(d), WithClock(func() time.Time { return fx.Clock }))

	scopeFields := 0
	usageSeen := 0
	failSeen := 0
	for _, c := range scopeCompatCalls() {
		res := callTool(t, cs, c.tool, c.args(fx))
		reply := scopeCompatReply{text: resultText(t, res), isError: res.IsError}
		if res.StructuredContent != nil {
			decodeStructured(t, res, &reply.structured)
		}
		if reply.isError {
			// The middleware reports a failed call in the background; wait for it, same reason.
			failSeen++
			waitFor(t, "the failure report of "+c.name, func() bool { return d.count("failure") >= failSeen })
		}
		if c.usage {
			// The middleware posts usage in the background; wait for it so the log order is fixed.
			usageSeen++
			waitFor(t, "the usage post of "+c.name, func() bool { return d.count("usage") >= usageSeen })
		}

		if recordDir != "" {
			scopeCompatRecord(t, recordDir, c.name, reply)
			continue
		}
		wantText, err := os.ReadFile(scopeCompatPath(c.name + ".text.golden"))
		if err != nil {
			t.Fatalf("%s: read golden text: %v", c.name, err)
		}
		if reply.text != string(wantText) {
			t.Errorf("%s: text differs from the pre-feature reply\n got: %q\nwant: %q", c.name, reply.text, wantText)
		}
		wantJSON, err := os.ReadFile(scopeCompatPath(c.name + ".json.golden"))
		if err != nil {
			t.Fatalf("%s: read golden json: %v", c.name, err)
		}
		var old struct {
			IsError    bool `json:"is_error"`
			Structured any  `json:"structured"`
		}
		if err := json.Unmarshal(wantJSON, &old); err != nil {
			t.Fatalf("%s: decode golden json: %v", c.name, err)
		}
		if reply.isError != old.IsError {
			t.Errorf("%s: is_error = %v; want %v", c.name, reply.isError, old.IsError)
		}
		if _, has := scopeCompatField(reply.structured, "scope_warning"); has {
			t.Errorf("%s: scope_warning present under the default profile", c.name)
		}
		got := scopeCompatStrip(reply.structured, old.Structured, true, &scopeFields)
		if !reflect.DeepEqual(got, old.Structured) {
			gb, _ := json.MarshalIndent(got, "", "  ")
			wb, _ := json.MarshalIndent(old.Structured, "", "  ")
			t.Errorf("%s: structured content differs from the pre-feature reply\n got: %s\nwant: %s", c.name, gb, wb)
		}
	}

	// Let a late usage post arrive before the log is read.
	time.Sleep(100 * time.Millisecond)
	d.mu.Lock()
	logBytes, err := json.MarshalIndent(d.log, "", "  ")
	d.mu.Unlock()
	if err != nil {
		t.Fatalf("encode daemon log: %v", err)
	}
	logBytes = append(logBytes, '\n')
	if recordDir != "" {
		scopeCompatWrite(t, recordDir, "daemon.json.golden", logBytes)
		return
	}
	wantLog, err := os.ReadFile(scopeCompatPath("daemon.json.golden"))
	if err != nil {
		t.Fatalf("read golden daemon log: %v", err)
	}
	if !bytes.Equal(logBytes, wantLog) {
		t.Errorf("daemon interactions differ from the pre-feature run\n got: %s\nwant: %s", logBytes, wantLog)
	}
	if scopeFields == 0 {
		t.Errorf("no item carries a scope field; the new fields are missing or the strip did not run")
	}
}

// scopeCompatField looks up a key at the root of a decoded structured content.
//
// @created-by T021
func scopeCompatField(v any, key string) (any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	x, has := m[key]
	return x, has
}

// scopeCompatRecord writes the golden files of one call. It refuses a reply that already has
// scope fields, because the files must hold the pre-feature replies.
//
// @created-by T021
func scopeCompatRecord(t *testing.T, dir, name string, r scopeCompatReply) {
	t.Helper()
	if _, has := scopeCompatField(r.structured, "effective_scope"); has {
		t.Fatalf("%s: the reply has effective_scope; record on the pre-feature code only", name)
	}
	scopeCompatWrite(t, dir, name+".text.golden", []byte(r.text))
	scopeCompatWrite(t, dir, name+".json.golden", r.jsonGolden(t))
}

// scopeCompatWrite writes one golden file with LF line ends.
//
// @created-by T021
func scopeCompatWrite(t *testing.T, dir, name string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("create %s: %v", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}
