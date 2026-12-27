package config

import (
	"errors"
	"strings"
	"testing"
)

// @created-by T015
// @spec FR-018
func TestModulesTableLoads(t *testing.T) {
	cfg, _, err := collectorsResolve(t, "[modules.x]\nenabled = false\ntimer = \"5m\"\n\n[modules.y]\n")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if len(cfg.ModuleProblems) != 0 {
		t.Errorf("ModuleProblems = %v, want none", cfg.ModuleProblems)
	}
	x := cfg.ModuleTable("x")
	if x["enabled"] != false || x["timer"] != "5m" {
		t.Errorf("ModuleTable(x) = %v", x)
	}
	if _, ok := cfg.Modules["y"]; !ok {
		t.Errorf("Modules has no y: %v", cfg.Modules)
	}
	if got := cfg.ModuleTable("missing"); got != nil {
		t.Errorf("ModuleTable(missing) = %v, want nil", got)
	}
}

// @created-by T015
// @spec FR-018
func TestModulesEnabledMustBeBool(t *testing.T) {
	cfg, path, err := collectorsResolve(t, "[modules.a]\nenabled = true\n\n[modules.b]\n  enabled = \""+collectorSecret+"\"\n")
	var ce *Error
	if !errors.As(err, &ce) {
		t.Fatalf("Resolve error = %v, want a *config.Error", err)
	}
	if ce.Path != path || ce.Line != 5 || ce.Column != 3 {
		t.Errorf("error position = %s:%d:%d, want %s:5:3", ce.Path, ce.Line, ce.Column, path)
	}
	if want := "modules.b.enabled: must be true or false"; ce.Msg != want {
		t.Errorf("Msg = %q, want %q", ce.Msg, want)
	}
	if strings.Contains(ce.Error(), collectorSecret) {
		t.Errorf("error shows the value: %v", ce)
	}
	if cfg.ModuleTable("b") != nil {
		t.Errorf("module b stays in the config after the error: %v", cfg.Modules)
	}
}

// @created-by T015
// @spec FR-018
func TestModulesCoreKeysStayStrict(t *testing.T) {
	_, _, err := collectorsResolve(t, "[modules.x]\nenabled = true\n\n[bogus]\nk = 1\n")
	var ce *Error
	if !errors.As(err, &ce) || !strings.Contains(ce.Msg, "unknown key") {
		t.Fatalf("Resolve error = %v, want an unknown key error", err)
	}
	_, _, err = collectorsResolve(t, "bogus_core_key = 1\n[modules.x]\n")
	if !errors.As(err, &ce) || ce.Line != 1 {
		t.Fatalf("Resolve error = %v, want an error at line 1", err)
	}
}

// @created-by T015
// @spec FR-018
func TestModulesAbsent(t *testing.T) {
	cfg, _, err := collectorsResolve(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Modules != nil || cfg.ModuleProblems != nil || cfg.ModuleTable("x") != nil {
		t.Errorf("modules = %v %v", cfg.Modules, cfg.ModuleProblems)
	}
}

// TestLegacyCasesTableIsAFreeMap checks that the old [cases] table is available as a free map.
// The core has no typed field for it (T052).
//
// @created-by T051
// @modified-by T052
func TestLegacyCasesTableIsAFreeMap(t *testing.T) {
	cfg, _, err := collectorsResolve(t, "[cases]\ntimer_interval = \"30s\"\n")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if got := cfg.LegacyTable("cases"); got["timer_interval"] != "30s" {
		t.Errorf("LegacyTable(cases) = %v", got)
	}
	none, _, err := collectorsResolve(t, "log_level = \"info\"\n")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if got := none.LegacyTable("cases"); got != nil {
		t.Errorf("LegacyTable(cases) with no table = %v, want nil", got)
	}
}
