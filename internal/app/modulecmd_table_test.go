package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shod/memortex/ext"
)

// configModule is a module that needs the config key `needed` and has one command. Register
// fails without the key, and the test counts the calls of Register.
type configModule struct {
	name  string
	cmd   string
	calls atomic.Int64
}

func (m *configModule) Name() string { return m.name }

func (m *configModule) Register(r *ext.Registry) error {
	m.calls.Add(1)
	var c struct {
		Needed string `json:"needed"`
	}
	if err := r.Config().Decode(&c); err != nil {
		return err
	}
	if c.Needed == "" {
		return errors.New("the key needed is required")
	}
	r.Command(ext.Command{
		Name: m.cmd, Summary: "A command of " + m.name + ".", Usage: m.cmd,
		Run: func(_ context.Context, cc ext.CommandContext, _ []string) int {
			_, _ = cc.Stdout().Write([]byte("ran " + m.cmd + "\n"))
			return ext.ExitOK
		},
	})
	return nil
}

// mainWithConfig runs MainWith with the given config file text in a short data folder.
func mainWithConfig(t *testing.T, configText string, mods []ext.Module, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	cfg := moduleCfg(t)
	path := filepath.Join(cfg.DataDir, "config.toml")
	if err := os.WriteFile(path, []byte(configText), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	env := func(key string) string {
		switch key {
		case "MEMORTEX_DATA_DIR":
			return cfg.DataDir
		case "MEMORTEX_CONFIG":
			return path
		}
		return ""
	}
	var out, errOut bytes.Buffer
	code = MainWith(args, &out, &errOut, env, mods)
	return code, out.String(), errOut.String()
}

// TestModuleCommandNeedsConfigKeyAndRegistersOnce checks that a module whose Register needs a
// config key still gets its command when the key is set, that Register runs once in the
// process, and that the command runs.
//
// @created-by T022
// @spec FR-007
func TestModuleCommandNeedsConfigKeyAndRegistersOnce(t *testing.T) {
	m := &configModule{name: "cfgmod", cmd: "cfgrun"}
	code, stdout, stderr := mainWithConfig(t, "[modules.cfgmod]\nneeded = \"yes\"\n", []ext.Module{m}, "cfgrun")
	if code != ExitOK || stdout != "ran cfgrun\n" {
		t.Fatalf("cfgrun: exit %d, stdout %q, stderr %q; want exit 0 and the command output", code, stdout, stderr)
	}
	if got := m.calls.Load(); got != 1 {
		t.Fatalf("Register ran %d times, want 1", got)
	}

	m = &configModule{name: "cfgmod", cmd: "cfgrun"}
	code, stdout, _ = mainWithConfig(t, "[modules.cfgmod]\nneeded = \"yes\"\n", []ext.Module{m}, "--help")
	if code != ExitOK || !strings.Contains(stdout, "cfgrun") {
		t.Fatalf("--help: exit %d, stdout %q; want the command of the module in the help", code, stdout)
	}
	if got := m.calls.Load(); got != 1 {
		t.Fatalf("Register ran %d times for --help, want 1", got)
	}
}

// TestDisabledModuleIsNotInHelp checks that a module with `enabled = false` has no command in
// the help and its command is unknown.
//
// @created-by T022
// @spec FR-018
func TestDisabledModuleIsNotInHelp(t *testing.T) {
	text := "[modules.cfgmod]\nenabled = false\nneeded = \"yes\"\n"
	m := &configModule{name: "cfgmod", cmd: "cfgrun"}
	code, stdout, _ := mainWithConfig(t, text, []ext.Module{m}, "--help")
	if code != ExitOK || strings.Contains(stdout, "cfgrun") {
		t.Fatalf("--help: exit %d, stdout %q; want no command of the disabled module", code, stdout)
	}
	code, _, stderr := mainWithConfig(t, text, []ext.Module{m}, "cfgrun")
	if code != ExitUsage || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("cfgrun: exit %d, stderr %q; want exit 2 and unknown command", code, stderr)
	}
}
