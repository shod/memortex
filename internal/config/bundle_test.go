package config

import (
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// TestBundleDefaults checks that a config without [bundle] gives an empty
// path and no folders (SC-9).
//
// @created-by T011
// @spec FR-001
func TestBundleDefaults(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":   "",
		"other table":  "[sync]\nimport_projects = []\n",
		"empty bundle": "[bundle]\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, content)
			if err != nil {
				t.Fatalf("Resolve error = %v", err)
			}
			if cfg.BundlePath != "" {
				t.Errorf("BundlePath = %q, want empty", cfg.BundlePath)
			}
			if len(cfg.BundleFolders) != 0 {
				t.Errorf("BundleFolders = %v, want none", cfg.BundleFolders)
			}
		})
	}
}

// TestBundlePathAbsolute checks that an absolute path is kept as written.
//
// @created-by T011
// @spec FR-001
func TestBundlePathAbsolute(t *testing.T) {
	for _, path := range []string{`C:\Work\acme-kb\memortex-bundle`, "/work/acme-kb/memortex-bundle"} {
		t.Run(path, func(t *testing.T) {
			cfg, _, err := writeWorktreeConfig(t, "[bundle]\npath = '"+path+"'\n")
			if err != nil {
				t.Fatalf("Resolve error = %v", err)
			}
			if cfg.BundlePath != path {
				t.Errorf("BundlePath = %q, want %q", cfg.BundlePath, path)
			}
		})
	}
}

// TestBundlePathRelative checks that a relative path is resolved against the
// folder of the config file, like ResolveProfilePath.
//
// @created-by T011
// @spec FR-001
func TestBundlePathRelative(t *testing.T) {
	cfg, path, err := writeWorktreeConfig(t, "[bundle]\npath = 'team/bundle'\n")
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	want := filepath.Join(filepath.Dir(path), "team", "bundle")
	if cfg.BundlePath != want {
		t.Errorf("BundlePath = %q, want %q", cfg.BundlePath, want)
	}
	if rule := ResolveProfilePath("team/bundle", path); cfg.BundlePath != rule {
		t.Errorf("BundlePath = %q, differs from the profile rule %q", cfg.BundlePath, rule)
	}
}

// TestBundleFoldersValid checks that absolute folder paths are read as written.
//
// @created-by T011
// @spec FR-001
func TestBundleFoldersValid(t *testing.T) {
	content := "[bundle.folders]\n" +
		"team-notes = 'C:" + `\` + "Work" + `\` + "acme-notes'\n" +
		"docs = '/work/docs'\n"
	cfg, _, err := writeWorktreeConfig(t, content)
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	want := map[string]string{"team-notes": `C:\Work\acme-notes`, "docs": "/work/docs"}
	if !reflect.DeepEqual(cfg.BundleFolders, want) {
		t.Errorf("BundleFolders = %v, want %v", cfg.BundleFolders, want)
	}
}

// TestBundleFoldersWithPath checks that [bundle] path and [bundle.folders]
// work together.
//
// @created-by T011
// @spec FR-001
func TestBundleFoldersWithPath(t *testing.T) {
	content := "[bundle]\npath = '/work/bundle'\n[bundle.folders]\nnotes = '/work/notes'\n"
	cfg, _, err := writeWorktreeConfig(t, content)
	if err != nil {
		t.Fatalf("Resolve error = %v", err)
	}
	if cfg.BundlePath != "/work/bundle" {
		t.Errorf("BundlePath = %q, want %q", cfg.BundlePath, "/work/bundle")
	}
	if want := map[string]string{"notes": "/work/notes"}; !reflect.DeepEqual(cfg.BundleFolders, want) {
		t.Errorf("BundleFolders = %v, want %v", cfg.BundleFolders, want)
	}
}

// TestBundleFoldersRelative checks that a relative folder path is an error with
// the position of its key.
//
// @created-by T011
// @spec FR-001
func TestBundleFoldersRelative(t *testing.T) {
	tests := []struct {
		name    string
		content string
		line    int
	}{
		{"relative name", "[bundle.folders]\nnotes = 'acme-notes'\n", 2},
		{"relative dots", "[bundle.folders]\nnotes = '../notes'\n", 2},
		{"relative Windows", "[bundle.folders]\nnotes = 'acme" + `\` + "notes'\n", 2},
		{"second key", "[bundle.folders]\ndocs = '/work/docs'\nnotes = 'acme-notes'\n", 3},
		{"after path", "[bundle]\npath = '/work/bundle'\n[bundle.folders]\nnotes = 'x'\n", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			wantError(t, err, path, tt.line, 1, "bundle.folders.notes")
			if err != nil && !strings.Contains(err.Error(), "must be an absolute path") {
				t.Errorf("error = %q, want it to contain %q", err, "must be an absolute path")
			}
		})
	}
}

// TestBundleFoldersEmpty checks that an empty or blank folder value is a config
// error with the position of its key, not a panic.
//
// @modified-by review-phase-2
// @spec FR-001
func TestBundleFoldersEmpty(t *testing.T) {
	tests := []struct {
		name    string
		content string
		line    int
	}{
		{"empty", "[bundle.folders]\nteam-notes = ''\n", 2},
		{"blank", "[bundle.folders]\nteam-notes = '  '\n", 2},
		{"second key", "[bundle.folders]\ndocs = '/work/docs'\nteam-notes = ''\n", 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			wantError(t, err, path, tt.line, 1, "bundle.folders.team-notes")
			if err != nil && !strings.Contains(err.Error(), "must be an absolute path") {
				t.Errorf("error = %q, want it to contain %q", err, "must be an absolute path")
			}
		})
	}
}

// TestBundleUnknownKey checks that an unknown key in [bundle] is an error in
// the "config error: <file>:<line>:<column>" format.
//
// @created-by T011
// @spec FR-001
func TestBundleUnknownKey(t *testing.T) {
	for name, content := range map[string]string{
		"only key":   "[bundle]\nbogus = 1\n",
		"after path": "[bundle]\npath = '/work/bundle'\nbogus = 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, content)
			line := strings.Count(content, "\n")
			wantError(t, err, path, line, 1, "unknown key bundle.bogus")
			if err == nil {
				return
			}
			if prefix := "config error: " + path + ":"; !strings.HasPrefix(err.Error(), prefix) {
				t.Errorf("error = %q, want prefix %q", err, prefix)
			}
		})
	}
}

// TestBundleLocalLayerRejectsBundleContent checks that profiles, card types and
// rules in config.toml are a config error with a position: the local layer keeps
// only [bundle] path and [bundle.folders] (FR-005, research R10).
//
// @created-by T034
// @spec FR-005
func TestBundleLocalLayerRejectsBundleContent(t *testing.T) {
	tests := []struct {
		name    string
		content string
		line    int
		msg     string
	}{
		{"profiles table", "[bundle.profiles]\nwork = 'x'\n", 1, "bundle.profiles"},
		{"profile entry", "[bundle.profiles.work]\ninstructions = 'x'\n", 1, "bundle.profiles"},
		{"card types table", "[bundle.card_types]\nmeeting = 'x'\n", 1, "bundle.card_types"},
		{"card type entry", "[bundle.card_types.meeting]\ndescription = 'x'\n", 1, "bundle.card_types"},
		{"rules array", "[[bundle.rules]]\nprofile = 'work'\n", 1, "bundle.rules"},
		{"after folders", "[bundle.folders]\nnotes = '/work/notes'\n[bundle.profiles]\nwork = 'x'\n", 3, "bundle.profiles"},
		{"after path", "[bundle]\npath = '/work/bundle'\n[[bundle.rules]]\nprofile = 'work'\n", 3, "bundle.rules"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, path, err := writeWorktreeConfig(t, tt.content)
			if err == nil {
				t.Fatal("Resolve error = nil, want a config error")
			}
			wantError(t, err, path, tt.line, 0, tt.msg)
			if prefix := "config error: " + path + ":" + strconv.Itoa(tt.line) + ":"; !strings.HasPrefix(err.Error(), prefix) {
				t.Errorf("error = %q, want prefix %q", err, prefix)
			}
		})
	}
}
