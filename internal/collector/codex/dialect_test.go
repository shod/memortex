package codex

import (
	"strings"
	"testing"

	"github.com/shod/memortex/internal/collector/claudecode"
)

const testUUID = "019ac1f2-3b4c-7d5e-8f90-a1b2c3d4e5f6"

// @created-by T012
func TestDialectBasics(t *testing.T) {
	d := NewDialect()
	if d.Name() != "Codex" {
		t.Errorf("Name = %q", d.Name())
	}
	if d.MaxDepth() != 3 {
		t.Errorf("MaxDepth = %d, want 3", d.MaxDepth())
	}
	if d.Retention(t.TempDir()) != "" {
		t.Error("Retention must be empty")
	}
	if d.NewParser(claudecode.ParserSeed{}) == nil {
		t.Error("NewParser returned nil")
	}
}

// @created-by T012
func TestDialectIsSessionFile(t *testing.T) {
	d := NewDialect()
	name := "rollout-2026-11-27T22-10-54-" + testUUID + ".jsonl"
	cases := []struct {
		rel  []string
		want bool
	}{
		{[]string{name}, true},                               // depth 0
		{[]string{"27", name}, true},                         // depth 1
		{[]string{"11", "27", name}, true},                   // depth 2
		{[]string{"2026", "11", "27", name}, true},           // depth 3
		{[]string{"2026", "11", "27", "extra", name}, false}, // depth 4: too deep
		{[]string{"2026", "11", "27", strings.ToUpper(name[:len(name)-6]) + ".JSONL"}, false}, // upper-case prefix
		{[]string{"2026", "11", "27", strings.TrimSuffix(name, ".jsonl") + ".JSONL"}, true},
		{[]string{"2026", "11", "27", strings.TrimSuffix(name, ".jsonl") + ".Jsonl"}, true},
		{[]string{"2026", "11", "27", "session.jsonl"}, false},
		{[]string{"2026", "11", "27", "rollout-x.json"}, false},
		{[]string{"2026", "11", "27", "rollout-x.jsonl.tmp"}, false},
		{[]string{"..", name}, false},
		{nil, false},
	}
	for _, c := range cases {
		if got := d.IsSessionFile(c.rel, claudecode.Config{}); got != c.want {
			t.Errorf("IsSessionFile(%v) = %v, want %v", c.rel, got, c.want)
		}
	}
}

// exclude_projects_glob does not apply to the date folders of Codex.
//
// @created-by T012
func TestDialectIgnoresExcludeProjectsGlob(t *testing.T) {
	cfg := claudecode.Config{ExcludeProjectsGlob: []string{"*"}}
	rel := []string{"2026", "11", "27", "rollout-a.jsonl"}
	if !NewDialect().IsSessionFile(rel, cfg) {
		t.Error("exclude_projects_glob must not hide a Codex session file")
	}
}

// @created-by T012
func TestDialectExternalID(t *testing.T) {
	d := NewDialect()
	path := `C:\x\2026\11\27\rollout-2026-11-27T22-10-54-` + testUUID + ".jsonl"
	events := []claudecode.Event{{}, {SessionID: "from-event"}, {SessionID: "later"}}
	if got := d.ExternalID(events, path); got != "from-event" {
		t.Errorf("event id: got %q", got)
	}
	if got := d.ExternalID(nil, path); got != testUUID {
		t.Errorf("uuid in name: got %q", got)
	}
	if got := d.ExternalID(nil, "/x/rollout-2026-11-27T22-10-54-"+strings.ToUpper(testUUID)+".jsonl"); got != strings.ToUpper(testUUID) {
		t.Errorf("upper uuid: got %q", got)
	}
	// Not a uuid at the end: fall back to the name without extension.
	for _, p := range []string{
		"/x/rollout-2026-11-27T22-10-54-not-a-uuid.jsonl",
		"/x/rollout-2026-11-27T22-10-54-019ac1f2-3b4c-7d5e-8f90-a1b2c3d4e5fz.jsonl",
		"/x/rollout-short.jsonl",
	} {
		want := strings.TrimSuffix(p[len("/x/"):], ".jsonl")
		if got := d.ExternalID(nil, p); got != want {
			t.Errorf("%s: got %q, want %q", p, got, want)
		}
	}
}
