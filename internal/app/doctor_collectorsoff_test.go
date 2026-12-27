package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/shod/memortex/internal/doctor"
)

// runDoctorWithConfig runs `memortex doctor --json` through the dispatcher with a
// config file that holds the given text. The home folder holds only an empty
// ".claude" folder: Claude Code is detected, it has no MCP entry and no hook, so
// the doctor starts no program. The data folder is empty, so no daemon answers.
//
// @created-by T025
func runDoctorWithConfig(t *testing.T, content string) map[string]doctor.Result {
	t.Helper()
	t.Setenv("MEMORTEX_TEST_CLAUDE_COMMAND", "brain-test-no-such-claude-command")

	// A short temp dir: a long t.TempDir() name looks like a secret in redact.
	root, err := os.MkdirTemp("", "kb")
	if err != nil {
		t.Fatalf("mkdir temp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	home, data := filepath.Join(root, "home"), filepath.Join(root, "data")
	for _, dir := range []string{filepath.Join(home, ".claude"), data} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	cfgPath := filepath.Join(root, "config.toml")
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	getenv := func(k string) string {
		switch k {
		case "APPDATA", "LOCALAPPDATA", "HOME", "USERPROFILE", "XDG_CONFIG_HOME", "XDG_DATA_HOME":
			return home
		}
		return ""
	}

	var out, errOut bytes.Buffer
	Main([]string{"--config", cfgPath, "--data-dir", data, "doctor", "--json"}, &out, &errOut, getenv)
	var rep doctor.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("report is not JSON: %v; stderr: %s", err, errOut.String())
	}
	results := make(map[string]doctor.Result, len(rep.Results))
	for _, res := range rep.Results {
		results[res.ID] = res
	}
	return results
}

// TestDoctorCommandAppliesCollectorSwitches checks that the switches of the
// config file reach the retention and the collector check of the real command.
//
// @created-by T025
// @spec FR-009
func TestDoctorCommandAppliesCollectorSwitches(t *testing.T) {
	const (
		retention = "agent.claude-code.retention"
		collector = "collector"
	)
	tests := []struct {
		name                           string
		config                         string
		retentionStatus, collectorStat doctor.Status
	}{
		{name: "no switch", config: "", retentionStatus: doctor.StatusWarn, collectorStat: doctor.StatusFail},
		{name: "claude_code off", config: "[collectors]\nclaude_code = false\n", retentionStatus: doctor.StatusSkip, collectorStat: doctor.StatusFail},
		{name: "codex off", config: "[collectors]\ncodex = false\n", retentionStatus: doctor.StatusWarn, collectorStat: doctor.StatusFail},
		{name: "claude_code and codex off", config: "[collectors]\nclaude_code = false\ncodex = false\n", retentionStatus: doctor.StatusSkip, collectorStat: doctor.StatusSkip},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			results := runDoctorWithConfig(t, tc.config)
			got := results[retention]
			if got.Status != tc.retentionStatus {
				t.Errorf("retention = %s %q, want %s", got.Status, got.Message, tc.retentionStatus)
			}
			if got.Status == doctor.StatusSkip && got.Message != "the collector is off in the config" {
				t.Errorf("retention message = %q", got.Message)
			}
			got = results[collector]
			if got.Status != tc.collectorStat {
				t.Errorf("collector = %s %q, want %s", got.Status, got.Message, tc.collectorStat)
			}
			if got.Status == doctor.StatusSkip && got.Message != "the agent collectors are off in the config" {
				t.Errorf("collector message = %q", got.Message)
			}
		})
	}
}
