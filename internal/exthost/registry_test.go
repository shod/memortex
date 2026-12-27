package exthost

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/shod/memortex/ext"
	"github.com/shod/memortex/internal/config"
)

type fakeModule struct {
	name string
	reg  func(r *ext.Registry) error
}

func (m fakeModule) Name() string { return m.name }
func (m fakeModule) Register(r *ext.Registry) error {
	if m.reg == nil {
		return nil
	}
	return m.reg(r)
}

func mod(name string, reg func(r *ext.Registry)) fakeModule {
	return fakeModule{name: name, reg: func(r *ext.Registry) error {
		if reg != nil {
			reg(r)
		}
		return nil
	}}
}

func noTables(string) map[string]any { return nil }

// @created-by T014
func TestBuildStartChecks(t *testing.T) {
	core := CoreNames{
		Tools:         []string{"search"},
		Routes:        []RouteName{{Method: "GET", Pattern: "/status"}},
		Commands:      []string{"status"},
		Tables:        []string{"cards"},
		BundleFolders: []string{"rules"},
		SourceKinds:   []string{"claude"},
		CardTypes:     []string{"note"},
		EventTypes:    []string{"card.stored"},
	}
	against := []struct {
		name string
		set  func(r *ext.Registry)
		want string
	}{
		{"tool", func(r *ext.Registry) { r.Tool(ext.Tool{Name: "search"}) }, `tool "search"`},
		{"route", func(r *ext.Registry) { r.Route(ext.Route{Method: "GET", Pattern: "/status"}) }, `route "GET /status"`},
		{"command", func(r *ext.Registry) { r.Command(ext.Command{Name: "status"}) }, `command "status"`},
		{"table", func(r *ext.Registry) { r.Migrations(ext.MigrationTrack{Tables: []string{"cards"}}) }, `table "cards"`},
		{"bundle", func(r *ext.Registry) { r.BundleSection(ext.BundleSection{Folder: "rules"}) }, `bundle folder "rules"`},
		{"source kind", func(r *ext.Registry) { r.DerivedKind(ext.DerivedKind{SourceKind: "claude", CardType: "x"}) }, `source kind "claude"`},
		{"card type", func(r *ext.Registry) { r.DerivedKind(ext.DerivedKind{SourceKind: "x", CardType: "note"}) }, `card type "note"`},
		{"event type", func(r *ext.Registry) { r.EventType("card.stored") }, `event type "card.stored"`},
	}
	for _, k := range against {
		t.Run("core "+k.name, func(t *testing.T) {
			_, err := build([]ext.Module{mod("demo", k.set)}, noTables, core)
			want := `module "demo": ` + k.want + ` is already registered by core`
			if err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		})
	}

	twin := []struct {
		name string
		set  func(r *ext.Registry)
		want string
	}{
		{"tool", func(r *ext.Registry) { r.Tool(ext.Tool{Name: "t"}) }, `tool "t"`},
		{"route", func(r *ext.Registry) { r.Route(ext.Route{Method: "POST", Pattern: "/x"}) }, `route "POST /x"`},
		{"command", func(r *ext.Registry) { r.Command(ext.Command{Name: "c"}) }, `command "c"`},
		{"table", func(r *ext.Registry) { r.Migrations(ext.MigrationTrack{Tables: []string{"tt"}}) }, `table "tt"`},
		{"bundle", func(r *ext.Registry) { r.BundleSection(ext.BundleSection{Folder: "f"}) }, `bundle folder "f"`},
		{"source kind", func(r *ext.Registry) { r.DerivedKind(ext.DerivedKind{SourceKind: "sk"}) }, `source kind "sk"`},
		{"card type", func(r *ext.Registry) { r.DerivedKind(ext.DerivedKind{CardType: "ct"}) }, `card type "ct"`},
		{"event type", func(r *ext.Registry) { r.EventType("ev") }, `event type "ev"`},
	}
	for _, k := range twin {
		t.Run("module "+k.name, func(t *testing.T) {
			_, err := build([]ext.Module{mod("one", k.set), mod("two", k.set)}, noTables, core)
			want := `module "two": ` + k.want + ` is already registered by module "one"`
			if err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		})
	}
}

// @created-by T014
func TestBuildDuplicateInsideModule(t *testing.T) {
	m := mod("one", func(r *ext.Registry) {
		r.Tool(ext.Tool{Name: "t"})
		r.Tool(ext.Tool{Name: "t"})
	})
	_, err := build([]ext.Module{m}, noTables, CoreNames{})
	if err == nil || !strings.Contains(err.Error(), `tool "t" is already registered by module "one"`) {
		t.Errorf("error = %v", err)
	}
}

// @created-by T014
func TestBuildDuplicateModuleName(t *testing.T) {
	_, err := build([]ext.Module{mod("one", nil), mod("one", nil)}, noTables, CoreNames{})
	want := `module "one": module name "one" is already registered by module "one"`
	if err == nil || err.Error() != want {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// @created-by T014
func TestBuildDisabledModuleIsNotRegistered(t *testing.T) {
	called := false
	off := fakeModule{name: "off", reg: func(r *ext.Registry) error {
		called = true
		r.Tool(ext.Tool{Name: "search"}) // would clash with core
		return nil
	}}
	tables := func(name string) map[string]any {
		if name == "off" {
			return map[string]any{"enabled": false}
		}
		return nil
	}
	h, err := build([]ext.Module{off, mod("on", nil)}, tables, CoreNames{Tools: []string{"search"}})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if called {
		t.Error("Register ran for a disabled module")
	}
	if got := h.Modules(); len(got) != 1 || got[0].Module != "on" {
		t.Errorf("modules = %+v", got)
	}
}

// @created-by T014
func TestBuildRegisterErrorNamesModule(t *testing.T) {
	cause := errors.New("boom")
	m := fakeModule{name: "bad", reg: func(*ext.Registry) error { return cause }}
	_, err := build([]ext.Module{m}, noTables, CoreNames{})
	if err == nil || !errors.Is(err, cause) || !strings.Contains(err.Error(), `module "bad"`) {
		t.Errorf("error = %v", err)
	}
}

// @created-by T014
func TestBuildKeepsConfigErrorType(t *testing.T) {
	ce := &ext.ConfigError{Key: "timer", Problem: "too short"}
	m := fakeModule{name: "bad", reg: func(*ext.Registry) error { return ce }}
	_, err := build([]ext.Module{m}, noTables, CoreNames{})
	var got *ext.ConfigError
	if !errors.As(err, &got) || got != ce {
		t.Fatalf("errors.As failed: %v", err)
	}
	if !strings.Contains(err.Error(), `module "bad"`) {
		t.Errorf("error = %v", err)
	}
}

// @created-by T014
func TestBuildBadModuleNameIsConfigError(t *testing.T) {
	_, err := build([]ext.Module{mod("Bad-Name", nil)}, noTables, CoreNames{})
	var got *ext.ConfigError
	if !errors.As(err, &got) {
		t.Fatalf("want *ext.ConfigError, got %v", err)
	}
}

// @created-by T014
func TestBuildPublic(t *testing.T) {
	m := mod("one", func(r *ext.Registry) { r.Tool(ext.Tool{Name: "t"}) })
	h, err := Build([]ext.Module{m}, config.Config{}, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := h.Modules(); len(got) != 1 || len(got[0].Tools) != 1 {
		t.Errorf("modules = %+v", got)
	}
}

// @created-by T015
func TestBuildReadsConfigModuleTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[modules.x]\nenabled = false\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{ConfigPath: path}, func(string) string { return "" }, "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	called := false
	x := fakeModule{name: "x", reg: func(*ext.Registry) error { called = true; return nil }}
	h, err := Build([]ext.Module{x, mod("y", nil)}, cfg, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if called {
		t.Error("Register ran for module x with enabled = false")
	}
	if got := h.Modules(); len(got) != 1 || got[0].Module != "y" {
		t.Errorf("modules = %+v", got)
	}
}

// TestBuildGivesLegacyTableToDeclaringModule checks that the old [cases] table reaches only the
// module that declared it with LegacyConfig, also when that module has no table in [modules].
//
// @created-by T051
func TestBuildGivesLegacyTableToDeclaringModule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[cases]\ntimer_interval = \"30s\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Resolve(config.Overrides{ConfigPath: path}, func(string) string { return "" }, "linux", "/home/u")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	var withDecl, without map[string]any
	owner := mod("owner", func(r *ext.Registry) {
		r.LegacyConfig("cases")
		withDecl = r.Config().Legacy("cases")
	})
	other := mod("other", func(r *ext.Registry) { without = r.Config().Legacy("cases") })
	h, err := Build([]ext.Module{owner, other}, cfg, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if withDecl["timer_interval"] != "30s" {
		t.Errorf("declaring module got %v", withDecl)
	}
	if without != nil {
		t.Errorf("module without a declaration got %v", without)
	}
	// The config that the daemon keeps serves the table later (status, jobs).
	if got := h.configs["owner"].Legacy("cases"); got["timer_interval"] != "30s" {
		t.Errorf("kept config of the owner = %v", got)
	}
}

// TestUnknownLegacyTables checks that an old [cases] table with no declaring module is reported
// with the warning of the contract, and that a module that declared it clears the warning.
//
// @created-by T052
func TestUnknownLegacyTables(t *testing.T) {
	cfg := config.Config{Legacy: map[string]map[string]any{"cases": {"timer_interval": "30s"}}}
	if got := UnknownLegacyTables(cfg, nil); !slices.Equal(got, []string{"cases"}) {
		t.Fatalf("UnknownLegacyTables with no host = %v, want [cases]", got)
	}
	want := `cases: this build has no module "workflows"; the table is skipped`
	if got := UnknownLegacyWarning("cases"); got != want {
		t.Fatalf("UnknownLegacyWarning = %q, want %q", got, want)
	}
	plain, err := Build([]ext.Module{mod("plain", func(*ext.Registry) {})}, cfg, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := UnknownLegacyTables(cfg, plain); !slices.Equal(got, []string{"cases"}) {
		t.Fatalf("module with no declaration: %v, want [cases]", got)
	}
	owner, err := Build([]ext.Module{mod("workflows", func(r *ext.Registry) { r.LegacyConfig("cases") })}, cfg, CoreNames{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := UnknownLegacyTables(cfg, owner); len(got) != 0 {
		t.Fatalf("declaring module: %v, want none", got)
	}
	if got := UnknownLegacyTables(config.Config{}, nil); len(got) != 0 {
		t.Fatalf("no table: %v, want none", got)
	}
}
