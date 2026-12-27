package claudecode

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestToolMarkerLabel checks the default marker branch: a label is printed
// only when set, so Claude Code markers stay unchanged (FR-026).
//
// @created-by T008
// @spec FR-026
func TestToolMarkerLabel(t *testing.T) {
	tests := []struct {
		name  string
		block Block
		want  string
	}{
		{"no label", Block{Kind: "tool_use", ToolName: "WebSearch"}, "[WebSearch]"},
		{"label set", Block{Kind: "tool_use", ToolName: "WebSearch", Label: "go path.Match"}, "[WebSearch: go path.Match]"},
		{"label on known tool is ignored", Block{Kind: "tool_use", ToolName: "Read", Label: "x"}, "[Read]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stats := &dialogStats{}
			got := toolMarker(tt.block, `C:\Projects\demo`, stats, map[string]bool{})
			if got != tt.want {
				t.Errorf("toolMarker() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestParseConfigNeverFillsExcludeCwdGlob checks that the Claude Code config
// parser leaves ExcludeCwdGlob empty, even for unknown keys.
//
// @created-by T008
// @spec FR-026
func TestParseConfigNeverFillsExcludeCwdGlob(t *testing.T) {
	cfg, err := ParseConfig(`{"exclude_cwd_glob":["x*"],"exclude_projects_glob":["y*"]}`)
	if err != nil {
		t.Fatalf("ParseConfig() error = %v", err)
	}
	if len(cfg.ExcludeCwdGlob) != 0 {
		t.Errorf("ExcludeCwdGlob = %v, want empty", cfg.ExcludeCwdGlob)
	}
	if len(cfg.ExcludeProjectsGlob) != 1 {
		t.Errorf("ExcludeProjectsGlob = %v, want one pattern", cfg.ExcludeProjectsGlob)
	}
}

// TestIsExcludedCwdGlob checks the glob on the last folder name of the cwd
// (research R11). Matching is case sensitive, like exclude_projects_glob.
//
// @created-by T008
// @spec FR-003
func TestIsExcludedCwdGlob(t *testing.T) {
	tests := []struct {
		name     string
		cwd      string
		patterns []string
		want     bool
	}{
		{"windows exact", `C:\Projects\demo-app`, []string{"demo-app"}, true},
		{"windows star", `C:\Projects\demo-app`, []string{"demo-*"}, true},
		{"posix star", "/home/me/demo-app", []string{"demo-*"}, true},
		{"trailing windows separator", `C:\Projects\demo-app\`, []string{"demo-app"}, true},
		{"trailing posix separator", "/home/me/demo-app/", []string{"demo-app"}, true},
		{"mixed separators", `C:/Projects\demo-app`, []string{"demo-app"}, true},
		{"only last folder counts", `C:\Projects\demo-app\sub`, []string{"demo-app"}, false},
		{"parent name does not match", "/home/demo-app/work", []string{"demo-*"}, false},
		{"case sensitive", `C:\Projects\Demo-App`, []string{"demo-*"}, false},
		{"no match", "/home/me/other", []string{"demo-*"}, false},
		{"no patterns", "/home/me/demo-app", nil, false},
		{"bad pattern ignored", "/home/me/demo-app", []string{"[", "demo-app"}, true},
		{"bad pattern alone", "/home/me/demo-app", []string{"["}, false},
		{"empty cwd", "", []string{"*"}, false},
		{"root only", "/", []string{"*"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := testFilterConfig()
			cfg.ExcludeCwdGlob = tt.patterns
			if got := isExcludedCwd(tt.cwd, cfg); got != tt.want {
				t.Errorf("isExcludedCwd(%q, %v) = %v, want %v", tt.cwd, tt.patterns, got, tt.want)
			}
		})
	}
}

// TestLastFolderName checks the helper on both separators.
//
// @created-by T008
func TestLastFolderName(t *testing.T) {
	tests := map[string]string{
		`C:\Projects\demo-app`:  "demo-app",
		"/home/me/demo-app":     "demo-app",
		`C:\Projects\demo-app\`: "demo-app",
		"demo-app":              "demo-app",
		"":                      "",
		"/":                     "",
		`C:\`:                   "C:",
	}
	for in, want := range tests {
		if got := lastFolderName(in); got != want {
			t.Errorf("lastFolderName(%q) = %q, want %q", in, got, want)
		}
	}
	if strings.Contains(lastFolderName(`a\b/c`), "/") {
		t.Error("mixed separators must be split")
	}
}

// A session whose cwd folder name matches Config.ExcludeCwdGlob is skipped as
// excluded; a session with another folder name is not. This fails when the
// collector does not copy the glob into the run filter.
//
// @created-by T008
// @spec FR-003
func TestSyncExcludeCwdGlobWired(t *testing.T) {
	base := "/brain-test"
	if runtime.GOOS == "windows" {
		base = `C:\brain-test`
	}
	e := newEnv(t, func(c *Config) { c.ExcludeCwdGlob = []string{"glob-private-*"} })
	e.lowFilter()
	cwds := map[string]string{
		"sess-glob":  filepath.Join(base, "glob-private-app"),
		"sess-other": filepath.Join(base, "open-app"),
	}
	for id, cwd := range cwds {
		e.put(demoFolder, id+".jsonl", newSession(id, cwd, fixtureStart()).
			userText("first").assistantText("ok").userText("second").assistantText("ok").bytes())
	}
	e.setNow(fixtureStart().Add(24 * time.Hour))
	e.syncFull()

	for id := range cwds {
		segs := e.segments(e.item(id).ID)
		if len(segs) == 0 {
			t.Fatalf("%s: no segments", id)
		}
		for _, g := range segs {
			excluded := g.Status == "skipped" && g.SkipReason == "excluded"
			if want := id == "sess-glob"; excluded != want {
				t.Errorf("%s: segment %d status/reason = %q/%q, excluded want %v",
					id, g.Seq, g.Status, g.SkipReason, want)
			}
		}
	}
}
