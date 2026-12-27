package config

import (
	"strings"
	"testing"
)

// TestScopeKeysDefaults checks that a config without the scope keys gives the
// defaults: normal mode, default scope "all" and no profiles.
//
// @created-by T003
// @spec FR-011
func TestScopeKeysDefaults(t *testing.T) {
	for _, content := range []string{"", "[instance]\nname = 'pc'\n", "[mcp]\n"} {
		cfg, _, err := writeWorktreeConfig(t, content)
		if err != nil {
			t.Fatalf("content %q: Resolve error = %v, want nil", content, err)
		}
		if cfg.InstanceMode != "normal" {
			t.Errorf("content %q: InstanceMode = %q, want normal", content, cfg.InstanceMode)
		}
		if cfg.MCPDefaultScope != "all" {
			t.Errorf("content %q: MCPDefaultScope = %q, want all", content, cfg.MCPDefaultScope)
		}
		if len(cfg.MCPProfiles) != 0 {
			t.Errorf("content %q: MCPProfiles = %v, want none", content, cfg.MCPProfiles)
		}
	}
}

// TestInstanceModeValues checks the two valid modes.
//
// @created-by T003
// @spec FR-023
func TestInstanceModeValues(t *testing.T) {
	for _, mode := range []string{"normal", "team-only"} {
		cfg, _, err := writeWorktreeConfig(t, "[instance]\nmode = '"+mode+"'\n")
		if err != nil {
			t.Fatalf("mode %q: Resolve error = %v, want nil", mode, err)
		}
		if cfg.InstanceMode != mode {
			t.Errorf("InstanceMode = %q, want %q", cfg.InstanceMode, mode)
		}
	}
}

// TestInstanceModeInvalid checks that a bad mode fails the load with the line
// and column of the key.
//
// @created-by T003
// @spec FR-023
func TestInstanceModeInvalid(t *testing.T) {
	for _, value := range []string{"''", "'Team-Only'", "'team'", "'off'"} {
		t.Run(value, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, "[instance]\nmode = "+value+"\n")
			wantError(t, err, path, 2, 1, "mode")
		})
	}
	t.Run("wrong type", func(t *testing.T) {
		_, path, err := writeWorktreeConfig(t, "[instance]\nmode = 1\n")
		wantError(t, err, path, 2, 0, "mode")
	})
}

// TestMCPDefaultScopeValues checks the three valid values.
//
// @created-by T003
// @spec FR-011
func TestMCPDefaultScopeValues(t *testing.T) {
	for _, scope := range []string{"personal", "team", "all"} {
		cfg, _, err := writeWorktreeConfig(t, "[mcp]\ndefault_scope = '"+scope+"'\n")
		if err != nil {
			t.Fatalf("scope %q: Resolve error = %v, want nil", scope, err)
		}
		if cfg.MCPDefaultScope != scope {
			t.Errorf("MCPDefaultScope = %q, want %q", cfg.MCPDefaultScope, scope)
		}
	}
}

// TestMCPDefaultScopeInvalid checks that a bad value fails the load with the
// line and column of the key.
//
// @created-by T003
// @spec FR-011
func TestMCPDefaultScopeInvalid(t *testing.T) {
	for _, value := range []string{"''", "'ALL'", "'private'", "'both'"} {
		t.Run(value, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, "[mcp]\ndefault_scope = "+value+"\n")
			wantError(t, err, path, 2, 1, "default_scope")
		})
	}
}

// TestMCPUnknownKey checks that an unknown key under [mcp] or a profile fails
// the load with its position.
//
// @created-by T003
// @spec FR-011
func TestMCPUnknownKey(t *testing.T) {
	t.Run("under mcp", func(t *testing.T) {
		_, path, err := writeWorktreeConfig(t, "[mcp]\nmax_scope = 'all'\n")
		wantError(t, err, path, 2, 1, "unknown key")
	})
	t.Run("under profile", func(t *testing.T) {
		content := "[mcp.profiles.docs]\nmax_scope = 'team'\ndefault_scope = 'team'\nextra = 1\n"
		_, path, err := writeWorktreeConfig(t, content)
		wantError(t, err, path, 4, 1, "unknown key")
	})
}

// TestMCPProfileValid checks that valid profiles load with no problem,
// including the narrower default_scope cases.
//
// @created-by T003
// @spec FR-011
func TestMCPProfileValid(t *testing.T) {
	tests := []struct{ name, maxScope, defScope string }{
		{"same-team", "team", "team"},
		{"same-personal", "personal", "personal"},
		{"all-all", "all", "all"},
		{"all-team", "all", "team"},
		{"all-personal", "all", "personal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := "[mcp.profiles." + tt.name + "]\nmax_scope = '" + tt.maxScope + "'\ndefault_scope = '" + tt.defScope + "'\n"
			cfg, _, err := writeWorktreeConfig(t, content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil", err)
			}
			got, ok := cfg.MCPProfiles[tt.name]
			if !ok {
				t.Fatalf("profile %q missing in %v", tt.name, cfg.MCPProfiles)
			}
			want := MCPProfile{MaxScope: tt.maxScope, DefaultScope: tt.defScope}
			if got != want {
				t.Errorf("profile = %+v, want %+v", got, want)
			}
		})
	}
}

// TestMCPProfileName checks the name rule [a-z0-9_-]{1,40} and that "default"
// is reserved.
//
// @created-by T003
// @spec FR-011
func TestMCPProfileName(t *testing.T) {
	body := "\nmax_scope = 'team'\ndefault_scope = 'team'\n"
	valid := []string{"a", "docs-writer", "docs_writer", "x1", strings.Repeat("a", 40)}
	for _, name := range valid {
		cfg, _, err := writeWorktreeConfig(t, "[mcp.profiles."+name+"]"+body)
		if err != nil {
			t.Fatalf("name %q: Resolve error = %v, want nil", name, err)
		}
		if p, ok := cfg.MCPProfiles[name]; !ok || p.Problem != "" {
			t.Errorf("name %q: profile = %+v (found %v), want valid", name, p, ok)
		}
	}
	invalid := []string{`"Docs"`, `"a b"`, `"a.b"`, `"` + strings.Repeat("a", 41) + `"`, `"default"`}
	for _, name := range invalid {
		t.Run(name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, "[mcp.profiles."+name+"]"+body)
			wantError(t, err, path, 1, 0, "profile")
		})
	}
}

// TestMCPProfileProblems checks that a bad value, a missing key or a
// default_scope outside max_scope marks only that profile invalid.
//
// @created-by T003
// @spec FR-011
func TestMCPProfileProblems(t *testing.T) {
	tests := []struct {
		name, body, wantPart string
	}{
		{"bad-max", "max_scope = 'everything'\ndefault_scope = 'team'\n", "max_scope"},
		{"bad-default", "max_scope = 'team'\ndefault_scope = 'nobody'\n", "default_scope"},
		{"no-max", "default_scope = 'team'\n", "max_scope"},
		{"no-default", "max_scope = 'team'\n", "default_scope"},
		{"empty", "", "max_scope"},
		{"team-personal", "max_scope = 'team'\ndefault_scope = 'personal'\n", "default_scope"},
		{"personal-team", "max_scope = 'personal'\ndefault_scope = 'team'\n", "default_scope"},
		{"personal-all", "max_scope = 'personal'\ndefault_scope = 'all'\n", "default_scope"},
		{"team-all", "max_scope = 'team'\ndefault_scope = 'all'\n", "default_scope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content := "[mcp.profiles.good]\nmax_scope = 'all'\ndefault_scope = 'all'\n" +
				"[mcp.profiles." + tt.name + "]\n" + tt.body
			cfg, _, err := writeWorktreeConfig(t, content)
			if err != nil {
				t.Fatalf("Resolve error = %v, want nil (only the profile is invalid)", err)
			}
			if p := cfg.MCPProfiles["good"]; p.Problem != "" {
				t.Errorf("good profile Problem = %q, want empty", p.Problem)
			}
			p, ok := cfg.MCPProfiles[tt.name]
			if !ok {
				t.Fatalf("profile %q missing in %v", tt.name, cfg.MCPProfiles)
			}
			if p.Problem == "" || !strings.Contains(p.Problem, tt.wantPart) {
				t.Errorf("Problem = %q, want it to contain %q", p.Problem, tt.wantPart)
			}
		})
	}
}
