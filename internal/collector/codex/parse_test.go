package codex

import (
	"runtime"
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
)

// lineOf returns the bytes of one fixture entry as a numbered line.
func lineOf(t *testing.T, e entry) []byte {
	t.Helper()
	r := newRollout(fixtureStart)
	r.add(e)
	return r.lines[0]
}

// TestLineClasses checks the class of every line type of
// contracts/codex-format.md "Line classes". The classes that give events
// (item_completed and the legacy types) belong to the mapping tests.
//
// @created-by T010
func TestLineClasses(t *testing.T) {
	tests := []struct {
		name string
		line []byte
		want claudecode.LineKind
	}{
		{"not JSON", []byte("this is not json at all"), claudecode.LineParseError},
		{"empty line", []byte(""), claudecode.LineParseError},
		{"cut JSON", []byte(`{"timestamp":"2026-11-27T09:00:00.000Z","type":"event_msg","payload":{"type":"item_comp`), claudecode.LineParseError},
		{"JSON without type", []byte(`{"timestamp":"2026-11-27T09:00:00.000Z","payload":{"note":"no type"}}`), claudecode.LineUnrecognized},
		{"unknown top-level type", lineOf(t, unknownTop("mystery_record")), claudecode.LineUnrecognized},
		{"session_meta", lineOf(t, sessionMeta(uuid(1), fixtureCwd, fixtureOrig, fixtureSource, fixtureVersion, []string{fixtureCwd})), claudecode.LineIgnored},
		{"turn_context", lineOf(t, turnContext(fixtureCwd)), claudecode.LineIgnored},
		{"response_item user message", lineOf(t, responseMsg("user", "", "Hello.")), claudecode.LineIgnored},
		{"response_item assistant message", lineOf(t, responseMsg("assistant", "final_answer", "Hi.")), claudecode.LineIgnored},
		{"response_item developer message", lineOf(t, developerMsg("Follow the rules.")), claudecode.LineIgnored},
		{"response_item environment context", lineOf(t, envContext(fixtureCwd)), claudecode.LineIgnored},
		{"response_item other payload", lineOf(t, entry{"response_item", map[string]any{"type": "function_call", "name": "shell"}}), claudecode.LineIgnored},
		{"world_state full", lineOf(t, worldState(true)), claudecode.LineIgnored},
		{"world_state update", lineOf(t, worldState(false)), claudecode.LineIgnored},
		{"token_usage_record", lineOf(t, entry{"token_usage_record", map[string]any{"total_tokens": 10}}), claudecode.LineIgnored},
		{"task_started", lineOf(t, taskStarted("turn-1")), claudecode.LineIgnored},
		{"task_complete", lineOf(t, taskComplete("turn-1", 1000, "Done.")), claudecode.LineIgnored},
		{"token_count", lineOf(t, tokenCount()), claudecode.LineIgnored},
		{"thread_settings_applied", lineOf(t, unknownEvent("thread_settings_applied")), claudecode.LineIgnored},
		{"unknown event_msg type", lineOf(t, unknownEvent("future_event")), claudecode.LineIgnored},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			events, kind := newParser(claudecode.ParserSeed{}).Parse(tt.line, 0)
			if kind != tt.want {
				t.Errorf("kind = %d, want %d", kind, tt.want)
			}
			if len(events) != 0 {
				t.Errorf("got %d events, want none", len(events))
			}
		})
	}
}

// TestLargeMetaLineSkipsInstructions checks that a 1 MB session_meta line is
// classified without decoding base_instructions. A decode into a Go string
// allocates at least the size of the value, so the allocation of one Parse
// call must stay far below 1 MB. The session id is still read.
//
// @created-by T010
func TestLargeMetaLineSkipsInstructions(t *testing.T) {
	meta := sessionMeta(uuid(1), fixtureCwd, fixtureOrig, fixtureSource, fixtureVersion, []string{fixtureCwd})
	meta.payload["base_instructions"] = strings.Repeat("Fixture instruction line. ", 40_000)
	line := lineOf(t, meta)
	if len(line) < 1_000_000 {
		t.Fatalf("fixture line has %d bytes, want at least 1 MB", len(line))
	}

	p := newParser(claudecode.ParserSeed{})
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	events, kind := p.Parse(line, 0)
	runtime.ReadMemStats(&after)

	if kind != claudecode.LineIgnored || len(events) != 0 {
		t.Fatalf("kind = %d with %d events, want ignored with none", kind, len(events))
	}
	if got := after.TotalAlloc - before.TotalAlloc; got > 256*1024 {
		t.Errorf("Parse allocated %d bytes, want under 256 KB: base_instructions was decoded", got)
	}
	if p.sessionID != uuid(1) {
		t.Errorf("session id = %q, want %q", p.sessionID, uuid(1))
	}
}

// TestLineIDs checks the event id of a line (research R5).
//
// @created-by T010
func TestLineIDs(t *testing.T) {
	numbered := newRollout(fixtureStart)
	numbered.add(taskStarted("turn-1"), taskStarted("turn-2"), taskStarted("turn-3"))
	plain := newRollout(fixtureStart).withoutOrdinal()
	plain.add(taskStarted("turn-1"))

	tests := []struct {
		name  string
		line  []byte
		start int64
		n     int
		want  string
	}{
		{"first line, first event", numbered.lines[0], 0, 1, "o0"},
		{"third line, first event", numbered.lines[2], 410, 1, "o2"},
		{"third line, second event", numbered.lines[2], 410, 2, "o2#2"},
		{"no ordinal, first event", plain.lines[0], 1234, 1, "b1234"},
		{"no ordinal, second event", plain.lines[0], 1234, 2, "b1234#2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := lineID(tt.line, tt.start, tt.n); got != tt.want {
				t.Errorf("lineID = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestParserState checks the state a parser keeps from the ignored lines.
//
// @created-by T010
func TestParserState(t *testing.T) {
	meta := lineOf(t, sessionMeta(uuid(7), fixtureCwd, fixtureOrig, fixtureSource, fixtureVersion, []string{fixtureCwd}))

	t.Run("session_meta sets id, cwd, version and client", func(t *testing.T) {
		p := newParser(claudecode.ParserSeed{})
		p.Parse(meta, 0)
		if p.sessionID != uuid(7) {
			t.Errorf("session id = %q, want %q", p.sessionID, uuid(7))
		}
		if p.cwd != fixtureCwd {
			t.Errorf("cwd = %q, want %q", p.cwd, fixtureCwd)
		}
		if p.version != fixtureVersion {
			t.Errorf("version = %q, want %q", p.version, fixtureVersion)
		}
		if p.originator != fixtureOrig || p.source != fixtureSource {
			t.Errorf("client = %q / %q, want %q / %q", p.originator, p.source, fixtureOrig, fixtureSource)
		}
	})

	t.Run("turn_context updates the cwd", func(t *testing.T) {
		p := newParser(claudecode.ParserSeed{})
		p.Parse(meta, 0)
		p.Parse(lineOf(t, turnContext(fixtureUniCwd)), 100)
		if p.cwd != fixtureUniCwd {
			t.Errorf("cwd = %q, want %q", p.cwd, fixtureUniCwd)
		}
		if p.sessionID != uuid(7) {
			t.Errorf("session id = %q after turn_context, want %q", p.sessionID, uuid(7))
		}
	})

	t.Run("turn_context without cwd keeps the cwd", func(t *testing.T) {
		p := newParser(claudecode.ParserSeed{})
		p.Parse(meta, 0)
		p.Parse(lineOf(t, entry{"turn_context", map[string]any{"model": "fixture-model"}}), 100)
		if p.cwd != fixtureCwd {
			t.Errorf("cwd = %q, want %q", p.cwd, fixtureCwd)
		}
	})

	t.Run("command cwd file URI is decoded to a local path", func(t *testing.T) {
		tests := []struct{ name, cwd string }{
			{"drive path", fixtureCwd},
			{"space and non-Latin letters", fixtureUniCwd},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				p := newParser(claudecode.ParserSeed{})
				p.Parse(lineOf(t, commandItem(shell("Get-ChildItem"), cwdURI(tt.cwd), 0, "ok")), 0)
				if p.cwd != tt.cwd {
					t.Errorf("cwd = %q, want %q", p.cwd, tt.cwd)
				}
			})
		}
	})

	t.Run("seed values are the start state", func(t *testing.T) {
		p := newParser(claudecode.ParserSeed{
			SessionID: uuid(9), Cwd: fixtureChatCwd, Version: "0.1.0", ItemStream: true,
		})
		if p.sessionID != uuid(9) || p.cwd != fixtureChatCwd || p.version != "0.1.0" || !p.itemStream {
			t.Errorf("state = %+v, want the seed values", *p)
		}
	})

	t.Run("a later session_meta overrides the seed", func(t *testing.T) {
		p := newParser(claudecode.ParserSeed{SessionID: uuid(9), Cwd: fixtureChatCwd, Version: "0.1.0"})
		p.Parse(meta, 0)
		if p.sessionID != uuid(7) || p.cwd != fixtureCwd || p.version != fixtureVersion {
			t.Errorf("state = %+v, want the session_meta values", *p)
		}
	})
}
