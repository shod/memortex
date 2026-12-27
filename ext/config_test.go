package ext_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
)

// @created-by T016
func TestNewConfig(t *testing.T) {
	none := ext.NewConfig(nil)
	if !none.Enabled() {
		t.Error("a nil table must be enabled")
	}
	if err := none.Decode(&struct{}{}); err != nil {
		t.Errorf("Decode of a nil table: %v", err)
	}

	type keys struct {
		Interval int `json:"interval"`
	}
	c := ext.NewConfig(map[string]any{"enabled": false, "interval": int64(5)})
	if c.Enabled() {
		t.Error("enabled = false must be reported")
	}
	var got keys
	if err := c.Decode(&got); err != nil || got.Interval != 5 {
		t.Errorf("Decode = %+v, %v", got, err)
	}

	bad := ext.NewConfig(map[string]any{"interval": 1, "secret_value": "hunter2"})
	var ce *ext.ConfigError
	err := bad.Decode(&got)
	if !errors.As(err, &ce) || ce.Key != "secret_value" || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("unknown key error = %v", err)
	}
	wrong := ext.NewConfig(map[string]any{"interval": "text-value"})
	err = wrong.Decode(&got)
	if !errors.As(err, &ce) || ce.Key != "interval" || strings.Contains(err.Error(), "text-value") {
		t.Errorf("wrong type error = %v", err)
	}
}

// TestConfigLegacyNeedsDeclaration checks that a module gets an old table only after
// Registry.LegacyConfig declared it, also when it has no table [modules.<name>].
//
// @created-by T051
func TestConfigLegacyNeedsDeclaration(t *testing.T) {
	old := map[string]map[string]any{"cases": {"timer_interval": "30s"}}
	read := func(name string) map[string]any { return old[name] }

	for name, table := range map[string]map[string]any{"no module table": nil, "module table": {"x": 1}} {
		cfg := ext.NewConfigWithLegacy(table, read)
		r, err := ext.NewRegistry("demo", cfg)
		if err != nil {
			t.Fatalf("NewRegistry: %v", err)
		}
		if got := r.Config().Legacy("cases"); got != nil {
			t.Errorf("%s: undeclared table = %v, want nil", name, got)
		}
		r.LegacyConfig("cases")
		if got := r.Config().Legacy("cases"); got["timer_interval"] != "30s" {
			t.Errorf("%s: declared table = %v", name, got)
		}
		if got := r.Config().Legacy("other"); got != nil {
			t.Errorf("%s: other table = %v, want nil", name, got)
		}
	}

	plain, err := ext.NewRegistry("demo", ext.NewConfig(nil))
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	plain.LegacyConfig("cases")
	if got := plain.Config().Legacy("cases"); got != nil {
		t.Errorf("config with no reader = %v, want nil", got)
	}
}
