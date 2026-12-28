package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestExampleProfiles checks the config profiles in examples/config, which
// docs/agent-install.md gives to agents and users. Each profile must load
// without a problem and must give the sources that its text promises.
func TestExampleProfiles(t *testing.T) {
	cases := []struct {
		file     string
		want     Collectors
		markdown int
	}{
		{"docs-only.toml", Collectors{ClaudeCodeOff: true, CodexOff: true, CursorOff: true}, 1},
		{"claude-code-only.toml", Collectors{CodexOff: true, CursorOff: true}, 0},
		{"full.toml", Collectors{}, 1},
	}
	dir := filepath.Join("..", "..", "examples", "config")
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(dir, tc.file))
			if err != nil {
				t.Fatal(err)
			}
			cfg, _, err := collectorsResolve(t, string(data))
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if cfg.Collectors != tc.want {
				t.Errorf("Collectors = %+v, want %+v", cfg.Collectors, tc.want)
			}
			if len(cfg.CollectorProblems) != 0 {
				t.Errorf("CollectorProblems = %v, want none", cfg.CollectorProblems)
			}
			if len(cfg.MarkdownProblems) != 0 {
				t.Errorf("MarkdownProblems = %v, want none", cfg.MarkdownProblems)
			}
			if got := len(cfg.MarkdownSources); got != tc.markdown {
				t.Errorf("MarkdownSources = %d, want %d", got, tc.markdown)
			}
		})
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cases) {
		t.Errorf("examples/config has %d profiles, the test covers %d", len(files), len(cases))
	}
}
